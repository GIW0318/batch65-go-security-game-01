package task

import (
	"errors"
	"reflect"
	"sync"
	"testing"

	impl "gsb/batch65-go-safety-other-03"
)

func policyConfig() impl.PolicyConfig {
	return impl.PolicyConfig{MaxPoliciesPerTable: 8, MaxPredicateDepth: 4, MaxRolesPerPolicy: 4}
}

func orderColumns() []impl.ColumnDef {
	return []impl.ColumnDef{
		{Name: "region", Type: "string"},
		{Name: "score", Type: "int"},
	}
}

func orderRows() []impl.Row {
	return []impl.Row{
		{ID: "r1", Values: map[string]string{"region": "us", "score": "10"}},
		{ID: "r2", Values: map[string]string{"region": "eu", "score": "9"}},
		{ID: "r3", Values: map[string]string{"region": "eu", "score": "2"}},
	}
}

func newOrderEvaluator(t *testing.T, cfg impl.PolicyConfig) *impl.RowPolicyEvaluator {
	t.Helper()
	evaluator := impl.NewRowPolicyEvaluator(cfg)
	if err := evaluator.CreateTable("orders", orderColumns()); err != nil {
		t.Fatalf("CreateTable error = %v, want nil", err)
	}
	return evaluator
}

func leaf(column, op, value string) impl.Predicate {
	return impl.Predicate{Column: column, Op: op, Value: value}
}

func orderPolicy(policyID, mode string, predicate impl.Predicate) impl.RowPolicy {
	return impl.RowPolicy{PolicyID: policyID, Table: "orders", Roles: []string{"viewer"}, Modes: []string{mode}, Predicate: predicate}
}

func addAndCommit(t *testing.T, evaluator *impl.RowPolicyEvaluator, policies ...impl.RowPolicy) int {
	t.Helper()
	for _, policy := range policies {
		if err := evaluator.AddPolicy(policy); err != nil {
			t.Fatalf("AddPolicy(%q) error = %v, want nil", policy.PolicyID, err)
		}
	}
	generation, err := evaluator.Commit()
	if err != nil {
		t.Fatalf("Commit error = %v, want nil", err)
	}
	return generation
}

func TestCreateTableValidatesDefinition(t *testing.T) {
	evaluator := impl.NewRowPolicyEvaluator(policyConfig())
	if err := evaluator.CreateTable("", orderColumns()); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank table error = %v, want ErrInvalidRequest", err)
	}
	if err := evaluator.CreateTable("orders", nil); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("empty columns error = %v, want ErrInvalidRequest", err)
	}
	duplicate := []impl.ColumnDef{{Name: "region", Type: "string"}, {Name: "region", Type: "int"}}
	if err := evaluator.CreateTable("orders", duplicate); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("duplicate columns error = %v, want ErrInvalidRequest", err)
	}
	unknownType := []impl.ColumnDef{{Name: "region", Type: "float"}}
	if err := evaluator.CreateTable("orders", unknownType); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("unknown column type error = %v, want ErrInvalidRequest", err)
	}
	if err := evaluator.CreateTable("orders", orderColumns()); err != nil {
		t.Fatalf("CreateTable error = %v, want nil", err)
	}
	if err := evaluator.CreateTable("orders", orderColumns()); !errors.Is(err, impl.ErrTableExists) {
		t.Fatalf("duplicate table error = %v, want ErrTableExists", err)
	}
	if stats := evaluator.Stats(); stats.Tables != 1 {
		t.Fatalf("stats = %+v, want one table", stats)
	}
}

func TestAddPolicyValidatesIdentityAndTable(t *testing.T) {
	evaluator := newOrderEvaluator(t, policyConfig())
	blank := orderPolicy("", "permissive", leaf("region", "eq", "us"))
	if err := evaluator.AddPolicy(blank); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank policy id error = %v, want ErrInvalidRequest", err)
	}
	missing := orderPolicy("p1", "permissive", leaf("region", "eq", "us"))
	missing.Table = "absent"
	if err := evaluator.AddPolicy(missing); !errors.Is(err, impl.ErrTableNotFound) {
		t.Fatalf("unknown table error = %v, want ErrTableNotFound", err)
	}
	if err := evaluator.AddPolicy(orderPolicy("p1", "permissive", leaf("region", "eq", "us"))); err != nil {
		t.Fatalf("AddPolicy error = %v, want nil", err)
	}
	if err := evaluator.AddPolicy(orderPolicy("p1", "permissive", leaf("region", "eq", "eu"))); !errors.Is(err, impl.ErrPolicyExists) {
		t.Fatalf("duplicate policy error = %v, want ErrPolicyExists", err)
	}
	if err := evaluator.RemovePolicy("p-ghost"); !errors.Is(err, impl.ErrPolicyNotFound) {
		t.Fatalf("unknown policy removal error = %v, want ErrPolicyNotFound", err)
	}
}

