package task

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"sync"
)

// Errors reported while registering and resolving import metadata.
var (
	ErrInvalidRequest   = errors.New("invalid request")
	ErrPrefixMismatch   = errors.New("module path prefix mismatch")
	ErrUnsafeProtocol   = errors.New("unsafe fetch protocol")
	ErrHostMismatch     = errors.New("repository host mismatch")
	ErrRootNotAncestor  = errors.New("repository root is not an ancestor")
	ErrRedirectBudget   = errors.New("redirect budget exhausted")
	ErrMetaBudget       = errors.New("metadata entry budget exhausted")
	ErrGenerationBudget = errors.New("metadata generation budget exhausted")
	ErrUnknownPath      = errors.New("module path not resolved")
	ErrBadSnapshot      = errors.New("malformed metadata snapshot")
)

// MetaGuardConfig bounds the metadata cache. A non-positive MaxPaths or
// MaxGenerations means that dimension is not capped; MaxRedirects at or below
// zero allows no redirect at all.
type MetaGuardConfig struct {
	MaxPaths       int
	MaxRedirects   int
	MaxGenerations int
}

// ImportMeta is one declaration fetched for a module path.
type ImportMeta struct {
	ModulePath  string
	Protocol    string
	Roots       []string
	Redirect    string
	RedirectTag string
}

// MetaDecision is the accepted resolution of one module path.
type MetaDecision struct {
	Path       string
	RepoRoot   string
	Protocol   string
	Generation int
	Redirects  int
	Digest     string
}

// MetaGuardStats reports the current metadata cache occupancy.
type MetaGuardStats struct {
	Paths       int
	Generations int
	Rejected    int
	Redirects   int
}

// metaEntry is the cached state of one resolved module path.
type metaEntry struct {
	decision MetaDecision
	digest   string
}

// GoImportMetaGuard owns import metadata declarations, their decisions and the
// generation counters behind them.
type GoImportMetaGuard struct {
	cfg      MetaGuardConfig
	mu       sync.Mutex
	entries  map[string]metaEntry
	rejected int
}

// NewGoImportMetaGuard builds an empty guard with the given bounds.
func NewGoImportMetaGuard(cfg MetaGuardConfig) *GoImportMetaGuard {
	return &GoImportMetaGuard{cfg: cfg, entries: make(map[string]metaEntry)}
}

// Config returns the bounds the guard was built with.
func (g *GoImportMetaGuard) Config() MetaGuardConfig {
	return g.cfg
}

func writeDigestField(w io.Writer, field string) {
	fmt.Fprintf(w, "%d:%s;", len(field), field)
}

// MetaDigest returns the digest of the whole declaration.
func (g *GoImportMetaGuard) MetaDigest(meta ImportMeta) string {
	h := sha256.New()
	writeDigestField(h, meta.ModulePath)
	writeDigestField(h, meta.Protocol)
	fmt.Fprintf(h, "%d;", len(meta.Roots))
	for _, root := range meta.Roots {
		writeDigestField(h, root)
	}
	writeDigestField(h, meta.Redirect)
	writeDigestField(h, meta.RedirectTag)
	return hex.EncodeToString(h.Sum(nil))
}

// RedirectTag returns the verifiable tag bound to a module path and a redirect
// target.
func (g *GoImportMetaGuard) RedirectTag(path, redirect string) string {
	h := sha256.New()
	writeDigestField(h, path)
	writeDigestField(h, redirect)
	return hex.EncodeToString(h.Sum(nil))
}

// validRequestPath reports whether the path is slash segmented with a host
// first and no empty segments.
func validRequestPath(path string) bool {
	if path == "" {
		return false
	}
	for _, segment := range strings.Split(path, "/") {
		if segment == "" {
			return false
		}
	}
	return true
}

// prefixMatches reports whether the declared module path equals the requested
// path or is a whole-segment ancestor of it.
func prefixMatches(modulePath, requestPath string) bool {
	if modulePath == "" {
		return false
	}
	return modulePath == requestPath || strings.HasPrefix(requestPath, modulePath+"/")
}

// selectRoot picks the first declared root whose path portion is an ancestor
// of (or equal to) the module path with its host stripped.
func selectRoot(meta ImportMeta) (string, bool) {
	moduleSegments := strings.Split(meta.ModulePath, "/")
	modulePathSegments := moduleSegments[1:]
	for _, root := range meta.Roots {
		rootSegments := strings.Split(root, "/")
		valid := len(rootSegments) >= 1
		for _, segment := range rootSegments {
			if segment == "" {
				valid = false
				break
			}
		}
		if !valid {
			continue
		}
		rootPathSegments := rootSegments[1:]
		if len(rootPathSegments) > len(modulePathSegments) {
			continue
		}
		ancestor := true
		for i := range rootPathSegments {
			if rootPathSegments[i] != modulePathSegments[i] {
				ancestor = false
				break
			}
		}
		if ancestor {
			return root, true
		}
	}
	return "", false
}

func redirectLimit(maxRedirects int) int {
	if maxRedirects <= 0 {
		return 0
	}
	return maxRedirects
}

// redirectedPathsLocked counts cached paths whose decisions used a redirect.
func (g *GoImportMetaGuard) redirectedPathsLocked() int {
	count := 0
	for _, entry := range g.entries {
		if entry.decision.Redirects > 0 {
			count++
		}
	}
	return count
}

