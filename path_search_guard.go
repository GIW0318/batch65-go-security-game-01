package task

import (
	"errors"
	"strings"
	"sync"
)

// Errors reported while configuring the search path and resolving commands.
var (
	ErrBadCommand    = errors.New("bad command")
	ErrNotFound      = errors.New("command not found")
	ErrNotExecutable = errors.New("command not executable")
	ErrBadDirectory  = errors.New("bad directory")
	ErrBadFile       = errors.New("bad file")
	ErrSearchLimit   = errors.New("search entry limit exceeded")
	ErrPathLimit     = errors.New("path length limit exceeded")
)

// Skip reasons classify why a search-path entry was not considered usable.
const (
	SkipReasonEmpty         = "empty"
	SkipReasonRelative      = "relative"
	SkipReasonUnregistered  = "unregistered"
	SkipReasonGroupWritable = "group-writable"
	SkipReasonNotExecutable = "not-executable"
	SkipReasonOwnerMismatch = "owner-mismatch"
)

// PathSearchConfig carries the bounds and the privileged owner used while
// resolving commands.
type PathSearchConfig struct {
	MaxSearchEntries int
	MaxCacheEntries  int
	MaxPathLen       int
	PrivilegedOwner  string
}

// SkipRecord names one search directory that was rejected and why.
type SkipRecord struct {
	DirPath string
	Reason  string
}

// ResolveResult is the outcome of resolving one command.
type ResolveResult struct {
	Command    string
	Path       string
	DirIndex   int
	CacheHit   bool
	Generation int
	Skipped    []SkipRecord
}

// ResolveStats reports resolution counters.
type ResolveStats struct {
	Resolves int
	Hits     int
	Misses   int
	Skips    int
	Rejects  int
}

type directoryRecord struct {
	path          string
	identity      string
	owner         string
	groupWritable bool
	restricted    bool
}

type fileRecord struct {
	owner      string
	executable bool
}

type fileKey struct {
	dirPath string
	name    string
}

type cacheRecord struct {
	path       string
	dirIndex   int
	generation int
}

// PathSearchGuard resolves a command against registered directories, skips
// unsafe search entries and keeps a generation scoped resolution cache.
type PathSearchGuard struct {
	cfg PathSearchConfig

	mu          sync.Mutex
	searchPath  []string
	directories map[string]directoryRecord
	files       map[fileKey]fileRecord
	generation  int
	cache       map[string]cacheRecord
	stats       ResolveStats
}

// NewPathSearchGuard builds an empty guard with the supplied bounds.
func NewPathSearchGuard(cfg PathSearchConfig) *PathSearchGuard {
	return &PathSearchGuard{
		cfg:         cfg,
		directories: make(map[string]directoryRecord),
		files:       make(map[fileKey]fileRecord),
		generation:  1,
		cache:       make(map[string]cacheRecord),
	}
}

// Config returns the bounds the guard was built with.
func (g *PathSearchGuard) Config() PathSearchConfig {
	return g.cfg
}

// SetSearchPath replaces the search path after validating its entries.
func (g *PathSearchGuard) SetSearchPath(entries []string) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	if len(entries) > g.cfg.MaxSearchEntries {
		return ErrSearchLimit
	}
	for _, entry := range entries {
		if len(entry) > g.cfg.MaxPathLen {
			return ErrPathLimit
		}
	}

	g.ensureStateLocked()
	g.searchPath = append([]string(nil), entries...)
	g.advanceGenerationLocked()
	return nil
}

// SearchPath returns a copy of the configured search path.
func (g *PathSearchGuard) SearchPath() []string {
	g.mu.Lock()
	defer g.mu.Unlock()

	return append([]string(nil), g.searchPath...)
}

