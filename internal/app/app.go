// Package app wires the process together: config, database, model pool,
// engine and HTTP server. Both shells (`zwai web` and `zwai desktop`) build
// the same App, which is what keeps them functionally identical.
package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/LubyRuffy/eino-swarm/frontend"
	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/desktoppair"
	"github.com/LubyRuffy/eino-swarm/internal/engine"
	"github.com/LubyRuffy/eino-swarm/internal/panelplugins/easm"
	"github.com/LubyRuffy/eino-swarm/internal/peerfiles"
	"github.com/LubyRuffy/eino-swarm/internal/peerresource"
	"github.com/LubyRuffy/eino-swarm/internal/provider"
	"github.com/LubyRuffy/eino-swarm/internal/remote"
	"github.com/LubyRuffy/eino-swarm/internal/search"
	"github.com/LubyRuffy/eino-swarm/internal/server"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/LubyRuffy/eino-swarm/internal/update"
)

// Options configures the process.
type Options struct {
	// DataDir holds the config file, the database and the workspaces. Empty
	// means the default (~/.zwai-swarm, or ZWAI_HOME).
	DataDir string
	// Addr is the listen address. Empty means the configured one; ":0" or
	// "127.0.0.1:0" picks a free port, which is what desktop mode does.
	Addr string
	// Mock runs on the scripted offline provider.
	Mock bool
	// Mode is server.ModeWeb or server.ModeDesktop.
	Mode string
	// Version is reported by /api/meta.
	Version string
	// Assets overrides the embedded front end; nil uses the embedded bundle.
	Assets fs.FS
	// NoAssets serves the API only, which is what the handler tests want.
	NoAssets bool
	// DeferRestore lets the engine publish its listener before recovery.
	DeferRestore bool
	// HostUpdateTrial permits only the existing Pairlink identity and the
	// local metadata probe until the boot supervisor authorizes work.
	HostUpdateTrial bool
	// HostListener is a duplicate owned by this child. The boot supervisor
	// keeps the original listening socket across child replacement.
	HostListener net.Listener
}

// App is an assembled, not-yet-listening process.
type App struct {
	Config *config.Config
	Store  *store.Store
	Pool   *provider.Pool
	Engine *engine.Engine
	Server *server.Server
	Remote *remote.Host
	Peers  *desktoppair.Service
	Search *search.Service
	Logger *slog.Logger

	hostUpdate *update.HostService
	hostTrial  atomic.Bool

	addr      string
	restoreMu sync.Mutex
	restored  bool

	startupCtx  context.Context
	startupStop context.CancelFunc

	// Serve can bind lazily while another goroutine asks for the URL or shuts
	// the process down, so the listener and the server are behind a lock.
	mu           sync.Mutex
	listener     net.Listener
	hostListener net.Listener
	http         *http.Server
	// httpStop cancels every in-flight request, including the event stream.
	// Without it, Shutdown waits out the whole deadline for a connection that
	// is designed never to end — Cmd+Q freezes the window, then Wails warns
	// that the window it just closed is already gone.
	httpStop context.CancelFunc
}

