package task

import (
	"errors"
	"sync"
)

// errNotImplemented is reported by every entry point whose contract forming,
// graduation, dissolve and cooldown behaviour is still missing.
var errNotImplemented = errors.New("not implemented")

// Errors reported while forming, finishing and dissolving mentorship
// contracts.
var (
	ErrInvalidConfig    = errors.New("invalid mentor config")
	ErrInvalidRequest   = errors.New("invalid contract request")
	ErrInvalidPlayer    = errors.New("invalid player id")
	ErrInvalidRank      = errors.New("invalid rank")
	ErrRankUnknown      = errors.New("rank unknown")
	ErrRankGap          = errors.New("rank gap too small")
	ErrMentorQuota      = errors.New("mentor quota exhausted")
	ErrApprenticeBusy   = errors.New("apprentice already contracted")
	ErrRequestReused    = errors.New("request id reused with another payload")
	ErrCooldown         = errors.New("pair still cooling down")
	ErrContractNotFound = errors.New("contract not found")
	ErrNotParty         = errors.New("actor is not a party of the contract")
	ErrContractFinished = errors.New("contract already finished")
	ErrBadSnapshot      = errors.New("malformed mentor snapshot")
)

// ContractState is the lifecycle position of one mentorship contract.
type ContractState string

// Contract states. A graduated contract can never return to the active state.
const (
	ContractActive    ContractState = "active"
	ContractGraduated ContractState = "graduated"
	ContractDissolved ContractState = "dissolved"
)

// MentorConfig holds the hard bounds of one registry.
type MentorConfig struct {
	MinRankGap     int
	MentorQuota    int
	CooldownFrames int64
}

// ContractRequest asks for a contract between one mentor and one apprentice.
type ContractRequest struct {
	RequestID    string
	MentorID     string
	ApprenticeID string
	Frame        int64
}

// Contract is one mentorship relationship.
type Contract struct {
	ContractID   string
	RequestID    string
	MentorID     string
	ApprenticeID string
	State        ContractState
	StartedFrame int64
	EndedFrame   int64
}

// MentorStats reports the current contract population.
type MentorStats struct {
	Contracts int
	Active    int
	Graduated int
	Dissolved int
	Cooldowns int
}

// MentorContractRegistry owns ranks, contracts, request ids, the cooldown map
// and the permanent graduation records.
type MentorContractRegistry struct {
	cfg MentorConfig
	mu  sync.Mutex
}

// NewMentorContractRegistry builds an empty registry with the given bounds.
func NewMentorContractRegistry(cfg MentorConfig) *MentorContractRegistry {
	return &MentorContractRegistry{cfg: cfg}
}

// Config returns the limits the registry was built with.
func (r *MentorContractRegistry) Config() MentorConfig {
	return r.cfg
}

// SetRank records the rank of one player. Ranks must be non negative.
func (r *MentorContractRegistry) SetRank(playerID string, rank int) error {
	return errNotImplemented
}

// Rank returns the recorded rank of one player.
func (r *MentorContractRegistry) Rank(playerID string) (int, bool) {
	return 0, false
}

// Apply forms a contract after checking the rank gap, the mentor quota, the
// apprentice uniqueness and the pair cooldown. A repeated request id returns
// the contract that was formed the first time.
func (r *MentorContractRegistry) Apply(req ContractRequest) (Contract, error) {
	return Contract{}, errNotImplemented
}

// Dissolve ends an active contract at the given frame and starts the cooldown
// of the pair. Only the mentor or the apprentice may dissolve it.
func (r *MentorContractRegistry) Dissolve(contractID, actorID string, frame int64) (Contract, error) {
	return Contract{}, errNotImplemented
}

// CompleteTraining graduates the active contract of one apprentice at the
// given frame and keeps a permanent graduation record.
func (r *MentorContractRegistry) CompleteTraining(apprenticeID string, frame int64) (Contract, error) {
	return Contract{}, errNotImplemented
}

// Contract returns one contract by id.
func (r *MentorContractRegistry) Contract(contractID string) (Contract, bool) {
	return Contract{}, false
}

// ActiveContractOf returns the active contract of one apprentice.
func (r *MentorContractRegistry) ActiveContractOf(apprenticeID string) (Contract, bool) {
	return Contract{}, false
}

// ApprenticesOf lists the apprentices currently contracted to one mentor.
func (r *MentorContractRegistry) ApprenticesOf(mentorID string) []string {
	return nil
}

// Graduations lists the permanent graduation records of one mentor.
func (r *MentorContractRegistry) Graduations(mentorID string) []Contract {
	return nil
}

// Stats reports contract counts and the number of recorded cooldowns.
func (r *MentorContractRegistry) Stats() MentorStats {
	return MentorStats{}
}

// Snapshot exports ranks, contracts, request ids, cooldowns, graduation
// records and the contract id counter.
func (r *MentorContractRegistry) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole registry state from a snapshot.
func (r *MentorContractRegistry) Restore(data []byte) error {
	return errNotImplemented
}
