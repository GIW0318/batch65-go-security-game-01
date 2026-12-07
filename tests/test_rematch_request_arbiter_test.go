package task

import (
	"errors"
	"testing"

	impl "gsb/batch65-go-game-dev-13"
)

func newArbiter() *impl.RematchRequestArbiter {
	return impl.NewRematchRequestArbiter(impl.ArbiterConfig{
		RetainFrames:      10,
		SubstituteSeats:   2,
		MinConfirmPerTeam: 1,
	})
}

func sampleSettlement() impl.Settlement {
	return impl.Settlement{
		MatchID: "m1",
		Frame:   100,
		Teams: []impl.Team{
			{ID: "blue", Members: []impl.Member{{PlayerID: "p1", Position: 0}, {PlayerID: "p2", Position: 1}}},
			{ID: "red", Members: []impl.Member{{PlayerID: "p3", Position: 0}, {PlayerID: "p4", Position: 1}}},
		},
	}
}

func mustLoadSettlement(t *testing.T, r *impl.RematchRequestArbiter) {
	t.Helper()
	if err := r.LoadSettlement(sampleSettlement()); err != nil {
		t.Fatalf("LoadSettlement failed: %v", err)
	}
}

func mustRequest(t *testing.T, r *impl.RematchRequestArbiter) impl.RematchState {
	t.Helper()
	state, err := r.Request(impl.RematchRequest{RequestID: "rq1", Frame: 120, TeamID: "blue"})
	if err != nil {
		t.Fatalf("Request failed: %v", err)
	}
	return state
}

func teamOf(state impl.RematchState, teamID string) (impl.TeamState, bool) {
	for _, team := range state.Teams {
		if team.TeamID == teamID {
			return team, true
		}
	}
	return impl.TeamState{}, false
}

func seatOf(group impl.SeatGroup, playerID string) (impl.Seat, bool) {
	for _, seat := range group.Seats {
		if seat.PlayerID == playerID {
			return seat, true
		}
	}
	return impl.Seat{}, false
}

func TestLoadSettlementValidates(t *testing.T) {
	r := newArbiter()
	if err := r.LoadSettlement(impl.Settlement{}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("empty settlement error = %v, want ErrInvalidRequest", err)
	}
	oneTeam := sampleSettlement()
	oneTeam.Teams = oneTeam.Teams[:1]
	if err := r.LoadSettlement(oneTeam); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("one team settlement error = %v, want ErrInvalidRequest", err)
	}
	duplicate := sampleSettlement()
	duplicate.Teams[1].Members[0].PlayerID = "p2"
	if err := r.LoadSettlement(duplicate); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("duplicate player error = %v, want ErrInvalidRequest", err)
	}
	mustLoadSettlement(t, r)
	loaded, ok := r.Settlement("m1")
	if !ok || len(loaded.Teams) != 2 {
		t.Fatalf("Settlement(m1) = %+v/%v, want two teams", loaded, ok)
	}
	if err := r.LoadSettlement(sampleSettlement()); !errors.Is(err, impl.ErrMatchExists) {
		t.Fatalf("duplicate settlement error = %v, want ErrMatchExists", err)
	}
	if _, ok := r.Settlement("ghost"); ok {
		t.Fatal("Settlement(ghost) reported an unknown match")
	}
	if stats := r.Stats(); stats.Settlements != 1 {
		t.Fatalf("settlement count = %d, want 1", stats.Settlements)
	}
}

func TestRequestValidatesSettlementAndTeam(t *testing.T) {
	r := newArbiter()
	if _, err := r.Request(impl.RematchRequest{RequestID: "rq1", Frame: 120, TeamID: "blue"}); !errors.Is(err, impl.ErrNoSettlement) {
		t.Fatalf("request without settlement error = %v, want ErrNoSettlement", err)
	}
	noRetain := impl.NewRematchRequestArbiter(impl.ArbiterConfig{SubstituteSeats: 1, MinConfirmPerTeam: 1})
	if err := noRetain.LoadSettlement(sampleSettlement()); err != nil {
		t.Fatalf("LoadSettlement failed: %v", err)
	}
	if _, err := noRetain.Request(impl.RematchRequest{RequestID: "rq1", Frame: 120, TeamID: "blue"}); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("bad config request error = %v, want ErrInvalidConfig", err)
	}
	mustLoadSettlement(t, r)
	if _, err := r.Request(impl.RematchRequest{RequestID: "", Frame: 120, TeamID: "blue"}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank request error = %v, want ErrInvalidRequest", err)
	}
	if _, err := r.Request(impl.RematchRequest{RequestID: "rq1", Frame: -1, TeamID: "blue"}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("negative frame error = %v, want ErrInvalidRequest", err)
	}
	if _, err := r.Request(impl.RematchRequest{RequestID: "rq1", Frame: 120, TeamID: "green"}); !errors.Is(err, impl.ErrTeamNotFound) {
		t.Fatalf("unknown team error = %v, want ErrTeamNotFound", err)
	}
	mustRequest(t, r)
	if _, err := r.Request(impl.RematchRequest{RequestID: "rq1", Frame: 120, TeamID: "red"}); !errors.Is(err, impl.ErrRequestExists) {
		t.Fatalf("duplicate request error = %v, want ErrRequestExists", err)
	}
	if stats := r.Stats(); stats.Requests != 1 {
		t.Fatalf("request count = %d, want 1", stats.Requests)
	}
}

