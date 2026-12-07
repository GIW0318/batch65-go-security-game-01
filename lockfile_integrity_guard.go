package task

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while registering lockfile data and while verifying a
// dependency closure.
var (
	ErrInvalidRequest  = errors.New("invalid request")
	ErrDuplicateEntry  = errors.New("duplicate lock entry")
	ErrEntryNotFound   = errors.New("lock entry not found")
	ErrEntryBudget     = errors.New("lock entry budget exhausted")
	ErrDigestLength    = errors.New("lock digest too long")
	ErrDigestMissing   = errors.New("lock digest missing")
	ErrDigestMismatch  = errors.New("lock digest mismatch")
	ErrMissingEntry    = errors.New("closure entry missing from lockfile")
	ErrExtraEntry      = errors.New("lockfile entry outside closure")
	ErrVersionConflict = errors.New("module version conflict")
	ErrDepthBudget     = errors.New("closure depth budget exhausted")
	ErrNoArtifact      = errors.New("artifact content missing")
	ErrNotVerified     = errors.New("closure not verified")
	ErrBadSnapshot     = errors.New("malformed lockfile snapshot")
)

// LockfileConfig bounds the closure the guard is willing to verify. A
// non-positive bound means that dimension is not capped.
type LockfileConfig struct {
	MaxClosureDepth int
	MaxLockEntries  int
	MaxDigestLength int
}

// LockRef names one module path at one version.
type LockRef struct {
	Path    string
	Version string
}

// LockEntry is one lockfile row: a module path, a version, a content digest
// and an optional source hint.
type LockEntry struct {
	Path    string
	Version string
	Digest  string
	Source  string
}

// Requirement is one parent to child edge in the dependency graph.
type Requirement struct {
	Parent LockRef
	Child  LockRef
}

// VerifyReport summarizes one closure verification.
type VerifyReport struct {
	LockEntries    int
	Roots          int
	ClosureEntries int
	MaxDepth       int
	Confirmed      int
	Extras         int
}

// GuardStats reports the current guard occupancy.
type GuardStats struct {
	LockEntries  int
	Roots        int
	Requirements int
	Artifacts    int
	Replaces     int
	Verified     bool
}

const (
	snapshotMagic  = "gsb/batch65-go-safety-vuln-09/lockfile-integrity-guard-snapshot"
	snapshotFormat = 1
)

// snapshotReplace is the persisted form of one replacement directive.
type snapshotReplace struct {
	From LockRef `json:"from"`
	To   LockRef `json:"to"`
}

// snapshotArtifact is one persisted module content blob.
type snapshotArtifact struct {
	Path    string `json:"path"`
	Version string `json:"version"`
	Content string `json:"content"`
}

// snapshotState is the serializable guard state. The verification conclusion
// is retained for audit purposes but is never trusted after Restore.
type snapshotState struct {
	Magic        string             `json:"magic"`
	Format       int                `json:"format"`
	Entries      []LockEntry        `json:"entries"`
	Roots        []LockRef          `json:"roots"`
	Requirements []Requirement      `json:"requirements"`
	Replaces     []snapshotReplace  `json:"replaces"`
	Artifacts    []snapshotArtifact `json:"artifacts"`
	Verified     bool               `json:"verified"`
	Report       VerifyReport       `json:"report"`
	Installable  []LockEntry        `json:"installable"`
}

// closureNode is one BFS work item carrying its shortest graph depth.
type closureNode struct {
	ref   LockRef
	depth int
}

// LockfileIntegrityGuard owns lockfile entries, the dependency graph, artifact
// contents and the last verification result.
type LockfileIntegrityGuard struct {
	cfg LockfileConfig
	mu  sync.Mutex

	entries      map[string]LockEntry
	roots        []LockRef
	requirements map[string]Requirement
	reqOrder     []Requirement
	replaces     map[string]LockRef
	artifacts    map[string]string

	verified    bool
	report      VerifyReport
	installable []LockEntry
}

// NewLockfileIntegrityGuard builds an empty guard with the given bounds.
func NewLockfileIntegrityGuard(cfg LockfileConfig) *LockfileIntegrityGuard {
	return &LockfileIntegrityGuard{
		cfg:          cfg,
		entries:      make(map[string]LockEntry),
		requirements: make(map[string]Requirement),
		replaces:     make(map[string]LockRef),
		artifacts:    make(map[string]string),
	}
}