func TestAddPolicyValidatesMode(t *testing.T) {
	evaluator := newOrderEvaluator(t, policyConfig())
	if err := evaluator.AddPolicy(orderPolicy("p1", "strict", leaf("region", "eq", "us"))); !errors.Is(err, impl.ErrPolicyMode) {
		t.Fatalf("unknown mode error = %v, want ErrPolicyMode", err)
	}
	blank := orderPolicy("p2", "", leaf("region", "eq", "us"))
	blank.Modes = nil
	if err := evaluator.AddPolicy(blank); !errors.Is(err, impl.ErrPolicyMode) {
		t.Fatalf("empty mode error = %v, want ErrPolicyMode", err)
	}
	if err := evaluator.AddPolicy(orderPolicy("p3", "permissive", leaf("region", "eq", "us"))); err != nil {
		t.Fatalf("valid mode error = %v, want nil", err)
	}
}

func TestAddPolicyRoleAndDepthBudgets(t *testing.T) {
	roleConfig := policyConfig()
	roleConfig.MaxRolesPerPolicy = 2
	roleEvaluator := newOrderEvaluator(t, roleConfig)
	wide := orderPolicy("p1", "permissive", leaf("region", "eq", "us"))
	wide.Roles = []string{"viewer", "auditor", "operator"}
	if err := roleEvaluator.AddPolicy(wide); !errors.Is(err, impl.ErrRoleBudget) {
		t.Fatalf("role over budget error = %v, want ErrRoleBudget", err)
	}
	depthConfig := policyConfig()
	depthConfig.MaxPredicateDepth = 1
	depthEvaluator := newOrderEvaluator(t, depthConfig)
	nested := orderPolicy("p2", "permissive", impl.Predicate{All: []impl.Predicate{
		leaf("region", "eq", "us"),
		leaf("score", "gt", "5"),
	}})
	if err := depthEvaluator.AddPolicy(nested); !errors.Is(err, impl.ErrPredicateDepth) {
		t.Fatalf("nested predicate error = %v, want ErrPredicateDepth", err)
	}
}

func TestPolicyBudgetPerTable(t *testing.T) {
	cfg := policyConfig()
	cfg.MaxPoliciesPerTable = 2
	evaluator := newOrderEvaluator(t, cfg)
	if err := evaluator.AddPolicy(orderPolicy("p1", "permissive", leaf("region", "eq", "us"))); err != nil {
		t.Fatalf("first AddPolicy error = %v, want nil", err)
	}
	if err := evaluator.AddPolicy(orderPolicy("p2", "permissive", leaf("region", "eq", "eu"))); err != nil {
		t.Fatalf("second AddPolicy error = %v, want nil", err)
	}
	if err := evaluator.AddPolicy(orderPolicy("p3", "permissive", leaf("score", "gt", "5"))); !errors.Is(err, impl.ErrPolicyBudget) {
		t.Fatalf("policy over budget error = %v, want ErrPolicyBudget", err)
	}
}

func TestEvaluateBeforeCommitRejected(t *testing.T) {
	evaluator := newOrderEvaluator(t, policyConfig())
	if err := evaluator.AddPolicy(orderPolicy("p1", "permissive", leaf("region", "eq", "us"))); err != nil {
		t.Fatalf("AddPolicy error = %v, want nil", err)
	}
	if _, err := evaluator.Evaluate("orders", []string{"viewer"}, orderRows()); !errors.Is(err, impl.ErrNotCommitted) {
		t.Fatalf("Evaluate before Commit error = %v, want ErrNotCommitted", err)
	}
	if generation, err := evaluator.Commit(); err != nil || generation != 1 {
		t.Fatalf("Commit = %d/%v, want generation 1", generation, err)
	}
	result, err := evaluator.Evaluate("orders", []string{"viewer"}, orderRows())
	if err != nil {
		t.Fatalf("Evaluate error = %v, want nil", err)
	}
	if result.Generation != 1 || result.Evaluated != 3 || result.Denied {
		t.Fatalf("result = %+v, want generation 1 over three rows", result)
	}
	if !reflect.DeepEqual(result.Visible, []string{"r1"}) {
		t.Fatalf("visible = %v, want r1", result.Visible)
	}
}

