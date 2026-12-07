package task

import (
	"errors"
	"strings"
	"testing"

	impl "gsb/batch65-go-safety-auth-04"
)

func newSet(required ...string) *impl.SdDisclosureSet {
	return impl.NewSdDisclosureSet(impl.SdConfig{HolderKey: "holder-key", Required: required})
}

func sampleClaims() []impl.Claim {
	return []impl.Claim{
		{Name: "name", Value: "alice", Salt: "salt-1"},
		{Name: "role", Value: "runner", Salt: "salt-2"},
		{Name: "limit", Value: "3", Salt: "salt-3"},
	}
}

func issueClaims(t *testing.T, s *impl.SdDisclosureSet, claims []impl.Claim) impl.Credential {
	t.Helper()
	cred, err := s.IssueCredential(claims)
	if err != nil {
		t.Fatalf("IssueCredential failed: %v", err)
	}
	return cred
}

func presentClaims(t *testing.T, s *impl.SdDisclosureSet, selected []string) impl.Presentation {
	t.Helper()
	p, err := s.Present(selected)
	if err != nil {
		t.Fatalf("Present(%v) failed: %v", selected, err)
	}
	return p
}

func TestIssueCredentialComputesDigests(t *testing.T) {
	s := newSet("name")
	cred := issueClaims(t, s, sampleClaims())
	if cred.Claims != 3 || len(cred.Digests) != 3 {
		t.Fatalf("credential = %+v, want three digests", cred)
	}
	seen := make(map[string]bool)
	for i, digest := range cred.Digests {
		if len(digest) != 64 {
			t.Fatalf("digest %d = %q, want 64 hex characters", i, digest)
		}
		if seen[digest] {
			t.Fatalf("digest %d repeated across distinct claims", i)
		}
		seen[digest] = true
	}
	if s.DigestCount() != 3 {
		t.Fatalf("DigestCount = %d, want 3", s.DigestCount())
	}
	first, ok := s.DigestAt(0)
	if !ok || first != cred.Digests[0] {
		t.Fatalf("DigestAt(0) = %q/%v, want %q", first, ok, cred.Digests[0])
	}
	if _, ok := s.DigestAt(-1); ok {
		t.Fatal("DigestAt(-1) reported a digest")
	}
	if _, ok := s.DigestAt(3); ok {
		t.Fatal("DigestAt(3) reported a digest")
	}
	if position := s.FindPosition(cred.Digests[2]); position != 2 {
		t.Fatalf("FindPosition = %d, want 2", position)
	}
	if position := s.FindPosition("missing-digest"); position != -1 {
		t.Fatalf("FindPosition of missing digest = %d, want -1", position)
	}
}

func TestIssueCredentialValidatesClaims(t *testing.T) {
	s := newSet("name")
	bad := [][]impl.Claim{
		{{Name: "", Value: "v", Salt: "s"}},
		{{Name: "n", Value: "", Salt: "s"}},
		{{Name: "n", Value: "v", Salt: ""}},
	}
	for _, claims := range bad {
		if _, err := s.IssueCredential(claims); !errors.Is(err, impl.ErrInvalidRequest) {
			t.Fatalf("IssueCredential(%+v) error = %v, want ErrInvalidRequest", claims, err)
		}
	}
	if _, err := s.IssueCredential(nil); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("empty credential error = %v, want ErrInvalidRequest", err)
	}
}

func TestIssueCredentialRequiresConfiguredClaims(t *testing.T) {
	s := newSet("email")
	if _, err := s.IssueCredential(sampleClaims()); !errors.Is(err, impl.ErrMissingClaim) {
		t.Fatalf("missing configured claim error = %v, want ErrMissingClaim", err)
	}
	ok := newSet("name")
	if cred := issueClaims(t, ok, sampleClaims()); cred.Claims != 3 {
		t.Fatalf("credential = %+v, want three claims", cred)
	}
}