// New assembles everything. The caller owns Close.
func New(opts Options) (*App, error) {
	cfg, err := config.Load(opts.DataDir)
	if err != nil {
		return nil, err
	}
	logger := newLogger(cfg)

	phaseStarted := time.Now()
	st, err := store.Open(cfg.DBPath())
	if err != nil {
		return nil, err
	}
	if err := easm.UpgradeStoredPanels(context.Background(), st); err != nil {
		_ = st.Close()
		return nil, fmt.Errorf("app: upgrade saved EASM panels: %w", err)
	}
	logger.Info("engine startup", "phase", "database_ready", "duration_ms", time.Since(phaseStarted).Milliseconds())
	phaseStarted = time.Now()

	pool := provider.New(cfg)
	if opts.Mock {
		pool = provider.NewMock(cfg)
		logger.Info("running on the scripted offline provider; no model will be called")
	}
	eng := engine.New(cfg, st, pool, logger)
	idx := search.New(st, pool, cfg, logger)
	eng.SetThreadIndex(idx)
	eng.BeginRestore()

	assets := opts.Assets
	if assets == nil && !opts.NoAssets {
		assets = frontend.Assets()
	}
	addr := opts.Addr
	if addr == "" {
		addr = cfg.Server.Addr
	}
	srv, err := server.New(server.Options{
		Engine:  eng,
		Logger:  logger,
		Version: opts.Version,
		Mode:    opts.Mode,
		Assets:  assets,
		Reveal:  revealFor(opts.Mode, addr),
		OpenURL: openURLFor(opts.Mode, addr),
		Updater: desktopUpdater(cfg, opts),
	})
	if err != nil {
		idx.Stop()
		eng.Shutdown()
		_ = st.Close()
		return nil, err
	}

	host := remote.New(eng, cfg, logger)
	host.SetVersion(opts.Version)
	srv.SetRemote(host)
	peerFiles, resources := peerfiles.New(eng), peerresource.New(eng)
	resources.SetAttachmentOpener(peerFiles.OpenReceived)
	peers := desktoppair.New(cfg, func(ctx context.Context, source, op string, payload json.RawMessage) (any, error) {
		if value, handled, err := peerFiles.Handle(ctx, source, op, payload); handled {
			return value, err
		}
		value, err := resources.Handle(ctx, source, op, payload)
		return value, server.PublicPeerResourceError(err)
	})
	drafts := peerDraftHandler(eng, peers)
	srv.SetPeers(peers, peerFiles, resources, drafts)
	installPeerTools(eng, peers)
	host.SetPeerDraftHandler(drafts)
	if !opts.HostUpdateTrial {
		host.StartBackground()
		peers.Start()
	}
	srv.SetSearch(idx)
	logger.Info("engine startup", "phase", "local_handlers_ready", "duration_ms", time.Since(phaseStarted).Milliseconds())
	startupCtx, startupStop := context.WithCancel(context.Background())
	a := &App{
		Config: cfg, Store: st, Pool: pool, Engine: eng, Server: srv,
		Remote: host, Peers: peers, Search: idx, Logger: logger, addr: addr,
		startupCtx: startupCtx, startupStop: startupStop, hostListener: opts.HostListener,
	}
	a.hostTrial.Store(opts.HostUpdateTrial)
	if !opts.DeferRestore {
		if err := a.Restore(context.Background()); err != nil {
			a.Shutdown(context.Background())
			return nil, err
		}
	}
	return a, nil
}

func desktopUpdater(cfg *config.Config, opts Options) *update.Service {
	return &update.Service{Current: opts.Version, DataDir: cfg.DataDir(), Mock: opts.Mock}
}

func newLogger(cfg *config.Config) *slog.Logger {
	return slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{
		Level: slog.Level(cfg.SlogLevel()),
	}))
}

// Listen binds the address without serving yet, so the caller can learn the
// real URL before anything tries to load it. Desktop mode needs that: the
// window cannot open until the port is known.
func (a *App) Listen() (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.listen()
}

// listen is Listen with the lock already held.
func (a *App) listen() (string, error) {
	ln := a.hostListener
	if ln != nil {
		a.hostListener = nil
	} else {
		var err error
		ln, err = net.Listen("tcp", a.addr)
		if err != nil {
			return "", fmt.Errorf("app: listen on %s: %w", a.addr, err)
		}
	}
	a.listener = ln
	reqCtx, stop := context.WithCancel(context.Background())
	a.httpStop = stop
	a.http = &http.Server{
		Handler: http.HandlerFunc(a.serveRequest),
		// No write timeout: the event stream is a response that lasts as long
		// as the tab is open.
		ReadHeaderTimeout: 10 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return reqCtx },
	}
	return a.url(), nil
}

// URL is the base URL of the listening server.
func (a *App) URL() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.url()
}

