package task

import (
	"errors"
	"testing"

	impl "gsb/batch65-go-game-dev-17"
)

func newSunset(cfg impl.SunsetConfig) *impl.SeasonCurrencySunset {
	return impl.NewSeasonCurrencySunset(cfg)
}

func defaultSunsetConfig() impl.SunsetConfig {
	return impl.SunsetConfig{CarryCap: 100, RateNumerator: 1, RateDenominator: 2, FreezeFrames: 3}
}

func mustOpenSeason(t *testing.T, s *impl.SeasonCurrencySunset, seasonID string) {
	t.Helper()
	if err := s.OpenSeason(seasonID); err != nil {
		t.Fatalf("OpenSeason(%q) failed: %v", seasonID, err)
	}
}

func mustCredit(t *testing.T, s *impl.SeasonCurrencySunset, seasonID, playerID string, amount int) {
	t.Helper()
	if err := s.Credit(seasonID, playerID, amount); err != nil {
		t.Fatalf("Credit(%q, %q, %d) failed: %v", seasonID, playerID, amount, err)
	}
}

func mustBeginSunset(t *testing.T, s *impl.SeasonCurrencySunset, seasonID string) impl.SunsetState {
	t.Helper()
	state, err := s.BeginSunset(seasonID)
	if err != nil {
		t.Fatalf("BeginSunset(%q) failed: %v", seasonID, err)
	}
	return state
}

func mustSubmitConversion(t *testing.T, s *impl.SeasonCurrencySunset, seasonID, playerID, requestID string) {
	t.Helper()
	if err := s.SubmitConversion(seasonID, playerID, requestID); err != nil {
		t.Fatalf("SubmitConversion(%q, %q, %q) failed: %v", seasonID, playerID, requestID, err)
	}
}

func mustSettleConversions(t *testing.T, s *impl.SeasonCurrencySunset, seasonID, playerID string) []impl.ConversionRecord {
	t.Helper()
	records, err := s.SettleConversions(seasonID, playerID)
	if err != nil {
		t.Fatalf("SettleConversions(%q, %q) failed: %v", seasonID, playerID, err)
	}
	return records
}

func TestOpenSeasonValidatesAndRejectsDuplicates(t *testing.T) {
	s := newSunset(defaultSunsetConfig())
	if err := s.OpenSeason(" "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank season error = %v, want ErrInvalidRequest", err)
	}
	badConfig := newSunset(impl.SunsetConfig{CarryCap: 0, RateNumerator: 1, RateDenominator: 2, FreezeFrames: 3})
	if err := badConfig.OpenSeason("s1"); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("zero carry cap error = %v, want ErrInvalidConfig", err)
	}
	mustOpenSeason(t, s, "s1")
	if err := s.OpenSeason("s1"); !errors.Is(err, impl.ErrSeasonExists) {
		t.Fatalf("duplicate season error = %v, want ErrSeasonExists", err)
	}
	if err := s.Credit("s1", "p1", 10); err != nil {
		t.Fatalf("credit on open season failed: %v", err)
	}
}

func TestCreditRequiresActiveSeasonAndPositiveAmount(t *testing.T) {
	s := newSunset(defaultSunsetConfig())
	if err := s.Credit("missing", "p1", 10); !errors.Is(err, impl.ErrSeasonNotFound) {
		t.Fatalf("unknown season credit error = %v, want ErrSeasonNotFound", err)
	}
	mustOpenSeason(t, s, "s1")
	if err := s.Credit("s1", " ", 10); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank player credit error = %v, want ErrInvalidRequest", err)
	}
	if err := s.Credit("s1", "p1", 0); !errors.Is(err, impl.ErrInvalidAmount) {
		t.Fatalf("zero credit error = %v, want ErrInvalidAmount", err)
	}
	if err := s.Credit("s1", "p1", -5); !errors.Is(err, impl.ErrInvalidAmount) {
		t.Fatalf("negative credit error = %v, want ErrInvalidAmount", err)
	}
	mustCredit(t, s, "s1", "p1", 120)
	mustCredit(t, s, "s1", "p1", 180)
	balance, ok := s.Balance("s1", "p1")
	if !ok || balance.Frozen != 300 || balance.NewUnits != 0 {
		t.Fatalf("balance = %+v/%v, want 300 active currency", balance, ok)
	}
}