// Config returns the bounds the guard was built with.
func (g *LockfileIntegrityGuard) Config() LockfileConfig {
	return g.cfg
}

func moduleKey(path, version string) string {
	return path + "\x00" + version
}

func edgeKey(parent, child LockRef) string {
	return moduleKey(parent.Path, parent.Version) + "\x01" + moduleKey(child.Path, child.Version)
}

func validRef(ref LockRef) bool {
	return ref.Path != "" && ref.Version != ""
}

func sortEntries(entries []LockEntry) {
	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].Path != entries[j].Path {
			return entries[i].Path < entries[j].Path
		}
		return entries[i].Version < entries[j].Version
	})
}

func sortRefs(refs []LockRef) {
	sort.SliceStable(refs, func(i, j int) bool {
		if refs[i].Path != refs[j].Path {
			return refs[i].Path < refs[j].Path
		}
		return refs[i].Version < refs[j].Version
	})
}

// computeDigest derives the content digest bound to the module path and
// version. Length-prefixed fields keep the framing unambiguous so that the
// same body under a different path or version yields a different digest.
func computeDigest(path, version, content string) string {
	h := sha256.New()
	fmt.Fprintf(h, "lockfile-integrity-guard\x00path-len=%d\x00%s\x00version-len=%d\x00%s\x00content-len=%d\x00",
		len(path), path, len(version), version, len(content))
	_, _ = h.Write([]byte(content))
	return hex.EncodeToString(h.Sum(nil))
}

// invalidateLocked drops any committed verification conclusion. The caller
// must hold g.mu.
func (g *LockfileIntegrityGuard) invalidateLocked() {
	g.verified = false
	g.report = VerifyReport{}
	g.installable = nil
}

// AddLockEntry registers one lockfile entry.
func (g *LockfileIntegrityGuard) AddLockEntry(entry LockEntry) error {
	if entry.Path == "" || entry.Version == "" {
		return fmt.Errorf("%w: path and version must both be non-empty", ErrInvalidRequest)
	}
	if g.cfg.MaxDigestLength > 0 && len(entry.Digest) > g.cfg.MaxDigestLength {
		return fmt.Errorf("%w: digest length %d exceeds MaxDigestLength %d",
			ErrDigestLength, len(entry.Digest), g.cfg.MaxDigestLength)
	}
	key := moduleKey(entry.Path, entry.Version)

	g.mu.Lock()
	defer g.mu.Unlock()

	if _, exists := g.entries[key]; exists {
		return fmt.Errorf("%w: %s@%s", ErrDuplicateEntry, entry.Path, entry.Version)
	}
	if g.cfg.MaxLockEntries > 0 && len(g.entries) >= g.cfg.MaxLockEntries {
		return fmt.Errorf("%w: MaxLockEntries %d reached", ErrEntryBudget, g.cfg.MaxLockEntries)
	}
	g.entries[key] = entry
	g.invalidateLocked()
	return nil
}

// RemoveLockEntry drops the entry of one module path and version.
func (g *LockfileIntegrityGuard) RemoveLockEntry(path, version string) error {
	if path == "" || version == "" {
		return fmt.Errorf("%w: path and version must both be non-empty", ErrInvalidRequest)
	}
	key := moduleKey(path, version)

	g.mu.Lock()
	defer g.mu.Unlock()

	if _, exists := g.entries[key]; !exists {
		return fmt.Errorf("%w: %s@%s", ErrEntryNotFound, path, version)
	}
	delete(g.entries, key)
	g.invalidateLocked()
	return nil
}

// LockEntries returns the registered entries ordered by path and version.
func (g *LockfileIntegrityGuard) LockEntries() []LockEntry {
	g.mu.Lock()
	defer g.mu.Unlock()

	entries := make([]LockEntry, 0, len(g.entries))
	for _, entry := range g.entries {
		entries = append(entries, entry)
	}
	sortEntries(entries)
	return entries
}

