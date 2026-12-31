package extras

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/thonicdev/kubetower/internal/statefile"
)

// One switch per extension, for every cluster, and the settings each kept
// where they say: what this file holds, and the conversion of a file written
// when everything was per cluster.

const alpha, beta, gamma = "alpha", "beta", "gamma"

func threeClusters() []string { return []string{alpha, beta, gamma} }

// readDoc reads the file a store in dir wrote.
func readDoc(t *testing.T, dir string) stored {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, FileName))
	if err != nil {
		t.Fatal(err)
	}
	var doc stored
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	return doc
}

// stateDir writes a state file into a fresh directory.
func stateDir(t *testing.T, body string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, FileName), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestOneSwitchServesEveryClusterIncludingOneAddedLater(t *testing.T) {
	dir := t.TempDir()
	s := New(dir, threeClusters(), nil)
	if err := s.Set(Alfa, true); err != nil {
		t.Fatal(err)
	}
	if !s.Enabled(Alfa) || s.Enabled(Bravo) {
		t.Fatalf("alfa %v, bravo %v", s.Enabled(Alfa), s.Enabled(Bravo))
	}
	// A cluster the kubeconfig gains after the switch was set: the store has
	// no cluster axis for the switch, so a restart with four is the same.
	again := New(dir, append(threeClusters(), "delta-cluster"), nil)
	if !again.Enabled(Alfa) {
		t.Error("the switch did not survive a restart with a cluster added")
	}
	for _, row := range again.State("delta-cluster") {
		if row.Key == Alfa && !row.On {
			t.Error("a cluster added later does not see the switch")
		}
	}
	doc := readDoc(t, dir)
	if doc.Format != formatGlobal || !doc.Extensions[Alfa] || doc.On != nil {
		t.Errorf("the file is %+v", doc)
	}
}

func TestTurningOffIsWrittenAsAChoice(t *testing.T) {
	dir := t.TempDir()
	s := New(dir, nil, nil)
	if err := s.Set(Alfa, true); err != nil {
		t.Fatal(err)
	}
	if err := s.Set(Alfa, false); err != nil {
		t.Fatal(err)
	}
	if on, chosen := readDoc(t, dir).Extensions[Alfa]; on || !chosen {
		t.Errorf("off is written as %v, chosen %v", on, chosen)
	}
}

