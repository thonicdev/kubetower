package custom

import (
	"errors"
	"fmt"
	"os"
	"testing"
	"time"
)

// One view left open and drawn again at every refresh: its read is recorded
// once, and again only after RecordEvery. A draft's query is recorded every
// time.
func TestAViewLeftOpenIsRecordedOnce(t *testing.T) {
	e, prom, _, rec := engine(t, validManifest)
	prom.body = matrix
	e.Recent = NewRecent()
	now := drawNow
	e.Now = func() time.Time { return now }
	for i := 0; i < 10; i++ {
		if _, err := e.Draw(anna(), "prod", "ingress-latency", "latency"); err != nil {
			t.Fatalf("refresh %d: %v", i+1, err)
		}
		now = now.Add(30 * time.Second)
	}
	if len(prom.sent) != 10 || len(rec.got) != 1 {
		t.Fatalf("10 refreshes: %d queries sent, %d records, want 10 and 1", len(prom.sent), len(rec.got))
	}
	now = drawNow.Add(RecordEvery)
	if _, err := e.Draw(anna(), "prod", "ingress-latency", "latency"); err != nil {
		t.Fatal(err)
	}
	if len(rec.got) != 2 {
		t.Errorf("after %s: %d records, want a second", RecordEvery, len(rec.got))
	}
	// Another cluster is another read.
	if _, err := e.Draw(anna(), "staging", "ingress-latency", "latency"); err != nil {
		t.Fatal(err)
	}
	if len(rec.got) != 3 {
		t.Errorf("another cluster: %d records, want a third", len(rec.got))
	}
}

// A record the log refused is not remembered: the next refresh records it.
func TestARefusedRecordIsNotRemembered(t *testing.T) {
	e, prom, _, rec := engine(t, validManifest)
	prom.body = matrix
	e.Recent = NewRecent()
	rec.err = errors.New("disk full")
	if _, err := e.Draw(anna(), "prod", "ingress-latency", "latency"); !errors.Is(err, ErrRecord) {
		t.Fatalf("a refused record: %v, want ErrRecord", err)
	}
	rec.err = nil
	if _, err := e.Draw(anna(), "prod", "ingress-latency", "latency"); err != nil || len(rec.got) != 1 {
		t.Fatalf("the next refresh: %v, %d records, want 1", err, len(rec.got))
	}
}

// The assistant's proposals of new extras stop at MaxProposals; one of an
// extra already proposed replaces it; the person's own, from a file, are
// not counted.
func TestTheAssistantsProposalsAreCapped(t *testing.T) {
	s := Open(t.TempDir(), t.Logf)
	named := func(id, v string) []byte {
		return version(t, v, func(m map[string]any) { m["id"] = id })
	}
	// The person's own come first, and leave the assistant its whole count.
	for i := 0; i < 3; i++ {
		propose(t, s, named(fmt.Sprintf("file-%d", i), "1.0.0"), OriginFile)
	}
	for i := 0; i < MaxProposals; i++ {
		propose(t, s, named(fmt.Sprintf("x-%d", i), "1.0.0"), OriginClaude)
	}
	if _, err := s.Propose(named("one-more", "1.0.0"), OriginClaude); !errors.Is(err, ErrTooManyProposals) {
		t.Fatalf("proposal %d: %v, want ErrTooManyProposals", MaxProposals+1, err)
	}
	propose(t, s, named("x-0", "1.0.1"), OriginClaude)
	propose(t, s, named("from-a-file", "1.0.0"), OriginFile)
	if n := len(s.Load()); n != MaxProposals+4 {
		t.Errorf("%d proposals, want %d", n, MaxProposals+4)
	}
}

// The assistant never replaces what the person proposed from a file.
func TestTheAssistantDoesNotReplaceAFileProposal(t *testing.T) {
	s := Open(t.TempDir(), t.Logf)
	propose(t, s, []byte(validManifest), OriginFile)
	if _, err := s.Propose(version(t, "1.0.1", nil), OriginClaude); !errors.Is(err, ErrFileProposal) {
		t.Fatalf("the assistant over a file proposal: %v, want ErrFileProposal", err)
	}
	got := only(t, s)
	if got.Origin != OriginFile || got.Version != "1.0.0" || got.State != StateReview {
		t.Errorf("Load: %+v, want the file proposal 1.0.0 still waiting", got)
	}
	// The person may still replace their own.
	propose(t, s, version(t, "1.0.1", nil), OriginFile)
}

// A pinned file is parsed once while its bytes are the ones pinned; one
// changed on disk is read and found changed, never served from the cache.
func TestAPinnedFileIsParsedOnce(t *testing.T) {
	s := Open(t.TempDir(), t.Logf)
	install(t, s, []byte(validManifest))
	first, second := only(t, s), only(t, s)
	if first.Manifest == nil || first.Manifest != second.Manifest {
		t.Fatalf("two loads: %p and %p, want one parsed manifest", first.Manifest, second.Manifest)
	}
	if err := os.WriteFile(s.ManifestPath(first.ID, first.Version), []byte(validManifest+"\n# changed\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := only(t, s); got.State != StateModified || got.Manifest != nil {
		t.Errorf("a changed file: %s %p, want modified and no manifest", got.State, got.Manifest)
	}
}
