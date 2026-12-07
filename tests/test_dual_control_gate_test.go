package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch65-go-safety-other-02"
)

func dualConfig() impl.DualControlConfig {
	return impl.DualControlConfig{
		RequiredApprovals: 2,
		CredentialTTL:     10,
		MaxApprovers:      6,
		MaxRounds:         4,
		RequiredGroups:    map[string][]string{"rotate-key": {"security", "operations"}},
	}
}

func submitRequest(t *testing.T, g *impl.DualControlGate) impl.ControlRequest {
	t.Helper()
	request, err := g.Submit("req-1", "rotate-key", "key-42", "digest-abc", "initiator-1")
	if err != nil {
		t.Fatalf("Submit error = %v, want nil", err)
	}
	return request
}

func approveTwice(t *testing.T, g *impl.DualControlGate) {
	t.Helper()
	if err := g.Approve("req-1", "approver-1", "security"); err != nil {
		t.Fatalf("first Approve error = %v, want nil", err)
	}
	if err := g.Approve("req-1", "approver-2", "operations"); err != nil {
		t.Fatalf("second Approve error = %v, want nil", err)
	}
}

func issueCredential(t *testing.T, g *impl.DualControlGate) impl.ExecutionCredential {
	t.Helper()
	credential, err := g.Issue("req-1")
	if err != nil {
		t.Fatalf("Issue error = %v, want nil", err)
	}
	return credential
}

func TestSubmitStoresRequestAndRejectsDuplicates(t *testing.T) {
	g := impl.NewDualControlGate(dualConfig())
	request := submitRequest(t, g)
	if request.State != "pending" || request.Approvals != 0 || request.Round != 0 {
		t.Fatalf("request = %+v, want pending with no approvals", request)
	}
	if request.Target != "key-42" || request.ParamsDigest != "digest-abc" || request.Initiator != "initiator-1" {
		t.Fatalf("request = %+v, want the submitted target, digest and initiator", request)
	}
	if _, err := g.Submit("req-1", "rotate-key", "key-42", "digest-abc", "initiator-1"); !errors.Is(err, impl.ErrRequestExists) {
		t.Fatalf("duplicate Submit error = %v, want ErrRequestExists", err)
	}
	if _, err := g.Submit("req-2", "delete-key", "key-42", "digest-abc", "initiator-1"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("unknown action error = %v, want ErrInvalidRequest", err)
	}
}

func TestSubmitRejectsEmptyFields(t *testing.T) {
	g := impl.NewDualControlGate(dualConfig())
	cases := [][5]string{
		{"", "rotate-key", "key-42", "digest-abc", "initiator-1"},
		{"req-1", "", "key-42", "digest-abc", "initiator-1"},
		{"req-1", "rotate-key", "", "digest-abc", "initiator-1"},
		{"req-1", "rotate-key", "key-42", "", "initiator-1"},
		{"req-1", "rotate-key", "key-42", "digest-abc", ""},
	}
	for _, item := range cases {
		if _, err := g.Submit(item[0], item[1], item[2], item[3], item[4]); !errors.Is(err, impl.ErrInvalidRequest) {
			t.Fatalf("Submit(%q, %q) error = %v, want ErrInvalidRequest", item[0], item[1], err)
		}
	}
}

func TestSelfApprovalIsRejected(t *testing.T) {
	g := impl.NewDualControlGate(dualConfig())
	submitRequest(t, g)
	if err := g.Approve("req-1", "initiator-1", "security"); !errors.Is(err, impl.ErrSelfApproval) {
		t.Fatalf("self approval error = %v, want ErrSelfApproval", err)
	}
	request, ok := g.Request("req-1")
	if !ok || request.Approvals != 0 || request.State != "pending" {
		t.Fatalf("request after self approval = %+v/%v, want pending with no approval", request, ok)
	}
	if err := g.Approve("req-1", "approver-1", "security"); err != nil {
		t.Fatalf("Approve error = %v, want nil", err)
	}
	if request, _ := g.Request("req-1"); request.Approvals != 1 {
		t.Fatalf("approvals = %d, want 1", request.Approvals)
	}
}

func TestApproveRequiresDutyGroup(t *testing.T) {
	g := impl.NewDualControlGate(dualConfig())
	submitRequest(t, g)
	if err := g.Approve("req-1", "approver-1", "finance"); !errors.Is(err, impl.ErrDutyGroup) {
		t.Fatalf("wrong duty group error = %v, want ErrDutyGroup", err)
	}
	if request, _ := g.Request("req-1"); request.Approvals != 0 {
		t.Fatalf("approvals after wrong group = %d, want 0", request.Approvals)
	}
	if err := g.Approve("req-1", "approver-1", "operations"); err != nil {
		t.Fatalf("Approve with accepted group error = %v, want nil", err)
	}
}