func TestRequestInheritsRosters(t *testing.T) {
	r := newArbiter()
	mustLoadSettlement(t, r)
	state := mustRequest(t, r)
	if state.Phase != impl.PhaseRequested {
		t.Fatalf("phase = %v, want PhaseRequested", state.Phase)
	}
	if state.ExpireFrame != 130 {
		t.Fatalf("expire frame = %d, want 130", state.ExpireFrame)
	}
	if len(state.Teams) != 2 {
		t.Fatalf("teams = %d, want 2", len(state.Teams))
	}
	blue, ok := teamOf(state, "blue")
	if !ok || len(blue.Members) != 2 || blue.Confirmed != 0 || blue.MinConfirm != 1 {
		t.Fatalf("blue team = %+v/%v, want two members waiting for confirmation", blue, ok)
	}
	if blue.Members[0] != "p1" || blue.Members[1] != "p2" {
		t.Fatalf("blue members = %v, want [p1 p2]", blue.Members)
	}
}

func TestConfirmCountsTeamProgress(t *testing.T) {
	r := newArbiter()
	mustLoadSettlement(t, r)
	mustRequest(t, r)
	state, err := r.Confirm("rq1", "p1")
	if err != nil {
		t.Fatalf("Confirm failed: %v", err)
	}
	blue, _ := teamOf(state, "blue")
	red, _ := teamOf(state, "red")
	if blue.Confirmed != 1 || red.Confirmed != 0 {
		t.Fatalf("confirmed = %d/%d, want one for blue and zero for red", blue.Confirmed, red.Confirmed)
	}
	if state.Phase != impl.PhaseRequested {
		t.Fatalf("phase = %v, want PhaseRequested", state.Phase)
	}
	if stats := r.Stats(); stats.Confirmed != 0 {
		t.Fatalf("confirmed requests = %d, want 0", stats.Confirmed)
	}
}

func TestConfirmDuplicateCountsOnce(t *testing.T) {
	r := newArbiter()
	mustLoadSettlement(t, r)
	mustRequest(t, r)
	if _, err := r.Confirm("rq1", "p1"); err != nil {
		t.Fatalf("first confirm failed: %v", err)
	}
	state, err := r.Confirm("rq1", "p1")
	if err != nil {
		t.Fatalf("second confirm failed: %v", err)
	}
	blue, _ := teamOf(state, "blue")
	if blue.Confirmed != 1 {
		t.Fatalf("duplicate confirmation counted %d times, want 1", blue.Confirmed)
	}
}

func TestConfirmRejectsOutsider(t *testing.T) {
	r := newArbiter()
	mustLoadSettlement(t, r)
	mustRequest(t, r)
	if _, err := r.Confirm("rq1", "ghost"); !errors.Is(err, impl.ErrNotRosterMember) {
		t.Fatalf("outsider confirm error = %v, want ErrNotRosterMember", err)
	}
	if _, err := r.Confirm("rq-missing", "p1"); !errors.Is(err, impl.ErrRequestNotFound) {
		t.Fatalf("unknown request error = %v, want ErrRequestNotFound", err)
	}
}

func TestConfirmReachesConfirmedPhase(t *testing.T) {
	r := newArbiter()
	mustLoadSettlement(t, r)
	mustRequest(t, r)
	if _, err := r.Confirm("rq1", "p1"); err != nil {
		t.Fatalf("blue confirm failed: %v", err)
	}
	state, err := r.Confirm("rq1", "p3")
	if err != nil {
		t.Fatalf("red confirm failed: %v", err)
	}
	if state.Phase != impl.PhaseConfirmed {
		t.Fatalf("phase = %v, want PhaseConfirmed", state.Phase)
	}
	again, err := r.Confirm("rq1", "p2")
	if err != nil {
		t.Fatalf("post-confirmation confirm failed: %v", err)
	}
	blue, _ := teamOf(again, "blue")
	if blue.Confirmed != 2 {
		t.Fatalf("blue confirmed = %d, want 2", blue.Confirmed)
	}
	if stats := r.Stats(); stats.Confirmed != 1 {
		t.Fatalf("confirmed requests = %d, want 1", stats.Confirmed)
	}
}

