package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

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

// GoImportMetaGuard owns import metadata declarations, their decisions and the
// generation counters behind them.
type GoImportMetaGuard struct {
	cfg MetaGuardConfig
	mu  sync.Mutex
}

// NewGoImportMetaGuard builds an empty guard with the given bounds.
func NewGoImportMetaGuard(cfg MetaGuardConfig) *GoImportMetaGuard {
	return &GoImportMetaGuard{cfg: cfg}
}

// Config returns the bounds the guard was built with.
func (g *GoImportMetaGuard) Config() MetaGuardConfig {
	return g.cfg
}

// MetaDigest returns the digest of the whole declaration.
func (g *GoImportMetaGuard) MetaDigest(meta ImportMeta) string {
	return ""
}

// RedirectTag returns the verifiable tag bound to a module path and a redirect
// target.
func (g *GoImportMetaGuard) RedirectTag(path, redirect string) string {
	return ""
}

// Register validates one declaration and caches the resulting decision.
func (g *GoImportMetaGuard) Register(requestPath string, meta ImportMeta) (MetaDecision, error) {
	return MetaDecision{}, errNotImplemented
}

// Resolve returns the cached decision of one module path.
func (g *GoImportMetaGuard) Resolve(requestPath string) (MetaDecision, error) {
	return MetaDecision{}, errNotImplemented
}

// Lookup returns the cached decision of one module path when present.
func (g *GoImportMetaGuard) Lookup(requestPath string) (MetaDecision, bool) {
	return MetaDecision{}, false
}

// Remove drops the cached decision of one module path.
func (g *GoImportMetaGuard) Remove(requestPath string) error {
	return errNotImplemented
}

// Paths returns the cached module paths in lexical order.
func (g *GoImportMetaGuard) Paths() []string {
	return nil
}

// Stats reports the current metadata cache occupancy.
func (g *GoImportMetaGuard) Stats() MetaGuardStats {
	return MetaGuardStats{}
}

// Snapshot exports decisions, generations, redirects and rejection counters.
func (g *GoImportMetaGuard) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole cache from a snapshot.
func (g *GoImportMetaGuard) Restore(data []byte) error {
	return errNotImplemented
}