// RegisterDirectory records one directory, its identity token and its trust
// attributes.
func (g *PathSearchGuard) RegisterDirectory(path, identity, owner string, groupWritable, restricted bool) error {
	if path == "" || strings.IndexByte(path, 0) >= 0 {
		return ErrBadDirectory
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	g.ensureStateLocked()
	g.directories[path] = directoryRecord{
		path:          path,
		identity:      identity,
		owner:         owner,
		groupWritable: groupWritable,
		restricted:    restricted,
	}
	g.advanceGenerationLocked()
	return nil
}

// RegisterFile records one file inside a registered directory.
func (g *PathSearchGuard) RegisterFile(dirPath, name, owner string, executable bool) error {
	if dirPath == "" || strings.IndexByte(dirPath, 0) >= 0 {
		return ErrBadDirectory
	}
	if !validFileName(name) {
		return ErrBadFile
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	g.ensureStateLocked()
	if _, ok := g.directories[dirPath]; !ok {
		return ErrBadDirectory
	}
	g.files[fileKey{dirPath: dirPath, name: name}] = fileRecord{
		owner:      owner,
		executable: executable,
	}
	g.advanceGenerationLocked()
	return nil
}

// SetExecutable changes the executable bit of one registered file.
func (g *PathSearchGuard) SetExecutable(dirPath, name string, executable bool) error {
	if dirPath == "" || strings.IndexByte(dirPath, 0) >= 0 {
		return ErrBadDirectory
	}
	if !validFileName(name) {
		return ErrBadFile
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	g.ensureStateLocked()
	if _, ok := g.directories[dirPath]; !ok {
		return ErrBadDirectory
	}
	key := fileKey{dirPath: dirPath, name: name}
	file, ok := g.files[key]
	if !ok {
		return ErrBadFile
	}
	file.executable = executable
	g.files[key] = file
	g.advanceGenerationLocked()
	return nil
}

// SetDirectoryIdentity replaces the identity token of one directory, which
// retires the current resolution cache generation.
func (g *PathSearchGuard) SetDirectoryIdentity(path, identity string) error {
	if path == "" || strings.IndexByte(path, 0) >= 0 {
		return ErrBadDirectory
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	g.ensureStateLocked()
	directory, ok := g.directories[path]
	if !ok {
		return ErrBadDirectory
	}
	directory.identity = identity
	g.directories[path] = directory
	g.advanceGenerationLocked()
	return nil
}

// Resolve returns the executable candidate for one command.
func (g *PathSearchGuard) Resolve(command string) (ResolveResult, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	if command == "" || strings.IndexByte(command, 0) >= 0 {
		g.ensureStateLocked()
		g.stats.Rejects++
		return ResolveResult{}, ErrBadCommand
	}

	g.ensureStateLocked()
	if strings.ContainsRune(command, '/') {
		result, err := g.resolveDirectLocked(command)
		if err != nil {
			g.stats.Rejects++
			return result, err
		}
		g.stats.Resolves++
		return result, nil
	}

	if cached, ok := g.cache[command]; ok {
		if cached.generation == g.generation {
			g.stats.Resolves++
			g.stats.Hits++
			return ResolveResult{
				Command:    command,
				Path:       cached.path,
				DirIndex:   cached.dirIndex,
				CacheHit:   true,
				Generation: cached.generation,
			}, nil
		}
		delete(g.cache, command)
	}

	g.stats.Misses++
	result, err := g.searchLocked(command)
	g.stats.Skips += len(result.Skipped)
	if err != nil {
		g.stats.Rejects++
		return result, err
	}

	g.stats.Resolves++
	if g.cfg.MaxCacheEntries > 0 && len(g.cache) < g.cfg.MaxCacheEntries {
		g.cache[command] = cacheRecord{
			path:       result.Path,
			dirIndex:   result.DirIndex,
			generation: result.Generation,
		}
	}
	return result, nil
}

// Lookup returns the cached resolution of one command.
func (g *PathSearchGuard) Lookup(command string) (ResolveResult, bool) {
	if command == "" || strings.IndexByte(command, 0) >= 0 || strings.ContainsRune(command, '/') {
		return ResolveResult{}, false
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	g.ensureStateLocked()
	cached, ok := g.cache[command]
	if !ok {
		return ResolveResult{}, false
	}
	if cached.generation != g.generation {
		delete(g.cache, command)
		return ResolveResult{}, false
	}
	return ResolveResult{
		Command:    command,
		Path:       cached.path,
		DirIndex:   cached.dirIndex,
		CacheHit:   true,
		Generation: cached.generation,
	}, true
}

// Generation returns the current cache generation.
func (g *PathSearchGuard) Generation() int {
	g.mu.Lock()
	defer g.mu.Unlock()

	g.ensureStateLocked()
	return g.generation
}

// CacheSize returns the number of cached resolutions.
func (g *PathSearchGuard) CacheSize() int {
	g.mu.Lock()
	defer g.mu.Unlock()

	g.ensureStateLocked()
	return len(g.cache)
}

// InvalidateCache discards every cached resolution and starts a new
// generation.
func (g *PathSearchGuard) InvalidateCache() error {
	g.mu.Lock()
	defer g.mu.Unlock()

	g.ensureStateLocked()
	g.advanceGenerationLocked()
	return nil
}

// Stats returns the resolution counters.
func (g *PathSearchGuard) Stats() ResolveStats {
	g.mu.Lock()
	defer g.mu.Unlock()

	g.ensureStateLocked()
	return g.stats
}

func (g *PathSearchGuard) resolveDirectLocked(command string) (ResolveResult, error) {
	separator := strings.LastIndex(command, "/")
	dirPath := command[:separator]
	if separator == 0 {
		dirPath = "/"
	}
	name := command[separator+1:]
	result := ResolveResult{
		Command:    command,
		DirIndex:   -1,
		Generation: g.generation,
	}

	if name == "" || !validFileName(name) {
		return result, ErrNotFound
	}
	directory, ok := g.directories[dirPath]
	if !ok {
		return result, ErrNotFound
	}
	file, ok := g.files[fileKey{dirPath: dirPath, name: name}]
	if !ok {
		return result, ErrNotFound
	}
	if !file.executable {
		return result, ErrNotExecutable
	}
	if directory.restricted && file.owner != g.cfg.PrivilegedOwner {
		return result, ErrNotExecutable
	}

	result.Path = command
	return result, nil
}

func (g *PathSearchGuard) searchLocked(command string) (ResolveResult, error) {
	result := ResolveResult{
		Command:    command,
		DirIndex:   -1,
		Generation: g.generation,
	}
	var skipped []SkipRecord

	for index, dirPath := range g.searchPath {
		reason := g.searchEntrySkipReasonLocked(dirPath)
		if reason != "" {
			skipped = append(skipped, SkipRecord{DirPath: dirPath, Reason: reason})
			continue
		}

		directory := g.directories[dirPath]
		file, ok := g.files[fileKey{dirPath: dirPath, name: command}]
		if !ok {
			continue
		}
		if !file.executable {
			skipped = append(skipped, SkipRecord{DirPath: dirPath, Reason: SkipReasonNotExecutable})
			continue
		}
		if directory.restricted && file.owner != g.cfg.PrivilegedOwner {
			skipped = append(skipped, SkipRecord{DirPath: dirPath, Reason: SkipReasonOwnerMismatch})
			continue
		}

		result.Path = joinPath(dirPath, command)
		result.DirIndex = index
		result.Skipped = skipped
		return result, nil
	}

	result.Skipped = skipped
	return result, ErrNotFound
}

func (g *PathSearchGuard) searchEntrySkipReasonLocked(dirPath string) string {
	if dirPath == "" {
		return SkipReasonEmpty
	}
	if !strings.HasPrefix(dirPath, "/") {
		return SkipReasonRelative
	}
	directory, ok := g.directories[dirPath]
	if !ok {
		return SkipReasonUnregistered
	}
	if directory.groupWritable {
		return SkipReasonGroupWritable
	}
	return ""
}

func (g *PathSearchGuard) ensureStateLocked() {
	if g.directories == nil {
		g.directories = make(map[string]directoryRecord)
	}
	if g.files == nil {
		g.files = make(map[fileKey]fileRecord)
	}
	if g.cache == nil {
		g.cache = make(map[string]cacheRecord)
	}
	if g.generation < 1 {
		g.generation = 1
	}
}

func (g *PathSearchGuard) advanceGenerationLocked() {
	g.ensureStateLocked()
	g.cache = make(map[string]cacheRecord)
	g.generation++
}

func validFileName(name string) bool {
	if name == "" || name == "." || name == ".." || strings.IndexByte(name, 0) >= 0 {
		return false
	}
	return !strings.ContainsRune(name, '/')
}

func joinPath(dirPath, name string) string {
	if strings.HasSuffix(dirPath, "/") {
		return dirPath + name
	}
	return dirPath + "/" + name
}
