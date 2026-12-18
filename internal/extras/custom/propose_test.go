package custom

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func propose(t *testing.T, s *Store, raw []byte, origin Origin) Extra {
	t.Helper()
	e, err := s.Propose(raw, origin)
	if err != nil {
		t.Fatalf("Propose: %v", err)
	}
	return e
}

func TestAProposalIsKeptToReviewAndNeverActive(t *testing.T) {
	dir := t.TempDir()
	raw := []byte(validManifest)
	e := propose(t, Open(dir, t.Logf), raw, OriginClaude)
	if e.State != StateReview || e.Origin != OriginClaude || e.Manifest != nil || e.Proposed == nil ||
		e.ProposedAt == nil || e.SHA256 != Hash(raw) {
		t.Fatalf("Propose: %+v", e)
	}

	onDisk, err := os.ReadFile(filepath.Join(dir, "extras", "ingress-latency", "1.0.0", "manifest.json"))
	if err != nil || string(onDisk) != validManifest {
		t.Fatalf("the proposal on disk: %q, %v", onDisk, err)
	}
	var state stateDoc
	stateRaw, err := os.ReadFile(filepath.Join(dir, FileName))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(stateRaw, &state); err != nil {
		t.Fatal(err)
	}
	if _, installed := state.Extras["ingress-latency"]; installed {
		t.Error("a proposal was pinned as installed")
	}
	if got := state.Proposals["ingress-latency"]; got.Version != "1.0.0" || got.SHA256 != Hash(raw) || got.Origin != OriginClaude {
		t.Errorf("the state file pins the proposal as %+v", got)
	}

	// Read again by a new process: to review, never active.
	got := only(t, Open(dir, t.Logf))
	if got.State != StateReview || got.Manifest != nil || got.Proposed == nil || got.Proposed.Name != "Ingress latency" ||
		got.Origin != OriginClaude {
		t.Errorf("Load: %+v", got)
	}
}

func TestAnInvalidProposalIsRefusedWithItsReasons(t *testing.T) {
	dir := t.TempDir()
	s := Open(dir, t.Logf)
	_, err := s.Propose(edit(t, func(m map[string]any) {
		m["contract"] = 2
		m["actions"] = []any{"delete"}
	}), OriginClaude)
	if !errors.Is(err, ErrInvalid) || len(Reasons(err)) < 2 {
		t.Fatalf("Propose: %v, want ErrInvalid with every reason", err)
	}
	if all := s.Load(); len(all) != 0 {
		t.Errorf("an invalid proposal was kept: %+v", all)
	}
	if _, err := os.Stat(filepath.Join(dir, "extras")); !os.IsNotExist(err) {
		t.Errorf("an invalid proposal was written: %v", err)
	}
}

func TestAProposalBesideTheInstalledVersion(t *testing.T) {
	s := Open(t.TempDir(), t.Logf)
	install(t, s, []byte(validManifest))

	for name, tc := range map[string]struct {
		version string
		want    error
	}{
		"the installed version": {"1.0.0", ErrInstalled},
		"an older version":      {"0.9.0", ErrNotNewer},
	} {
		if _, err := s.Propose(version(t, tc.version, func(m map[string]any) { m["name"] = "Other" }), OriginClaude); !errors.Is(err, tc.want) {
			t.Errorf("%s: Propose: %v, want %v", name, err, tc.want)
		}
	}

	propose(t, s, version(t, "1.1.0", nil), OriginFile)
	all := s.Load()
	if len(all) != 2 || all[0].State != StateActive || all[0].Version != "1.0.0" ||
		all[1].State != StateReview || all[1].Version != "1.1.0" || all[1].Origin != OriginFile || all[1].Manifest != nil {
		t.Fatalf("Load: %+v", all)
	}
}

