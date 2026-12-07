package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while opening seasons, crediting balances and settling the
// sunset freeze.
var (
	ErrInvalidConfig    = errors.New("invalid sunset config")
	ErrInvalidRequest   = errors.New("invalid sunset request")
	ErrSeasonNotFound   = errors.New("season not found")
	ErrSeasonExists     = errors.New("season already exists")
	ErrSeasonNotActive  = errors.New("season phase does not allow this operation")
	ErrPlayerNotFound   = errors.New("season player not found")
	ErrInvalidAmount    = errors.New("invalid currency amount")
	ErrFreezeEnded      = errors.New("sunset freeze window already ended")
	ErrAlreadyConfirmed = errors.New("clear already confirmed")
	ErrInvalidFrames    = errors.New("invalid frame count")
	ErrBadSnapshot      = errors.New("malformed sunset snapshot")
)

// SunsetConfig carries the carry budget, conversion rate and freeze window.
type SunsetConfig struct {
	CarryCap        int
	RateNumerator   int
	RateDenominator int
	FreezeFrames    int
}

// CurrencyBalance is one player's season balance and conversion record.
type CurrencyBalance struct {
	SeasonID       string
	PlayerID       string
	Frozen         int
	ConvertedUnits int
	NewUnits       int
	ClearedUnits   int
	Confirmed      bool
}

// SunsetState is the outward phase view of one season.
type SunsetState struct {
	SeasonID   string
	Phase      string
	FramesLeft int
	Players    int
}

// ConversionRecord is one settled carry-over request.
type ConversionRecord struct {
	RequestID   string
	PlayerID    string
	FrozenUnits int
	NewUnits    int
}

// ClearRecord reports the balance removed at the end of one freeze window.
type ClearRecord struct {
	SeasonID     string
	PlayerID     string
	ClearedUnits int
	Confirmed    bool
}

// ClearAck reports a recorded clear confirmation.
type ClearAck struct {
	SeasonID   string
	PlayerID   string
	Confirmed  bool
	FramesLeft int
}

// SunsetStats reports season and settlement occupancy.
type SunsetStats struct {
	Seasons           int
	ActiveSeasons     int
	FrozenSeasons     int
	EndedSeasons      int
	Players           int
	ConvertedRequests int
	ConvertedUnits    int
	ClearedUnits      int
}

// SeasonCurrencySunset owns season balances, the sunset freeze window and the
// carry-over records written into the next season.
type SeasonCurrencySunset struct {
	cfg SunsetConfig
	mu  sync.Mutex
}

// NewSeasonCurrencySunset builds an empty sunset with the given budgets.
func NewSeasonCurrencySunset(cfg SunsetConfig) *SeasonCurrencySunset {
	return &SeasonCurrencySunset{cfg: cfg}
}

// Config returns the carry budget, rate and freeze window the sunset was built
// with.
func (s *SeasonCurrencySunset) Config() SunsetConfig {
	return s.cfg
}

// OpenSeason registers one season in the active phase.
func (s *SeasonCurrencySunset) OpenSeason(seasonID string) error {
	return errNotImplemented
}

// Credit adds season currency to one player while the season is active.
func (s *SeasonCurrencySunset) Credit(seasonID, playerID string, amount int) error {
	return errNotImplemented
}

// Adjust applies a signed correction to one player's balance. Corrections are
// allowed in the active and frozen phases.
func (s *SeasonCurrencySunset) Adjust(seasonID, playerID string, delta int) error {
	return errNotImplemented
}

// Balance reports one player's frozen balance and conversion totals.
func (s *SeasonCurrencySunset) Balance(seasonID, playerID string) (CurrencyBalance, bool) {
	return CurrencyBalance{}, false
}

// BeginSunset moves one season from active to frozen and starts its freeze
// window.
func (s *SeasonCurrencySunset) BeginSunset(seasonID string) (SunsetState, error) {
	return SunsetState{}, errNotImplemented
}

// SubmitConversion files one carry-over request identified by requestID.
// Repeating the same request identifier never converts twice.
func (s *SeasonCurrencySunset) SubmitConversion(seasonID, playerID, requestID string) error {
	return errNotImplemented
}

// SettleConversions applies the pending carry-over requests of one player in
// ascending request identifier order.
func (s *SeasonCurrencySunset) SettleConversions(seasonID, playerID string) ([]ConversionRecord, error) {
	return nil, errNotImplemented
}

// AdvanceFrames advances the freeze clock and reports the balances cleared when
// a window ends.
func (s *SeasonCurrencySunset) AdvanceFrames(frames int) ([]ClearRecord, error) {
	return nil, errNotImplemented
}

// ConfirmClear records the one-time clear confirmation of one player.
func (s *SeasonCurrencySunset) ConfirmClear(seasonID, playerID string) (ClearAck, error) {
	return ClearAck{}, errNotImplemented
}

// SeasonState reports one season's phase and remaining freeze frames.
func (s *SeasonCurrencySunset) SeasonState(seasonID string) (SunsetState, bool) {
	return SunsetState{}, false
}

// Stats reports season phases, players and settlement totals.
func (s *SeasonCurrencySunset) Stats() SunsetStats {
	return SunsetStats{}
}

// Snapshot exports the configuration, every season, balances and pending
// carry-over requests.
func (s *SeasonCurrencySunset) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole sunset state from a snapshot.
func (s *SeasonCurrencySunset) Restore(data []byte) error {
	return errNotImplemented
}