func TestPermissivePoliciesUnion(t *testing.T) {
	evaluator := newOrderEvaluator(t, policyConfig())
	addAndCommit(t, evaluator,
		orderPolicy("p1", "permissive", leaf("region", "eq", "us")),
		orderPolicy("p2", "permissive", leaf("score", "gt", "5")),
	)
	result, err := evaluator.Evaluate("orders", []string{"viewer"}, orderRows())
	if err != nil {
		t.Fatalf("Evaluate error = %v, want nil", err)
	}
	if !reflect.DeepEqual(result.Visible, []string{"r1", "r2"}) {
		t.Fatalf("visible = %v, want the union r1 and r2", result.Visible)
	}
}

func TestRestrictivePoliciesIntersect(t *testing.T) {
	evaluator := newOrderEvaluator(t, policyConfig())
	addAndCommit(t, evaluator,
		orderPolicy("p1", "permissive", leaf("score", "gt", "0")),
		orderPolicy("p2", "restrictive", leaf("region", "eq", "us")),
	)
	result, err := evaluator.Evaluate("orders", []string{"viewer"}, orderRows())
	if err != nil {
		t.Fatalf("Evaluate error = %v, want nil", err)
	}
	if !reflect.DeepEqual(result.Visible, []string{"r1"}) {
		t.Fatalf("visible = %v, want r1 after the restrictive intersection", result.Visible)
	}
}

func TestRestrictiveOnlyDeniesAll(t *testing.T) {
	evaluator := newOrderEvaluator(t, policyConfig())
	addAndCommit(t, evaluator, orderPolicy("p1", "restrictive", leaf("region", "eq", "us")))
	result, err := evaluator.Evaluate("orders", []string{"viewer"}, orderRows())
	if err != nil {
		t.Fatalf("Evaluate error = %v, want nil", err)
	}
	if !result.Denied || len(result.Visible) != 0 {
		t.Fatalf("result = %+v, want a denied query with no visible rows", result)
	}
}

func TestDefaultDenyWithoutMatchingPolicy(t *testing.T) {
	evaluator := newOrderEvaluator(t, policyConfig())
	policy := orderPolicy("p1", "permissive", leaf("region", "eq", "us"))
	policy.Roles = []string{"analyst"}
	addAndCommit(t, evaluator, policy)
	result, err := evaluator.Evaluate("orders", []string{"viewer"}, orderRows())
	if err != nil {
		t.Fatalf("Evaluate error = %v, want nil", err)
	}
	if !result.Denied || len(result.Visible) != 0 || result.Evaluated != 3 {
		t.Fatalf("result = %+v, want default deny over three rows", result)
	}
}

func TestUnknownColumnFailsQuery(t *testing.T) {
	evaluator := newOrderEvaluator(t, policyConfig())
	addAndCommit(t, evaluator, orderPolicy("p1", "permissive", leaf("missing", "eq", "x")))
	if _, err := evaluator.Evaluate("orders", []string{"viewer"}, orderRows()); !errors.Is(err, impl.ErrPredicateColumn) {
		t.Fatalf("unknown column error = %v, want ErrPredicateColumn", err)
	}
}

func TestTypeAndOperatorMismatch(t *testing.T) {
	typeEvaluator := newOrderEvaluator(t, policyConfig())
	addAndCommit(t, typeEvaluator, orderPolicy("p1", "permissive", leaf("score", "eq", "abc")))
	if _, err := typeEvaluator.Evaluate("orders", []string{"viewer"}, orderRows()); !errors.Is(err, impl.ErrPredicateType) {
		t.Fatalf("type mismatch error = %v, want ErrPredicateType", err)
	}
	opEvaluator := newOrderEvaluator(t, policyConfig())
	addAndCommit(t, opEvaluator, orderPolicy("p2", "permissive", leaf("score", "bogus", "5")))
	if _, err := opEvaluator.Evaluate("orders", []string{"viewer"}, orderRows()); !errors.Is(err, impl.ErrPredicateOp) {
		t.Fatalf("unknown operator error = %v, want ErrPredicateOp", err)
	}
}

