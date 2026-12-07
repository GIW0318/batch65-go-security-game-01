package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch65-go-game-other-01"
)

func newMentorRegistry(cfg impl.MentorConfig) *impl.MentorContractRegistry {
	return impl.NewMentorContractRegistry(cfg)
}

func mustRank(t *testing.T, r *impl.MentorContractRegistry, playerID string, rank int) {
	t.Helper()
	if err := r.SetRank(playerID, rank); err != nil {
		t.Fatalf("SetRank(%q, %d) failed: %v", playerID, rank, err)
	}
}

func mustApply(t *testing.T, r *impl.MentorContractRegistry, req impl.ContractRequest) impl.Contract {
	t.Helper()
	c, err := r.Apply(req)
	if err != nil {
		t.Fatalf("Apply(%+v) failed: %v", req, err)
	}
	return c
}

func TestConfigAndRanks(t *testing.T) {
	cfg := impl.MentorConfig{MinRankGap: 10, MentorQuota: 2, CooldownFrames: 30}
	r := newMentorRegistry(cfg)
	if got := r.Config(); got != cfg {
		t.Fatalf("Config = %+v, want %+v", got, cfg)
	}
	if err := r.SetRank("", 10); !errors.Is(err, impl.ErrInvalidPlayer) {
		t.Fatalf("blank player error = %v, want ErrInvalidPlayer", err)
	}
	if err := r.SetRank("m", -1); !errors.Is(err, impl.ErrInvalidRank) {
		t.Fatalf("negative rank error = %v, want ErrInvalidRank", err)
	}
	if _, ok := r.Rank("m"); ok {
		t.Fatal("Rank reported a value before any rank was set")
	}
	mustRank(t, r, "m", 100)
	if got, ok := r.Rank("m"); !ok || got != 100 {
		t.Fatalf("Rank(m) = %d/%v, want 100/true", got, ok)
	}
	if _, err := r.Apply(impl.ContractRequest{RequestID: "r0", MentorID: "m", ApprenticeID: "a", Frame: 1}); !errors.Is(err, impl.ErrRankUnknown) {
		t.Fatalf("unknown apprentice rank error = %v, want ErrRankUnknown", err)
	}
}

func TestApplyCreatesContract(t *testing.T) {
	r := newMentorRegistry(impl.MentorConfig{MinRankGap: 10, MentorQuota: 2, CooldownFrames: 30})
	mustRank(t, r, "m", 100)
	mustRank(t, r, "a", 80)
	c := mustApply(t, r, impl.ContractRequest{RequestID: "r1", MentorID: "m", ApprenticeID: "a", Frame: 10})
	if c.ContractID != "c-1" || c.RequestID != "r1" {
		t.Fatalf("contract = %+v, want id c-1 for request r1", c)
	}
	if c.State != impl.ContractActive || c.StartedFrame != 10 || c.EndedFrame != 0 {
		t.Fatalf("contract = %+v, want an active contract started at 10", c)
	}
	active, ok := r.ActiveContractOf("a")
	if !ok || active.ContractID != c.ContractID {
		t.Fatalf("ActiveContractOf(a) = %+v/%v, want %q", active, ok, c.ContractID)
	}
	apprentices := r.ApprenticesOf("m")
	if len(apprentices) != 1 || apprentices[0] != "a" {
		t.Fatalf("ApprenticesOf(m) = %v, want [a]", apprentices)
	}
	stats := r.Stats()
	if stats.Contracts != 1 || stats.Active != 1 {
		t.Fatalf("stats = %+v, want one active contract", stats)
	}
	if _, err := r.Apply(impl.ContractRequest{RequestID: "r2", MentorID: "m", ApprenticeID: "m", Frame: 11}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("self contract error = %v, want ErrInvalidRequest", err)
	}
	if _, err := r.Apply(impl.ContractRequest{RequestID: " ", MentorID: "m", ApprenticeID: "a", Frame: 12}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank request error = %v, want ErrInvalidRequest", err)
	}
}

