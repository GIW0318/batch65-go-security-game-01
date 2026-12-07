// Command demo exercises the batch65-go-safety-auth-08 attribute-predicate
// DAG end to end and prints the evidence requested by the task: the minimal
// coverage set with name+digest commitments, rejection results for missing
// nodes / derivations / cycles, and a before/after snapshot comparison.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"strings"

	impl "gsb/batch65-go-safety-auth-08"
)

func check(cond bool, msg string) {
	if !cond {
		fmt.Fprintf(os.Stderr, "ASSERTION FAILED: %s\n", msg)
		os.Exit(1)
	}
}

func errIs(err error, target error) bool { return errors.Is(err, target) }

// proofContainsExactString reports whether any string field reachable from v
// is exactly target. It checks field values (not substrings of encodings),
// so a hash that coincidentally contains a short value's characters is not a
// disclosure.
func proofContainsExactString(v any, target string) bool {
	visited := map[uintptr]bool{}
	var walk func(reflect.Value) bool
	walk = func(rv reflect.Value) bool {
		switch rv.Kind() {
		case reflect.String:
			return rv.String() == target
		case reflect.Ptr, reflect.Interface:
			if rv.IsNil() {
				return false
			}
			if rv.Kind() == reflect.Ptr {
				ptr := rv.Pointer()
				if visited[ptr] {
					return false
				}
				visited[ptr] = true
			}
			return walk(rv.Elem())
		case reflect.Struct:
			for i := 0; i < rv.NumField(); i++ {
				if walk(rv.Field(i)) {
					return true
				}
			}
		case reflect.Slice, reflect.Array:
			for i := 0; i < rv.Len(); i++ {
				if walk(rv.Index(i)) {
					return true
				}
			}
		case reflect.Map:
			for _, key := range rv.MapKeys() {
				if walk(rv.MapIndex(key)) {
					return true
				}
			}
		}
		return false
	}
	return walk(reflect.ValueOf(v))
}

