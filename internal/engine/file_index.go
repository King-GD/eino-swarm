package engine

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"

	"github.com/LubyRuffy/eino-swarm/internal/store"
)

type workspaceDirectory struct {
	path string
	info fs.FileInfo
}

type workspaceListing struct {
	// A query obtains size and modification time only for its matched paths.
	entries []string
	dirs    []workspaceDirectory
}

type workspaceScan struct {
	gen     uint64
	done    chan struct{}
	refresh bool
	listing workspaceListing
	err     error
}

// workspaceScans shares complete workspace walks. A cached listing is usable
// only while its directory identities and modification times still match.
// Root refreshes and API mutations can also invalidate a listing explicitly.
type workspaceScans struct {
	mu      sync.Mutex
	stopped bool
	gen     map[string]uint64
	current map[string]*workspaceScan
	flight  map[string]*workspaceScan
	wg      sync.WaitGroup
	ctx     context.Context
	cancel  context.CancelFunc
	roots   map[string]workspaceRootIdentity
}

type workspaceRootIdentity struct {
	info fs.FileInfo
	key  string
}

func (s *workspaceScans) rootKey(path string, info fs.FileInfo) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.initLocked()
	if record, ok := s.roots[path]; ok && os.SameFile(record.info, info) {
		return record.key
	}
	key := store.NewID("root_")
	s.roots[path] = workspaceRootIdentity{info: info, key: key}
	s.gen[path]++
	delete(s.current, path)
	return key
}
func (s *workspaceScans) initLocked() {
	if s.gen != nil {
		return
	}
	s.ctx, s.cancel = context.WithCancel(context.Background())
	s.gen = map[string]uint64{}
	s.current = map[string]*workspaceScan{}
	s.flight = map[string]*workspaceScan{}
	s.roots = map[string]workspaceRootIdentity{}
}

func (s *workspaceScans) stop() {
	s.mu.Lock()
	s.initLocked()
	s.stopped = true
	s.cancel()
	s.mu.Unlock()
	s.wg.Wait()
}

func (s *workspaceScans) refresh(root string, scan func(context.Context, string) (workspaceListing, error)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.initLocked()
	if s.stopped {
		return
	}
	s.gen[root]++
	delete(s.current, root)
	if flight := s.flight[root]; flight != nil {
		flight.refresh = true
		return
	}
	s.startScanLocked(root, scan)
}

func (s *workspaceScans) dropAll() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.initLocked()
	if s.stopped {
		return
	}
	for root := range s.gen {
		s.gen[root]++
	}
	for _, flight := range s.flight {
		flight.refresh = false
	}
	clear(s.current)
}

func (s *workspaceScans) paths(ctx context.Context, root *os.Root, scan func(context.Context, string) (workspaceListing, error)) ([]string, error) {
	var stale *workspaceScan
	for range 3 {
		current, err := s.scan(ctx, root.Name(), scan, stale)
		if err != nil {
			return nil, err
		}
		valid, err := current.listing.unchanged(ctx, root)
		if err != nil {
			return nil, err
		}
		if valid {
			return current.listing.entries, nil
		}
		stale = current
	}
	return nil, errors.New("workspace directories changed during file search")
}

func (s *workspaceScans) scan(ctx context.Context, root string, scan func(context.Context, string) (workspaceListing, error), stale *workspaceScan) (*workspaceScan, error) {
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		s.mu.Lock()
		s.initLocked()
		if s.stopped {
			err := s.ctx.Err()
			s.mu.Unlock()
			return nil, err
		}
		want := s.gen[root]
		if cur := s.current[root]; cur != nil && cur != stale && cur.gen == want {
			s.mu.Unlock()
			return cur, nil
		}
		flight := s.flight[root]
		if flight == nil {
			flight = s.startScanLocked(root, scan)
		}
		s.mu.Unlock()

		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-flight.done:
		}
		s.mu.Lock()
		superseded := s.gen[root] != flight.gen
		s.mu.Unlock()
		if superseded {
			continue
		}
		if flight.err != nil {
			return nil, flight.err
		}
		return flight, nil
	}
}

func (s *workspaceScans) startScanLocked(root string, scan func(context.Context, string) (workspaceListing, error)) *workspaceScan {
	gen := s.gen[root]
	s.gen[root] = gen // Track even the first generation for a concurrent dropAll.
	flight := &workspaceScan{gen: gen, done: make(chan struct{})}
	s.flight[root] = flight
	scanCtx := s.ctx
	s.wg.Add(1)

	go func() {
		defer s.wg.Done()
		listing, err := scan(scanCtx, root)
		s.mu.Lock()
		defer s.mu.Unlock()
		flight.listing, flight.err = listing, err
		delete(s.flight, root)
		if !s.stopped {
			if flight.refresh {
				// All invalidations during the old walk share this successor.
				s.startScanLocked(root, scan)
			} else if err == nil && s.gen[root] == gen {
				s.current[root] = flight
			}
		}
		close(flight.done)
	}()
	return flight
}

func (e *Engine) scanListed(ctx context.Context, root string) (workspaceListing, error) {
	if e.scanWorkspace != nil {
		return e.scanWorkspace(ctx, root)
	}
	return scanListedPaths(ctx, root)
}

// invalidateFileScan forgets the listing for root and starts the replacement
// walk without waiting. A query that arrives during that walk shares it.
func (e *Engine) invalidateFileScan(root string) {
	if root == "" {
		return
	}
	e.fileScans.refresh(root, e.scanListed)
}

func scanListedPaths(ctx context.Context, workspace string) (workspaceListing, error) {
	if err := ctx.Err(); err != nil {
		return workspaceListing{}, err
	}
	var listing workspaceListing
	err := filepath.WalkDir(workspace, func(abs string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if d.IsDir() && abs != workspace && skipListedDir(d.Name()) {
			return filepath.SkipDir
		}
		rel, err := filepath.Rel(workspace, abs)
		if err != nil {
			return err
		}
		name := filepath.ToSlash(rel)
		if d.IsDir() {
			info, err := d.Info()
			if err != nil {
				return err
			}
			listing.dirs = append(listing.dirs, workspaceDirectory{path: name, info: info})
		}
		if name != "." {
			listing.entries = append(listing.entries, name)
		}
		return nil
	})
	if err != nil {
		return workspaceListing{}, err
	}
	return listing, nil
}

func (listing workspaceListing) unchanged(ctx context.Context, root *os.Root) (bool, error) {
	for _, dir := range listing.dirs {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		info, err := root.Lstat(filepath.FromSlash(dir.path))
		if errors.Is(err, fs.ErrNotExist) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if !info.IsDir() || !os.SameFile(info, dir.info) || !info.ModTime().Equal(dir.info.ModTime()) || info.Mode() != dir.info.Mode() {
			return false, nil
		}
	}
	return true, nil
}

func filterWorkspaceEntries(ctx context.Context, root *os.Root, query string, entries []string) ([]FileEntry, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	needle := strings.ToLower(query)
	out := make([]FileEntry, 0)
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !strings.Contains(strings.ToLower(entry), needle) {
			continue
		}
		info, err := root.Lstat(filepath.FromSlash(entry))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out = append(out, FileEntry{Path: entry, Name: path.Base(entry), Dir: info.IsDir(), Size: info.Size(), Modified: info.ModTime()})
	}
	return out, nil
}
