package task

import (
	"errors"
	"reflect"
	"testing"

	impl "gsb/batch65-go-safety-net-01"
)

func firstHello() impl.HelloCommitment {
	return impl.HelloCommitment{
		ServerName: "edge.example",
		Protocols:  []string{"h2", "http/1.1"},
		Group:      "x25519",
		Random:     "random-first",
		Credential: "cookie-abc",
	}
}

func secondHello(group string) impl.SecondHello {
	return impl.SecondHello{
		ServerName:    "edge.example",
		Protocols:     []string{"h2", "http/1.1"},
		SelectedGroup: group,
		Random:        "random-first",
		Credential:    "cookie-abc",
	}
}

func acceptedFirst(t *testing.T, ctx *impl.TlsHelloReselection) {
	t.Helper()
	if err := ctx.AcceptFirstHello(firstHello()); err != nil {
		t.Fatalf("AcceptFirstHello failed: %v", err)
	}
}

func requestedSecond(t *testing.T, ctx *impl.TlsHelloReselection, group string) {
	t.Helper()
	if err := ctx.RequestSecondHello(group); err != nil {
		t.Fatalf("RequestSecondHello(%q) failed: %v", group, err)
	}
}

func TestAcceptFirstHelloValidatesCommitment(t *testing.T) {
	cases := []struct {
		name  string
		hello impl.HelloCommitment
	}{
		{"blank server name", impl.HelloCommitment{Protocols: []string{"h2"}, Group: "x25519", Random: "r", Credential: "c"}},
		{"no protocols", impl.HelloCommitment{ServerName: "edge.example", Group: "x25519", Random: "r", Credential: "c"}},
		{"blank protocol", impl.HelloCommitment{ServerName: "edge.example", Protocols: []string{"h2", " "}, Group: "x25519", Random: "r", Credential: "c"}},
		{"blank group", impl.HelloCommitment{ServerName: "edge.example", Protocols: []string{"h2"}, Random: "r", Credential: "c"}},
		{"blank random", impl.HelloCommitment{ServerName: "edge.example", Protocols: []string{"h2"}, Group: "x25519", Credential: "c"}},
		{"blank credential", impl.HelloCommitment{ServerName: "edge.example", Protocols: []string{"h2"}, Group: "x25519", Random: "r"}},
	}
	for _, tc := range cases {
		ctx := impl.NewTlsHelloReselection()
		if err := ctx.AcceptFirstHello(tc.hello); !errors.Is(err, impl.ErrInvalidHello) {
			t.Fatalf("%s: error = %v, want ErrInvalidHello", tc.name, err)
		}
		if _, ok := ctx.Commitment(); ok {
			t.Fatalf("%s: rejected hello left a commitment behind", tc.name)
		}
		if ctx.Stats().FirstHellos != 0 {
			t.Fatalf("%s: stats = %+v, want no accepted hello", tc.name, ctx.Stats())
		}
	}
}

func TestAcceptFirstHelloSnapshotsProtocols(t *testing.T) {
	ctx := impl.NewTlsHelloReselection()
	hello := firstHello()
	acceptedFirst(t, ctx)
	hello.Protocols[0] = "mutated"
	commitment, ok := ctx.Commitment()
	if !ok {
		t.Fatal("Commitment reported no accepted first hello")
	}
	if !reflect.DeepEqual(commitment, firstHello()) {
		t.Fatalf("commitment = %+v, want %+v", commitment, firstHello())
	}
	if ctx.Stats().FirstHellos != 1 {
		t.Fatalf("stats = %+v, want one first hello", ctx.Stats())
	}
}

func TestAcceptFirstHelloTwiceRejected(t *testing.T) {
	ctx := impl.NewTlsHelloReselection()
	acceptedFirst(t, ctx)
	if err := ctx.AcceptFirstHello(firstHello()); !errors.Is(err, impl.ErrDuplicateHello) {
		t.Fatalf("second first hello error = %v, want ErrDuplicateHello", err)
	}
	if ctx.Stats().FirstHellos != 1 {
		t.Fatalf("stats = %+v, want one first hello", ctx.Stats())
	}
	if ctx.Terminated() {
		t.Fatal("duplicate first hello terminated the handshake")
	}
}

