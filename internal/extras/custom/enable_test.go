package custom

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestADisabledExtraStaysPinnedAndIsNotActive(t *testing.T) {
	dir := t.TempDir()
	s := Open(dir, t.Logf)
	install(t, s, []byte(validManifest))

	e, err := s.Enable("ingress-latency", false)
	if err != nil {
		t.Fatalf("Enable(false): %v", err)
	}
	if e.State != StateDisabled || e.Manifest == nil {
		t.Fatalf("after Enable(false): %+v, want disabled with its manifest", e)
	}
	// Read again by a new process: still disabled.
	if again := only(t, Open(dir, t.Logf)); again.State != StateDisabled {
		t.Fatalf("after a restart: %s, want disabled", again.State)
	}
	e, err = s.Enable("ingress-latency", true)
	if err != nil || e.State != StateActive {
		t.Fatalf("Enable(true): %+v %v, want active", e, err)
	}
	if again := only(t, Open(dir, t.Logf)); again.State != StateActive {
		t.Fatalf("after a restart: %s, want active", again.State)
	}
}

func TestADisabledExtraThatWasChangedIsModified(t *testing.T) {
	dir := t.TempDir()
	s := Open(dir, t.Logf)
	install(t, s, []byte(validManifest))
	if _, err := s.Enable("ingress-latency", false); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.ManifestPath("ingress-latency", "1.0.0"), []byte(validManifest+" "), 0o600); err != nil {
		t.Fatal(err)
	}
	if e := only(t, s); e.State != StateModified || e.Manifest != nil {
		t.Fatalf("a disabled extra changed on disk: %+v, want modified with no manifest", e)
	}
}

func TestADisabledExtraStaysDisabledAcrossAnUpdate(t *testing.T) {
	s := Open(t.TempDir(), t.Logf)
	install(t, s, []byte(validManifest))
	if _, err := s.Enable("ingress-latency", false); err != nil {
		t.Fatal(err)
	}
	// An update reading nothing new replaces it at once.
	e := install(t, s, version(t, "1.0.1", nil))
	if e.Version != "1.0.1" || e.State != StateDisabled {
		t.Fatalf("after an update: %s %s, want 1.0.1 disabled", e.Version, e.State)
	}
	// One that widens is held, and its confirmation keeps it disabled.
	wide := version(t, "1.1.0", func(m map[string]any) {
		at(m, "sources")["kinds"] = append(at(m, "sources")["kinds"].([]any),
			map[string]any{"id": "svc", "version": "v1", "resource": "services"})
	})
	e = install(t, s, wide)
	if e.Update == nil || e.Update.State != StateHeld {
		t.Fatalf("a widening update: %+v, want held", e)
	}
	e, err := s.Confirm("ingress-latency", "1.1.0", Hash(wide))
	if err != nil || e.State != StateDisabled || e.Version != "1.1.0" {
		t.Fatalf("Confirm: %+v %v, want 1.1.0 disabled", e, err)
	}
}

func TestEnablingOrRemovingWhatIsNotInstalledIsRefused(t *testing.T) {
	s := Open(t.TempDir(), t.Logf)
	if _, err := s.Enable("nothing", false); !errors.Is(err, ErrNotInstalled) {
		t.Errorf("Enable: %v, want ErrNotInstalled", err)
	}
	if err := s.Remove("nothing"); !errors.Is(err, ErrNotInstalled) {
		t.Errorf("Remove: %v, want ErrNotInstalled", err)
	}
	var none *Store
	if _, err := none.Enable("x", true); !errors.Is(err, ErrUnavailable) {
		t.Errorf("Enable on a nil store: %v", err)
	}
	if err := none.Remove("x"); !errors.Is(err, ErrUnavailable) {
		t.Errorf("Remove on a nil store: %v", err)
	}
}

func TestARemovedExtraIsGoneWithItsFiles(t *testing.T) {
	dir := t.TempDir()
	s := Open(dir, t.Logf)
	install(t, s, []byte(validManifest))
	wide := version(t, "2.0.0", func(m map[string]any) {
		at(m, "sources")["kinds"] = append(at(m, "sources")["kinds"].([]any),
			map[string]any{"id": "svc", "version": "v1", "resource": "services"})
	})
	install(t, s, wide)

	if err := s.Remove("ingress-latency"); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	if all := s.Load(); len(all) != 0 {
		t.Fatalf("Load after Remove: %+v", all)
	}
	if all := Open(dir, t.Logf).Load(); len(all) != 0 {
		t.Fatalf("Load after a restart: %+v", all)
	}
	for _, v := range []string{"1.0.0", "2.0.0"} {
		if _, err := os.Stat(s.ManifestPath("ingress-latency", v)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s is still on disk: %v", v, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, DirName, "ingress-latency")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the extra's directory is still there: %v", err)
	}
	// Installed again from nothing.
	if e := install(t, s, []byte(validManifest)); e.State != StateActive || e.Update != nil {
		t.Fatalf("installed again: %+v", e)
	}
}

func TestARemoveThatCannotBeSavedKeepsThePin(t *testing.T) {
	dir := t.TempDir()
	s := Open(dir, t.Logf)
	install(t, s, []byte(validManifest))
	// The state file cannot be replaced: its directory is read-only.
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	if os.Getuid() == 0 {
		t.Skip("root writes through a read-only directory")
	}
	if err := s.Remove("ingress-latency"); err == nil {
		t.Fatal("Remove saved into a read-only directory")
	}
	if e := only(t, s); e.State != StateActive {
		t.Fatalf("after a failed Remove: %+v, want still active", e)
	}
	if _, err := os.Stat(s.ManifestPath("ingress-latency", "1.0.0")); err != nil {
		t.Errorf("the file went with a pin that stayed: %v", err)
	}
}
