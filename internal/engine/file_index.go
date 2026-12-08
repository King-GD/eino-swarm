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

func (s *workspaceScans) drop(root string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.initLocked()
	if s.stopped {
		return
	}
	s.gen[root]++
	delete(s.current, root)
}

func (s *workspaceScans) dropAll() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.initLocked()
	if s.stopped {
		return
	}
	next := make(map[string]uint64, len(s.gen)+len(s.current))
	for root, gen := range s.gen {
		next[root] = gen + 1
	}
	for root := range s.current {
		if _, ok := next[root]; !ok {
			next[root] = 1
		}
	}
	s.gen = next
	s.current = map[string]*workspaceScan{}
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
	if f := s.flight[root]; f != nil && f.gen == want {
		s.mu.Unlock()
		return waitWorkspaceScan(ctx, f)
	}
	f := &workspaceScan{gen: want, done: make(chan struct{})}
	s.flight[root] = f
	scanCtx := s.ctx
	s.wg.Add(1)
	s.mu.Unlock()

	go func() {
		defer s.wg.Done()
		listing, err := scan(scanCtx, root)
		s.mu.Lock()
		f.listing, f.err = listing, err
		if err == nil && !s.stopped && s.gen[root] == want {
			s.current[root] = f
		}
		if s.flight[root] == f {
			delete(s.flight, root)
		}
		close(f.done)
		s.mu.Unlock()
	}()
	return waitWorkspaceScan(ctx, f)
}

func waitWorkspaceScan(ctx context.Context, f *workspaceScan) (*workspaceScan, error) {
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-f.done:
		if f.err != nil {
			return nil, f.err
		}
		return f, nil
	}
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
	e.fileScans.drop(root)
	go func() {
		_, _ = e.fileScans.scan(context.Background(), root, e.scanListed, nil)
	}()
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
