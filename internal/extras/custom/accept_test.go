package custom

import (
	"errors"
	"os"
	"testing"
)

func TestAnAcceptedProposalIsInstalledWithItsOrigin(t *testing.T) {
	dir := t.TempDir()
	s := Open(dir, t.Logf)
	raw := []byte(validManifest)
	p := propose(t, s, raw, OriginClaude)

	e, err := s.Accept(p.ID, p.Version, p.SHA256)
	if err != nil {
		t.Fatalf("Accept: %v", err)
	}
	if e.State != StateActive || e.Origin != OriginClaude || e.Manifest == nil {
		t.Fatalf("accepted: %+v", e)
	}
	// The proposal is over, and a new process reads the extra with its origin.
	got := only(t, Open(dir, t.Logf))
	if got.State != StateActive || got.Origin != OriginClaude || got.Version != "1.0.0" {
		t.Errorf("Load: %+v", got)
	}
}

func TestAnAcceptedUpdateThatReadsMoreIsConfirmedAtOnce(t *testing.T) {
	s := Open(t.TempDir(), t.Logf)
	install(t, s, edit(t, func(m map[string]any) { at(m, "sources", "kinds", 0)["namespace"] = "web" }))
	update := version(t, "1.1.0", func(m map[string]any) {}) // every namespace: it reads more
	p := propose(t, s, update, OriginFile)

	e, err := s.Accept(p.ID, "1.1.0", p.SHA256)
	if err != nil {
		t.Fatalf("Accept: %v", err)
	}
	if e.Version != "1.1.0" || e.State != StateActive || e.Update != nil || e.Origin != OriginFile {
		t.Errorf("accepted: %+v", e)
	}
	if all := s.Load(); len(all) != 1 {
		t.Errorf("Load after accepting: %+v", all)
	}
}

func TestOnlyTheProposalReviewedIsAccepted(t *testing.T) {
	dir := t.TempDir()
	s := Open(dir, t.Logf)
	p := propose(t, s, []byte(validManifest), OriginClaude)
	for _, c := range []struct{ name, version, sum string }{
		{"another version", "1.0.1", p.SHA256},
		{"another content", p.Version, Hash([]byte("x"))},
	} {
		if _, err := s.Accept(p.ID, c.version, c.sum); !errors.Is(err, ErrNoProposal) {
			t.Errorf("%s: %v, want ErrNoProposal", c.name, err)
		}
	}
	if _, err := s.Accept("other-extra", "1.0.0", p.SHA256); !errors.Is(err, ErrNoProposal) {
		t.Errorf("no proposal: %v", err)
	}
	// The file changed on disk after the review: refused, nothing installed.
	if err := os.WriteFile(s.ManifestPath(p.ID, p.Version), []byte(validManifest+" "), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Accept(p.ID, p.Version, p.SHA256); !errors.Is(err, ErrModified) {
		t.Errorf("a changed file: %v, want ErrModified", err)
	}
	for _, e := range s.Load() {
		if e.State != StateModified && e.State != StateReview {
			t.Errorf("installed anyway: %+v", e)
		}
	}
}

func TestADiscardedProposalIsGoneWithItsFile(t *testing.T) {
	s := Open(t.TempDir(), t.Logf)
	p := propose(t, s, []byte(validManifest), OriginFile)
	if err := s.Discard(p.ID, "9.9.9"); !errors.Is(err, ErrNoProposal) {
		t.Errorf("another version: %v", err)
	}
	if err := s.Discard(p.ID, p.Version); err != nil {
		t.Fatalf("Discard: %v", err)
	}
	if all := s.Load(); len(all) != 0 {
		t.Errorf("Load: %+v", all)
	}
	if _, err := os.Stat(s.ManifestPath(p.ID, p.Version)); !os.IsNotExist(err) {
		t.Errorf("the file is still there: %v", err)
	}
	if err := s.Discard(p.ID, p.Version); !errors.Is(err, ErrNoProposal) {
		t.Errorf("twice: %v", err)
	}
}

func TestDiscardingAProposalKeepsTheInstalledExtra(t *testing.T) {
	s := Open(t.TempDir(), t.Logf)
	install(t, s, []byte(validManifest))
	p := propose(t, s, version(t, "1.1.0", func(map[string]any) {}), OriginClaude)
	if err := s.Discard(p.ID, "1.1.0"); err != nil {
		t.Fatalf("Discard: %v", err)
	}
	got := only(t, s)
	if got.State != StateActive || got.Version != "1.0.0" {
		t.Errorf("Load: %+v", got)
	}
}