func TestRequestSecondHelloRequiresFirstHello(t *testing.T) {
	ctx := impl.NewTlsHelloReselection()
	if err := ctx.RequestSecondHello("secp256r1"); !errors.Is(err, impl.ErrNoFirstHello) {
		t.Fatalf("request without first hello error = %v, want ErrNoFirstHello", err)
	}
	if group, ok := ctx.SelectedGroup(); ok || group != "" {
		t.Fatalf("SelectedGroup = %q/%v, want no selection", group, ok)
	}
}

func TestRequestSecondHelloRejectsUnchangedGroup(t *testing.T) {
	ctx := impl.NewTlsHelloReselection()
	acceptedFirst(t, ctx)
	if err := ctx.RequestSecondHello("x25519"); !errors.Is(err, impl.ErrInvalidHello) {
		t.Fatalf("same group request error = %v, want ErrInvalidHello", err)
	}
	if err := ctx.RequestSecondHello(" "); !errors.Is(err, impl.ErrInvalidHello) {
		t.Fatalf("blank group request error = %v, want ErrInvalidHello", err)
	}
	if group, ok := ctx.SelectedGroup(); ok || group != "" {
		t.Fatalf("SelectedGroup = %q/%v, want no selection", group, ok)
	}
	if ctx.Stats().Requests != 0 {
		t.Fatalf("stats = %+v, want no request", ctx.Stats())
	}
}

func TestRequestSecondHelloOnlyOnce(t *testing.T) {
	ctx := impl.NewTlsHelloReselection()
	acceptedFirst(t, ctx)
	requestedSecond(t, ctx, "secp256r1")
	if err := ctx.RequestSecondHello("secp384r1"); !errors.Is(err, impl.ErrSecondHelloNotAllowed) {
		t.Fatalf("second request error = %v, want ErrSecondHelloNotAllowed", err)
	}
	if !ctx.Terminated() {
		t.Fatal("repeated request did not terminate the handshake")
	}
	if ctx.Stats().Requests != 1 || ctx.Stats().Terminated != 1 {
		t.Fatalf("stats = %+v, want one request and one termination", ctx.Stats())
	}
	if group, ok := ctx.SelectedGroup(); !ok || group != "secp256r1" {
		t.Fatalf("SelectedGroup = %q/%v, want secp256r1", group, ok)
	}
}

func TestAcceptSecondHelloRequiresRequest(t *testing.T) {
	ctx := impl.NewTlsHelloReselection()
	acceptedFirst(t, ctx)
	if err := ctx.AcceptSecondHello(secondHello("secp256r1")); !errors.Is(err, impl.ErrSecondHelloNotAllowed) {
		t.Fatalf("unrequested second hello error = %v, want ErrSecondHelloNotAllowed", err)
	}
	if !ctx.Terminated() {
		t.Fatal("unrequested second hello did not terminate the handshake")
	}
	if ctx.Stats().SecondHellos != 0 {
		t.Fatalf("stats = %+v, want no accepted second hello", ctx.Stats())
	}
}

func TestAcceptSecondHelloRejectsProtocolChange(t *testing.T) {
	ctx := impl.NewTlsHelloReselection()
	acceptedFirst(t, ctx)
	requestedSecond(t, ctx, "secp256r1")
	altered := secondHello("secp256r1")
	altered.Protocols = []string{"h2", "http/1.1", "http/1.0"}
	if err := ctx.AcceptSecondHello(altered); !errors.Is(err, impl.ErrCommitmentChanged) {
		t.Fatalf("protocol change error = %v, want ErrCommitmentChanged", err)
	}
	if !ctx.Terminated() {
		t.Fatal("protocol change did not terminate the handshake")
	}
	if ctx.Reselected() {
		t.Fatal("rejected second hello was marked as reselected")
	}
	if ctx.Stats().SecondHellos != 0 {
		t.Fatalf("stats = %+v, want no accepted second hello", ctx.Stats())
	}
}