func TestApproveCountsDistinctApprovers(t *testing.T) {
	g := impl.NewDualControlGate(dualConfig())
	submitRequest(t, g)
	if err := g.Approve("req-1", "approver-1", "security"); err != nil {
		t.Fatalf("first Approve error = %v, want nil", err)
	}
	if err := g.Approve("req-1", "approver-1", "operations"); !errors.Is(err, impl.ErrDuplicateApproval) {
		t.Fatalf("duplicate approver error = %v, want ErrDuplicateApproval", err)
	}
	if request, _ := g.Request("req-1"); request.Approvals != 1 {
		t.Fatalf("approvals after duplicate = %d, want 1", request.Approvals)
	}
	if err := g.Approve("req-1", "approver-2", "operations"); err != nil {
		t.Fatalf("second approver error = %v, want nil", err)
	}
	request, _ := g.Request("req-1")
	if request.Approvals != 2 || request.State != "approved" {
		t.Fatalf("request = %+v, want two approvals and the approved state", request)
	}
}

func TestIssueRequiresEnoughApprovals(t *testing.T) {
	g := impl.NewDualControlGate(dualConfig())
	submitRequest(t, g)
	if _, err := g.Issue("req-1"); !errors.Is(err, impl.ErrNotEnoughApprovals) {
		t.Fatalf("early Issue error = %v, want ErrNotEnoughApprovals", err)
	}
	approveTwice(t, g)
	credential := issueCredential(t, g)
	if credential.CredentialID == "" || credential.RequestID != "req-1" || credential.ParamsDigest != "digest-abc" {
		t.Fatalf("credential = %+v, want a bound credential for req-1", credential)
	}
	if credential.IssuedTick != 0 || credential.ExpiresTick != 10 || credential.Used || credential.Voided {
		t.Fatalf("credential = %+v, want issued at tick 0 and expiring at tick 10", credential)
	}
}

func TestIssueReturnsSingleCredential(t *testing.T) {
	g := impl.NewDualControlGate(dualConfig())
	submitRequest(t, g)
	approveTwice(t, g)
	first := issueCredential(t, g)
	second := issueCredential(t, g)
	if first.CredentialID != second.CredentialID {
		t.Fatalf("second credential = %+v, want the first credential %+v", second, first)
	}
	if stats := g.Stats(); stats.Credentials != 1 {
		t.Fatalf("stats = %+v, want one credential", stats)
	}
}

func TestExecuteChecksParamsDigest(t *testing.T) {
	g := impl.NewDualControlGate(dualConfig())
	submitRequest(t, g)
	approveTwice(t, g)
	credential := issueCredential(t, g)
	if err := g.Execute(credential.CredentialID, "digest-other"); !errors.Is(err, impl.ErrParamsMismatch) {
		t.Fatalf("mismatched execute error = %v, want ErrParamsMismatch", err)
	}
}

func TestExecuteIsSuccessfulAndIdempotent(t *testing.T) {
	g := impl.NewDualControlGate(dualConfig())
	submitRequest(t, g)
	approveTwice(t, g)
	credential := issueCredential(t, g)
	if err := g.Execute(credential.CredentialID, "digest-abc"); err != nil {
		t.Fatalf("Execute error = %v, want nil", err)
	}
	request, ok := g.Request("req-1")
	if !ok || request.State != "executed" {
		t.Fatalf("request = %+v/%v, want executed", request, ok)
	}
	stored, ok := g.Credential(credential.CredentialID)
	if !ok || !stored.Used {
		t.Fatalf("credential = %+v/%v, want used", stored, ok)
	}
	if err := g.Execute(credential.CredentialID, "digest-abc"); err != nil {
		t.Fatalf("repeated Execute error = %v, want nil", err)
	}
	if stats := g.Stats(); stats.Executed != 1 {
		t.Fatalf("stats = %+v, want one execution", stats)
	}
}

func TestExecuteAfterExpiryRejected(t *testing.T) {
	g := impl.NewDualControlGate(dualConfig())
	submitRequest(t, g)
	approveTwice(t, g)
	credential := issueCredential(t, g)
	if tick := g.Advance(10); tick != 10 {
		t.Fatalf("Advance = %d, want 10", tick)
	}
	if err := g.Execute(credential.CredentialID, "digest-abc"); !errors.Is(err, impl.ErrCredentialExpired) {
		t.Fatalf("expired execute error = %v, want ErrCredentialExpired", err)
	}
	if stats := g.Stats(); stats.Executed != 0 {
		t.Fatalf("stats = %+v, want no execution", stats)
	}
}

func TestWithdrawVoidsCredential(t *testing.T) {
	g := impl.NewDualControlGate(dualConfig())
	submitRequest(t, g)
	approveTwice(t, g)
	first := issueCredential(t, g)
	if err := g.Withdraw("req-1", "approver-2"); err != nil {
		t.Fatalf("Withdraw error = %v, want nil", err)
	}
	stored, ok := g.Credential(first.CredentialID)
	if !ok || !stored.Voided {
		t.Fatalf("credential = %+v/%v, want voided", stored, ok)
	}
	if err := g.Execute(first.CredentialID, "digest-abc"); !errors.Is(err, impl.ErrCredentialVoided) {
		t.Fatalf("voided execute error = %v, want ErrCredentialVoided", err)
	}
	request, _ := g.Request("req-1")
	if request.State != "pending" || request.Approvals != 1 {
		t.Fatalf("request = %+v, want pending with one approval", request)
	}
	if err := g.Approve("req-1", "approver-2", "operations"); err != nil {
		t.Fatalf("re-approve error = %v, want nil", err)
	}
	second := issueCredential(t, g)
	if second.CredentialID == first.CredentialID {
		t.Fatalf("second credential = %+v, want a new credential", second)
	}
	if request, _ := g.Request("req-1"); request.Round != 2 {
		t.Fatalf("request round = %d, want 2", request.Round)
	}
	stats := g.Stats()
	if stats.Credentials != 2 || stats.Voided != 1 {
		t.Fatalf("stats = %+v, want two credentials and one voided", stats)
	}
}