func TestBeginSunsetFreezesSeason(t *testing.T) {
	s := newSunset(defaultSunsetConfig())
	mustOpenSeason(t, s, "s1")
	mustCredit(t, s, "s1", "p1", 250)
	state := mustBeginSunset(t, s, "s1")
	if state.Phase != "frozen" || state.FramesLeft != 3 || state.Players != 1 {
		t.Fatalf("sunset state = %+v, want a frozen season with three frames and one player", state)
	}
	if _, err := s.BeginSunset("s1"); !errors.Is(err, impl.ErrSeasonNotActive) {
		t.Fatalf("second sunset error = %v, want ErrSeasonNotActive", err)
	}
	current, ok := s.SeasonState("s1")
	if !ok || current.Phase != "frozen" || current.FramesLeft != 3 {
		t.Fatalf("season state = %+v/%v, want the same frozen window", current, ok)
	}
}

func TestSubmitConversionRequiresFrozenSeason(t *testing.T) {
	s := newSunset(defaultSunsetConfig())
	if err := s.SubmitConversion("missing", "p1", "r1"); !errors.Is(err, impl.ErrSeasonNotFound) {
		t.Fatalf("unknown season request error = %v, want ErrSeasonNotFound", err)
	}
	mustOpenSeason(t, s, "s1")
	if err := s.SubmitConversion("s1", "p1", "r1"); !errors.Is(err, impl.ErrSeasonNotActive) {
		t.Fatalf("active season request error = %v, want ErrSeasonNotActive", err)
	}
	mustCredit(t, s, "s1", "p1", 20)
	mustBeginSunset(t, s, "s1")
	if err := s.SubmitConversion("s1", "ghost", "r1"); !errors.Is(err, impl.ErrPlayerNotFound) {
		t.Fatalf("unknown player request error = %v, want ErrPlayerNotFound", err)
	}
	if err := s.SubmitConversion("s1", "p1", " "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank request error = %v, want ErrInvalidRequest", err)
	}
	mustSubmitConversion(t, s, "s1", "p1", "r1")
}

func TestSettleConversionRespectsCarryBudget(t *testing.T) {
	s := newSunset(impl.SunsetConfig{CarryCap: 100, RateNumerator: 1, RateDenominator: 2, FreezeFrames: 5})
	mustOpenSeason(t, s, "s1")
	mustCredit(t, s, "s1", "p1", 250)
	mustBeginSunset(t, s, "s1")
	mustSubmitConversion(t, s, "s1", "p1", "r1")
	records := mustSettleConversions(t, s, "s1", "p1")
	if len(records) != 1 {
		t.Fatalf("records = %d, want one settled request", len(records))
	}
	if records[0].RequestID != "r1" || records[0].FrozenUnits != 100 || records[0].NewUnits != 50 {
		t.Fatalf("record = %+v, want 100 frozen units converted into 50", records[0])
	}
	balance, ok := s.Balance("s1", "p1")
	if !ok || balance.ConvertedUnits != 100 || balance.NewUnits != 50 {
		t.Fatalf("balance = %+v/%v, want 100 converted units and 50 new units", balance, ok)
	}
}

func TestConversionRateFloorsNewCurrency(t *testing.T) {
	s := newSunset(impl.SunsetConfig{CarryCap: 100, RateNumerator: 1, RateDenominator: 3, FreezeFrames: 5})
	mustOpenSeason(t, s, "s1")
	mustCredit(t, s, "s1", "p1", 10)
	mustBeginSunset(t, s, "s1")
	mustSubmitConversion(t, s, "s1", "p1", "r1")
	records := mustSettleConversions(t, s, "s1", "p1")
	if len(records) != 1 || records[0].FrozenUnits != 10 || records[0].NewUnits != 3 {
		t.Fatalf("records = %+v, want 10 frozen units converted into 3 by integer division", records)
	}
}

func TestSettlementsApplyRequestsInAscendingOrder(t *testing.T) {
	s := newSunset(impl.SunsetConfig{CarryCap: 50, RateNumerator: 1, RateDenominator: 1, FreezeFrames: 5})
	mustOpenSeason(t, s, "s1")
	mustCredit(t, s, "s1", "p1", 100)
	mustBeginSunset(t, s, "s1")
	mustSubmitConversion(t, s, "s1", "p1", "req-c")
	mustSubmitConversion(t, s, "s1", "p1", "req-a")
	mustSubmitConversion(t, s, "s1", "p1", "req-b")
	records := mustSettleConversions(t, s, "s1", "p1")
	if len(records) != 3 {
		t.Fatalf("records = %d, want three settled requests", len(records))
	}
	wantIDs := []string{"req-a", "req-b", "req-c"}
	wantUnits := []int{50, 0, 0}
	for i := range wantIDs {
		if records[i].RequestID != wantIDs[i] || records[i].FrozenUnits != wantUnits[i] {
			t.Fatalf("records[%d] = %+v, want %s with %d frozen units", i, records[i], wantIDs[i], wantUnits[i])
		}
	}
}