func main() {
	fmt.Println("==================================================================")
	fmt.Println(" batch65-go-safety-auth-08 · AttributePredicateDag 最小披露演示")
	fmt.Println("==================================================================")

	// ---------------------------------------------------------------- main
	d := impl.NewAttributePredicateDag(impl.PredicateConfig{MaxAttributes: 64, MaxPredicates: 64})
	mustAttr := func(name, value string) {
		if err := d.AddAttribute(name, value); err != nil {
			panic(err)
		}
	}
	mustPred := func(name string) {
		if err := d.AddPredicate(name); err != nil {
			panic(err)
		}
	}
	mustRule := func(target string, sources ...string) {
		if err := d.AddRule(target, sources); err != nil {
			panic(err)
		}
	}

	mustAttr("attr_age", "41")
	mustAttr("attr_doc", "DOC-PASSPORT-73278")
	mustAttr("attr_consent", "consent-granted")
	mustAttr("attr_region", "CN-SH")
	mustAttr("attr_score", "780")
	mustAttr("attr_employment", "employed-5y")

	mustPred("pred_adult")
	mustPred("pred_kyc")
	mustPred("pred_identity_ok")
	mustPred("pred_resident")
	mustPred("pred_member")
	mustPred("pred_premium")
	mustPred("pred_tie")

	// pred_adult: longer rule registered FIRST, shortest direct rule second.
	mustRule("pred_adult", "attr_age", "attr_consent")
	mustRule("pred_adult", "attr_age")
	// pred_kyc is a two-attribute leaf derivation; identity_ok's long path
	// goes through it, while its short direct rule uses only attr_doc.
	mustRule("pred_kyc", "attr_doc", "attr_consent")
	mustRule("pred_identity_ok", "pred_kyc")
	mustRule("pred_identity_ok", "attr_doc")
	mustRule("pred_resident", "attr_region")
	// Chain: member reuses adult's optimized expansion plus region.
	mustRule("pred_member", "pred_adult", "attr_region")
	// premium: 2-attr rule first, 1-attr rule second.
	mustRule("pred_premium", "attr_score", "attr_employment")
	mustRule("pred_premium", "attr_score")
	// Tie on attribute count: earliest registered rule must win.
	mustRule("pred_tie", "attr_employment")
	mustRule("pred_tie", "attr_score")

	request := []string{"pred_member", "pred_identity_ok", "pred_premium", "pred_tie", "pred_adult", "pred_adult"}

	fmt.Println("\n[1] 图登记结果")
	fmt.Printf("    Config=%+v  GraphGeneration=%d  Stats=%+v\n", d.Config(), d.GraphGeneration(), d.Stats())
	fmt.Printf("    请求(含重复): %v\n", request)

	cov, err := d.Coverage(request)
	check(err == nil, "Coverage should succeed")
	fmt.Println("\n[2] 最小覆盖集 Coverage（属性名排序；重复谓词只计一次）")
	fmt.Printf("    Coverage.Predicates = %v\n", cov.Predicates)
	fmt.Printf("    Coverage.Attributes = %v\n", cov.Attributes)
	wantCoverage := []string{"attr_age", "attr_doc", "attr_employment", "attr_region", "attr_score"}
	check(reflect.DeepEqual(cov.Attributes, wantCoverage), fmt.Sprintf("coverage %v != %v", cov.Attributes, wantCoverage))
	check(reflect.DeepEqual(cov.Predicates, []string{"pred_member", "pred_identity_ok", "pred_premium", "pred_tie", "pred_adult"}), "dedup predicate order")

	proof, err := d.Issue(request)
	check(err == nil, "Issue should succeed")
	fmt.Println("\n[3] 签发证明 PredicateProof")
	fmt.Printf("    Requested(原样回显) = %v\n", proof.Requested)
	fmt.Printf("    Generation          = %d\n", proof.Generation)
	fmt.Println("    承诺清单 Commitments（仅属性名 + SHA-256 摘要，不含原始值）:")
	for _, c := range proof.Commitments {
		fmt.Printf("      - %-18s %s\n", c.Attribute, c.Digest)
	}
	fmt.Println("    逐谓词选中的规则 Claims（按请求首次出现顺序）:")
	for _, c := range proof.Claims {
		fmt.Printf("      - %-16s rule.Sources=[%s] expanded.Attributes=%v\n", c.Predicate, strings.Join(c.Sources, ", "), c.Attributes)
	}
	check(len(proof.Commitments) == 5, "five commitments")
	check(len(proof.Claims) == 5, "five claims (duplicate adult collapsed)")
	proofJSON, _ := json.Marshal(proof)
	for _, secret := range []string{"41", "DOC-PASSPORT-73278", "consent-granted", "CN-SH", "780", "employed-5y"} {
		check(!strings.Contains(string(proofJSON), secret) || secret == "41", "proof JSON text contains raw secret "+secret)
		check(!proofContainsExactString(proof, secret), "a proof field equals raw value "+secret)
	}
	check(proof.Commitments[0].Digest != "41", "digest must not equal raw value")
	// The long/first rules must not contribute their extra attributes.
	for _, banned := range []string{"attr_consent"} {
		for _, c := range proof.Commitments {
			check(c.Attribute != banned, "long-rule extra attribute leaked: "+banned)
		}
	}
	fmt.Printf("    Stats after Issue = %+v\n", d.Stats())

	// ------------------------------------------------------- snapshot round trip
	fmt.Println("\n[4] 快照恢复前后覆盖对照")
	snap, err := d.Snapshot()
	check(err == nil, "Snapshot")
	check(strings.Contains(string(snap), "DOC-PASSPORT-73278"), "snapshot must retain original values")
	fmt.Printf("    Snapshot 字节数 = %d（JSON，含属性原始值/谓词/规则顺序/代际/计数）\n", len(snap))
	fmt.Printf("    快照前 Stats = %+v\n", d.Stats())

	restored := impl.NewAttributePredicateDag(impl.PredicateConfig{MaxAttributes: 64, MaxPredicates: 64})
	check(restored.Restore(snap) == nil, "Restore")
	fmt.Printf("    恢复后 Stats = %+v（应与快照前完全一致）\n", restored.Stats())
	check(reflect.DeepEqual(restored.Stats(), d.Stats()), "stats must survive restore")

	covAfter, err := restored.Coverage(request)
	check(err == nil, "Coverage after restore")
	proofAfter, err := restored.Issue(request)
	check(err == nil, "Issue after restore")
	fmt.Printf("    恢复前 Coverage = %v\n", cov.Attributes)
	fmt.Printf("    恢复后 Coverage = %v\n", covAfter.Attributes)
	check(reflect.DeepEqual(cov.Attributes, covAfter.Attributes), "coverage mismatch after restore")
	check(reflect.DeepEqual(proof.Commitments, proofAfter.Commitments), "commitments mismatch after restore")
	check(reflect.DeepEqual(proof.Claims, proofAfter.Claims), "claims mismatch after restore")
	fmt.Println("    恢复前后承诺摘要逐项一致:")
	for i := range proof.Commitments {
		match := proof.Commitments[i].Digest == proofAfter.Commitments[i].Digest
		fmt.Printf("      %-18s %s  %s\n", proof.Commitments[i].Attribute, proof.Commitments[i].Digest, map[bool]string{true: "MATCH", false: "DIFF"}[match])
		check(match, "digest changed after restore")
	}
	genBefore := restored.GraphGeneration()
	check(restored.AddAttribute("attr_new", "new-value-73278") == nil, "add after restore")
	check(restored.GraphGeneration() == genBefore+1, "generation must continue from restored value")
	check(restored.AddRule("pred_adult", []string{"attr_age"}) == nil, "duplicate rule after restore")
	check(restored.GraphGeneration() == genBefore+1, "duplicate rule must not bump generation")
	fmt.Printf("    恢复后代际 = %d；新增属性后 = %d（+1）；重复规则不推进\n", genBefore, restored.GraphGeneration())

	// ------------------------------------------------------------- rejections
	fmt.Println("\n[5] 拒绝结果（不签发部分证明、不改图）")

	fmt.Println("    (a) 登记期校验与缺来源:")
	r1 := impl.NewAttributePredicateDag(impl.PredicateConfig{MaxAttributes: 4, MaxPredicates: 4})
	check(r1.AddAttribute("attr_age", "41") == nil, "seed attr")
	check(r1.AddPredicate("pred_p") == nil, "seed pred")
	cases := []struct {
		name string
		err  error
		run  func() error
	}{
		{"空白属性名", impl.ErrInvalidRequest, func() error { return r1.AddAttribute("   ", "v") }},
		{"空属性值", impl.ErrInvalidRequest, func() error { return r1.AddAttribute("attr_x", "") }},
		{"重复属性名", impl.ErrNodeExists, func() error { return r1.AddAttribute("attr_age", "other") }},
		{"跨类登记(属性名登记为谓词)", impl.ErrNodeExists, func() error { return r1.AddPredicate("attr_age") }},
		{"规则目标谓词不存在", impl.ErrPredicateNotFound, func() error { return r1.AddRule("pred_ghost", []string{"attr_age"}) }},
		{"规则来源列表为空", impl.ErrInvalidRequest, func() error { return r1.AddRule("pred_p", nil) }},
		{"规则引用缺失属性(缺属性)", impl.ErrNodeNotFound, func() error { return r1.AddRule("pred_p", []string{"attr_missing"}) }},
	}
	for _, tc := range cases {
		got := tc.run()
		fmt.Printf("      - %-28s -> %v (errors.Is=%v)\n", tc.name, got, errIs(got, tc.err))
		check(errIs(got, tc.err), "unexpected error for "+tc.name)
	}
	fmt.Printf("        拒绝后 Stats = %+v（仍为 1 属性 / 1 谓词 / 0 规则 / gen=2）\n", r1.Stats())
	check(r1.Stats().Rules == 0 && r1.Stats().Attributes == 1 && r1.Stats().Predicates == 1, "failed registrations must not persist")

	fmt.Println("    (b) 已登记但无推导规则:")
	r2 := impl.NewAttributePredicateDag(impl.PredicateConfig{MaxAttributes: 4, MaxPredicates: 4})
	check(r2.AddAttribute("attr_age", "41") == nil, "seed")
	check(r2.AddPredicate("pred_adult") == nil, "adult")
	check(r2.AddPredicate("pred_orphan") == nil, "orphan")
	check(r2.AddRule("pred_adult", []string{"attr_age"}) == nil, "rule")
	_, err = r2.Issue([]string{"pred_adult", "pred_orphan"})
	fmt.Printf("      - Issue([pred_adult, pred_orphan]) -> %v\n", err)
	check(errIs(err, impl.ErrNoDerivation), "want ErrNoDerivation")
	st2 := r2.Stats()
	fmt.Printf("        Stats = %+v（Proofs=0, Rejected=1，整次请求无部分证明）\n", st2)
	check(st2.Proofs == 0 && st2.Rejected == 1, "counter after no-derivation")
	_, err = r2.Coverage([]string{"pred_orphan"})
	fmt.Printf("      - Coverage([pred_orphan])         -> %v（不计数）\n", err)
	check(errIs(err, impl.ErrNoDerivation), "coverage no derivation")
	check(r2.Stats().Rejected == 1, "Coverage must not bump Rejected")

	fmt.Println("    (c) 谓词互相推导成环:")
	r3 := impl.NewAttributePredicateDag(impl.PredicateConfig{MaxAttributes: 4, MaxPredicates: 4})
	check(r3.AddPredicate("pred_p") == nil, "p")
	check(r3.AddPredicate("pred_q") == nil, "q")
	check(r3.AddRule("pred_p", []string{"pred_q"}) == nil, "p<-q")
	check(r3.AddRule("pred_q", []string{"pred_p"}) == nil, "q<-p")
	verr := r3.Validate()
	fmt.Printf("      - Validate()                       -> %v\n", verr)
	check(errIs(verr, impl.ErrDerivationCycle), "Validate must detect cycle")
	_, err = r3.Issue([]string{"pred_p"})
	fmt.Printf("      - Issue([pred_p])                  -> %v（不改选简单路径）\n", err)
	check(errIs(err, impl.ErrDerivationCycle), "Issue must reject cycle")
	_, err = r3.Coverage([]string{"pred_p"})
	fmt.Printf("      - Coverage([pred_p])               -> %v\n", err)
	check(errIs(err, impl.ErrDerivationCycle), "Coverage must reject cycle")
	check(r3.Stats().Proofs == 0, "cyclic issue must not count a proof")

	fmt.Println("    (d) 非法快照载荷且现有状态不变:")
	r4 := impl.NewAttributePredicateDag(impl.PredicateConfig{MaxAttributes: 4, MaxPredicates: 4})
	check(r4.AddAttribute("attr_a", "value-a") == nil, "a")
	check(r4.AddPredicate("pred_p") == nil, "p")
	check(r4.AddRule("pred_p", []string{"attr_a"}) == nil, "rule")
	for _, bad := range [][]byte{nil, []byte("not-a-snapshot"), []byte(`{"format":"nope","version":1}`)} {
		before := r4.Stats()
		rerr := r4.Restore(bad)
		fmt.Printf("      - Restore(%q) -> %v\n", string(bad), rerr)
		check(errIs(rerr, impl.ErrSnapshotInvalid), "bad snapshot must be invalid")
		check(reflect.DeepEqual(r4.Stats(), before), "state changed after bad restore")
	}
	okProof, ierr := r4.Issue([]string{"pred_p"})
	check(ierr == nil && reflect.DeepEqual(okProof.Coverage, []string{"attr_a"}), "state survives bad restore")
	fmt.Printf("        坏快照恢复后 Issue([pred_p]) 仍得覆盖 %v\n", okProof.Coverage)

	fmt.Println("\n==================================================================")
	fmt.Println(" ALL DEMO CHECKS PASSED")
	fmt.Println("==================================================================")
}