func TestAProposalOfTheHeldVersionIsRefused(t *testing.T) {
	s := Open(t.TempDir(), t.Logf)
	install(t, s, []byte(validManifest))
	install(t, s, version(t, "2.0.0-rc", func(m map[string]any) {
		m["sources"].(map[string]any)["prometheus"].([]any)[1].(map[string]any)["query"] = "up"
	}))
	if e := only(t, s); e.Update == nil || e.Update.State != StateHeld {
		t.Fatalf("no held update: %+v", e)
	}
	if _, err := s.Propose(version(t, "2.0.0-rc", nil), OriginClaude); !errors.Is(err, ErrInstalled) {
		t.Errorf("Propose the held version: %v, want ErrInstalled", err)
	}
	if _, err := s.Propose(version(t, "2.0.0-RC", nil), OriginClaude); !errors.Is(err, ErrVersionCase) {
		t.Errorf("Propose the held version in other case: %v, want ErrVersionCase", err)
	}
}

func TestANewProposalReplacesTheOneBefore(t *testing.T) {
	dir := t.TempDir()
	s := Open(dir, t.Logf)
	propose(t, s, []byte(validManifest), OriginClaude)
	second := version(t, "1.0.0", func(m map[string]any) { m["name"] = "Ingress latency, again" })
	propose(t, s, second, OriginClaude)
	propose(t, s, version(t, "1.0.1", nil), OriginClaude)

	got := only(t, Open(dir, t.Logf))
	if got.Version != "1.0.1" || got.State != StateReview {
		t.Errorf("Load: %+v", got)
	}
}

// A proposal replaced at its own version keeps the file just written: the
// one before is the same path.
func TestAProposalReplacedAtTheSameVersionKeepsItsFile(t *testing.T) {
	dir := t.TempDir()
	s := Open(dir, t.Logf)
	propose(t, s, []byte(validManifest), OriginClaude)
	second := version(t, "1.0.0", func(m map[string]any) { m["name"] = "Ingress latency, again" })
	propose(t, s, second, OriginFile)

	onDisk, err := os.ReadFile(s.ManifestPath("ingress-latency", "1.0.0"))
	if err != nil || string(onDisk) != string(second) {
		t.Fatalf("the manifest on disk is not the second proposal (%v)", err)
	}
	got := only(t, Open(dir, t.Logf))
	if got.State != StateReview || got.SHA256 != Hash(second) || got.Proposed == nil ||
		got.Proposed.Name != "Ingress latency, again" {
		t.Errorf("Load: %+v", got)
	}
}

func TestAChangedProposalIsNotToReview(t *testing.T) {
	dir := t.TempDir()
	s := Open(dir, t.Logf)
	e := propose(t, s, []byte(validManifest), OriginClaude)
	path := s.ManifestPath(e.ID, e.Version)
	if err := os.WriteFile(path, version(t, "1.0.0", func(m map[string]any) { m["name"] = "Swapped" }), 0o600); err != nil {
		t.Fatal(err)
	}
	got := only(t, Open(dir, t.Logf))
	if got.State != StateModified || got.Proposed != nil || got.Manifest != nil {
		t.Errorf("Load: %+v", got)
	}
	// The same proposal again puts the file back.
	propose(t, s, []byte(validManifest), OriginClaude)
	if got := only(t, Open(dir, t.Logf)); got.State != StateReview {
		t.Errorf("after proposing again: %+v", got)
	}
}

func TestAProposalNeedsAnOrigin(t *testing.T) {
	s := Open(t.TempDir(), t.Logf)
	if _, err := s.Propose([]byte(validManifest), "mcp"); !errors.Is(err, ErrOrigin) {
		t.Errorf("Propose: %v, want ErrOrigin", err)
	}
	var nilStore *Store
	if _, err := nilStore.Propose([]byte(validManifest), OriginClaude); !errors.Is(err, ErrUnavailable) {
		t.Errorf("Propose on the server profile's nil store: %v, want ErrUnavailable", err)
	}
}

func TestAnUnreadableStateFileRefusesProposals(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, FileName), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir, t.Logf).Propose([]byte(validManifest), OriginClaude); !errors.Is(err, ErrStateUnreadable) {
		t.Errorf("Propose: %v, want ErrStateUnreadable", err)
	}
}