func TestDuplicateRequestIDConvertsOnce(t *testing.T) {
	s := newSunset(defaultSunsetConfig())
	mustOpenSeason(t, s, "s1")
	mustCredit(t, s, "s1", "p1", 80)
	mustBeginSunset(t, s, "s1")
	mustSubmitConversion(t, s, "s1", "p1", "r1")
	mustSubmitConversion(t, s, "s1", "p1", "r1")
	records := mustSettleConversions(t, s, "s1", "p1")
	if len(records) != 1 || records[0].FrozenUnits != 80 || records[0].NewUnits != 40 {
		t.Fatalf("records = %+v, want one 80-to-40 conversion", records)
	}
	if again := mustSettleConversions(t, s, "s1", "p1"); len(again) != 0 {
		t.Fatalf("second settlement records = %+v, want none", again)
	}
	mustSubmitConversion(t, s, "s1", "p1", "r1")
	if again := mustSettleConversions(t, s, "s1", "p1"); len(again) != 0 {
		t.Fatalf("replayed request records = %+v, want none", again)
	}
}

func TestSettleWithoutPendingRequestsReturnsEmpty(t *testing.T) {
	s := newSunset(defaultSunsetConfig())
	mustOpenSeason(t, s, "s1")
	mustCredit(t, s, "s1", "p1", 30)
	mustBeginSunset(t, s, "s1")
	records := mustSettleConversions(t, s, "s1", "p1")
	if len(records) != 0 {
		t.Fatalf("records = %+v, want an empty settlement", records)
	}
}

func TestAdvanceFramesRunsFreezeWindow(t *testing.T) {
	s := newSunset(defaultSunsetConfig())
	mustOpenSeason(t, s, "s1")
	mustCredit(t, s, "s1", "p1", 30)
	mustBeginSunset(t, s, "s1")
	if _, err := s.AdvanceFrames(1); err != nil {
		t.Fatalf("AdvanceFrames(1) failed: %v", err)
	}
	state, ok := s.SeasonState("s1")
	if !ok || state.Phase != "frozen" || state.FramesLeft != 2 {
		t.Fatalf("state = %+v/%v, want a two-frame frozen window", state, ok)
	}
	if _, err := s.AdvanceFrames(0); !errors.Is(err, impl.ErrInvalidFrames) {
		t.Fatalf("zero frame advance error = %v, want ErrInvalidFrames", err)
	}
	if _, err := s.AdvanceFrames(-2); !errors.Is(err, impl.ErrInvalidFrames) {
		t.Fatalf("negative frame advance error = %v, want ErrInvalidFrames", err)
	}
	if _, err := s.AdvanceFrames(2); err != nil {
		t.Fatalf("AdvanceFrames(2) failed: %v", err)
	}
	ended, ok := s.SeasonState("s1")
	if !ok || ended.Phase != "ended" || ended.FramesLeft != 0 {
		t.Fatalf("state = %+v/%v, want an ended freeze window", ended, ok)
	}
}

func TestFreezeEndClearsRemainingBalance(t *testing.T) {
	s := newSunset(impl.SunsetConfig{CarryCap: 100, RateNumerator: 1, RateDenominator: 2, FreezeFrames: 2})
	mustOpenSeason(t, s, "s1")
	mustCredit(t, s, "s1", "p1", 40)
	mustBeginSunset(t, s, "s1")
	records, err := s.AdvanceFrames(2)
	if err != nil {
		t.Fatalf("AdvanceFrames failed: %v", err)
	}
	if len(records) != 1 || records[0].ClearedUnits != 40 || records[0].Confirmed {
		t.Fatalf("clear records = %+v, want one unconfirmed clear of 40", records)
	}
	if records[0].SeasonID != "s1" || records[0].PlayerID != "p1" {
		t.Fatalf("clear record = %+v, want season s1 and player p1", records[0])
	}
	balance, ok := s.Balance("s1", "p1")
	if !ok || balance.Frozen != 0 || balance.ClearedUnits != 40 {
		t.Fatalf("balance = %+v/%v, want a cleared balance of 40", balance, ok)
	}
}