func TestRemovePolicyOnlyAffectsNextGeneration(t *testing.T) {
	evaluator := newOrderEvaluator(t, policyConfig())
	addAndCommit(t, evaluator, orderPolicy("p1", "permissive", leaf("region", "eq", "us")))
	if err := evaluator.RemovePolicy("p1"); err != nil {
		t.Fatalf("RemovePolicy error = %v, want nil", err)
	}
	before, err := evaluator.Evaluate("orders", []string{"viewer"}, orderRows())
	if err != nil {
		t.Fatalf("Evaluate before recommit error = %v, want nil", err)
	}
	if before.Generation != 1 || !reflect.DeepEqual(before.Visible, []string{"r1"}) {
		t.Fatalf("result before recommit = %+v, want generation 1 with r1", before)
	}
	if generation, err := evaluator.Commit(); err != nil || generation != 2 {
		t.Fatalf("second Commit = %d/%v, want generation 2", generation, err)
	}
	after, err := evaluator.Evaluate("orders", []string{"viewer"}, orderRows())
	if err != nil {
		t.Fatalf("Evaluate after recommit error = %v, want nil", err)
	}
	if after.Generation != 2 || !after.Denied || len(after.Visible) != 0 {
		t.Fatalf("result after recommit = %+v, want generation 2 denied", after)
	}
}

func TestSnapshotRestoreKeepsGeneration(t *testing.T) {
	cfg := policyConfig()
	evaluator := newOrderEvaluator(t, cfg)
	addAndCommit(t, evaluator, orderPolicy("p1", "permissive", leaf("region", "eq", "us")))
	before, err := evaluator.Evaluate("orders", []string{"viewer"}, orderRows())
	if err != nil {
		t.Fatalf("Evaluate error = %v, want nil", err)
	}
	data, err := evaluator.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot error = %v, want nil", err)
	}
	restored := impl.NewRowPolicyEvaluator(cfg)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore error = %v, want nil", err)
	}
	after, err := restored.Evaluate("orders", []string{"viewer"}, orderRows())
	if err != nil {
		t.Fatalf("Evaluate after restore error = %v, want nil", err)
	}
	if after.Generation != 1 || !reflect.DeepEqual(after.Visible, before.Visible) {
		t.Fatalf("restored result = %+v, want generation 1 with %v", after, before.Visible)
	}
	if err := restored.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("Restore(nil) error = %v, want ErrBadSnapshot", err)
	}
	again, err := restored.Evaluate("orders", []string{"viewer"}, orderRows())
	if err != nil || !reflect.DeepEqual(again.Visible, before.Visible) {
		t.Fatalf("result after failed restore = %+v/%v, want %v", again, err, before.Visible)
	}
}

func TestConcurrentEvaluateUsesSingleGeneration(t *testing.T) {
	evaluator := newOrderEvaluator(t, policyConfig())
	addAndCommit(t, evaluator, orderPolicy("p1", "permissive", leaf("score", "gt", "5")))
	if err := evaluator.AddPolicy(orderPolicy("p2", "permissive", leaf("region", "eq", "us"))); err != nil {
		t.Fatalf("AddPolicy error = %v, want nil", err)
	}
	const workers = 12
	var wg sync.WaitGroup
	commitErr := make(chan error, 1)
	results := make(chan impl.EvalResult, workers)
	failures := make(chan error, workers)
	wg.Add(1)
	go func() {
		defer wg.Done()
		if _, err := evaluator.Commit(); err != nil {
			commitErr <- err
		}
	}()
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			result, err := evaluator.Evaluate("orders", []string{"viewer"}, orderRows())
			if err != nil {
				failures <- err
				return
			}
			results <- result
		}()
	}
	wg.Wait()
	close(commitErr)
	close(results)
	close(failures)
	for err := range commitErr {
		t.Fatalf("concurrent Commit error = %v, want nil", err)
	}
	for err := range failures {
		t.Fatalf("concurrent Evaluate error = %v, want nil", err)
	}
	count := 0
	for result := range results {
		count++
		switch result.Generation {
		case 1:
			if !reflect.DeepEqual(result.Visible, []string{"r2"}) {
				t.Fatalf("generation 1 visible = %v, want r2", result.Visible)
			}
		case 2:
			if !reflect.DeepEqual(result.Visible, []string{"r1", "r2"}) {
				t.Fatalf("generation 2 visible = %v, want r1 and r2", result.Visible)
			}
		default:
			t.Fatalf("result generation = %d, want 1 or 2", result.Generation)
		}
		if result.Evaluated != 3 {
			t.Fatalf("result = %+v, want three evaluated rows", result)
		}
	}
	if count != workers {
		t.Fatalf("successful evaluations = %d, want %d", count, workers)
	}
}