func TestRankGapRejected(t *testing.T) {
	r := newMentorRegistry(impl.MentorConfig{MinRankGap: 10, MentorQuota: 2, CooldownFrames: 30})
	mustRank(t, r, "m", 100)
	mustRank(t, r, "low", 95)
	mustRank(t, r, "edge", 90)
	if _, err := r.Apply(impl.ContractRequest{RequestID: "r1", MentorID: "m", ApprenticeID: "low", Frame: 10}); !errors.Is(err, impl.ErrRankGap) {
		t.Fatalf("small gap error = %v, want ErrRankGap", err)
	}
	c := mustApply(t, r, impl.ContractRequest{RequestID: "r2", MentorID: "m", ApprenticeID: "edge", Frame: 11})
	if c.ApprenticeID != "edge" {
		t.Fatalf("contract apprentice = %q, want edge", c.ApprenticeID)
	}
	if stats := r.Stats(); stats.Contracts != 1 || stats.Active != 1 {
		t.Fatalf("stats = %+v, want exactly one active contract", stats)
	}
}

func TestMentorQuotaRejected(t *testing.T) {
	r := newMentorRegistry(impl.MentorConfig{MinRankGap: 10, MentorQuota: 1, CooldownFrames: 30})
	mustRank(t, r, "m", 100)
	mustRank(t, r, "a1", 80)
	mustRank(t, r, "a2", 70)
	mustApply(t, r, impl.ContractRequest{RequestID: "r1", MentorID: "m", ApprenticeID: "a1", Frame: 10})
	if _, err := r.Apply(impl.ContractRequest{RequestID: "r2", MentorID: "m", ApprenticeID: "a2", Frame: 11}); !errors.Is(err, impl.ErrMentorQuota) {
		t.Fatalf("full quota error = %v, want ErrMentorQuota", err)
	}
	if _, ok := r.ActiveContractOf("a2"); ok {
		t.Fatal("a rejected request still created a contract")
	}
	if stats := r.Stats(); stats.Active != 1 {
		t.Fatalf("active contracts = %d, want 1", stats.Active)
	}
}

func TestApprenticeSingleMentor(t *testing.T) {
	r := newMentorRegistry(impl.MentorConfig{MinRankGap: 10, MentorQuota: 2, CooldownFrames: 30})
	mustRank(t, r, "m1", 100)
	mustRank(t, r, "m2", 120)
	mustRank(t, r, "a", 70)
	mustApply(t, r, impl.ContractRequest{RequestID: "r1", MentorID: "m1", ApprenticeID: "a", Frame: 10})
	if _, err := r.Apply(impl.ContractRequest{RequestID: "r2", MentorID: "m2", ApprenticeID: "a", Frame: 11}); !errors.Is(err, impl.ErrApprenticeBusy) {
		t.Fatalf("second mentor error = %v, want ErrApprenticeBusy", err)
	}
	if stats := r.Stats(); stats.Contracts != 1 {
		t.Fatalf("contracts = %d, want 1", stats.Contracts)
	}
}

func TestRequestIDIdempotent(t *testing.T) {
	r := newMentorRegistry(impl.MentorConfig{MinRankGap: 10, MentorQuota: 2, CooldownFrames: 30})
	mustRank(t, r, "m", 100)
	mustRank(t, r, "a", 80)
	req := impl.ContractRequest{RequestID: "r1", MentorID: "m", ApprenticeID: "a", Frame: 10}
	first := mustApply(t, r, req)
	second := mustApply(t, r, req)
	if second.ContractID != first.ContractID {
		t.Fatalf("second apply returned %q, want %q", second.ContractID, first.ContractID)
	}
	if stats := r.Stats(); stats.Contracts != 1 || stats.Active != 1 {
		t.Fatalf("stats after repeated request = %+v, want one active contract", stats)
	}
	if got := r.ApprenticesOf("m"); len(got) != 1 {
		t.Fatalf("apprentices = %v, want exactly one", got)
	}
}

