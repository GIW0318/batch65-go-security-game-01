package task

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sync"
)

// Errors reported while appending leaves, proving membership and moving the
// trusted root forward.
var (
	ErrInvalidRequest = errors.New("invalid request")
	ErrBindingExists  = errors.New("identity already bound")
	ErrLeafLimit      = errors.New("leaf limit reached")
	ErrBadSize        = errors.New("invalid tree size")
	ErrOutOfRange     = errors.New("leaf index out of range")
	ErrBadProof       = errors.New("proof verification failed")
	ErrSizeRollback   = errors.New("tree size rollback")
	ErrForkDetected   = errors.New("transparency fork detected")
	ErrFrozen         = errors.New("trust frozen after fork")
	ErrBadSnapshot    = errors.New("malformed transparency snapshot")
)

// TransparencyConfig bounds how many bindings one tree may hold. A
// non-positive value means no bound.
type TransparencyConfig struct {
	MaxLeaves int
}

// Binding is one identity to public key binding stored as a leaf.
type Binding struct {
	Identity  string
	KeyID     string
	PublicKey string
}

// PublishedRoot is one directory snapshot: a tree size and its root digest.
type PublishedRoot struct {
	Size int
	Root string
}

// InclusionProof proves that one leaf belongs to a published root.
type InclusionProof struct {
	Index int
	Size  int
	Path  []string
}

// ConsistencyProof proves that an older root is a prefix of a newer root.
type ConsistencyProof struct {
	OldSize int
	NewSize int
	Path    []string
}

// TreeStats reports leaf and trust activity.
type TreeStats struct {
	Leaves      int
	Published   int
	TrustedSize int
	Verified    int
	Rejected    int
	Forks       int
}

// KeyTransparencyTree is an append-only tree of identity to key bindings.
type KeyTransparencyTree struct {
	cfg        TransparencyConfig
	mu         sync.Mutex
	leaves     []Binding
	byIdentity map[string]int

	trusted    PublishedRoot
	hasTrusted bool
	frozen     bool

	published int
	verified  int
	rejected  int
	forks     int
}

// NewKeyTransparencyTree builds an empty tree with the given bound.
func NewKeyTransparencyTree(cfg TransparencyConfig) *KeyTransparencyTree {
	return &KeyTransparencyTree{cfg: cfg, byIdentity: make(map[string]int)}
}

// Config returns the bound the tree was built with.
func (t *KeyTransparencyTree) Config() TransparencyConfig {
	return t.cfg
}

// AppendBinding adds one leaf and returns its index.
func (t *KeyTransparencyTree) AppendBinding(b Binding) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.frozen {
		return 0, ErrFrozen
	}
	if b.Identity == "" || b.KeyID == "" || b.PublicKey == "" {
		return 0, ErrInvalidRequest
	}
	if _, ok := t.byIdentity[b.Identity]; ok {
		return 0, ErrBindingExists
	}
	if t.cfg.MaxLeaves > 0 && len(t.leaves) >= t.cfg.MaxLeaves {
		return 0, ErrLeafLimit
	}
	index := len(t.leaves)
	t.leaves = append(t.leaves, b)
	t.byIdentity[b.Identity] = index
	return index, nil
}

// Size returns the number of leaves in the tree.
func (t *KeyTransparencyTree) Size() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.leaves)
}

// RootAt returns the root digest for one tree size.
func (t *KeyTransparencyTree) RootAt(size int) (string, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if size < 0 || size > len(t.leaves) {
		return "", ErrBadSize
	}
	if size == 0 {
		return "", nil
	}
	return merkleRoot(leafHashes(t.leaves[:size])), nil
}

// Publish returns the root at the current size.
func (t *KeyTransparencyTree) Publish() (PublishedRoot, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	root := ""
	if len(t.leaves) > 0 {
		root = merkleRoot(leafHashes(t.leaves))
	}
	t.published++
	return PublishedRoot{Size: len(t.leaves), Root: root}, nil
}

// InclusionProof returns the membership proof for one leaf index.
func (t *KeyTransparencyTree) InclusionProof(index int) (InclusionProof, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.frozen {
		return InclusionProof{}, ErrFrozen
	}
	if index < 0 || index >= len(t.leaves) {
		return InclusionProof{}, ErrOutOfRange
	}
	hashes := leafHashes(t.leaves)
	return InclusionProof{
		Index: index,
		Size:  len(t.leaves),
		Path:  auditPath(index, hashes),
	}, nil
}

// VerifyBinding recomputes the leaf path and compares it with a published root.
func (t *KeyTransparencyTree) VerifyBinding(b Binding, proof InclusionProof, published PublishedRoot) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.frozen {
		return ErrFrozen
	}
	if !verifyInclusion(proof, leafHash(b), published) {
		t.rejected++
		return ErrBadProof
	}
	t.verified++
	return nil
}