// SetRoots declares the direct dependencies the closure starts from. Direct
// dependencies sit at depth 0.
func (g *LockfileIntegrityGuard) SetRoots(roots []LockRef) error {
	if len(roots) == 0 {
		return fmt.Errorf("%w: at least one root is required", ErrInvalidRequest)
	}
	copied := make([]LockRef, len(roots))
	for index, root := range roots {
		if root.Path == "" {
			return fmt.Errorf("%w: root at index %d has an empty path", ErrInvalidRequest, index)
		}
		copied[index] = root
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	g.roots = copied
	g.invalidateLocked()
	return nil
}

// AddRequirement registers one parent to child dependency edge. Duplicate
// edges are stored only once.
func (g *LockfileIntegrityGuard) AddRequirement(parent, child LockRef) error {
	if !validRef(parent) || !validRef(child) {
		return fmt.Errorf("%w: requirement endpoints must name both path and version", ErrInvalidRequest)
	}
	key := edgeKey(parent, child)

	g.mu.Lock()
	defer g.mu.Unlock()

	if _, exists := g.requirements[key]; exists {
		return nil
	}
	requirement := Requirement{Parent: parent, Child: child}
	g.requirements[key] = requirement
	g.reqOrder = append(g.reqOrder, requirement)
	g.invalidateLocked()
	return nil
}

// AddReplace registers a replacement that redirects one reference to another
// module path and version.
func (g *LockfileIntegrityGuard) AddReplace(from, to LockRef) error {
	if !validRef(from) || !validRef(to) {
		return fmt.Errorf("%w: replacement endpoints must name both path and version", ErrInvalidRequest)
	}
	key := moduleKey(from.Path, from.Version)

	g.mu.Lock()
	defer g.mu.Unlock()

	g.replaces[key] = to
	g.invalidateLocked()
	return nil
}

// AddArtifact stores the content used to recompute the digest of one module
// version.
func (g *LockfileIntegrityGuard) AddArtifact(path, version, content string) error {
	if path == "" || version == "" {
		return fmt.Errorf("%w: artifact key requires path and version", ErrInvalidRequest)
	}
	key := moduleKey(path, version)

	g.mu.Lock()
	defer g.mu.Unlock()

	g.artifacts[key] = content
	g.invalidateLocked()
	return nil
}

// DigestFor returns the digest bound to one module path, version and content.
func (g *LockfileIntegrityGuard) DigestFor(path, version, content string) string {
	return computeDigest(path, version, content)
}

// resolveReplaceLocked follows replacement directives for one reference. A
// chain is resolved to its terminal target; a cycle is a fail-closed error.
// The caller must hold g.mu.
func (g *LockfileIntegrityGuard) resolveReplaceLocked(ref LockRef) (LockRef, error) {
	current := ref
	seen := make(map[string]struct{})
	for {
		key := moduleKey(current.Path, current.Version)
		target, replaced := g.replaces[key]
		if !replaced {
			return current, nil
		}
		if _, cycled := seen[key]; cycled {
			return LockRef{}, fmt.Errorf("%w: replacement cycle at %s", ErrInvalidRequest, key)
		}
		seen[key] = struct{}{}
		current = target
	}
}

// expandClosureLocked performs an order-independent BFS from the roots.
// Adjacency lists and seed roots are sorted, visited nodes are marked at
// enqueue time so depths are shortest-path depths, and every map iteration is
// replaced by a sorted traversal. The returned refs are the effective closure
// identities after replacement rewriting, sorted by path and version.
// The caller must hold g.mu.
func (g *LockfileIntegrityGuard) expandClosureLocked() ([]LockRef, int, error) {
	adjacency := make(map[string][]LockRef)
	for _, requirement := range g.reqOrder {
		parentKey := moduleKey(requirement.Parent.Path, requirement.Parent.Version)
		adjacency[parentKey] = append(adjacency[parentKey], requirement.Child)
	}
	for parentKey := range adjacency {
		sortRefs(adjacency[parentKey])
	}

	roots := append([]LockRef(nil), g.roots...)
	sortRefs(roots)

	visited := make(map[string]int)
	queue := make([]closureNode, 0, len(roots))
	for _, root := range roots {
		key := moduleKey(root.Path, root.Version)
		if _, seen := visited[key]; seen {
			continue
		}
		visited[key] = 0
		queue = append(queue, closureNode{ref: root, depth: 0})
	}

	effective := make(map[string]LockRef)
	maxDepth := 0

	for cursor := 0; cursor < len(queue); cursor++ {
		current := queue[cursor]
		ref := current.ref
		depth := current.depth

		target, err := g.resolveReplaceLocked(ref)
		if err != nil {
			return nil, 0, err
		}
		sourceKey := moduleKey(ref.Path, ref.Version)
		targetKey := moduleKey(target.Path, target.Version)
		effective[targetKey] = target
		if depth > maxDepth {
			maxDepth = depth
		}

		children := append([]LockRef(nil), adjacency[sourceKey]...)
		if targetKey != sourceKey {
			// Expand edges declared against the replacement target as well, so
			// the target's own transitive closure is reached.
			children = append(children, adjacency[targetKey]...)
		}
		sortRefs(children)

		seenChild := make(map[string]struct{}, len(children))
		for _, child := range children {
			childKey := moduleKey(child.Path, child.Version)
			if _, duplicate := seenChild[childKey]; duplicate {
				continue
			}
			seenChild[childKey] = struct{}{}

			if _, alreadyVisited := visited[childKey]; alreadyVisited {
				continue
			}
			nextDepth := depth + 1
			if g.cfg.MaxClosureDepth > 0 && nextDepth > g.cfg.MaxClosureDepth {
				return nil, maxDepth, fmt.Errorf("%w: %s@%s first reached at depth %d, limit %d",
					ErrDepthBudget, child.Path, child.Version, nextDepth, g.cfg.MaxClosureDepth)
			}
			visited[childKey] = nextDepth
			queue = append(queue, closureNode{ref: child, depth: nextDepth})
		}
	}

	closure := make([]LockRef, 0, len(effective))
	for _, ref := range effective {
		closure = append(closure, ref)
	}
	sortRefs(closure)
	return closure, maxDepth, nil
}

// detectVersionConflict rejects a closure that demands two distinct versions
// of the same module path. The closure only contains versions explicitly
// required by roots or requirement edges, so registration order can never
// pick a version by accident.
func detectVersionConflict(closure []LockRef) error {
	versionsByPath := make(map[string][]string)
	for _, ref := range closure {
		versionsByPath[ref.Path] = append(versionsByPath[ref.Path], ref.Version)
	}
	paths := make([]string, 0, len(versionsByPath))
	for path := range versionsByPath {
		paths = append(paths, path)
	}
	sort.Strings(paths)

	for _, path := range paths {
		versions := versionsByPath[path]
		distinct := make(map[string]struct{}, len(versions))
		for _, version := range versions {
			distinct[version] = struct{}{}
		}
		if len(distinct) > 1 {
			ordered := make([]string, 0, len(distinct))
			for version := range distinct {
				ordered = append(ordered, version)
			}
			sort.Strings(ordered)
			return fmt.Errorf("%w: %s referenced at versions %s",
				ErrVersionConflict, path, strings.Join(ordered, ", "))
		}
	}
	return nil
}

func entrySuffix(count int) string {
	if count == 1 {
		return "y"
	}
	return "ies"
}

func (g *LockfileIntegrityGuard) sortedEntriesLocked() []LockEntry {
	entries := make([]LockEntry, 0, len(g.entries))
	for _, entry := range g.entries {
		entries = append(entries, entry)
	}
	sortEntries(entries)
	return entries
}

// Verify expands the closure and compares it with the lockfile entries. The
// whole computation runs under g.mu and the report plus installable set are
// committed together, so concurrent callers never observe a partial closure.
func (g *LockfileIntegrityGuard) Verify() (VerifyReport, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	report := VerifyReport{LockEntries: len(g.entries), Roots: len(g.roots)}
	if len(g.roots) == 0 {
		return report, fmt.Errorf("%w: no roots declared", ErrInvalidRequest)
	}

	closure, maxDepth, err := g.expandClosureLocked()
	if err != nil {
		return report, err
	}
	report.ClosureEntries = len(closure)
	report.MaxDepth = maxDepth

	if conflict := detectVersionConflict(closure); conflict != nil {
		return report, conflict
	}

	closureSet := make(map[string]struct{}, len(closure))
	for _, ref := range closure {
		closureSet[moduleKey(ref.Path, ref.Version)] = struct{}{}
	}

	// Missing-entry判定 precedes artifact and digest comparison.
	for _, ref := range closure {
		if _, ok := g.entries[moduleKey(ref.Path, ref.Version)]; !ok {
			return report, fmt.Errorf("%w: %s@%s", ErrMissingEntry, ref.Path, ref.Version)
		}
	}

	// Extra-entry判定 precedes digest comparison; extras are never dropped to
	// make the closure look consistent.
	extras := 0
	for _, entry := range g.sortedEntriesLocked() {
		if _, inClosure := closureSet[moduleKey(entry.Path, entry.Version)]; !inClosure {
			extras++
		}
	}
	report.Extras = extras
	if extras > 0 {
		return report, fmt.Errorf("%w: %d registered lockfile entr%s outside the closure",
			ErrExtraEntry, extras, entrySuffix(extras))
	}

	// Artifact presence and path/version-bound digest comparison.
	confirmed := 0
	for _, ref := range closure {
		key := moduleKey(ref.Path, ref.Version)
		content, ok := g.artifacts[key]
		if !ok {
			return report, fmt.Errorf("%w: %s@%s", ErrNoArtifact, ref.Path, ref.Version)
		}
		entry := g.entries[key]
		if entry.Digest == "" {
			return report, fmt.Errorf("%w: %s@%s carries no digest; source hint %q cannot replace it",
				ErrDigestMissing, ref.Path, ref.Version, entry.Source)
		}
		if entry.Digest != computeDigest(ref.Path, ref.Version, content) {
			return report, fmt.Errorf("%w: %s@%s", ErrDigestMismatch, ref.Path, ref.Version)
		}
		confirmed++
	}
	report.Confirmed = confirmed

	installable := make([]LockEntry, 0, len(closure))
	for _, ref := range closure {
		installable = append(installable, g.entries[moduleKey(ref.Path, ref.Version)])
	}
	sortEntries(installable)

	// Atomic commit of the conclusion and the installable set.
	g.report = report
	g.installable = installable
	g.verified = true
	return report, nil
}

// InstallableEntries returns the verified closure entries ordered by path and
// version. It never returns a partial set: a failed, missing or stale
// verification yields ErrNotVerified.
func (g *LockfileIntegrityGuard) InstallableEntries() ([]LockEntry, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	if !g.verified {
		return nil, fmt.Errorf("%w: call Verify successfully first", ErrNotVerified)
	}
	entries := make([]LockEntry, len(g.installable))
	copy(entries, g.installable)
	return entries, nil
}

// Snapshot exports entries, roots, requirements, replacements, artifacts and
// the current verification conclusion as deterministic JSON.
func (g *LockfileIntegrityGuard) Snapshot() ([]byte, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	state := snapshotState{
		Magic:        snapshotMagic,
		Format:       snapshotFormat,
		Entries:      g.sortedEntriesLocked(),
		Roots:        append([]LockRef(nil), g.roots...),
		Requirements: append([]Requirement(nil), g.reqOrder...),
		Verified:     g.verified,
		Report:       g.report,
	}
	if g.installable != nil {
		state.Installable = append([]LockEntry(nil), g.installable...)
	}

	replaceKeys := make([]string, 0, len(g.replaces))
	for key := range g.replaces {
		replaceKeys = append(replaceKeys, key)
	}
	sort.Strings(replaceKeys)
	for _, key := range replaceKeys {
		parts := strings.SplitN(key, "\x00", 2)
		state.Replaces = append(state.Replaces, snapshotReplace{
			From: LockRef{Path: parts[0], Version: parts[1]},
			To:   g.replaces[key],
		})
	}

	artifactKeys := make([]string, 0, len(g.artifacts))
	for key := range g.artifacts {
		artifactKeys = append(artifactKeys, key)
	}
	sort.Strings(artifactKeys)
	for _, key := range artifactKeys {
		parts := strings.SplitN(key, "\x00", 2)
		state.Artifacts = append(state.Artifacts, snapshotArtifact{
			Path:    parts[0],
			Version: parts[1],
			Content: g.artifacts[key],
		})
	}

	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("snapshot encode: %w", err)
	}
	return data, nil
}

