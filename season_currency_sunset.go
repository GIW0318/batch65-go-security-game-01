package task

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"sort"
	"strings"
	"sync"
)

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

const (
	phaseActive = "active"
	phaseFrozen = "frozen"
	phaseEnded  = "ended"

	requestPending = "pending"
	requestSettled = "settled"

	snapshotVersion = 1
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

type sunsetPlayer struct {
	frozen         int
	convertedUnits int
	newUnits       int
	clearedUnits   int
	confirmed      bool
}

type sunsetRequest struct {
	playerID string
	status   string
}

type sunsetSeason struct {
	id         string
	phase      string
	framesLeft int
	players    map[string]*sunsetPlayer
	requests   map[string]*sunsetRequest
}

// SeasonCurrencySunset owns season balances, the sunset freeze window and the
// carry-over records written into the next season.
type SeasonCurrencySunset struct {
	cfg     SunsetConfig
	mu      sync.Mutex
	seasons map[string]*sunsetSeason
}

// NewSeasonCurrencySunset builds an empty sunset with the given budgets.
func NewSeasonCurrencySunset(cfg SunsetConfig) *SeasonCurrencySunset {
	return &SeasonCurrencySunset{
		cfg:     cfg,
		seasons: make(map[string]*sunsetSeason),
	}
}

// Config returns the carry budget, rate and freeze window the sunset was built
// with.
func (s *SeasonCurrencySunset) Config() SunsetConfig {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfg
}

// OpenSeason registers one season in the active phase.
func (s *SeasonCurrencySunset) OpenSeason(seasonID string) error {
	if isBlank(seasonID) {
		return ErrInvalidRequest
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if !validConfig(s.cfg) {
		return ErrInvalidConfig
	}
	if _, exists := s.seasons[seasonID]; exists {
		return ErrSeasonExists
	}
	s.seasons[seasonID] = &sunsetSeason{
		id:       seasonID,
		phase:    phaseActive,
		players:  make(map[string]*sunsetPlayer),
		requests: make(map[string]*sunsetRequest),
	}
	return nil
}

// Credit adds season currency to one player while the season is active.
func (s *SeasonCurrencySunset) Credit(seasonID, playerID string, amount int) error {
	if isBlank(seasonID) || isBlank(playerID) {
		return ErrInvalidRequest
	}
	if amount <= 0 {
		return ErrInvalidAmount
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	season, ok := s.seasons[seasonID]
	if !ok {
		return ErrSeasonNotFound
	}
	if season.phase != phaseActive {
		return ErrSeasonNotActive
	}

	player, exists := season.players[playerID]
	if !exists {
		player = &sunsetPlayer{}
	}
	newFrozen, ok := checkedAdd(player.frozen, amount)
	if !ok {
		return ErrInvalidAmount
	}
	player.frozen = newFrozen
	season.players[playerID] = player
	return nil
}

// Adjust applies a signed correction to one player's balance. Corrections are
// allowed in the active and frozen phases.
func (s *SeasonCurrencySunset) Adjust(seasonID, playerID string, delta int) error {
	if isBlank(seasonID) || isBlank(playerID) {
		return ErrInvalidRequest
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	season, ok := s.seasons[seasonID]
	if !ok {
		return ErrSeasonNotFound
	}
	if season.phase != phaseActive && season.phase != phaseFrozen {
		return ErrSeasonNotActive
	}
	player, ok := season.players[playerID]
	if !ok {
		return ErrInvalidRequest
	}
	newFrozen, ok := checkedAdd(player.frozen, delta)
	if !ok {
		return ErrInvalidAmount
	}
	player.frozen = newFrozen
	return nil
}

// Balance reports one player's frozen balance and conversion totals.
func (s *SeasonCurrencySunset) Balance(seasonID, playerID string) (CurrencyBalance, bool) {
	if seasonID == "" || playerID == "" {
		return CurrencyBalance{}, false
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	season, ok := s.seasons[seasonID]
	if !ok {
		return CurrencyBalance{}, false
	}
	player, ok := season.players[playerID]
	if !ok {
		return CurrencyBalance{}, false
	}
	return CurrencyBalance{
		SeasonID:       seasonID,
		PlayerID:       playerID,
		Frozen:         player.frozen,
		ConvertedUnits: player.convertedUnits,
		NewUnits:       player.newUnits,
		ClearedUnits:   player.clearedUnits,
		Confirmed:      player.confirmed,
	}, true
}

// BeginSunset moves one season from active to frozen and starts its freeze
// window.
func (s *SeasonCurrencySunset) BeginSunset(seasonID string) (SunsetState, error) {
	if isBlank(seasonID) {
		return SunsetState{}, ErrInvalidRequest
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	season, ok := s.seasons[seasonID]
	if !ok {
		return SunsetState{}, ErrSeasonNotFound
	}
	if season.phase != phaseActive {
		return SunsetState{}, ErrSeasonNotActive
	}
	season.phase = phaseFrozen
	season.framesLeft = s.cfg.FreezeFrames
	return stateOf(season), nil
}

// SubmitConversion files one carry-over request identified by requestID.
// Repeating the same request identifier never converts twice.
func (s *SeasonCurrencySunset) SubmitConversion(seasonID, playerID, requestID string) error {
	if isBlank(seasonID) || isBlank(playerID) || isBlank(requestID) {
		return ErrInvalidRequest
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	season, ok := s.seasons[seasonID]
	if !ok {
		return ErrSeasonNotFound
	}
	if season.phase == phaseActive {
		return ErrSeasonNotActive
	}
	if season.phase == phaseEnded || season.framesLeft == 0 {
		return ErrFreezeEnded
	}
	if _, ok := season.players[playerID]; !ok {
		return ErrPlayerNotFound
	}
	if _, exists := season.requests[requestID]; exists {
		return nil
	}
	season.requests[requestID] = &sunsetRequest{playerID: playerID, status: requestPending}
	return nil
}

// SettleConversions applies the pending carry-over requests of one player in
// ascending request identifier order.
func (s *SeasonCurrencySunset) SettleConversions(seasonID, playerID string) ([]ConversionRecord, error) {
	if isBlank(seasonID) || isBlank(playerID) {
		return nil, ErrInvalidRequest
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	season, ok := s.seasons[seasonID]
	if !ok {
		return nil, ErrSeasonNotFound
	}
	if season.phase == phaseActive {
		return nil, ErrSeasonNotActive
	}
	if season.phase == phaseEnded || season.framesLeft == 0 {
		return nil, ErrFreezeEnded
	}
	player, ok := season.players[playerID]
	if !ok {
		return nil, ErrPlayerNotFound
	}

	requestIDs := make([]string, 0)
	for requestID, request := range season.requests {
		if request.playerID == playerID && request.status == requestPending {
			requestIDs = append(requestIDs, requestID)
		}
	}
	sort.Strings(requestIDs)
	if len(requestIDs) == 0 {
		return make([]ConversionRecord, 0), nil
	}

	frozen := player.frozen
	converted := player.convertedUnits
	newUnits := player.newUnits
	remainingCap := s.cfg.CarryCap - converted
	records := make([]ConversionRecord, 0, len(requestIDs))

	for _, requestID := range requestIDs {
		units := 0
		if frozen > 0 && remainingCap > 0 {
			units = frozen
			if units > remainingCap {
				units = remainingCap
			}
		}
		convertedNewUnits, ok := convertUnits(units, s.cfg)
		if !ok {
			return nil, ErrInvalidAmount
		}
		nextNewUnits, ok := checkedAdd(newUnits, convertedNewUnits)
		if !ok {
			return nil, ErrInvalidAmount
		}
		frozen -= units
		converted += units
		remainingCap -= units
		newUnits = nextNewUnits
		records = append(records, ConversionRecord{
			RequestID:   requestID,
			PlayerID:    playerID,
			FrozenUnits: units,
			NewUnits:    convertedNewUnits,
		})
	}

	player.frozen = frozen
	player.convertedUnits = converted
	player.newUnits = newUnits
	for _, requestID := range requestIDs {
		season.requests[requestID].status = requestSettled
	}
	return records, nil
}

// AdvanceFrames advances the freeze clock and reports the balances cleared when
// a window ends.
func (s *SeasonCurrencySunset) AdvanceFrames(frames int) ([]ClearRecord, error) {
	if frames <= 0 {
		return nil, ErrInvalidFrames
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	seasonIDs := make([]string, 0)
	for seasonID, season := range s.seasons {
		if season.phase == phaseFrozen {
			seasonIDs = append(seasonIDs, seasonID)
		}
	}
	sort.Strings(seasonIDs)

	records := make([]ClearRecord, 0)
	for _, seasonID := range seasonIDs {
		season := s.seasons[seasonID]
		if frames < season.framesLeft {
			season.framesLeft -= frames
			continue
		}

		season.framesLeft = 0
		playerIDs := make([]string, 0, len(season.players))
		for playerID := range season.players {
			playerIDs = append(playerIDs, playerID)
		}
		sort.Strings(playerIDs)
		for _, playerID := range playerIDs {
			player := season.players[playerID]
			cleared := 0
			if player.frozen > 0 {
				cleared = player.frozen
			}
			if cleared > 0 {
				records = append(records, ClearRecord{
					SeasonID:     seasonID,
					PlayerID:     playerID,
					ClearedUnits: cleared,
					Confirmed:    player.confirmed,
				})
				player.clearedUnits = cleared
			}
			player.frozen = 0
		}
		season.phase = phaseEnded
	}
	return records, nil
}

// ConfirmClear records the one-time clear confirmation of one player.
func (s *SeasonCurrencySunset) ConfirmClear(seasonID, playerID string) (ClearAck, error) {
	if isBlank(seasonID) || isBlank(playerID) {
		return ClearAck{}, ErrInvalidRequest
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	season, ok := s.seasons[seasonID]
	if !ok {
		return ClearAck{}, ErrSeasonNotFound
	}
	if season.phase == phaseActive {
		return ClearAck{}, ErrSeasonNotActive
	}
	if season.phase == phaseEnded || season.framesLeft == 0 {
		return ClearAck{}, ErrFreezeEnded
	}
	player, ok := season.players[playerID]
	if !ok {
		return ClearAck{}, ErrPlayerNotFound
	}
	if player.confirmed {
		return ClearAck{}, ErrAlreadyConfirmed
	}
	player.confirmed = true
	return ClearAck{
		SeasonID:   seasonID,
		PlayerID:   playerID,
		Confirmed:  true,
		FramesLeft: season.framesLeft,
	}, nil
}

// SeasonState reports one season's phase and remaining freeze frames.
func (s *SeasonCurrencySunset) SeasonState(seasonID string) (SunsetState, bool) {
	if seasonID == "" {
		return SunsetState{}, false
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	season, ok := s.seasons[seasonID]
	if !ok {
		return SunsetState{}, false
	}
	return stateOf(season), true
}

// Stats reports season phases, players and settlement totals.
func (s *SeasonCurrencySunset) Stats() SunsetStats {
	s.mu.Lock()
	defer s.mu.Unlock()

	stats := SunsetStats{Seasons: len(s.seasons)}
	for _, season := range s.seasons {
		switch season.phase {
		case phaseActive:
			stats.ActiveSeasons++
		case phaseFrozen:
			stats.FrozenSeasons++
		case phaseEnded:
			stats.EndedSeasons++
		}
		stats.Players += len(season.players)
		for _, player := range season.players {
			stats.ConvertedUnits += player.convertedUnits
			stats.ClearedUnits += player.clearedUnits
		}
		for _, request := range season.requests {
			if request.status == requestSettled {
				stats.ConvertedRequests++
			}
		}
	}
	return stats
}

type sunsetSnapshot struct {
	Version int                    `json:"version"`
	Config  SunsetConfig           `json:"config"`
	Seasons []sunsetSeasonSnapshot `json:"seasons"`
}

type sunsetSeasonSnapshot struct {
	SeasonID   string                  `json:"season_id"`
	Phase      string                  `json:"phase"`
	FramesLeft int                     `json:"frames_left"`
	Players    []sunsetPlayerSnapshot  `json:"players"`
	Requests   []sunsetRequestSnapshot `json:"requests"`
}

type sunsetPlayerSnapshot struct {
	PlayerID       string `json:"player_id"`
	Frozen         int    `json:"frozen"`
	ConvertedUnits int    `json:"converted_units"`
	NewUnits       int    `json:"new_units"`
	ClearedUnits   int    `json:"cleared_units"`
	Confirmed      bool   `json:"confirmed"`
}

type sunsetRequestSnapshot struct {
	RequestID string `json:"request_id"`
	PlayerID  string `json:"player_id"`
	Status    string `json:"status"`
}

// Snapshot exports the configuration, every season, balances and pending
// carry-over requests.
func (s *SeasonCurrencySunset) Snapshot() ([]byte, error) {
	s.mu.Lock()
	snapshot := sunsetSnapshot{
		Version: snapshotVersion,
		Config:  s.cfg,
		Seasons: make([]sunsetSeasonSnapshot, 0, len(s.seasons)),
	}
	for _, season := range s.seasons {
		seasonSnapshot := sunsetSeasonSnapshot{
			SeasonID:   season.id,
			Phase:      season.phase,
			FramesLeft: season.framesLeft,
			Players:    make([]sunsetPlayerSnapshot, 0, len(season.players)),
			Requests:   make([]sunsetRequestSnapshot, 0, len(season.requests)),
		}
		for playerID, player := range season.players {
			seasonSnapshot.Players = append(seasonSnapshot.Players, sunsetPlayerSnapshot{
				PlayerID:       playerID,
				Frozen:         player.frozen,
				ConvertedUnits: player.convertedUnits,
				NewUnits:       player.newUnits,
				ClearedUnits:   player.clearedUnits,
				Confirmed:      player.confirmed,
			})
		}
		for requestID, request := range season.requests {
			seasonSnapshot.Requests = append(seasonSnapshot.Requests, sunsetRequestSnapshot{
				RequestID: requestID,
				PlayerID:  request.playerID,
				Status:    request.status,
			})
		}
		sort.Slice(seasonSnapshot.Players, func(i, j int) bool {
			return seasonSnapshot.Players[i].PlayerID < seasonSnapshot.Players[j].PlayerID
		})
		sort.Slice(seasonSnapshot.Requests, func(i, j int) bool {
			return seasonSnapshot.Requests[i].RequestID < seasonSnapshot.Requests[j].RequestID
		})
		snapshot.Seasons = append(snapshot.Seasons, seasonSnapshot)
	}
	s.mu.Unlock()

	sort.Slice(snapshot.Seasons, func(i, j int) bool {
		return snapshot.Seasons[i].SeasonID < snapshot.Seasons[j].SeasonID
	})
	return json.Marshal(snapshot)
}

// Restore replaces the whole sunset state from a snapshot.
func (s *SeasonCurrencySunset) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var snapshot sunsetSnapshot
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&snapshot); err != nil {
		return ErrBadSnapshot
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return ErrBadSnapshot
	}
	if snapshot.Version != snapshotVersion || !validConfig(snapshot.Config) {
		return ErrBadSnapshot
	}
	if snapshot.Seasons == nil {
		return ErrBadSnapshot
	}

	seasons := make(map[string]*sunsetSeason, len(snapshot.Seasons))
	for _, seasonSnapshot := range snapshot.Seasons {
		if isBlank(seasonSnapshot.SeasonID) {
			return ErrBadSnapshot
		}
		if seasonSnapshot.Players == nil || seasonSnapshot.Requests == nil {
			return ErrBadSnapshot
		}
		if _, exists := seasons[seasonSnapshot.SeasonID]; exists {
			return ErrBadSnapshot
		}
		if !validPhaseFrames(seasonSnapshot.Phase, seasonSnapshot.FramesLeft, snapshot.Config.FreezeFrames) {
			return ErrBadSnapshot
		}

		players := make(map[string]*sunsetPlayer, len(seasonSnapshot.Players))
		for _, playerSnapshot := range seasonSnapshot.Players {
			if isBlank(playerSnapshot.PlayerID) {
				return ErrBadSnapshot
			}
			if _, exists := players[playerSnapshot.PlayerID]; exists {
				return ErrBadSnapshot
			}
			if playerSnapshot.ConvertedUnits < 0 ||
				playerSnapshot.NewUnits < 0 ||
				playerSnapshot.ClearedUnits < 0 ||
				playerSnapshot.ConvertedUnits > snapshot.Config.CarryCap ||
				(seasonSnapshot.Phase == phaseActive && playerSnapshot.Confirmed) {
				return ErrBadSnapshot
			}
			players[playerSnapshot.PlayerID] = &sunsetPlayer{
				frozen:         playerSnapshot.Frozen,
				convertedUnits: playerSnapshot.ConvertedUnits,
				newUnits:       playerSnapshot.NewUnits,
				clearedUnits:   playerSnapshot.ClearedUnits,
				confirmed:      playerSnapshot.Confirmed,
			}
		}

		requests := make(map[string]*sunsetRequest, len(seasonSnapshot.Requests))
		if seasonSnapshot.Phase == phaseActive && len(seasonSnapshot.Requests) != 0 {
			return ErrBadSnapshot
		}
		for _, requestSnapshot := range seasonSnapshot.Requests {
			if isBlank(requestSnapshot.RequestID) || isBlank(requestSnapshot.PlayerID) {
				return ErrBadSnapshot
			}
			if _, exists := requests[requestSnapshot.RequestID]; exists {
				return ErrBadSnapshot
			}
			if _, exists := players[requestSnapshot.PlayerID]; !exists {
				return ErrBadSnapshot
			}
			if requestSnapshot.Status != requestPending && requestSnapshot.Status != requestSettled {
				return ErrBadSnapshot
			}
			requests[requestSnapshot.RequestID] = &sunsetRequest{
				playerID: requestSnapshot.PlayerID,
				status:   requestSnapshot.Status,
			}
		}

		seasons[seasonSnapshot.SeasonID] = &sunsetSeason{
			id:         seasonSnapshot.SeasonID,
			phase:      seasonSnapshot.Phase,
			framesLeft: seasonSnapshot.FramesLeft,
			players:    players,
			requests:   requests,
		}
	}

	s.mu.Lock()
	s.cfg = snapshot.Config
	s.seasons = seasons
	s.mu.Unlock()
	return nil
}

func stateOf(season *sunsetSeason) SunsetState {
	return SunsetState{
		SeasonID:   season.id,
		Phase:      season.phase,
		FramesLeft: season.framesLeft,
		Players:    len(season.players),
	}
}

func validConfig(cfg SunsetConfig) bool {
	return cfg.CarryCap > 0 &&
		cfg.RateNumerator > 0 &&
		cfg.RateDenominator > 0 &&
		cfg.FreezeFrames > 0
}

func validPhaseFrames(phase string, framesLeft, freezeFrames int) bool {
	switch phase {
	case phaseActive, phaseEnded:
		return framesLeft == 0
	case phaseFrozen:
		return framesLeft > 0 && framesLeft <= freezeFrames
	default:
		return false
	}
}

func isBlank(value string) bool {
	return strings.TrimSpace(value) == ""
}

func checkedAdd(a, b int) (int, bool) {
	const maxInt = int(^uint(0) >> 1)
	const minInt = -maxInt - 1
	if b > 0 && a > maxInt-b {
		return 0, false
	}
	if b < 0 && a < minInt-b {
		return 0, false
	}
	return a + b, true
}

func convertUnits(units int, cfg SunsetConfig) (int, bool) {
	if units <= 0 {
		return 0, true
	}
	numerator := new(big.Int).Mul(
		big.NewInt(int64(units)),
		big.NewInt(int64(cfg.RateNumerator)),
	)
	quotient := new(big.Int).Quo(numerator, big.NewInt(int64(cfg.RateDenominator)))
	const maxInt = int(^uint(0) >> 1)
	if quotient.Sign() < 0 || quotient.Cmp(big.NewInt(int64(maxInt))) > 0 {
		return 0, false
	}
	return int(quotient.Int64()), true
}