// ConsistencyProof returns the proof that oldSize is a prefix of newSize.
func (t *KeyTransparencyTree) ConsistencyProof(oldSize, newSize int) (ConsistencyProof, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if oldSize < 0 || newSize < oldSize || newSize > len(t.leaves) {
		return ConsistencyProof{}, ErrBadSize
	}
	proof := ConsistencyProof{OldSize: oldSize, NewSize: newSize, Path: []string{}}
	if oldSize == newSize || oldSize == 0 {
		return proof, nil
	}
	proof.Path = consistencySubproof(oldSize, newSize, leafHashes(t.leaves[:newSize]), true)
	return proof, nil
}

// TrustRoot moves the trusted root forward after checking consistency.
func (t *KeyTransparencyTree) TrustRoot(next PublishedRoot, proof ConsistencyProof) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.frozen {
		return ErrFrozen
	}
	if !t.hasTrusted {
		t.trusted = next
		t.hasTrusted = true
		return nil
	}
	if next.Size < t.trusted.Size {
		t.frozen = true
		t.forks++
		return ErrSizeRollback
	}
	if next.Size == t.trusted.Size {
		if next.Root == t.trusted.Root {
			return nil
		}
		t.frozen = true
		t.forks++
		return ErrForkDetected
	}
	if proof.OldSize != t.trusted.Size || proof.NewSize != next.Size {
		return ErrBadProof
	}
	if !verifyConsistency(proof, t.trusted.Root, next.Root) {
		return ErrBadProof
	}
	t.trusted = next
	return nil
}

// FindBinding returns the stored binding of one identity.
func (t *KeyTransparencyTree) FindBinding(identity string) (Binding, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	index, ok := t.byIdentity[identity]
	if !ok {
		return Binding{}, false
	}
	return t.leaves[index], true
}

// Frozen reports whether a fork froze the trust state.
func (t *KeyTransparencyTree) Frozen() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.frozen
}

// ResetTrust clears the trusted root and the frozen state.
func (t *KeyTransparencyTree) ResetTrust() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.trusted = PublishedRoot{}
	t.hasTrusted = false
	t.frozen = false
	return nil
}

// Stats reports leaf, publication and decision counters.
func (t *KeyTransparencyTree) Stats() TreeStats {
	t.mu.Lock()
	defer t.mu.Unlock()
	trustedSize := 0
	if t.hasTrusted {
		trustedSize = t.trusted.Size
	}
	return TreeStats{
		Leaves:      len(t.leaves),
		Published:   t.published,
		TrustedSize: trustedSize,
		Verified:    t.verified,
		Rejected:    t.rejected,
		Forks:       t.forks,
	}
}

// snapshotDoc is the serialized form of the whole tree state.
type snapshotDoc struct {
	MaxLeaves   int       `json:"max_leaves"`
	Leaves      []Binding `json:"leaves"`
	HasTrusted  bool      `json:"has_trusted"`
	TrustedSize int       `json:"trusted_size"`
	TrustedRoot string    `json:"trusted_root"`
	Frozen      bool      `json:"frozen"`
	Published   int       `json:"published"`
	Verified    int       `json:"verified"`
	Rejected    int       `json:"rejected"`
	Forks       int       `json:"forks"`
}

// Snapshot exports leaves, trusted root, frozen state and counters.
func (t *KeyTransparencyTree) Snapshot() ([]byte, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	doc := snapshotDoc{
		MaxLeaves:   t.cfg.MaxLeaves,
		Leaves:      append([]Binding(nil), t.leaves...),
		HasTrusted:  t.hasTrusted,
		TrustedSize: t.trusted.Size,
		TrustedRoot: t.trusted.Root,
		Frozen:      t.frozen,
		Published:   t.published,
		Verified:    t.verified,
		Rejected:    t.rejected,
		Forks:       t.forks,
	}
	return json.Marshal(doc)
}

// Restore replaces the whole tree from a snapshot.
func (t *KeyTransparencyTree) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}
	var doc snapshotDoc
	if err := json.Unmarshal(data, &doc); err != nil {
		return ErrBadSnapshot
	}
	byIdentity := make(map[string]int, len(doc.Leaves))
	for i, b := range doc.Leaves {
		if b.Identity == "" || b.KeyID == "" || b.PublicKey == "" {
			return ErrBadSnapshot
		}
		if _, ok := byIdentity[b.Identity]; ok {
			return ErrBadSnapshot
		}
		byIdentity[b.Identity] = i
	}
	if doc.MaxLeaves > 0 && len(doc.Leaves) > doc.MaxLeaves {
		return ErrBadSnapshot
	}
	if doc.HasTrusted && doc.TrustedSize < 0 {
		return ErrBadSnapshot
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.cfg = TransparencyConfig{MaxLeaves: doc.MaxLeaves}
	t.leaves = append([]Binding(nil), doc.Leaves...)
	t.byIdentity = byIdentity
	t.hasTrusted = doc.HasTrusted
	t.trusted = PublishedRoot{Size: doc.TrustedSize, Root: doc.TrustedRoot}
	t.frozen = doc.Frozen
	t.published = doc.Published
	t.verified = doc.Verified
	t.rejected = doc.Rejected
	t.forks = doc.Forks
	return nil
}