func TestAcceptSecondHelloRejectsServerNameChange(t *testing.T) {
	ctx := impl.NewTlsHelloReselection()
	acceptedFirst(t, ctx)
	requestedSecond(t, ctx, "secp256r1")
	altered := secondHello("secp256r1")
	altered.ServerName = "other.example"
	if err := ctx.AcceptSecondHello(altered); !errors.Is(err, impl.ErrCommitmentChanged) {
		t.Fatalf("server name change error = %v, want ErrCommitmentChanged", err)
	}
	if !ctx.Terminated() {
		t.Fatal("server name change did not terminate the handshake")
	}
}

func TestAcceptSecondHelloSucceeds(t *testing.T) {
	ctx := impl.NewTlsHelloReselection()
	acceptedFirst(t, ctx)
	requestedSecond(t, ctx, "secp256r1")
	if err := ctx.AcceptSecondHello(secondHello("secp256r1")); err != nil {
		t.Fatalf("AcceptSecondHello failed: %v", err)
	}
	if !ctx.Reselected() || ctx.Terminated() {
		t.Fatalf("Reselected/Terminated = %v/%v, want true/false", ctx.Reselected(), ctx.Terminated())
	}
	if group, ok := ctx.SelectedGroup(); !ok || group != "secp256r1" {
		t.Fatalf("SelectedGroup = %q/%v, want secp256r1", group, ok)
	}
	stats := ctx.Stats()
	if stats.FirstHellos != 1 || stats.Requests != 1 || stats.SecondHellos != 1 || stats.Terminated != 0 {
		t.Fatalf("stats = %+v, want one of each greeting and no termination", stats)
	}
}

func TestTranscriptUsesReselectionPrefix(t *testing.T) {
	ctx := impl.NewTlsHelloReselection()
	acceptedFirst(t, ctx)
	before := ctx.Transcript()
	if before.Prefix != impl.TranscriptPrefixHello || before.Digest == "" || before.Messages != 1 || before.Reselected {
		t.Fatalf("initial transcript = %+v, want hello prefix with one message", before)
	}
	requestedSecond(t, ctx, "secp256r1")
	if err := ctx.AcceptSecondHello(secondHello("secp256r1")); err != nil {
		t.Fatalf("AcceptSecondHello failed: %v", err)
	}
	after := ctx.Transcript()
	if after.Prefix != impl.TranscriptPrefixReselection || after.Messages != 2 || !after.Reselected {
		t.Fatalf("transcript after reselection = %+v, want reselection prefix with two messages", after)
	}
	if after.Digest == "" || after.Digest == before.Digest {
		t.Fatalf("reselection digest = %q, want a new non-empty digest instead of %q", after.Digest, before.Digest)
	}
}

func TestTranscriptDigestFollowsCommitment(t *testing.T) {
	first := impl.NewTlsHelloReselection()
	acceptedFirst(t, first)
	base := first.Transcript()

	alteredHello := firstHello()
	alteredHello.Random = "random-second"
	second := impl.NewTlsHelloReselection()
	if err := second.AcceptFirstHello(alteredHello); err != nil {
		t.Fatalf("AcceptFirstHello with another random failed: %v", err)
	}
	other := second.Transcript()
	if base.Digest == "" || other.Digest == "" {
		t.Fatalf("digests are empty: %q and %q", base.Digest, other.Digest)
	}
	if base.Digest == other.Digest {
		t.Fatalf("different first hello commitments produced the same digest %q", base.Digest)
	}
}