func TestPresentSelectsDisclosures(t *testing.T) {
	s := newSet("name")
	issueClaims(t, s, sampleClaims())
	p := presentClaims(t, s, []string{"name", "role"})
	if len(p.Disclosures) != 2 {
		t.Fatalf("disclosures = %+v, want two selected claims", p.Disclosures)
	}
	if p.Disclosures[0].Name != "name" || p.Disclosures[1].Name != "role" {
		t.Fatalf("disclosures = %+v, want name then role", p.Disclosures)
	}
	if len(p.Digests) != 3 {
		t.Fatalf("presented digest array = %d, want the full three positions", len(p.Digests))
	}
	if len(p.Required) != 1 || p.Required[0] != "name" {
		t.Fatalf("required claims = %v, want [name]", p.Required)
	}
	if p.Signature == "" {
		t.Fatal("presentation has no holder signature")
	}
}

func TestPresentRequiresNecessaryClaims(t *testing.T) {
	s := newSet("name")
	issueClaims(t, s, sampleClaims())
	if _, err := s.Present([]string{"role"}); !errors.Is(err, impl.ErrMissingClaim) {
		t.Fatalf("missing required claim error = %v, want ErrMissingClaim", err)
	}
	if _, err := s.Present([]string{"role", "limit"}); !errors.Is(err, impl.ErrMissingClaim) {
		t.Fatalf("missing required claim error = %v, want ErrMissingClaim", err)
	}
}

func TestPresentRejectsUnknownAndDuplicateSelection(t *testing.T) {
	s := newSet("name")
	issueClaims(t, s, sampleClaims())
	if _, err := s.Present([]string{"name", "ghost"}); !errors.Is(err, impl.ErrUnknownClaim) {
		t.Fatalf("unknown claim error = %v, want ErrUnknownClaim", err)
	}
	if _, err := s.Present([]string{"name", "name"}); !errors.Is(err, impl.ErrDuplicateSelection) {
		t.Fatalf("duplicate selection error = %v, want ErrDuplicateSelection", err)
	}
	if _, err := s.Present(nil); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("empty selection error = %v, want ErrInvalidRequest", err)
	}
}

func TestVerifyPresentationAcceptsValid(t *testing.T) {
	s := newSet("name")
	issueClaims(t, s, sampleClaims())
	p := presentClaims(t, s, []string{"name", "role"})
	result, err := s.VerifyPresentation(p)
	if err != nil {
		t.Fatalf("VerifyPresentation failed: %v", err)
	}
	if !result.Accepted || result.Matched != 2 || result.MatchedRequired != 1 {
		t.Fatalf("result = %+v, want two matched disclosures and one required claim", result)
	}
	if len(result.Positions) != 2 || result.Positions[0] != 0 || result.Positions[1] != 1 {
		t.Fatalf("positions = %v, want [0 1]", result.Positions)
	}
	if stats := s.Stats(); stats.Accepted != 1 {
		t.Fatalf("accepted = %d, want 1", stats.Accepted)
	}
}

func TestVerifyRejectsDigestArrayMismatch(t *testing.T) {
	s := newSet("name")
	issueClaims(t, s, sampleClaims())
	p := presentClaims(t, s, []string{"name"})
	p.Digests[0] = strings.Repeat("0", 64)
	if _, err := s.VerifyPresentation(p); !errors.Is(err, impl.ErrDigestArrayMismatch) {
		t.Fatalf("tampered digest array error = %v, want ErrDigestArrayMismatch", err)
	}
	extra := presentClaims(t, s, []string{"name"})
	extra.Digests = append(extra.Digests, strings.Repeat("1", 64))
	if _, err := s.VerifyPresentation(extra); !errors.Is(err, impl.ErrDigestArrayMismatch) {
		t.Fatalf("extended digest array error = %v, want ErrDigestArrayMismatch", err)
	}
	if stats := s.Stats(); stats.Rejected < 2 {
		t.Fatalf("rejected = %d, want at least two", stats.Rejected)
	}
}

func TestVerifyRejectsTamperedDisclosure(t *testing.T) {
	s := newSet("name")
	issueClaims(t, s, sampleClaims())
	value := presentClaims(t, s, []string{"name", "role"})
	value.Disclosures[1].Value = "admin"
	if _, err := s.VerifyPresentation(value); !errors.Is(err, impl.ErrDigestUnmatched) {
		t.Fatalf("tampered value error = %v, want ErrDigestUnmatched", err)
	}
	salt := presentClaims(t, s, []string{"name", "role"})
	salt.Disclosures[0].Salt = "salt-replaced"
	if _, err := s.VerifyPresentation(salt); !errors.Is(err, impl.ErrDigestUnmatched) {
		t.Fatalf("tampered salt error = %v, want ErrDigestUnmatched", err)
	}
}