func TestRequestReuseMismatch(t *testing.T) {
	r := newMentorRegistry(impl.MentorConfig{MinRankGap: 10, MentorQuota: 2, CooldownFrames: 30})
	mustRank(t, r, "m", 100)
	mustRank(t, r, "a1", 80)
	mustRank(t, r, "a2", 70)
	mustApply(t, r, impl.ContractRequest{RequestID: "r1", MentorID: "m", ApprenticeID: "a1", Frame: 10})
	if _, err := r.Apply(impl.ContractRequest{RequestID: "r1", MentorID: "m", ApprenticeID: "a2", Frame: 11}); !errors.Is(err, impl.ErrRequestReused) {
		t.Fatalf("reused request error = %v, want ErrRequestReused", err)
	}
	if _, ok := r.ActiveContractOf("a2"); ok {
		t.Fatal("a reused request created a second contract")
	}
	if stats := r.Stats(); stats.Contracts != 1 {
		t.Fatalf("contracts = %d, want 1", stats.Contracts)
	}
}

func TestDissolveFreesQuota(t *testing.T) {
	r := newMentorRegistry(impl.MentorConfig{MinRankGap: 10, MentorQuota: 1, CooldownFrames: 30})
	mustRank(t, r, "m", 100)
	mustRank(t, r, "a1", 80)
	mustRank(t, r, "a2", 70)
	c := mustApply(t, r, impl.ContractRequest{RequestID: "r1", MentorID: "m", ApprenticeID: "a1", Frame: 10})
	d, err := r.Dissolve(c.ContractID, "m", 20)
	if err != nil {
		t.Fatalf("Dissolve failed: %v", err)
	}
	if d.State != impl.ContractDissolved || d.EndedFrame != 20 {
		t.Fatalf("dissolved contract = %+v, want dissolved at frame 20", d)
	}
	mustApply(t, r, impl.ContractRequest{RequestID: "r2", MentorID: "m", ApprenticeID: "a2", Frame: 21})
	if _, err := r.Dissolve(c.ContractID, "m", 25); !errors.Is(err, impl.ErrContractFinished) {
		t.Fatalf("second dissolve error = %v, want ErrContractFinished", err)
	}
	stats := r.Stats()
	if stats.Dissolved != 1 || stats.Active != 1 || stats.Contracts != 2 {
		t.Fatalf("stats = %+v, want one dissolved and one active contract", stats)
	}
}

func TestDissolveRequiresParty(t *testing.T) {
	r := newMentorRegistry(impl.MentorConfig{MinRankGap: 10, MentorQuota: 2, CooldownFrames: 30})
	mustRank(t, r, "m", 100)
	mustRank(t, r, "a", 80)
	mustRank(t, r, "stranger", 60)
	c := mustApply(t, r, impl.ContractRequest{RequestID: "r1", MentorID: "m", ApprenticeID: "a", Frame: 10})
	if _, err := r.Dissolve(c.ContractID, "stranger", 20); !errors.Is(err, impl.ErrNotParty) {
		t.Fatalf("third party dissolve error = %v, want ErrNotParty", err)
	}
	if got, ok := r.Contract(c.ContractID); !ok || got.State != impl.ContractActive {
		t.Fatalf("contract after rejected dissolve = %+v/%v, want active", got, ok)
	}
	if _, err := r.Dissolve("c-404", "m", 20); !errors.Is(err, impl.ErrContractNotFound) {
		t.Fatalf("unknown contract error = %v, want ErrContractNotFound", err)
	}
}

func TestCooldownBlocksSamePair(t *testing.T) {
	r := newMentorRegistry(impl.MentorConfig{MinRankGap: 10, MentorQuota: 2, CooldownFrames: 30})
	mustRank(t, r, "m", 100)
	mustRank(t, r, "a", 80)
	c := mustApply(t, r, impl.ContractRequest{RequestID: "r1", MentorID: "m", ApprenticeID: "a", Frame: 100})
	if _, err := r.Dissolve(c.ContractID, "a", 100); err != nil {
		t.Fatalf("Dissolve failed: %v", err)
	}
	if _, err := r.Apply(impl.ContractRequest{RequestID: "r2", MentorID: "m", ApprenticeID: "a", Frame: 129}); !errors.Is(err, impl.ErrCooldown) {
		t.Fatalf("early re-contract error = %v, want ErrCooldown", err)
	}
	again := mustApply(t, r, impl.ContractRequest{RequestID: "r3", MentorID: "m", ApprenticeID: "a", Frame: 130})
	if again.ContractID != "c-2" || again.State != impl.ContractActive {
		t.Fatalf("re-contract = %+v, want c-2 active", again)
	}
}