func TestSecondHelloAfterSuccessTerminates(t *testing.T) {
	ctx := impl.NewTlsHelloReselection()
	acceptedFirst(t, ctx)
	requestedSecond(t, ctx, "secp256r1")
	if err := ctx.AcceptSecondHello(secondHello("secp256r1")); err != nil {
		t.Fatalf("AcceptSecondHello failed: %v", err)
	}
	if err := ctx.AcceptSecondHello(secondHello("secp256r1")); !errors.Is(err, impl.ErrSecondHelloNotAllowed) {
		t.Fatalf("repeated second hello error = %v, want ErrSecondHelloNotAllowed", err)
	}
	if !ctx.Terminated() {
		t.Fatal("repeated second hello did not terminate the handshake")
	}
	if ctx.Stats().SecondHellos != 1 {
		t.Fatalf("stats = %+v, want exactly one accepted second hello", ctx.Stats())
	}
	if err := ctx.RequestSecondHello("secp384r1"); !errors.Is(err, impl.ErrHandshakeClosed) {
		t.Fatalf("request after termination error = %v, want ErrHandshakeClosed", err)
	}
	if err := ctx.AcceptFirstHello(firstHello()); !errors.Is(err, impl.ErrHandshakeClosed) {
		t.Fatalf("first hello after termination error = %v, want ErrHandshakeClosed", err)
	}
}

func TestSnapshotRestorePreservesHandshake(t *testing.T) {
	ctx := impl.NewTlsHelloReselection()
	acceptedFirst(t, ctx)
	requestedSecond(t, ctx, "secp256r1")
	if err := ctx.AcceptSecondHello(secondHello("secp256r1")); err != nil {
		t.Fatalf("AcceptSecondHello failed: %v", err)
	}
	data, err := ctx.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := impl.NewTlsHelloReselection()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	commitment, ok := restored.Commitment()
	if !ok || !reflect.DeepEqual(commitment, firstHello()) {
		t.Fatalf("restored commitment = %+v/%v, want %+v", commitment, ok, firstHello())
	}
	if group, ok := restored.SelectedGroup(); !ok || group != "secp256r1" {
		t.Fatalf("restored selected group = %q/%v, want secp256r1", group, ok)
	}
	if !restored.Reselected() || restored.Terminated() {
		t.Fatalf("restored flags = reselected %v terminated %v, want true/false", restored.Reselected(), restored.Terminated())
	}
	if !reflect.DeepEqual(restored.Transcript(), ctx.Transcript()) {
		t.Fatalf("restored transcript = %+v, want %+v", restored.Transcript(), ctx.Transcript())
	}
	if restored.Stats() != ctx.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), ctx.Stats())
	}
	if err := restored.AcceptSecondHello(secondHello("secp256r1")); !errors.Is(err, impl.ErrSecondHelloNotAllowed) {
		t.Fatalf("second hello after restore error = %v, want ErrSecondHelloNotAllowed", err)
	}
	if !restored.Terminated() {
		t.Fatal("second hello after restore did not terminate the handshake")
	}
}

func TestRestoreRejectsMalformedKeepsState(t *testing.T) {
	ctx := impl.NewTlsHelloReselection()
	acceptedFirst(t, ctx)
	requestedSecond(t, ctx, "secp256r1")
	if err := ctx.AcceptSecondHello(secondHello("secp256r1")); err != nil {
		t.Fatalf("AcceptSecondHello failed: %v", err)
	}
	before := ctx.Transcript()
	for _, payload := range [][]byte{nil, {}, []byte("not-a-snapshot"), []byte(`{"has_commitment":true}`)} {
		if err := ctx.Restore(payload); !errors.Is(err, impl.ErrBadSnapshot) {
			t.Fatalf("Restore(%q) error = %v, want ErrBadSnapshot", payload, err)
		}
	}
	if _, ok := ctx.Commitment(); !ok {
		t.Fatal("malformed restore dropped the commitment")
	}
	if !reflect.DeepEqual(ctx.Transcript(), before) {
		t.Fatalf("transcript after malformed restore = %+v, want %+v", ctx.Transcript(), before)
	}
	if !ctx.Reselected() || ctx.Terminated() {
		t.Fatalf("flags after malformed restore = reselected %v terminated %v", ctx.Reselected(), ctx.Terminated())
	}
}