func TestConversionRejectedAfterFreezeEnds(t *testing.T) {
	s := newSunset(impl.SunsetConfig{CarryCap: 100, RateNumerator: 1, RateDenominator: 2, FreezeFrames: 1})
	mustOpenSeason(t, s, "s1")
	mustCredit(t, s, "s1", "p1", 10)
	mustBeginSunset(t, s, "s1")
	if _, err := s.AdvanceFrames(1); err != nil {
		t.Fatalf("AdvanceFrames failed: %v", err)
	}
	if err := s.SubmitConversion("s1", "p1", "r1"); !errors.Is(err, impl.ErrFreezeEnded) {
		t.Fatalf("late request error = %v, want ErrFreezeEnded", err)
	}
	if _, err := s.SettleConversions("s1", "p1"); !errors.Is(err, impl.ErrFreezeEnded) {
		t.Fatalf("late settlement error = %v, want ErrFreezeEnded", err)
	}
	balance, ok := s.Balance("s1", "p1")
	if !ok || balance.NewUnits != 0 {
		t.Fatalf("balance = %+v/%v, want no new currency after the window", balance, ok)
	}
}

func TestConfirmClearWorksOnlyOnce(t *testing.T) {
	s := newSunset(defaultSunsetConfig())
	mustOpenSeason(t, s, "s1")
	mustCredit(t, s, "s1", "p1", 10)
	mustBeginSunset(t, s, "s1")
	ack, err := s.ConfirmClear("s1", "p1")
	if err != nil {
		t.Fatalf("ConfirmClear failed: %v", err)
	}
	if !ack.Confirmed || ack.FramesLeft != 3 || ack.SeasonID != "s1" || ack.PlayerID != "p1" {
		t.Fatalf("ack = %+v, want a confirmed three-frame window", ack)
	}
	if _, err := s.ConfirmClear("s1", "p1"); !errors.Is(err, impl.ErrAlreadyConfirmed) {
		t.Fatalf("second confirmation error = %v, want ErrAlreadyConfirmed", err)
	}
	if _, err := s.ConfirmClear("s1", "ghost"); !errors.Is(err, impl.ErrPlayerNotFound) {
		t.Fatalf("unknown player confirmation error = %v, want ErrPlayerNotFound", err)
	}
}

func TestSnapshotRestoreMidFreeze(t *testing.T) {
	s := newSunset(defaultSunsetConfig())
	mustOpenSeason(t, s, "s1")
	mustCredit(t, s, "s1", "p1", 80)
	mustBeginSunset(t, s, "s1")
	mustSubmitConversion(t, s, "s1", "p1", "r1")
	if _, err := s.ConfirmClear("s1", "p1"); err != nil {
		t.Fatalf("ConfirmClear failed: %v", err)
	}
	data, err := s.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newSunset(impl.SunsetConfig{CarryCap: 1, RateNumerator: 1, RateDenominator: 1, FreezeFrames: 1})
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != s.Config() {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), s.Config())
	}
	state, ok := restored.SeasonState("s1")
	if !ok || state.Phase != "frozen" || state.FramesLeft != 3 {
		t.Fatalf("restored state = %+v/%v, want the same frozen window", state, ok)
	}
	records := mustSettleConversions(t, restored, "s1", "p1")
	if len(records) != 1 || records[0].FrozenUnits != 80 || records[0].NewUnits != 40 {
		t.Fatalf("restored settlement = %+v, want 80 frozen units converted into 40", records)
	}
	if _, err := restored.ConfirmClear("s1", "p1"); !errors.Is(err, impl.ErrAlreadyConfirmed) {
		t.Fatalf("restored confirmation error = %v, want ErrAlreadyConfirmed", err)
	}
}

func TestRestoreRejectsMalformedPayload(t *testing.T) {
	s := newSunset(defaultSunsetConfig())
	mustOpenSeason(t, s, "s1")
	mustCredit(t, s, "s1", "p1", 60)
	mustBeginSunset(t, s, "s1")
	if err := s.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if err := s.Restore([]byte("not-a-sunset-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("garbage restore error = %v, want ErrBadSnapshot", err)
	}
	state, ok := s.SeasonState("s1")
	if !ok || state.Phase != "frozen" || state.FramesLeft != 3 {
		t.Fatalf("state after bad restore = %+v/%v, want the frozen window kept", state, ok)
	}
	balance, ok := s.Balance("s1", "p1")
	if !ok || balance.Frozen != 60 {
		t.Fatalf("balance after bad restore = %+v/%v, want the 60 balance kept", balance, ok)
	}
}