func TestCompleteTrainingGraduates(t *testing.T) {
	r := newMentorRegistry(impl.MentorConfig{MinRankGap: 10, MentorQuota: 2, CooldownFrames: 30})
	mustRank(t, r, "m", 100)
	mustRank(t, r, "a", 80)
	c := mustApply(t, r, impl.ContractRequest{RequestID: "r1", MentorID: "m", ApprenticeID: "a", Frame: 10})
	g, err := r.CompleteTraining("a", 40)
	if err != nil {
		t.Fatalf("CompleteTraining failed: %v", err)
	}
	if g.ContractID != c.ContractID || g.State != impl.ContractGraduated || g.EndedFrame != 40 {
		t.Fatalf("graduated contract = %+v, want %q graduated at 40", g, c.ContractID)
	}
	if _, ok := r.ActiveContractOf("a"); ok {
		t.Fatal("a graduated apprentice still reports an active contract")
	}
	records := r.Graduations("m")
	if len(records) != 1 || records[0].ContractID != c.ContractID {
		t.Fatalf("graduation records = %+v, want one record for %q", records, c.ContractID)
	}
	if _, err := r.CompleteTraining("a", 41); !errors.Is(err, impl.ErrContractFinished) {
		t.Fatalf("second graduation error = %v, want ErrContractFinished", err)
	}
	if _, err := r.CompleteTraining("ghost", 42); !errors.Is(err, impl.ErrContractNotFound) {
		t.Fatalf("unknown apprentice error = %v, want ErrContractNotFound", err)
	}
}

func TestGraduatedContractIsFinal(t *testing.T) {
	r := newMentorRegistry(impl.MentorConfig{MinRankGap: 10, MentorQuota: 2, CooldownFrames: 30})
	mustRank(t, r, "m", 100)
	mustRank(t, r, "a", 80)
	c := mustApply(t, r, impl.ContractRequest{RequestID: "r1", MentorID: "m", ApprenticeID: "a", Frame: 10})
	if _, err := r.CompleteTraining("a", 40); err != nil {
		t.Fatalf("CompleteTraining failed: %v", err)
	}
	if _, err := r.Dissolve(c.ContractID, "m", 50); !errors.Is(err, impl.ErrContractFinished) {
		t.Fatalf("dissolve after graduation error = %v, want ErrContractFinished", err)
	}
	if got, ok := r.Contract(c.ContractID); !ok || got.State != impl.ContractGraduated {
		t.Fatalf("contract after rejected dissolve = %+v/%v, want graduated", got, ok)
	}
	stats := r.Stats()
	if stats.Graduated != 1 || stats.Dissolved != 0 {
		t.Fatalf("stats = %+v, want one graduated and zero dissolved", stats)
	}
}