// Restore replaces the whole guard state from a snapshot. The snapshot is
// decoded and validated before any live state is touched, so a malformed
// snapshot returns ErrBadSnapshot and leaves the current content and
// conclusion unchanged. The restored verification conclusion is deliberately
// discarded: callers must run Verify again.
func (g *LockfileIntegrityGuard) Restore(data []byte) error {
	if len(data) == 0 {
		return fmt.Errorf("%w: empty snapshot", ErrBadSnapshot)
	}

	var state snapshotState
	if err := json.Unmarshal(data, &state); err != nil {
		return fmt.Errorf("%w: %v", ErrBadSnapshot, err)
	}
	if state.Magic != snapshotMagic || state.Format != snapshotFormat {
		return fmt.Errorf("%w: unknown snapshot marker or format", ErrBadSnapshot)
	}

	entries := make(map[string]LockEntry, len(state.Entries))
	for _, entry := range state.Entries {
		if entry.Path == "" || entry.Version == "" {
			return fmt.Errorf("%w: entry with empty path or version", ErrBadSnapshot)
		}
		key := moduleKey(entry.Path, entry.Version)
		if _, duplicate := entries[key]; duplicate {
			return fmt.Errorf("%w: duplicate entry %s", ErrBadSnapshot, key)
		}
		entries[key] = entry
	}

	roots := make([]LockRef, 0, len(state.Roots))
	for _, root := range state.Roots {
		if root.Path == "" {
			return fmt.Errorf("%w: root with empty path", ErrBadSnapshot)
		}
		roots = append(roots, root)
	}

	requirements := make(map[string]Requirement, len(state.Requirements))
	reqOrder := make([]Requirement, 0, len(state.Requirements))
	for _, requirement := range state.Requirements {
		if !validRef(requirement.Parent) || !validRef(requirement.Child) {
			return fmt.Errorf("%w: requirement with incomplete endpoints", ErrBadSnapshot)
		}
		key := edgeKey(requirement.Parent, requirement.Child)
		if _, duplicate := requirements[key]; duplicate {
			return fmt.Errorf("%w: duplicate requirement edge", ErrBadSnapshot)
		}
		requirements[key] = requirement
		reqOrder = append(reqOrder, requirement)
	}

	replaces := make(map[string]LockRef, len(state.Replaces))
	for _, rule := range state.Replaces {
		if !validRef(rule.From) || !validRef(rule.To) {
			return fmt.Errorf("%w: replacement with incomplete endpoints", ErrBadSnapshot)
		}
		key := moduleKey(rule.From.Path, rule.From.Version)
		if _, duplicate := replaces[key]; duplicate {
			return fmt.Errorf("%w: duplicate replacement", ErrBadSnapshot)
		}
		replaces[key] = rule.To
	}

	artifacts := make(map[string]string, len(state.Artifacts))
	for _, artifact := range state.Artifacts {
		if artifact.Path == "" || artifact.Version == "" {
			return fmt.Errorf("%w: artifact with empty key", ErrBadSnapshot)
		}
		key := moduleKey(artifact.Path, artifact.Version)
		if _, duplicate := artifacts[key]; duplicate {
			return fmt.Errorf("%w: duplicate artifact", ErrBadSnapshot)
		}
		artifacts[key] = artifact.Content
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	g.entries = entries
	g.roots = roots
	g.requirements = requirements
	g.reqOrder = reqOrder
	g.replaces = replaces
	g.artifacts = artifacts
	g.invalidateLocked()
	return nil
}

// Stats reports the current guard occupancy.
func (g *LockfileIntegrityGuard) Stats() GuardStats {
	g.mu.Lock()
	defer g.mu.Unlock()

	return GuardStats{
		LockEntries:  len(g.entries),
		Roots:        len(g.roots),
		Requirements: len(g.requirements),
		Artifacts:    len(g.artifacts),
		Replaces:     len(g.replaces),
		Verified:     g.verified,
	}
}