// Register validates one declaration and caches the resulting decision.
func (g *GoImportMetaGuard) Register(requestPath string, meta ImportMeta) (MetaDecision, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	if !validRequestPath(requestPath) {
		g.rejected++
		return MetaDecision{}, ErrInvalidRequest
	}
	reject := func(err error) (MetaDecision, error) {
		delete(g.entries, requestPath)
		g.rejected++
		return MetaDecision{}, err
	}

	if !prefixMatches(meta.ModulePath, requestPath) {
		return reject(ErrPrefixMismatch)
	}
	if meta.Protocol != "https" && meta.Protocol != "ssh" {
		return reject(ErrUnsafeProtocol)
	}
	root, ok := selectRoot(meta)
	if !ok {
		return reject(ErrRootNotAncestor)
	}

	requestHost := strings.SplitN(requestPath, "/", 2)[0]
	rootHost := strings.SplitN(root, "/", 2)[0]
	redirects := 0
	if rootHost != requestHost {
		if meta.Redirect == "" || meta.RedirectTag != g.RedirectTag(meta.ModulePath, meta.Redirect) {
			return reject(ErrHostMismatch)
		}
		redirects = 1
	}

	digest := g.MetaDigest(meta)
	entry, exists := g.entries[requestPath]
	if exists && entry.digest == digest {
		return entry.decision, nil
	}

	if redirects > 0 && (!exists || entry.decision.Redirects == 0) {
		if g.redirectedPathsLocked()+1 > redirectLimit(g.cfg.MaxRedirects) {
			return reject(ErrRedirectBudget)
		}
	}

	if exists {
		if g.cfg.MaxGenerations > 0 && entry.decision.Generation >= g.cfg.MaxGenerations {
			return reject(ErrGenerationBudget)
		}
		decision := MetaDecision{
			Path:       requestPath,
			RepoRoot:   root,
			Protocol:   meta.Protocol,
			Generation: entry.decision.Generation + 1,
			Redirects:  entry.decision.Redirects + redirects,
			Digest:     digest,
		}
		g.entries[requestPath] = metaEntry{decision: decision, digest: digest}
		return decision, nil
	}

	if g.cfg.MaxPaths > 0 && len(g.entries) >= g.cfg.MaxPaths {
		return reject(ErrMetaBudget)
	}
	decision := MetaDecision{
		Path:       requestPath,
		RepoRoot:   root,
		Protocol:   meta.Protocol,
		Generation: 1,
		Redirects:  redirects,
		Digest:     digest,
	}
	g.entries[requestPath] = metaEntry{decision: decision, digest: digest}
	return decision, nil
}

// Resolve returns the cached decision of one module path.
func (g *GoImportMetaGuard) Resolve(requestPath string) (MetaDecision, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	entry, ok := g.entries[requestPath]
	if !ok {
		return MetaDecision{}, ErrUnknownPath
	}
	return entry.decision, nil
}

// Lookup returns the cached decision of one module path when present.
func (g *GoImportMetaGuard) Lookup(requestPath string) (MetaDecision, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	entry, ok := g.entries[requestPath]
	if !ok {
		return MetaDecision{}, false
	}
	return entry.decision, true
}

// Remove drops the cached decision of one module path.
func (g *GoImportMetaGuard) Remove(requestPath string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if _, ok := g.entries[requestPath]; !ok {
		return ErrUnknownPath
	}
	delete(g.entries, requestPath)
	return nil
}

// Paths returns the cached module paths in lexical order.
func (g *GoImportMetaGuard) Paths() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	paths := make([]string, 0, len(g.entries))
	for path := range g.entries {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	return paths
}

// Stats reports the current metadata cache occupancy.
func (g *GoImportMetaGuard) Stats() MetaGuardStats {
	g.mu.Lock()
	defer g.mu.Unlock()
	stats := MetaGuardStats{Paths: len(g.entries), Rejected: g.rejected}
	for _, entry := range g.entries {
		stats.Generations += entry.decision.Generation
		stats.Redirects += entry.decision.Redirects
	}
	return stats
}

type snapshotEntry struct {
	Decision MetaDecision `json:"decision"`
	Digest   string       `json:"digest"`
}

type metaSnapshot struct {
	Entries  map[string]snapshotEntry `json:"entries"`
	Rejected int                      `json:"rejected"`
}

// Snapshot exports decisions, generations, redirects and rejection counters.
func (g *GoImportMetaGuard) Snapshot() ([]byte, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	snap := metaSnapshot{
		Entries:  make(map[string]snapshotEntry, len(g.entries)),
		Rejected: g.rejected,
	}
	for path, entry := range g.entries {
		snap.Entries[path] = snapshotEntry{Decision: entry.decision, Digest: entry.digest}
	}
	return json.Marshal(snap)
}

// Restore replaces the whole cache from a snapshot.
func (g *GoImportMetaGuard) Restore(data []byte) error {
	var snap metaSnapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return ErrBadSnapshot
	}
	if snap.Entries == nil {
		return ErrBadSnapshot
	}
	entries := make(map[string]metaEntry, len(snap.Entries))
	for path, exported := range snap.Entries {
		if !validRequestPath(path) || exported.Decision.Path != path ||
			exported.Decision.Generation < 1 || exported.Digest == "" {
			return ErrBadSnapshot
		}
		entries[path] = metaEntry{decision: exported.Decision, digest: exported.Digest}
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.entries = entries
	g.rejected = snap.Rejected
	return nil
}