func TestStartRequiresConfirmed(t *testing.T) {
	r := newArbiter()
	mustLoadSettlement(t, r)
	mustRequest(t, r)
	if _, err := r.Start("rq1"); !errors.Is(err, impl.ErrNotConfirmed) {
		t.Fatalf("early start error = %v, want ErrNotConfirmed", err)
	}
}

func TestStartBuildsInheritedPlan(t *testing.T) {
	r := newArbiter()
	mustLoadSettlement(t, r)
	mustRequest(t, r)
	if _, err := r.Confirm("rq1", "p1"); err != nil {
		t.Fatalf("blue confirm failed: %v", err)
	}
	if _, err := r.Confirm("rq1", "p3"); err != nil {
		t.Fatalf("red confirm failed: %v", err)
	}
	plan, err := r.Start("rq1")
	if err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	if len(plan.Groups) != 2 {
		t.Fatalf("plan groups = %d, want 2", len(plan.Groups))
	}
	blue := plan.Groups[0]
	if blue.TeamID != "blue" || len(blue.Seats) != 2 {
		t.Fatalf("blue group = %+v, want two inherited seats", blue)
	}
	seat, ok := seatOf(blue, "p2")
	if !ok || seat.Position != 1 || seat.Substitute {
		t.Fatalf("blue seat p2 = %+v/%v, want position 1 inherited", seat, ok)
	}
	red := plan.Groups[1]
	redSeat, ok := seatOf(red, "p3")
	if !ok || redSeat.Position != 0 {
		t.Fatalf("red seat p3 = %+v/%v, want position 0", redSeat, ok)
	}
	state, ok := r.Lookup("rq1")
	if !ok || state.Phase != impl.PhaseStarted {
		t.Fatalf("state after start = %+v/%v, want PhaseStarted", state, ok)
	}
	if stats := r.Stats(); stats.Started != 1 {
		t.Fatalf("started count = %d, want 1", stats.Started)
	}
}

func TestStartTwiceRejected(t *testing.T) {
	r := newArbiter()
	mustLoadSettlement(t, r)
	mustRequest(t, r)
	if _, err := r.Confirm("rq1", "p1"); err != nil {
		t.Fatalf("blue confirm failed: %v", err)
	}
	if _, err := r.Confirm("rq1", "p3"); err != nil {
		t.Fatalf("red confirm failed: %v", err)
	}
	if _, err := r.Start("rq1"); err != nil {
		t.Fatalf("first start failed: %v", err)
	}
	if _, err := r.Start("rq1"); !errors.Is(err, impl.ErrAlreadyStarted) {
		t.Fatalf("second start error = %v, want ErrAlreadyStarted", err)
	}
}

func TestRetentionExpiryVoidsRequest(t *testing.T) {
	r := newArbiter()
	mustLoadSettlement(t, r)
	mustRequest(t, r)
	if changed := r.AdvanceFrame(129); len(changed) != 0 {
		t.Fatalf("frame 129 changed %d requests, want none", len(changed))
	}
	changed := r.AdvanceFrame(130)
	if len(changed) != 1 || changed[0].Phase != impl.PhaseVoided {
		t.Fatalf("frame 130 changes = %+v, want one voided request", changed)
	}
	if stats := r.Stats(); stats.Voided != 1 {
		t.Fatalf("voided count = %d, want 1", stats.Voided)
	}
	if _, err := r.Start("rq1"); !errors.Is(err, impl.ErrRequestVoided) {
		t.Fatalf("start after void error = %v, want ErrRequestVoided", err)
	}
	state, ok := r.Lookup("rq1")
	if !ok || state.Phase != impl.PhaseVoided {
		t.Fatalf("state after void = %+v/%v, want PhaseVoided", state, ok)
	}
}

func TestAdvanceBeforeExpiryKeepsPending(t *testing.T) {
	r := newArbiter()
	mustLoadSettlement(t, r)
	mustRequest(t, r)
	if changed := r.AdvanceFrame(125); len(changed) != 0 {
		t.Fatalf("early advance changed %d requests, want none", len(changed))
	}
	if _, err := r.Confirm("rq1", "p1"); err != nil {
		t.Fatalf("blue confirm failed: %v", err)
	}
	state, err := r.Confirm("rq1", "p3")
	if err != nil {
		t.Fatalf("red confirm failed: %v", err)
	}
	if state.Phase != impl.PhaseConfirmed {
		t.Fatalf("phase = %v, want PhaseConfirmed", state.Phase)
	}
}