func TestApprovalBudget(t *testing.T) {
	cfg := dualConfig()
	cfg.RequiredApprovals = 3
	cfg.MaxApprovers = 2
	g := impl.NewDualControlGate(cfg)
	submitRequest(t, g)
	if err := g.Approve("req-1", "approver-1", "security"); err != nil {
		t.Fatalf("first Approve error = %v, want nil", err)
	}
	if err := g.Approve("req-1", "approver-2", "operations"); err != nil {
		t.Fatalf("second Approve error = %v, want nil", err)
	}
	if err := g.Approve("req-1", "approver-3", "security"); !errors.Is(err, impl.ErrApprovalLimit) {
		t.Fatalf("third approver error = %v, want ErrApprovalLimit", err)
	}
	if request, _ := g.Request("req-1"); request.Approvals != 2 {
		t.Fatalf("approvals = %d, want 2", request.Approvals)
	}
}

func TestRoundBudget(t *testing.T) {
	cfg := dualConfig()
	cfg.RequiredApprovals = 1
	cfg.MaxRounds = 1
	g := impl.NewDualControlGate(cfg)
	submitRequest(t, g)
	if err := g.Approve("req-1", "approver-1", "security"); err != nil {
		t.Fatalf("Approve error = %v, want nil", err)
	}
	issueCredential(t, g)
	if request, _ := g.Request("req-1"); request.Round != 1 {
		t.Fatalf("request round = %d, want 1", request.Round)
	}
	if err := g.Withdraw("req-1", "approver-1"); err != nil {
		t.Fatalf("Withdraw error = %v, want nil", err)
	}
	if err := g.Approve("req-1", "approver-1", "security"); err != nil {
		t.Fatalf("re-approve error = %v, want nil", err)
	}
	if _, err := g.Issue("req-1"); !errors.Is(err, impl.ErrRoundBudget) {
		t.Fatalf("round over budget error = %v, want ErrRoundBudget", err)
	}
}

func TestSnapshotRestore(t *testing.T) {
	g := impl.NewDualControlGate(dualConfig())
	submitRequest(t, g)
	approveTwice(t, g)
	credential := issueCredential(t, g)
	if tick := g.Advance(3); tick != 3 {
		t.Fatalf("Advance = %d, want 3", tick)
	}
	before := g.Stats()
	data, err := g.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot error = %v, want nil", err)
	}
	restored := impl.NewDualControlGate(dualConfig())
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore error = %v, want nil", err)
	}
	if restored.Tick() != 3 {
		t.Fatalf("restored tick = %d, want 3", restored.Tick())
	}
	if restored.Stats() != before {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), before)
	}
	if err := restored.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("Restore(nil) error = %v, want ErrBadSnapshot", err)
	}
	if err := restored.Execute(credential.CredentialID, "digest-abc"); err != nil {
		t.Fatalf("Execute after restore error = %v, want nil", err)
	}
	if request, ok := restored.Request("req-1"); !ok || request.State != "executed" {
		t.Fatalf("restored request = %+v/%v, want executed", request, ok)
	}
	if stats := restored.Stats(); stats.Executed != 1 {
		t.Fatalf("restored stats = %+v, want one execution", stats)
	}
}

func TestConcurrentIssueSingleCredential(t *testing.T) {
	g := impl.NewDualControlGate(dualConfig())
	submitRequest(t, g)
	approveTwice(t, g)
	const workers = 16
	var wg sync.WaitGroup
	credentials := make(chan impl.ExecutionCredential, workers)
	failures := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			credential, err := g.Issue("req-1")
			if err != nil {
				failures <- err
				return
			}
			credentials <- credential
		}()
	}
	wg.Wait()
	close(failures)
	close(credentials)
	for err := range failures {
		t.Fatalf("concurrent Issue error = %v, want nil", err)
	}
	count := 0
	var first impl.ExecutionCredential
	for credential := range credentials {
		count++
		if count == 1 {
			first = credential
			continue
		}
		if credential.CredentialID != first.CredentialID {
			t.Fatalf("concurrent credentials diverged: %+v vs %+v", credential, first)
		}
	}
	if count != workers {
		t.Fatalf("successful issues = %d, want %d", count, workers)
	}
	if stats := g.Stats(); stats.Credentials != 1 {
		t.Fatalf("stats = %+v, want one credential", stats)
	}
	if request, _ := g.Request("req-1"); request.Round != 1 {
		t.Fatalf("request round = %d, want 1", request.Round)
	}
}