func TestVerifyRejectsMissingRequired(t *testing.T) {
	s := newSet("name")
	issueClaims(t, s, sampleClaims())
	p := presentClaims(t, s, []string{"name", "role"})
	p.Disclosures = p.Disclosures[1:]
	if _, err := s.VerifyPresentation(p); !errors.Is(err, impl.ErrMissingClaim) {
		t.Fatalf("missing required disclosure error = %v, want ErrMissingClaim", err)
	}
}

func TestVerifyRejectsBadSignature(t *testing.T) {
	s := newSet("name")
	issueClaims(t, s, sampleClaims())
	p := presentClaims(t, s, []string{"name"})
	p.Signature = "00"
	if _, err := s.VerifyPresentation(p); !errors.Is(err, impl.ErrBadHolderSignature) {
		t.Fatalf("bad signature error = %v, want ErrBadHolderSignature", err)
	}
}

func TestVerifyRejectsAppendedDisclosure(t *testing.T) {
	s := newSet("name")
	issueClaims(t, s, sampleClaims())
	p := presentClaims(t, s, []string{"name", "role"})
	p.Disclosures = append(p.Disclosures, impl.Disclosure{Name: "limit", Value: "3", Salt: "salt-3"})
	if _, err := s.VerifyPresentation(p); !errors.Is(err, impl.ErrBadHolderSignature) {
		t.Fatalf("appended disclosure error = %v, want ErrBadHolderSignature", err)
	}
}

func TestStatsCounts(t *testing.T) {
	s := newSet("name")
	issueClaims(t, s, sampleClaims())
	p := presentClaims(t, s, []string{"name"})
	if _, err := s.VerifyPresentation(p); err != nil {
		t.Fatalf("VerifyPresentation failed: %v", err)
	}
	bad := presentClaims(t, s, []string{"name"})
	bad.Signature = "ff"
	if _, err := s.VerifyPresentation(bad); !errors.Is(err, impl.ErrBadHolderSignature) {
		t.Fatalf("bad signature error = %v, want ErrBadHolderSignature", err)
	}
	stats := s.Stats()
	if stats.Issued != 1 || stats.Presented != 2 || stats.Accepted != 1 || stats.Rejected != 1 {
		t.Fatalf("stats = %+v, want one issue, two presentations, one accept and one reject", stats)
	}
}

func TestSnapshotRestorePreservesCredential(t *testing.T) {
	s := newSet("name")
	issueClaims(t, s, sampleClaims())
	p := presentClaims(t, s, []string{"name", "role"})
	data, err := s.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newSet()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config().HolderKey != s.Config().HolderKey {
		t.Fatalf("restored holder key = %q, want %q", restored.Config().HolderKey, s.Config().HolderKey)
	}
	required := restored.RequiredClaims()
	if len(required) != 1 || required[0] != "name" {
		t.Fatalf("restored required claims = %v, want [name]", required)
	}
	if restored.DigestCount() != 3 {
		t.Fatalf("restored digest count = %d, want 3", restored.DigestCount())
	}
	for i := 0; i < 3; i++ {
		want, _ := s.DigestAt(i)
		got, ok := restored.DigestAt(i)
		if !ok || got != want {
			t.Fatalf("restored digest %d = %q/%v, want %q", i, got, ok, want)
		}
	}
	if _, err := restored.VerifyPresentation(p); err != nil {
		t.Fatalf("VerifyPresentation after restore failed: %v", err)
	}
}

func TestRestoreRejectsMalformed(t *testing.T) {
	s := newSet("name")
	issueClaims(t, s, sampleClaims())
	before, _ := s.DigestAt(0)
	if err := s.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := s.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if s.DigestCount() != 3 {
		t.Fatalf("digest count after malformed restore = %d, want 3", s.DigestCount())
	}
	after, ok := s.DigestAt(0)
	if !ok || after != before {
		t.Fatalf("digest after malformed restore = %q/%v, want %q", after, ok, before)
	}
}