func TestSettingsAreKeptWhereTheySay(t *testing.T) {
	dir := t.TempDir()
	s := New(dir, threeClusters(), nil)
	// echoColumn is kept for every cluster: written through alpha, read on
	// gamma.
	if err := s.SetSetting(alpha, Echo, echoColumn, false); err != nil {
		t.Fatal(err)
	}
	if s.Setting(gamma, Echo, echoColumn) || s.Setting("", Echo, echoColumn) {
		t.Error("a setting for every cluster is not read on every cluster")
	}
	// echoCompact is per cluster: on alpha only.
	if err := s.SetSetting(alpha, Echo, echoCompact, true); err != nil {
		t.Fatal(err)
	}
	if !s.Setting(alpha, Echo, echoCompact) || s.Setting(beta, Echo, echoCompact) {
		t.Error("a per-cluster setting leaked to another cluster")
	}
	if err := s.SetSetting("", Echo, echoCompact, true); err == nil {
		t.Error("a per-cluster setting was written with no cluster")
	}
	// The same for lines of text.
	if err := s.SetText(alpha, Foxtrot, foxtrotImage, "img@sha256:1"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetText(beta, Foxtrot, foxtrotServer, "beta-server"); err != nil {
		t.Fatal(err)
	}
	if s.Text(gamma, Foxtrot, foxtrotImage) != "img@sha256:1" || s.Text(alpha, Foxtrot, foxtrotServer) != "" ||
		s.Text(beta, Foxtrot, foxtrotServer) != "beta-server" {
		t.Error("text settings are not kept where they say")
	}

	doc := readDoc(t, dir)
	if doc.Shared[Echo][echoColumn] || !doc.Settings[alpha][Echo][echoCompact] ||
		doc.SharedTexts[Foxtrot][foxtrotImage] != "img@sha256:1" || doc.Texts[beta][Foxtrot][foxtrotServer] != "beta-server" {
		t.Errorf("the file is %+v", doc)
	}
	if _, perCluster := doc.Settings[alpha][Echo][echoColumn]; perCluster {
		t.Error("a setting for every cluster was written under a cluster")
	}
	if again := New(dir, nil, nil); again.Setting(beta, Echo, echoColumn) || !again.Setting(alpha, Echo, echoCompact) {
		t.Error("the settings did not survive a restart")
	}
}

// The conversion the issue asks for: on for one of three clusters gives On,
// off everywhere gives Off, per-cluster settings stay as they were, a setting
// for every cluster takes the first cluster's value in kubeconfig order, and a
// second start changes nothing.
func TestAPerClusterFileIsConvertedOnceAndReadBack(t *testing.T) {
	dir := stateDir(t, `{"format":2,
	  "on":{"alpha":{"alfa":false,"bravo":false},"beta":{"alfa":true},"gamma":{"bravo":false},"gone":{"zulu":true}},
	  "settings":{"gamma":{"echo":{"list-column":true,"compact":true}},"beta":{"echo":{"list-column":false}},
	              "gone":{"zulu":{"x":true}}},
	  "texts":{"beta":{"foxtrot":{"server":"beta-server","image":"beta-img"}},"alpha":{"foxtrot":{"image":"alpha-img"}}}}`)
	var said []string
	logf := func(f string, a ...any) { said = append(said, f) }
	// Kubeconfig order beta, gamma, alpha: beta set list-column first.
	s := New(dir, []string{beta, gamma, alpha}, logf)
	if !s.Enabled(Alfa) || s.Enabled(Bravo) {
		t.Errorf("alfa %v (on for one of three), bravo %v (off everywhere)", s.Enabled(Alfa), s.Enabled(Bravo))
	}
	if s.Setting(alpha, Echo, echoColumn) {
		t.Error("list-column did not take beta's value, the first in kubeconfig order")
	}
	if !s.Setting(gamma, Echo, echoCompact) || s.Setting(beta, Echo, echoCompact) {
		t.Error("a per-cluster setting was not kept as it was")
	}
	if s.Text(gamma, Foxtrot, foxtrotImage) != "beta-img" || s.Text(beta, Foxtrot, foxtrotServer) != "beta-server" {
		t.Errorf("texts: image %q, server %q", s.Text(gamma, Foxtrot, foxtrotImage), s.Text(beta, Foxtrot, foxtrotServer))
	}

	doc := readDoc(t, dir)
	if doc.Format != formatGlobal || doc.On != nil || !doc.Extensions[Alfa] || doc.Extensions[Bravo] ||
		!doc.Extensions["zulu"] || !doc.Settings["gone"]["zulu"]["x"] {
		t.Fatalf("the file was rewritten as %+v", doc)
	}
	if !strings.Contains(strings.Join(said, "\n"), "converted to one switch per extension") {
		t.Errorf("the conversion was not said: %q", said)
	}

	// A second start finds the current format and leaves the file alone.
	before, _ := os.ReadFile(filepath.Join(dir, FileName))
	said = nil
	again := New(dir, []string{alpha, beta, gamma}, logf)
	after, _ := os.ReadFile(filepath.Join(dir, FileName))
	if string(before) != string(after) || !again.Enabled(Alfa) || again.Setting(alpha, Echo, echoColumn) {
		t.Error("a second start changed something")
	}
	if strings.Contains(strings.Join(said, "\n"), "converted") {
		t.Error("a file in the current format was converted again")
	}
}

func TestTheOldestFormatsGlobalSwitchBecomesOn(t *testing.T) {
	dir := stateDir(t, `{"enabled":{"alfa":true,"bravo":false},"off":{"alpha":{"alfa":true}}}`)
	s := New(dir, nil, nil)
	if !s.Enabled(Alfa) || s.Enabled(Bravo) {
		t.Errorf("alfa %v, bravo %v", s.Enabled(Alfa), s.Enabled(Bravo))
	}
	if readDoc(t, dir).Format != formatGlobal {
		t.Error("the oldest format was not rewritten")
	}
}

func TestKTExtrasPinsGloballyPerExtension(t *testing.T) {
	t.Setenv(EnvExtras, "alfa,bravo=off")
	s := New(t.TempDir(), threeClusters(), nil)
	if !s.Enabled(Alfa) || s.Enabled(Bravo) || !s.Pinned(Alfa) || !s.Pinned(Bravo) || s.Pinned(Charlie) {
		t.Fatalf("alfa %v/%v, bravo %v/%v", s.Enabled(Alfa), s.Pinned(Alfa), s.Enabled(Bravo), s.Pinned(Bravo))
	}
	if err := s.Set(Bravo, true); !errors.Is(err, ErrPinned) {
		t.Errorf("a pinned switch moved: %v", err)
	}
	if err := s.Set(Charlie, true); err != nil || !s.Enabled(Charlie) {
		t.Errorf("an unpinned switch did not move: %v", err)
	}
}

func TestUnderTheServerProfileTheChartsValuesAreTheSwitch(t *testing.T) {
	t.Setenv(EnvExtras, "alfa,echo")
	s := New(t.TempDir(), []string{"in-cluster"}, nil, InCluster())
	if !s.Enabled(Alfa) || s.Enabled(Bravo) {
		t.Fatalf("alfa %v, bravo %v", s.Enabled(Alfa), s.Enabled(Bravo))
	}
	for _, key := range []string{Alfa, Bravo} {
		if !s.Pinned(key) {
			t.Errorf("%s's switch is not read-only", key)
		}
	}
	if err := s.Set(Alfa, false); !errors.Is(err, ErrPinned) {
		t.Errorf("Settings turned off what the values turn on: %v", err)
	}
	if err := s.Set(Bravo, true); !errors.Is(err, ErrNotInValues) {
		t.Errorf("Settings turned on what the values do not name: %v", err)
	}
	// One person's `use` on one cluster does not reach a setting for every
	// cluster; a per-cluster one is still theirs.
	if err := s.SetSetting("in-cluster", Echo, echoColumn, false); !errors.Is(err, ErrSharedInCluster) {
		t.Errorf("a setting for every cluster was written: %v", err)
	}
	if err := s.SetSetting("in-cluster", Echo, echoCompact, true); err != nil {
		t.Errorf("a per-cluster setting was refused: %v", err)
	}
	for _, row := range s.State("in-cluster") {
		switch row.Key {
		case Alfa:
			if !row.On || row.Note != InValues {
				t.Errorf("alfa row %+v", row)
			}
		case Bravo:
			if row.On || row.Allowed || row.Note != NotInValues {
				t.Errorf("bravo row %+v", row)
			}
		}
	}
}

// Every conversion keeps the file it converts, so going back to a build that
// reads only the per-cluster format has something to put back: after a
// downgrade, the copy put back and changed, and an upgrade again, the copy is
// the changed file, not the first one.
func TestEveryConversionKeepsTheFileItConverts(t *testing.T) {
	original := `{"format":2,"on":{"alpha":{"alfa":true}}}`
	dir := stateDir(t, original)
	New(dir, threeClusters(), nil)
	kept, err := os.ReadFile(filepath.Join(dir, BeforeGlobalName))
	if err != nil || string(kept) != original {
		t.Fatalf("the original kept as %q, %v", kept, err)
	}
	changed := `{"format":2,"on":{"alpha":{"alfa":true},"beta":{"bravo":true}}}`
	if err := os.WriteFile(filepath.Join(dir, FileName), []byte(changed), 0o600); err != nil {
		t.Fatal(err)
	}
	New(dir, threeClusters(), nil)
	second, _ := os.ReadFile(filepath.Join(dir, BeforeGlobalName))
	if string(second) != changed {
		t.Errorf("the second conversion kept %q, want the file it converted, %q", second, changed)
	}
	// The converted file is never converted again: a start on it leaves the
	// copy as it is.
	New(dir, threeClusters(), nil)
	if again, _ := os.ReadFile(filepath.Join(dir, BeforeGlobalName)); string(again) != string(second) {
		t.Errorf("a start on the converted file replaced the copy with %q", again)
	}
	// The first copy is not lost with it: it is kept under a dated name, the
	// only record left of its choices after a downgrade rewrote the file.
	dated, _ := filepath.Glob(filepath.Join(dir, "extras.per-cluster.*.json"))
	if len(dated) != 1 {
		t.Fatalf("dated copies %v, want one", dated)
	}
	if first, _ := os.ReadFile(dated[0]); string(first) != original {
		t.Errorf("the dated copy holds %q, want the first file, %q", first, original)
	}
}

// A file that holds no choice - `{}`, `null`, a format of 0 - is converted to
// nothing on, and never replaces a copy that holds some.
func TestAFileWithNoChoiceNeverReplacesTheCopy(t *testing.T) {
	original := `{"format":2,"on":{"alpha":{"alfa":true}}}`
	for _, empty := range []string{`{}`, `null`, `{"format":0}`, `{"format":-1}`, `{"format":2}`} {
		t.Run(empty, func(t *testing.T) {
			dir := stateDir(t, original)
			New(dir, threeClusters(), nil)
			if err := os.WriteFile(filepath.Join(dir, FileName), []byte(empty), 0o600); err != nil {
				t.Fatal(err)
			}
			if s := New(dir, threeClusters(), nil); s.Enabled(Alfa) {
				t.Error("a file with no choice turned alfa on")
			}
			if kept, _ := os.ReadFile(filepath.Join(dir, BeforeGlobalName)); string(kept) != original {
				t.Errorf("the copy became %q", kept)
			}
		})
	}
}

// A file to convert that holds a choice, in whatever field and with or
// without a format number, is kept before it is rewritten, and the log says
// so; one that holds none is not, and the log does not claim a copy.
func TestEveryFileWithAChoiceIsKeptAndTheLogSaysOnlyWhatWasDone(t *testing.T) {
	for _, body := range []string{
		`{"extensions":{"alfa":true}}`,
		`{"shared":{"alfa":{"x":true}}}`,
		`{"sharedTexts":{"alfa":{"x":"y"}}}`,
		`{"settings":{"alpha":{"alfa":{"x":true}}}}`,
		`{"texts":{"alpha":{"alfa":{"x":"y"}}}}`,
		`{"pages":{"alpha":{"apps":true}}}`,
		`{"on":{"alpha":{"alfa":true}}}`,
		`{"enabled":{"alfa":true}}`,
		`{"off":{"alpha":{"alfa":true}}}`,
		// Names this build does not know: a typo, and a field of some other build.
		`{"extension":{"alfa":true}}`,
		`{"format":0,"future":{"x":1}}`,
	} {
		t.Run(body, func(t *testing.T) {
			dir := stateDir(t, body)
			var said []string
			New(dir, threeClusters(), func(f string, a ...any) { said = append(said, fmt.Sprintf(f, a...)) })
			if kept, err := os.ReadFile(filepath.Join(dir, BeforeGlobalName)); err != nil || string(kept) != body {
				t.Errorf("kept as %q, %v", kept, err)
			}
			if !strings.Contains(strings.Join(said, "\n"), "the original kept as") {
				t.Errorf("the log does not say where it is kept: %q", said)
			}
		})
	}
	for _, body := range []string{`{}`, `null`, `{"format":0}`, `{"format":2}`} {
		t.Run(body, func(t *testing.T) {
			dir := stateDir(t, body)
			var said []string
			New(dir, threeClusters(), func(f string, a ...any) { said = append(said, fmt.Sprintf(f, a...)) })
			if strings.Contains(strings.Join(said, "\n"), "kept as") {
				t.Errorf("the log claims a copy of a file with no choice: %q", said)
			}
			if _, err := os.Stat(filepath.Join(dir, BeforeGlobalName)); !os.IsNotExist(err) {
				t.Errorf("a file with no choice was copied: %v", err)
			}
		})
	}
}

// A copy that cannot be written stops the conversion's rewrite, which comes
// after it, and every later write until it can be: the per-cluster file is
// never replaced without its copy.
func TestNoConversionReplacesTheFileWithoutItsCopy(t *testing.T) {
	original := `{"format":2,"on":{"alpha":{"alfa":true}}}`
	dir := stateDir(t, original)
	refuseCopies(t, func(string) bool { return true })
	var said []string
	s := New(dir, threeClusters(), func(f string, a ...any) { said = append(said, fmt.Sprintf(f, a...)) })
	if now, _ := os.ReadFile(filepath.Join(dir, FileName)); string(now) != original {
		t.Fatalf("the file was rewritten without its copy: %q", now)
	}
	if err := s.Set(Bravo, true); !errors.Is(err, statefile.ErrNotSaved) {
		t.Errorf("a switch over the per-cluster file without its copy answered %v, want ErrNotSaved", err)
	}
	if now, _ := os.ReadFile(filepath.Join(dir, FileName)); string(now) != original {
		t.Fatalf("a switch rewrote the file without its copy: %q", now)
	}
	writeCopy = statefile.Write
	if err := s.Set(Bravo, true); err != nil {
		t.Fatal(err)
	}
	if kept, _ := os.ReadFile(filepath.Join(dir, BeforeGlobalName)); string(kept) != original {
		t.Errorf("kept as %q", kept)
	}
	if doc := readDoc(t, dir); doc.Format != formatGlobal || !doc.Extensions[Bravo] || !doc.Extensions[Alfa] {
		t.Errorf("rewritten as %+v", doc)
	}
	keptLine := "converted from is kept as " + BeforeGlobalName
	if n := strings.Count(strings.Join(said, "\n"), keptLine); n != 1 {
		t.Errorf("the log names the copy %d times after the retry, want once: %q", n, said)
	}
	// Kept once: a later switch does not write the copy again, over whatever
	// was put there since.
	later := `{"format":2,"on":{"alpha":{"charlie":true}}}`
	if err := os.WriteFile(filepath.Join(dir, BeforeGlobalName), []byte(later), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.Set(Charlie, true); err != nil {
		t.Fatal(err)
	}
	if kept, _ := os.ReadFile(filepath.Join(dir, BeforeGlobalName)); string(kept) != later {
		t.Errorf("a switch after the copy was made wrote it again: %q", kept)
	}
	if dated := datedCopies(t, dir); len(dated) != 0 {
		t.Errorf("a switch after the copy was made dated one: %v", dated)
	}
}

// What stands at the copy's name cannot be read, and the dated name cannot be
// written either: the save is refused and the file is left as it was, until a
// copy can be made.
func TestNoConversionReplacesTheFileWhenTheDatedCopyFailsToo(t *testing.T) {
	dir := stateDir(t, convertFile)
	if err := os.Mkdir(filepath.Join(dir, BeforeGlobalName), 0o700); err != nil {
		t.Fatal(err)
	}
	refuseCopies(t, func(string) bool { return true })
	var said []string
	s := New(dir, threeClusters(), func(f string, a ...any) { said = append(said, fmt.Sprintf(f, a...)) })
	if now, _ := os.ReadFile(filepath.Join(dir, FileName)); string(now) != convertFile {
		t.Fatalf("the file was rewritten without a copy: %q", now)
	}
	if err := s.Set(Bravo, true); !errors.Is(err, statefile.ErrNotSaved) {
		t.Errorf("the switch answered %v, want ErrNotSaved", err)
	}
	if now, _ := os.ReadFile(filepath.Join(dir, FileName)); string(now) != convertFile {
		t.Fatalf("a switch rewrote the file without a copy: %q", now)
	}
	writeCopy = statefile.Write
	if err := s.Set(Bravo, true); err != nil {
		t.Fatal(err)
	}
	paths, _ := filepath.Glob(filepath.Join(dir, "extras.per-cluster.*.json"))
	if len(paths) != 1 {
		t.Fatalf("dated copies %v, want one", paths)
	}
	if kept, _ := os.ReadFile(paths[0]); string(kept) != convertFile {
		t.Errorf("the dated copy holds %q, want the file converted", kept)
	}
	if !strings.Contains(strings.Join(said, "\n"), "converted from is kept as "+filepath.Base(paths[0])) {
		t.Errorf("the log does not name the dated copy after the retry: %q", said)
	}
}

// The search for a dated copy lists maxListed entries and no more. The order
// of a listing is the file system's, so each file is looked for in turn: as
// many are found as the bound allows.
func TestTheSearchForADatedCopyIsBounded(t *testing.T) {
	const files = 8
	dir := t.TempDir()
	content := func(i int) []byte { return fmt.Appendf(nil, "copy %d", i) }
	for i := range files {
		name := fmt.Sprintf("%s2026010%dT000000.000000000Z.json", datedPrefix, i+1)
		if err := os.WriteFile(filepath.Join(dir, name), content(i), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	found := func() int {
		n := 0
		for i := range files {
			if datedCopy(dir, datedPrefix, content(i)) != "" {
				n++
			}
		}
		return n
	}
	if n := found(); n != files {
		t.Errorf("%d of %d found under the ordinary bound", n, files)
	}
	ordinary := maxListed
	t.Cleanup(func() { maxListed = ordinary })
	for _, bound := range []int{1, 5} {
		maxListed = bound
		if n := found(); n != bound {
			t.Errorf("%d found with a bound of %d", n, bound)
		}
	}
}

// refuseCopies makes writing a copy fail for the names refused, until the
// test ends or puts writeCopy back.
func refuseCopies(t *testing.T, refused func(name string) bool) {
	t.Helper()
	writeCopy = func(path string, data []byte) error {
		if refused(filepath.Base(path)) {
			return fmt.Errorf("%w: %s is busy", statefile.ErrNotSaved, path)
		}
		return statefile.Write(path, data)
	}
	t.Cleanup(func() { writeCopy = statefile.Write })
}

// datedCopies is the dated copies in dir, name to content.
func datedCopies(t *testing.T, dir string) map[string]string {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(dir, "extras.per-cluster.*.json"))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, path := range paths {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		out[filepath.Base(path)] = string(raw)
	}
	return out
}

const (
	earlierFile = `{"format":2,"on":{"beta":{"bravo":true}}}`
	convertFile = `{"format":2,"on":{"alpha":{"alfa":true}}}`
)

// What stands at the copy's name and cannot be read as a file is never
// replaced: the file being converted is kept under a dated name, the log says
// which, and the conversion goes on.
func TestACopyThatCannotBeReadIsLeftAndTheOriginalIsDated(t *testing.T) {
	for name, c := range map[string]struct {
		put   func(t *testing.T, copyPath string)
		still func(t *testing.T, copyPath string)
	}{
		"mode 000": {
			put: func(t *testing.T, copyPath string) {
				if os.Geteuid() <= 0 {
					t.Skip("a mode does not stop this user from reading")
				}
				if err := os.WriteFile(copyPath, []byte(earlierFile), 0o000); err != nil {
					t.Fatal(err)
				}
			},
			still: func(t *testing.T, copyPath string) {
				if err := os.Chmod(copyPath, 0o600); err != nil {
					t.Fatal(err)
				}
				if held, _ := os.ReadFile(copyPath); string(held) != earlierFile {
					t.Errorf("the unreadable copy now holds %q", held)
				}
			},
		},
		"a directory": {
			put: func(t *testing.T, copyPath string) {
				if err := os.Mkdir(copyPath, 0o700); err != nil {
					t.Fatal(err)
				}
			},
			still: func(t *testing.T, copyPath string) {
				if info, err := os.Lstat(copyPath); err != nil || !info.IsDir() {
					t.Errorf("the directory was replaced: %v, %v", info, err)
				}
			},
		},
		"a link": {
			put: func(t *testing.T, copyPath string) {
				target := filepath.Join(t.TempDir(), "elsewhere.json")
				if err := os.WriteFile(target, []byte(earlierFile), 0o600); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(target, copyPath); err != nil {
					t.Skipf("no links here: %v", err)
				}
			},
			still: func(t *testing.T, copyPath string) {
				if info, err := os.Lstat(copyPath); err != nil || info.Mode()&os.ModeSymlink == 0 {
					t.Errorf("the link was replaced: %v, %v", info, err)
				}
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			dir := stateDir(t, convertFile)
			copyPath := filepath.Join(dir, BeforeGlobalName)
			c.put(t, copyPath)
			var said []string
			s := New(dir, threeClusters(), func(f string, a ...any) { said = append(said, fmt.Sprintf(f, a...)) })
			if !s.Enabled(Alfa) || readDoc(t, dir).Format != formatGlobal {
				t.Error("the file was not converted")
			}
			c.still(t, copyPath)
			paths, _ := filepath.Glob(filepath.Join(dir, "extras.per-cluster.*.json"))
			if len(paths) != 1 {
				t.Fatalf("dated copies %v, want one", paths)
			}
			if kept, _ := os.ReadFile(paths[0]); string(kept) != convertFile {
				t.Errorf("the dated copy holds %q, want the file converted", kept)
			}
			log := strings.Join(said, "\n")
			if !strings.Contains(log, "cannot be read") ||
				!strings.Contains(log, "the original kept as "+filepath.Base(paths[0])) {
				t.Errorf("the log does not name the dated copy: %q", said)
			}
		})
	}
}

// A copy that reads but cannot be replaced is dated once, however many times
// the conversion is tried again, and the log names the dated file once.
func TestARetryWritesNoSecondDatedCopy(t *testing.T) {
	dir := stateDir(t, convertFile)
	copyPath := filepath.Join(dir, BeforeGlobalName)
	if err := os.WriteFile(copyPath, []byte(earlierFile), 0o600); err != nil {
		t.Fatal(err)
	}
	// Neither counts as the dated copy: a link to the same content, and a file
	// of the same size that holds something else.
	if err := os.Symlink(copyPath, filepath.Join(dir, "extras.per-cluster.20260101T000000.000000000Z.json")); err != nil {
		t.Logf("no links here, so that one is not tried: %v", err)
	}
	other := strings.Repeat("x", len(earlierFile))
	if err := os.WriteFile(filepath.Join(dir, "extras.per-cluster.20260102T000000.000000000Z.json"),
		[]byte(other), 0o600); err != nil {
		t.Fatal(err)
	}
	refuseCopies(t, func(name string) bool { return name == BeforeGlobalName })
	var said []string
	say := func(f string, a ...any) { said = append(said, fmt.Sprintf(f, a...)) }
	s := New(dir, threeClusters(), say)
	for i := range 5 {
		if err := s.Set(Bravo, i%2 == 0); !errors.Is(err, statefile.ErrNotSaved) {
			t.Fatalf("switch %d answered %v, want ErrNotSaved", i, err)
		}
	}
	New(dir, threeClusters(), say)
	dated := datedCopies(t, dir)
	delete(dated, "extras.per-cluster.20260101T000000.000000000Z.json")
	delete(dated, "extras.per-cluster.20260102T000000.000000000Z.json")
	if len(dated) != 1 {
		t.Fatalf("dated copies %v, want one", dated)
	}
	for name, held := range dated {
		if held != earlierFile {
			t.Errorf("%s holds %q, want the copy that was there", name, held)
		}
		if n := strings.Count(strings.Join(said, "\n"), "now kept as "+name); n != 1 {
			t.Errorf("the log names %s %d times, want once: %q", name, n, said)
		}
	}
	if held, _ := os.ReadFile(copyPath); string(held) != earlierFile {
		t.Errorf("the copy became %q", held)
	}
}

// The copy already there is the file being converted: nothing is written,
// under either name.
func TestAnEqualCopyIsNotDated(t *testing.T) {
	dir := stateDir(t, convertFile)
	if err := os.WriteFile(filepath.Join(dir, BeforeGlobalName), []byte(convertFile), 0o600); err != nil {
		t.Fatal(err)
	}
	refuseCopies(t, func(string) bool { return true })
	New(dir, threeClusters(), nil)
	if readDoc(t, dir).Format != formatGlobal {
		t.Error("the file was not converted")
	}
	writeCopy = statefile.Write
	if dated := datedCopies(t, dir); len(dated) != 0 {
		t.Errorf("an equal copy was dated: %v", dated)
	}
}

// A dated copy that cannot be written stops the conversion: the copy it was
// to keep is not replaced, nor the file.
func TestNoCopyIsReplacedWithoutItsDatedOne(t *testing.T) {
	dir := stateDir(t, convertFile)
	copyPath := filepath.Join(dir, BeforeGlobalName)
	if err := os.WriteFile(copyPath, []byte(earlierFile), 0o600); err != nil {
		t.Fatal(err)
	}
	refuseCopies(t, func(name string) bool { return name != BeforeGlobalName })
	s := New(dir, threeClusters(), nil)
	if err := s.Set(Bravo, true); !errors.Is(err, statefile.ErrNotSaved) {
		t.Errorf("the switch answered %v, want ErrNotSaved", err)
	}
	if held, _ := os.ReadFile(copyPath); string(held) != earlierFile {
		t.Errorf("the copy was replaced with no dated one: %q", held)
	}
	if now, _ := os.ReadFile(filepath.Join(dir, FileName)); string(now) != convertFile {
		t.Errorf("the file was rewritten: %q", now)
	}
}

// A file this build cannot read is never written over at start-up; the first
// switch pressed keeps it beside the new one.
func TestAnUnreadableOrNewerFileIsKeptBeforeItIsReplaced(t *testing.T) {
	for name, body := range map[string]string{
		"unparsable": `{"format":3,"extensions":{"alfa":tru`,
		"newer":      `{"format":9,"extensions":{"alfa":true},"future":{}}`,
	} {
		t.Run(name, func(t *testing.T) {
			dir := stateDir(t, body)
			var said []string
			s := New(dir, threeClusters(), func(f string, a ...any) { said = append(said, f) })
			if s.Enabled(Alfa) {
				t.Error("a file this build cannot read turned something on")
			}
			if now, _ := os.ReadFile(filepath.Join(dir, FileName)); string(now) != body {
				t.Fatalf("the file was rewritten at start-up: %q", now)
			}
			if _, err := os.Stat(filepath.Join(dir, UnreadableName)); !os.IsNotExist(err) {
				t.Fatalf("a copy was made before anything was pressed: %v", err)
			}
			if !strings.Contains(strings.Join(said, "\n"), "kept as") {
				t.Errorf("nothing said where it will be kept: %q", said)
			}
			if err := s.Set(Bravo, true); err != nil {
				t.Fatal(err)
			}
			if kept, _ := os.ReadFile(filepath.Join(dir, UnreadableName)); string(kept) != body {
				t.Errorf("kept as %q", kept)
			}
			if doc := readDoc(t, dir); doc.Format != formatGlobal || !doc.Extensions[Bravo] {
				t.Errorf("rewritten as %+v", doc)
			}
		})
	}
}

// The oldest format's per-cluster off, on every cluster, is off.
func TestTheOldestFormatsSwitchOffOnEveryClusterStaysOff(t *testing.T) {
	dir := stateDir(t, `{"enabled":{"alfa":true,"bravo":true},
	  "off":{"alpha":{"alfa":true,"bravo":true},"beta":{"alfa":true},"gamma":{"alfa":true}}}`)
	s := New(dir, threeClusters(), nil)
	if s.Enabled(Alfa) || !s.Enabled(Bravo) {
		t.Errorf("alfa %v (off on all three), bravo %v (off on one)", s.Enabled(Alfa), s.Enabled(Bravo))
	}
	if offEverywhere(map[string]map[string]bool{"x": {Alfa: true}}, Alfa, nil) {
		t.Error("with no kubeconfig, every cluster is not known, and the switch was turned off")
	}
}

// A per-cluster file read with no cluster known waits for them, takes no change
// meanwhile, and is then converted as it would have been at a start with them.
func TestAPerClusterFileWaitsForTheClusters(t *testing.T) {
	const old = `{"enabled":{"alfa":true,"bravo":true},"off":{"alpha":{"alfa":true}}}`
	dir := stateDir(t, old)
	s := New(dir, nil, nil, AwaitClusters())
	kept := func() string {
		raw, err := os.ReadFile(filepath.Join(dir, FileName))
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	if err := s.Set(Charlie, true); !errors.Is(err, ErrFileUnread) || s.Enabled(Charlie) {
		t.Errorf("a change before the conversion: %v, charlie %v", err, s.Enabled(Charlie))
	}
	s.ClustersKnown(nil)
	if kept() != old {
		t.Fatalf("the file is %s before any cluster is known", kept())
	}

	s.ClustersKnown([]string{alpha})
	if s.Enabled(Alfa) || !s.Enabled(Bravo) || readDoc(t, dir).Format != formatGlobal {
		t.Errorf("alfa %v, bravo %v, file %s", s.Enabled(Alfa), s.Enabled(Bravo), kept())
	}
	if raw, err := os.ReadFile(filepath.Join(dir, BeforeGlobalName)); err != nil || string(raw) != old {
		t.Errorf("the original is not kept: %q (%v)", raw, err)
	}
	if err := s.Set(Charlie, true); err != nil || !s.Enabled(Charlie) {
		t.Errorf("a change after it: %v", err)
	}
	// The first clusters are the ones: a later list converts nothing again.
	after := kept()
	s.ClustersKnown([]string{beta})
	if kept() != after {
		t.Errorf("the file changed again: %s", kept())
	}
}

// Nothing waits where a cluster is known, or where the file is in the current
// format or holds nothing.
func TestOnlyAPerClusterFileWithNoClusterWaits(t *testing.T) {
	for body, clusters := range map[string][]string{
		`{"enabled":{"alfa":true}}`:               {alpha},
		`{"format":3,"extensions":{"alfa":true}}`: nil,
		`{}`: nil,
	} {
		s := New(stateDir(t, body), clusters, nil, AwaitClusters())
		if err := s.Set(Charlie, true); err != nil {
			t.Errorf("%s with %v: %v", body, clusters, err)
		}
	}
}