// A version differing from the installed one only by case is one folder on a
// case-insensitive disk: proposing it would write over the installed manifest.
func TestAProposalInTheInstalledVersionsOtherCaseIsRefused(t *testing.T) {
	dir := t.TempDir()
	s := Open(dir, t.Logf)
	installed := version(t, "1.0.0-RC", nil)
	install(t, s, installed)
	if _, err := s.Propose(version(t, "1.0.0-rc", nil), OriginClaude); !errors.Is(err, ErrVersionCase) {
		t.Fatalf("Propose the installed version in other case: %v, want ErrVersionCase", err)
	}
	if _, err := os.Stat(s.ManifestPath("ingress-latency", "1.0.0-rc")); !os.IsNotExist(err) {
		t.Errorf("the refused proposal was written: %v", err)
	}
	if got := only(t, Open(dir, t.Logf)); got.Version != "1.0.0-RC" || got.State != StateActive {
		t.Errorf("Load: %+v", got)
	}
}

func TestAReplacedProposalLeavesNoManifestBehind(t *testing.T) {
	dir := t.TempDir()
	s := Open(dir, t.Logf)
	first := propose(t, s, []byte(validManifest), OriginClaude)
	old := s.ManifestPath(first.ID, first.Version)
	propose(t, s, version(t, "1.0.1", nil), OriginClaude)
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Errorf("the replaced proposal's manifest is still there: %v", err)
	}
	if _, err := os.Stat(filepath.Dir(old)); !os.IsNotExist(err) {
		t.Errorf("the replaced proposal's folder is still there: %v", err)
	}
	if got := only(t, Open(dir, t.Logf)); got.Version != "1.0.1" || got.State != StateReview {
		t.Errorf("Load: %+v", got)
	}

	// A proposal whose version was installed since keeps its file: it is
	// the installed extra's now.
	install(t, s, version(t, "1.0.1", nil))
	propose(t, s, version(t, "1.0.2", nil), OriginClaude)
	if _, err := os.Stat(s.ManifestPath(first.ID, "1.0.1")); err != nil {
		t.Errorf("the installed version's manifest was removed: %v", err)
	}
}

// caseInsensitive makes the folder of id's version `as` the folder of
// `version`, as a case-insensitive disk (macOS, Windows) does on its own.
func caseInsensitive(t *testing.T, s *Store, id, version, as string) {
	t.Helper()
	dir := filepath.Dir(s.ManifestPath(id, version))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(dir, filepath.Dir(s.ManifestPath(id, as))); err != nil {
		t.Skipf("no symlink here: %v", err)
	}
}

// A proposal differing from the pending one only by case is refused: on a
// case-insensitive disk it is the same file, which replacing the proposal
// would then remove.
func TestAProposalInThePendingProposalsOtherCaseIsRefused(t *testing.T) {
	dir := t.TempDir()
	s := Open(dir, t.Logf)
	caseInsensitive(t, s, "ingress-latency", "1.1.0-RC", "1.1.0-rc")
	propose(t, s, version(t, "1.1.0-RC", nil), OriginClaude)
	other := version(t, "1.1.0-rc", func(m map[string]any) { m["name"] = "Ingress latency, again" })
	if _, err := s.Propose(other, OriginClaude); !errors.Is(err, ErrVersionCase) {
		t.Fatalf("Propose the pending version in other case: %v, want ErrVersionCase", err)
	}
	if got := only(t, Open(dir, t.Logf)); got.Version != "1.1.0-RC" || got.State != StateReview {
		t.Errorf("Load: %+v", got)
	}
}