// leafHash derives the deterministic digest of one binding.
func leafHash(b Binding) string {
	h := sha256.New()
	h.Write([]byte("kt-leaf\x00"))
	h.Write([]byte(b.Identity))
	h.Write([]byte{0})
	h.Write([]byte(b.KeyID))
	h.Write([]byte{0})
	h.Write([]byte(b.PublicKey))
	return hex.EncodeToString(h.Sum(nil))
}

// nodeHash combines two child digests into their parent digest.
func nodeHash(left, right string) string {
	h := sha256.New()
	h.Write([]byte("kt-node\x00"))
	h.Write([]byte(left))
	h.Write([]byte{0})
	h.Write([]byte(right))
	return hex.EncodeToString(h.Sum(nil))
}

func leafHashes(leaves []Binding) []string {
	hashes := make([]string, len(leaves))
	for i, b := range leaves {
		hashes[i] = leafHash(b)
	}
	return hashes
}

// merkleRoot folds ordered leaf hashes into one root, RFC 6962 style.
func merkleRoot(hashes []string) string {
	switch len(hashes) {
	case 0:
		return ""
	case 1:
		return hashes[0]
	}
	k := largestPow2Below(len(hashes))
	return nodeHash(merkleRoot(hashes[:k]), merkleRoot(hashes[k:]))
}

// largestPow2Below returns the largest power of two strictly below n (n >= 2).
func largestPow2Below(n int) int {
	k := 1
	for k<<1 < n {
		k <<= 1
	}
	return k
}

func isPow2(n int) bool {
	return n > 0 && n&(n-1) == 0
}

// auditPath builds the inclusion proof path for leaf m among hashes.
func auditPath(m int, hashes []string) []string {
	n := len(hashes)
	if n == 1 {
		return []string{}
	}
	k := largestPow2Below(n)
	if m < k {
		return append(auditPath(m, hashes[:k]), merkleRoot(hashes[k:]))
	}
	return append(auditPath(m-k, hashes[k:]), merkleRoot(hashes[:k]))
}

// auditPathLen is the exact path length an inclusion proof must carry.
func auditPathLen(m, n int) int {
	if n == 1 {
		return 0
	}
	k := largestPow2Below(n)
	if m < k {
		return auditPathLen(m, k) + 1
	}
	return auditPathLen(m-k, n-k) + 1
}

// verifyInclusion recomputes the root from the leaf and the proof path. The
// path must be complete: a short or zero-padded path never verifies.
func verifyInclusion(proof InclusionProof, leaf string, published PublishedRoot) bool {
	if proof.Size != published.Size || proof.Index < 0 || proof.Index >= published.Size {
		return false
	}
	if len(proof.Path) != auditPathLen(proof.Index, proof.Size) {
		return false
	}
	fn := proof.Index
	sn := proof.Size - 1
	r := leaf
	for _, p := range proof.Path {
		if fn&1 == 1 || fn == sn {
			r = nodeHash(p, r)
			for fn&1 == 0 && fn != 0 {
				fn >>= 1
				sn >>= 1
			}
		} else {
			r = nodeHash(r, p)
		}
		fn >>= 1
		sn >>= 1
	}
	return fn == 0 && sn == 0 && r == published.Root
}

// consistencySubproof builds the RFC 6962 consistency proof that the first m
// leaves of hashes (length n) are a prefix of the whole tree.
func consistencySubproof(m, n int, hashes []string, b bool) []string {
	if m == n {
		if b {
			return []string{}
		}
		return []string{merkleRoot(hashes[:m])}
	}
	k := largestPow2Below(n)
	if m <= k {
		path := consistencySubproof(m, k, hashes[:k], b)
		return append(path, merkleRoot(hashes[k:n]))
	}
	path := consistencySubproof(m-k, n-k, hashes[k:], false)
	return append(path, merkleRoot(hashes[:k]))
}

// verifyConsistency recomputes both roots from the proof and compares them
// with the old trusted root and the candidate new root.
func verifyConsistency(proof ConsistencyProof, oldRoot, newRoot string) bool {
	oldSize, newSize, path := proof.OldSize, proof.NewSize, proof.Path
	if oldSize < 0 || newSize < oldSize {
		return false
	}
	if oldSize == newSize {
		return len(path) == 0 && oldRoot == newRoot
	}
	if oldSize == 0 {
		return len(path) == 0
	}
	if isPow2(oldSize) {
		path = append([]string{oldRoot}, path...)
	}
	if len(path) == 0 {
		return false
	}
	fn := oldSize - 1
	sn := newSize - 1
	for fn&1 == 1 {
		fn >>= 1
		sn >>= 1
	}
	fr := path[0]
	sr := path[0]
	for _, c := range path[1:] {
		if sn == 0 {
			return false
		}
		if fn&1 == 1 || fn == sn {
			fr = nodeHash(c, fr)
			sr = nodeHash(c, sr)
			for fn&1 == 0 && fn != 0 {
				fn >>= 1
				sn >>= 1
			}
		} else {
			sr = nodeHash(sr, c)
		}
		fn >>= 1
		sn >>= 1
	}
	return fr == oldRoot && sr == newRoot
}