func TestSubstituteSeatsBounded(t *testing.T) {
	r := impl.NewRematchRequestArbiter(impl.ArbiterConfig{RetainFrames: 10, SubstituteSeats: 1, MinConfirmPerTeam: 1})
	mustLoadSettlement(t, r)
	mustRequest(t, r)
	if err := r.JoinSubstitute("rq1", "blue", "s1"); err != nil {
		t.Fatalf("first substitute failed: %v", err)
	}
	if err := r.JoinSubstitute("rq1", "blue", "s1"); err != nil {
		t.Fatalf("duplicate substitute failed: %v", err)
	}
	if err := r.JoinSubstitute("rq1", "blue", "s2"); !errors.Is(err, impl.ErrSubstituteFull) {
		t.Fatalf("full substitute error = %v, want ErrSubstituteFull", err)
	}
	if err := r.JoinSubstitute("rq1", "green", "s3"); !errors.Is(err, impl.ErrTeamNotFound) {
		t.Fatalf("unknown team error = %v, want ErrTeamNotFound", err)
	}
	if err := r.JoinSubstitute("rq1", "blue", " "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank substitute error = %v, want ErrInvalidRequest", err)
	}
	if stats := r.Stats(); stats.Substitutes != 1 {
		t.Fatalf("substitute count = %d, want 1", stats.Substitutes)
	}
	state, _ := r.Lookup("rq1")
	blue, _ := teamOf(state, "blue")
	if len(blue.Substitutes) != 1 || blue.Substitutes[0] != "s1" {
		t.Fatalf("blue substitutes = %v, want [s1]", blue.Substitutes)
	}
}

func TestLeaveRemovesRosterMember(t *testing.T) {
	r := newArbiter()
	mustLoadSettlement(t, r)
	mustRequest(t, r)
	if err := r.Leave("rq1", "p2"); err != nil {
		t.Fatalf("Leave failed: %v", err)
	}
	state, _ := r.Lookup("rq1")
	blue, _ := teamOf(state, "blue")
	if len(blue.Members) != 1 || blue.Members[0] != "p1" {
		t.Fatalf("blue members after leave = %v, want [p1]", blue.Members)
	}
	if err := r.Leave("rq1", "p2"); !errors.Is(err, impl.ErrNotRosterMember) {
		t.Fatalf("second leave error = %v, want ErrNotRosterMember", err)
	}
	if err := r.Leave("rq1", "ghost"); !errors.Is(err, impl.ErrNotRosterMember) {
		t.Fatalf("outsider leave error = %v, want ErrNotRosterMember", err)
	}
}

func TestSnapshotRestorePreservesRequest(t *testing.T) {
	r := newArbiter()
	mustLoadSettlement(t, r)
	mustRequest(t, r)
	if _, err := r.Confirm("rq1", "p1"); err != nil {
		t.Fatalf("blue confirm failed: %v", err)
	}
	if err := r.JoinSubstitute("rq1", "blue", "s1"); err != nil {
		t.Fatalf("substitute failed: %v", err)
	}
	data, err := r.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newArbiter()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Stats() != r.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), r.Stats())
	}
	state, ok := restored.Lookup("rq1")
	if !ok || state.Phase != impl.PhaseRequested || state.ExpireFrame != 130 {
		t.Fatalf("restored state = %+v/%v, want pending request expiring at 130", state, ok)
	}
	blue, _ := teamOf(state, "blue")
	if blue.Confirmed != 1 || len(blue.Substitutes) != 1 {
		t.Fatalf("restored blue team = %+v, want one confirmation and one substitute", blue)
	}
	if _, err := restored.Confirm("rq1", "p3"); err != nil {
		t.Fatalf("red confirm after restore failed: %v", err)
	}
	plan, err := restored.Start("rq1")
	if err != nil {
		t.Fatalf("start after restore failed: %v", err)
	}
	if len(plan.Groups) != 2 {
		t.Fatalf("plan groups = %d, want 2", len(plan.Groups))
	}
	seat, ok := seatOf(plan.Groups[0], "s1")
	if !ok || !seat.Substitute || seat.Position != -1 {
		t.Fatalf("substitute seat = %+v/%v, want flagged substitute at position -1", seat, ok)
	}
	if stats := restored.Stats(); stats.Started != 1 {
		t.Fatalf("started count = %d, want 1", stats.Started)
	}
}