// Installing a case variant of the pending proposal is refused likewise: it
// would write into the proposal's folder, and the next proposal would remove
// what was installed.
func TestAnInstallInThePendingProposalsOtherCaseIsRefused(t *testing.T) {
	dir := t.TempDir()
	s := Open(dir, t.Logf)
	caseInsensitive(t, s, "ingress-latency", "1.1.0-rc", "1.1.0-RC")
	propose(t, s, version(t, "1.1.0-rc", nil), OriginClaude)
	if _, err := s.Install(version(t, "1.1.0-RC", nil)); !errors.Is(err, ErrVersionCase) {
		t.Fatalf("Install the pending version in other case: %v, want ErrVersionCase", err)
	}
	// The proposal's own version is how it is accepted, and the proposal
	// is gone with it.
	install(t, s, version(t, "1.1.0-rc", nil))
	if all := Open(dir, t.Logf).Load(); len(all) != 1 || all[0].State != StateActive || all[0].Version != "1.1.0-rc" {
		t.Errorf("Load after installing the proposal: %+v", all)
	}
}

// Installing the proposal's version with other content writes over its file:
// the proposal goes, rather than reading modified beside the installed extra.
func TestAnInstallAtTheProposalsVersionEndsTheProposal(t *testing.T) {
	dir := t.TempDir()
	s := Open(dir, t.Logf)
	propose(t, s, []byte(validManifest), OriginClaude)
	install(t, s, version(t, "1.0.0", func(m map[string]any) { m["name"] = "Mine" }))
	all := Open(dir, t.Logf).Load()
	if len(all) != 1 || all[0].State != StateActive || all[0].Manifest == nil || all[0].Manifest.Name != "Mine" {
		t.Errorf("Load: %+v", all)
	}
}

// Whatever got the installed or held version into the old proposal's folder
// in other case (a state file from before these refusals, edited by hand),
// replacing the proposal never removes it.
func TestReplacingAProposalKeepsAPinnedFileInOtherCase(t *testing.T) {
	for _, asHeld := range []bool{false, true} {
		dir := t.TempDir()
		s := Open(dir, t.Logf)
		caseInsensitive(t, s, "ingress-latency", "1.1.0-rc", "1.1.0-RC")
		propose(t, s, version(t, "1.1.0-rc", nil), OriginClaude)
		pinnedRaw := version(t, "1.1.0-RC", nil)
		if err := os.WriteFile(s.ManifestPath("ingress-latency", "1.1.0-RC"), pinnedRaw, 0o600); err != nil {
			t.Fatal(err)
		}
		s.mu.Lock()
		if asHeld {
			s.doc.Extras["ingress-latency"] = pin{Version: "1.0.0", SHA256: Hash([]byte(validManifest)),
				Held: &held{Version: "1.1.0-RC", SHA256: Hash(pinnedRaw)}}
		} else {
			s.doc.Extras["ingress-latency"] = pin{Version: "1.1.0-RC", SHA256: Hash(pinnedRaw)}
		}
		s.mu.Unlock()
		propose(t, s, version(t, "1.2.0", nil), OriginClaude)
		if _, err := os.Stat(s.ManifestPath("ingress-latency", "1.1.0-RC")); err != nil {
			t.Errorf("held %v: the pinned manifest was removed: %v", asHeld, err)
		}
	}
}

// A proposal installed as a held update is no longer a proposal, and the next
// proposal leaves the held update's file alone.
func TestReplacingAProposalKeepsAHeldUpdatesFile(t *testing.T) {
	dir := t.TempDir()
	s := Open(dir, t.Logf)
	install(t, s, []byte(validManifest))
	update := version(t, "1.1.0", func(m map[string]any) {
		m["sources"].(map[string]any)["prometheus"].([]any)[1].(map[string]any)["query"] = "up"
	})
	propose(t, s, update, OriginClaude)
	install(t, s, update)
	if e := only(t, s); e.Update == nil || e.Update.State != StateHeld {
		t.Fatalf("no held update: %+v", e)
	}
	propose(t, s, version(t, "1.2.0", nil), OriginClaude)
	if _, err := os.Stat(s.ManifestPath("ingress-latency", "1.1.0")); err != nil {
		t.Errorf("the held update's manifest was removed: %v", err)
	}
	if all := Open(dir, t.Logf).Load(); len(all) != 2 || all[0].Update == nil || all[0].Update.State != StateHeld {
		t.Errorf("after the next proposal: %+v", all)
	}
}