func TestSnapshotRestoreContinuesIDsAndCooldown(t *testing.T) {
	cfg := impl.MentorConfig{MinRankGap: 10, MentorQuota: 3, CooldownFrames: 30}
	r := newMentorRegistry(cfg)
	for _, player := range []struct {
		id   string
		rank int
	}{{"m1", 100}, {"a1", 80}, {"m2", 120}, {"a2", 70}, {"m3", 110}, {"a3", 60}, {"a4", 65}} {
		mustRank(t, r, player.id, player.rank)
	}
	c1 := mustApply(t, r, impl.ContractRequest{RequestID: "r1", MentorID: "m1", ApprenticeID: "a1", Frame: 10})
	if _, err := r.Dissolve(c1.ContractID, "m1", 100); err != nil {
		t.Fatalf("Dissolve failed: %v", err)
	}
	c2 := mustApply(t, r, impl.ContractRequest{RequestID: "r2", MentorID: "m2", ApprenticeID: "a2", Frame: 20})
	c3 := mustApply(t, r, impl.ContractRequest{RequestID: "r3", MentorID: "m3", ApprenticeID: "a3", Frame: 30})
	if _, err := r.CompleteTraining("a3", 50); err != nil {
		t.Fatalf("CompleteTraining failed: %v", err)
	}
	data, err := r.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newMentorRegistry(cfg)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if got := restored.Config(); got != cfg {
		t.Fatalf("restored config = %+v, want %+v", got, cfg)
	}
	if got, ok := restored.Contract(c1.ContractID); !ok || got.State != impl.ContractDissolved {
		t.Fatalf("restored dissolved contract = %+v/%v", got, ok)
	}
	if got, ok := restored.Contract(c2.ContractID); !ok || got.State != impl.ContractActive {
		t.Fatalf("restored active contract = %+v/%v", got, ok)
	}
	if got, ok := restored.Contract(c3.ContractID); !ok || got.State != impl.ContractGraduated {
		t.Fatalf("restored graduated contract = %+v/%v", got, ok)
	}
	if records := restored.Graduations("m3"); len(records) != 1 {
		t.Fatalf("restored graduation records = %+v, want one", records)
	}
	if _, err := restored.Apply(impl.ContractRequest{RequestID: "r4", MentorID: "m1", ApprenticeID: "a1", Frame: 105}); !errors.Is(err, impl.ErrCooldown) {
		t.Fatalf("restored cooldown error = %v, want ErrCooldown", err)
	}
	c4 := mustApply(t, restored, impl.ContractRequest{RequestID: "r5", MentorID: "m2", ApprenticeID: "a4", Frame: 106})
	if c4.ContractID != "c-4" {
		t.Fatalf("contract id after restore = %q, want c-4", c4.ContractID)
	}
	stats := restored.Stats()
	if stats.Contracts != 4 || stats.Active != 2 || stats.Graduated != 1 || stats.Dissolved != 1 {
		t.Fatalf("stats = %+v, want 4 contracts, 2 active, 1 graduated, 1 dissolved", stats)
	}
}

func TestRestoreRejectsMalformed(t *testing.T) {
	r := newMentorRegistry(impl.MentorConfig{MinRankGap: 10, MentorQuota: 2, CooldownFrames: 30})
	mustRank(t, r, "m", 100)
	mustRank(t, r, "a", 80)
	c := mustApply(t, r, impl.ContractRequest{RequestID: "r1", MentorID: "m", ApprenticeID: "a", Frame: 10})
	before := r.Stats()
	if err := r.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := r.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if after := r.Stats(); after != before {
		t.Fatalf("stats after bad restore = %+v, want %+v", after, before)
	}
	if got, ok := r.Contract(c.ContractID); !ok || got.State != impl.ContractActive {
		t.Fatalf("contract after bad restore = %+v/%v, want active", got, ok)
	}
}

func TestConcurrentApplySameRequest(t *testing.T) {
	r := newMentorRegistry(impl.MentorConfig{MinRankGap: 10, MentorQuota: 2, CooldownFrames: 30})
	mustRank(t, r, "m", 100)
	mustRank(t, r, "a", 80)
	req := impl.ContractRequest{RequestID: "r1", MentorID: "m", ApprenticeID: "a", Frame: 10}
	const workers = 16
	var wg sync.WaitGroup
	ids := make(chan string, workers)
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c, err := r.Apply(req)
			if err != nil {
				errs <- err
				return
			}
			ids <- c.ContractID
		}()
	}
	wg.Wait()
	close(ids)
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent apply error = %v, want nil", err)
	}
	count := 0
	for id := range ids {
		count++
		if id != "c-1" {
			t.Fatalf("concurrent apply returned %q, want c-1", id)
		}
	}
	if count != workers {
		t.Fatalf("successful applies = %d, want %d", count, workers)
	}
	if stats := r.Stats(); stats.Contracts != 1 || stats.Active != 1 {
		t.Fatalf("stats = %+v, want exactly one active contract", stats)
	}
}
