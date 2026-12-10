package updater

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// afterExit makes the installers act as Windows' do: the helper installs once
// the console has exited, out of this process's sight.
func afterExit(t *testing.T) {
	t.Helper()
	was := installsAfterExit
	installsAfterExit = true
	t.Cleanup(func() { installsAfterExit = was })
}

func heldOn(t *testing.T, dir string) settings {
	t.Helper()
	var held settings
	raw, err := os.ReadFile(filepath.Join(dir, settingsFile))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &held); err != nil {
		t.Fatal(err)
	}
	return held
}

// #465: Restart now on Windows handed the setup over, the setup changed
// nothing and the helper started the same old build, which downloaded the
// release again and offered it again, for ever. The release handed over is
// noted before the helper starts; the next start on the old build says it
// failed, with the setup's exit code from the log, and the automatic update
// leaves it alone until a person downloads again.
func TestRestartNowIntoTheSameOldBuildIsAFailureNotALoop(t *testing.T) {
	afterExit(t)
	f := newFake(t)
	dir := t.TempDir()
	u := readyOn(t, f, dir, &recorder{}, func(o *Options) { o.ExitWait = time.Hour })
	if _, err := u.Install(context.Background()); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for heldOn(t, dir).InstalledOnQuit == "" && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if got := heldOn(t, dir).InstalledOnQuit; got != "0.1.3" {
		t.Fatalf("handed over by Restart now, updater.json holds %q, want 0.1.3", got)
	}
	// What the helper wrote: the setup refused (closeRunning, silent Cancel).
	f2, err := os.OpenFile(filepath.Join(dir, installLog), os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f2.WriteString("2026-12-09T10:00:00Z helper: KubeTower exited; running x /S /D=C:\\kt\n" +
		"2026-12-09T10:00:01Z helper: setup exit code 2\n" +
		"2026-12-09T10:00:01Z helper: starting C:\\kt\\kubetower.exe\n")
	_ = f2.Close()

	next := f.updater(dir, &recorder{}, nil) // the same 0.1.2 again
	s := next.Status()
	if s.Phase != Failed || s.Version != "0.1.3" || !strings.Contains(s.Reason, "setup exit code 2") {
		t.Fatalf("the old build started again: %+v, want failed for 0.1.3 with the setup's exit code", s)
	}
	next.autoStep(func() string { return "0.1.3" })
	if s := next.Status(); s.Phase != Failed {
		t.Fatalf("the automatic update fetched the failed release again: %+v", s)
	}
	// A person asks: it is downloaded again.
	if _, err := next.Download(); err != nil {
		t.Fatal(err)
	}
	if s := settle(t, next); s.Phase != Ready {
		t.Fatalf("a download by hand after the failure: %+v", s)
	}
	// And the release running clears everything.
	if s := f.updater(dir, &recorder{}, func(o *Options) { o.Version = "0.1.3" }).Status(); s.Phase == Failed {
		t.Fatalf("0.1.3 runs: %+v", s)
	}
}

// An install that hands nothing over takes the note back: the next start of
// the same build is not told about a failure that never ran.
func TestAnInstallThatHandsNothingOverNotesNothing(t *testing.T) {
	afterExit(t)
	for _, c := range []struct {
		name string
		err  error
	}{
		{"back to ready", errBackToReady},
		{"not writable", ErrNotWritable},
		{"failed", errors.New("the helper did not start")},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFake(t)
			dir := t.TempDir()
			u := readyOn(t, f, dir, &recorder{err: c.err}, nil)
			if _, err := u.Install(context.Background()); err != nil {
				t.Fatal(err)
			}
			deadline := time.Now().Add(3 * time.Second)
			for u.Status().Phase == Installing && time.Now().Before(deadline) {
				time.Sleep(5 * time.Millisecond)
			}
			if got := heldOn(t, dir).InstalledOnQuit; got != "" {
				t.Fatalf("updater.json still holds %q after %v", got, c.err)
			}
			if s := f.updater(dir, &recorder{}, nil).Status(); s.Phase == Failed && strings.Contains(s.Reason, "handed over") {
				t.Fatalf("next start: %+v", s)
			}
		})
	}
}

// The console that does not stop for its helper (#96) takes the note back
// too: the helper was stopped and never ran.
func TestAConsoleThatDoesNotStopNotesNothing(t *testing.T) {
	afterExit(t)
	was := abandonHelper
	abandonHelper = func() error { return nil }
	t.Cleanup(func() { abandonHelper = was })
	f := newFake(t)
	dir := t.TempDir()
	u := readyOn(t, f, dir, &recorder{}, func(o *Options) { o.ExitWait = 20 * time.Millisecond })
	if _, err := u.Install(context.Background()); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for u.Status().Phase == Installing && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if s := u.Status(); s.Phase != Ready {
		t.Fatalf("%+v", s)
	}
	if got := heldOn(t, dir).InstalledOnQuit; got != "" {
		t.Fatalf("updater.json still holds %q", got)
	}
}

// The reason quotes only the helper's outcome lines, the last one.
func TestTheHelperOutcomeIsTheLastOutcomeLine(t *testing.T) {
	dir := t.TempDir()
	u := &Updater{o: Options{Dir: dir}}
	if got := u.helperOutcome(); got != "" {
		t.Fatalf("no log: %q", got)
	}
	log := "x helper: waiting for KubeTower (pid 4) to exit\n" +
		"x helper: move failed (try 1): in use\n" +
		"x helper: not moved: the old executable is still in place\n" +
		"x helper: starting C:\\kt\\kubetower.exe\n"
	if err := os.WriteFile(filepath.Join(dir, installLog), []byte(log), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := u.helperOutcome(); got != "not moved: the old executable is still in place" {
		t.Fatalf("got %q", got)
	}
	if got := notInstalledReason(""); got != errNotInstalledOnQuit.Error() {
		t.Fatalf("no outcome: %q", got)
	}
}