func (a *App) url() string {
	if a.listener == nil {
		return ""
	}
	host := a.listener.Addr().String()
	if tcp, ok := a.listener.Addr().(*net.TCPAddr); ok && tcp.IP.IsUnspecified() {
		host = fmt.Sprintf("127.0.0.1:%d", tcp.Port)
	}
	return "http://" + host
}

// Serve blocks until the server stops.
func (a *App) Serve() error {
	a.mu.Lock()
	if a.listener == nil {
		if _, err := a.listen(); err != nil {
			a.mu.Unlock()
			return err
		}
	}
	srv, ln := a.http, a.listener
	a.mu.Unlock()

	err := srv.Serve(ln)
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

// Shutdown stops accepting requests, abandons in-memory runs (the turns stay
// unfinished so the next start can continue them) and closes the database.
func (a *App) Shutdown(ctx context.Context) {
	if a.startupStop != nil {
		a.startupStop()
	}
	a.restoreMu.Lock()
	defer a.restoreMu.Unlock()
	a.mu.Lock()
	srv := a.http
	stop := a.httpStop
	a.httpStop = nil
	a.mu.Unlock()
	if stop != nil {
		stop()
	}
	if srv != nil {
		if err := srv.Shutdown(ctx); err != nil {
			_ = srv.Close()
		}
	}
	if a.Peers != nil {
		a.Peers.Close()
	}
	if a.Remote != nil {
		a.Remote.Stop()
	}
	if a.hostUpdate != nil {
		a.hostUpdate.Close()
	}
	if a.Search != nil {
		a.Search.Stop()
	}
	a.Engine.Shutdown()
	if err := a.Store.Close(); err != nil {
		a.Logger.Warn("could not close the database", "err", err)
	}
}

// OpenURL opens url in the system browser. Shells that attached to an engine
// they do not own use this; they have no App to ask.
func OpenURL(url string) error { return openURL(url) }
func (a *App) OpenBrowser() error {
	url := a.URL()
	if url == "" {
		return errors.New("app: the server is not listening yet")
	}
	return openURL(url)
}

// launch starts a detached OS command. It is a variable so tests can check
// which command would run without actually opening a browser or a Finder
// window on the machine running them.
var launch = func(name string, args ...string) error {
	return exec.Command(name, args...).Start()
}

func openURL(url string) error {
	switch runtime.GOOS {
	case "darwin":
		return launch("open", url)
	case "windows":
		return launch("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		return launch("xdg-open", url)
	}
}

// revealFor returns the file-manager hook, but only for the desktop shell:
// spawning a file manager on the server's machine is a reasonable thing for a
// desktop app to do and an unreasonable one for a web server.
func revealFor(mode, addr string) func(string) error {
	if mode == server.ModeDesktop || (mode == server.ModeEngine && loopbackBind(addr)) {
		return revealPath
	}
	return nil
}

func openURLFor(mode, addr string) func(string) error {
	if mode == server.ModeDesktop || (mode == server.ModeEngine && loopbackBind(addr)) {
		return openURL
	}
	return nil
}

// loopbackBind is the only listen address that may spawn Finder or a browser.
// A shared engine on 127.0.0.1 is the desktop. A non-loopback web bind is not.
func loopbackBind(addr string) bool {
	if strings.TrimSpace(addr) == "" {
		return true
	}
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		host = addr
	}
	if host == "" || host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func revealPath(path string) error {
	var err error
	switch runtime.GOOS {
	case "darwin":
		err = launch("open", "-R", path)
	case "windows":
		err = launch("explorer", "/select,"+path)
	default:
		// No portable "select the file" on Linux; opening the containing
		// directory is the closest equivalent every file manager supports.
		err = launch("xdg-open", parentDir(path))
	}
	if err != nil {
		return fmt.Errorf("app: could not open the file manager: %w", err)
	}
	return nil
}

func parentDir(path string) string {
	info, err := os.Stat(path)
	if err == nil && info.IsDir() {
		return path
	}
	return filepath.Dir(path)
}
