package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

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
	cfg TransparencyConfig
	mu  sync.Mutex
}

// NewKeyTransparencyTree builds an empty tree with the given bound.
func NewKeyTransparencyTree(cfg TransparencyConfig) *KeyTransparencyTree {
	return &KeyTransparencyTree{cfg: cfg}
}

// Config returns the bound the tree was built with.
func (t *KeyTransparencyTree) Config() TransparencyConfig {
	return t.cfg
}

// AppendBinding adds one leaf and returns its index.
func (t *KeyTransparencyTree) AppendBinding(b Binding) (int, error) {
	return 0, errNotImplemented
}

// Size returns the number of leaves in the tree.
func (t *KeyTransparencyTree) Size() int {
	return 0
}

// RootAt returns the root digest for one tree size.
func (t *KeyTransparencyTree) RootAt(size int) (string, error) {
	return "", errNotImplemented
}

// Publish returns the root at the current size.
func (t *KeyTransparencyTree) Publish() (PublishedRoot, error) {
	return PublishedRoot{}, errNotImplemented
}

// InclusionProof returns the membership proof for one leaf index.
func (t *KeyTransparencyTree) InclusionProof(index int) (InclusionProof, error) {
	return InclusionProof{}, errNotImplemented
}

// VerifyBinding recomputes the leaf path and compares it with a published root.
func (t *KeyTransparencyTree) VerifyBinding(b Binding, proof InclusionProof, published PublishedRoot) error {
	return errNotImplemented
}

// ConsistencyProof returns the proof that oldSize is a prefix of newSize.
func (t *KeyTransparencyTree) ConsistencyProof(oldSize, newSize int) (ConsistencyProof, error) {
	return ConsistencyProof{}, errNotImplemented
}

// TrustRoot moves the trusted root forward after checking consistency.
func (t *KeyTransparencyTree) TrustRoot(next PublishedRoot, proof ConsistencyProof) error {
	return errNotImplemented
}

// FindBinding returns the stored binding of one identity.
func (t *KeyTransparencyTree) FindBinding(identity string) (Binding, bool) {
	return Binding{}, false
}

// Frozen reports whether a fork froze the trust state.
func (t *KeyTransparencyTree) Frozen() bool {
	return false
}

// ResetTrust clears the trusted root and the frozen state.
func (t *KeyTransparencyTree) ResetTrust() error {
	return errNotImplemented
}

// Stats reports leaf, publication and decision counters.
func (t *KeyTransparencyTree) Stats() TreeStats {
	return TreeStats{}
}

// Snapshot exports leaves, trusted root, frozen state and counters.
func (t *KeyTransparencyTree) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole tree from a snapshot.
func (t *KeyTransparencyTree) Restore(data []byte) error {
	return errNotImplemented
}
