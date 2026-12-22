package custom

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/thonicdev/kubetower/internal/statefile"
)

// version returns the valid manifest at another version, with change applied.
func version(t *testing.T, v string, change func(m map[string]any)) []byte {
	t.Helper()
	return edit(t, func(m map[string]any) {
		m["version"] = v
		if change != nil {
			change(m)
		}
	})
}

func install(t *testing.T, s *Store, raw []byte) Extra {
	t.Helper()
	e, err := s.Install(raw)
	if err != nil {
		t.Fatalf("Install: %v", err)
	}
	return e
}

func only(t *testing.T, s *Store) Extra {
	t.Helper()
	all := s.Load()
	if len(all) != 1 {
		t.Fatalf("Load found %d extras, want 1: %+v", len(all), all)
	}
	return all[0]
}

func TestAnInstalledManifestLoads(t *testing.T) {
	dir := t.TempDir()
	raw := []byte(validManifest)
	install(t, Open(dir, t.Logf), raw)

	path := filepath.Join(dir, "extras", "ingress-latency", "1.0.0", "manifest.json")
	onDisk, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("the manifest is not at %s: %v", path, err)
	}
	if string(onDisk) != validManifest {
		t.Error("the manifest on disk is not the bytes installed")
	}
	var state stateDoc
	stateRaw, err := os.ReadFile(filepath.Join(dir, FileName))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(stateRaw, &state); err != nil {
		t.Fatal(err)
	}
	if got := state.Extras["ingress-latency"]; got.Version != "1.0.0" || got.SHA256 != Hash(raw) {
		t.Errorf("the state file pins %+v, want 1.0.0 at %s", got, Hash(raw))
	}

	// Read again by a new process.
	e := only(t, Open(dir, t.Logf))
	if e.State != StateActive || e.Manifest == nil || e.Manifest.Name != "Ingress latency" || e.Update != nil {
		t.Errorf("Load: %+v", e)
	}
}

func TestAnInvalidManifestIsNotInstalled(t *testing.T) {
	dir := t.TempDir()
	s := Open(dir, t.Logf)
	_, err := s.Install(edit(t, func(m map[string]any) { m["contract"] = 2 }))
	if !errors.Is(err, ErrInvalid) {
		t.Fatalf("Install: %v, want ErrInvalid", err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Errorf("a refused manifest left %d entries in the state directory", len(entries))
	}
	if got := s.Load(); len(got) != 0 {
		t.Errorf("Load: %+v", got)
	}
}

// A file changed on disk after install is refused and marked modified, by
// this process and by the next one.
func TestAChangedFileIsRefusedAndMarkedModified(t *testing.T) {
	dir := t.TempDir()
	s := Open(dir, t.Logf)
	install(t, s, []byte(validManifest))
	path := s.ManifestPath("ingress-latency", "1.0.0")
	// Still a valid manifest: only the pin tells.
	changed := strings.Replace(validManifest, `"Ingress latency"`, `"Ingress latency!"`, 1)
	if err := os.WriteFile(path, []byte(changed), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, store := range map[string]*Store{"this process": s, "the next": Open(dir, t.Logf)} {
		e := only(t, store)
		if e.State != StateModified || e.Manifest != nil {
			t.Errorf("%s: State %s, Manifest %v; want modified and none", name, e.State, e.Manifest)
		}
		if len(e.Reasons) != 1 || !strings.Contains(e.Reasons[0].Problem, Hash([]byte(validManifest))) {
			t.Errorf("%s: the reasons %v do not name the pinned sha256", name, e.Reasons)
		}
	}
}

func TestALostFileIsMissing(t *testing.T) {
	dir := t.TempDir()
	s := Open(dir, t.Logf)
	install(t, s, []byte(validManifest))
	if err := os.Remove(s.ManifestPath("ingress-latency", "1.0.0")); err != nil {
		t.Fatal(err)
	}
	if e := only(t, s); e.State != StateMissing || e.Manifest != nil {
		t.Errorf("Load: %+v", e)
	}
}

// A pinned file that the build no longer accepts - here a contract this build
// does not load, pinned by hand - is not loaded.
func TestAPinnedFileThatNoLongerValidatesIsInvalid(t *testing.T) {
	dir := t.TempDir()
	raw := edit(t, func(m map[string]any) { m["contract"] = 2 })
	s := Open(dir, t.Logf)
	if err := statefile.Write(s.ManifestPath("ingress-latency", "1.0.0"), raw); err != nil {
		t.Fatal(err)
	}
	writeState(t, dir, `{"format":1,"extras":{"ingress-latency":{"version":"1.0.0","sha256":"`+Hash(raw)+`"}}}`)
	e := only(t, Open(dir, t.Logf))
	if e.State != StateInvalid || e.Manifest != nil || len(e.Reasons) == 0 || e.Reasons[0].Path != "contract" {
		t.Errorf("Load: %+v", e)
	}
}

func writeState(t *testing.T, dir, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, FileName), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// The state file names paths: one naming a directory outside is not followed.
func TestAStateFileNamingAPathOutsideIsNotFollowed(t *testing.T) {
	dir := t.TempDir()
	outside := filepath.Join(dir, "outside", "1.0.0", "manifest.json")
	if err := statefile.Write(outside, []byte(validManifest)); err != nil {
		t.Fatal(err)
	}
	sum := Hash([]byte(validManifest))
	writeState(t, dir, `{"format":1,"extras":{
		"../../outside":{"version":"1.0.0","sha256":"`+sum+`"},
		"ingress-latency":{"version":"../../../outside/1.0.0","sha256":"`+sum+`"}}}`)
	for _, e := range Open(dir, t.Logf).Load() {
		if e.State != StateInvalid || e.Manifest != nil {
			t.Errorf("%q: %+v", e.ID, e)
		}
	}
}

// An update reading nothing new replaces the installed version.
func TestAnUpdateThatReadsNothingNewIsInstalled(t *testing.T) {
	s := Open(t.TempDir(), t.Logf)
	install(t, s, []byte(validManifest))
	// Fewer sources, a shorter window and another id for the same expression:
	// nothing new is read.
	e := install(t, s, version(t, "1.1.0", func(m map[string]any) {
		q := at(m, "sources", "prometheus", 0)
		q["range"], q["id"] = "1h", "p99-short"
		q["query"] = "histogram_quantile(0.99, sum by (le) (rate(nginx_ingress_controller_request_duration_seconds_bucket[5m])))"
		at(m, "views", 0)["source"] = "p99-short"
		delete(at(m, "sources"), "kinds")
		m["views"] = m["views"].([]any)[:3]
	}))
	if e.Version != "1.1.0" || e.State != StateActive || e.Update != nil {
		t.Fatalf("Install: %+v", e)
	}
	if got := only(t, s); got.Version != "1.1.0" || got.State != StateActive {
		t.Errorf("Load: %+v", got)
	}
}

// An update reading something the installed version did not is held, with the
// difference, until the person confirms it; the installed version stays.
func TestAWideningUpdateIsHeld(t *testing.T) {
	cases := []struct {
		name   string
		change func(m map[string]any)
		check  func(t *testing.T, d Diff)
	}{
		{"a new kind", func(m map[string]any) {
			at(m, "sources")["kinds"] = append(at(m, "sources")["kinds"].([]any),
				map[string]any{"id": "pods", "version": "v1", "resource": "pods"})
		}, func(t *testing.T, d Diff) {
			if len(d.AddedKinds) != 1 || d.AddedKinds[0].Resource != "pods" || len(d.AddedQueries) != 0 {
				t.Errorf("Diff: %+v", d)
			}
		}},
		{"a kind in every namespace", func(m map[string]any) {
			delete(at(m, "sources", "kinds", 0), "namespace")
		}, func(t *testing.T, d Diff) {
			if len(d.AddedKinds) != 1 || d.AddedKinds[0].Namespace != "" || len(d.RemovedKinds) != 0 {
				t.Errorf("Diff: %+v", d)
			}
		}},
		{"a new query", func(m map[string]any) {
			at(m, "sources")["prometheus"] = append(at(m, "sources")["prometheus"].([]any),
				map[string]any{"id": "errors", "query": `sum(rate(nginx_ingress_controller_requests{status=~"5.."}[5m]))`})
		}, func(t *testing.T, d Diff) {
			if len(d.AddedQueries) != 1 || d.AddedQueries[0].ID != "errors" {
				t.Errorf("Diff: %+v", d)
			}
		}},
		{"a query under an old id", func(m map[string]any) {
			at(m, "sources", "prometheus", 1)["query"] = "sum(rate(container_cpu_usage_seconds_total[5m]))"
		}, func(t *testing.T, d Diff) {
			if len(d.AddedQueries) != 1 || len(d.RemovedQueries) != 1 {
				t.Errorf("Diff: %+v", d)
			}
		}},
		{"a longer window", func(m map[string]any) {
			q := at(m, "sources", "prometheus", 0)
			q["range"], q["step"] = "1d", "5m"
		}, func(t *testing.T, d Diff) {
			if len(d.AddedQueries) != 1 || d.AddedQueries[0].Range != "1d" {
				t.Errorf("Diff: %+v", d)
			}
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := Open(t.TempDir(), t.Logf)
			// Installed: the kind in one namespace, so that every namespace widens it.
			install(t, s, edit(t, func(m map[string]any) { at(m, "sources", "kinds", 0)["namespace"] = "web" }))
			update := version(t, "1.1.0", func(m map[string]any) {
				at(m, "sources", "kinds", 0)["namespace"] = "web"
				c.change(m)
			})

			e := install(t, s, update)
			if e.Version != "1.0.0" || e.State != StateActive {
				t.Errorf("the installed version is %s %s, want 1.0.0 active", e.Version, e.State)
			}
			if e.Update == nil || e.Update.State != StateHeld || e.Update.Version != "1.1.0" ||
				e.Update.SHA256 != Hash(update) || e.Update.Manifest == nil || !e.Update.Diff.Widens() {
				t.Fatalf("the update is %+v, want 1.1.0 held", e.Update)
			}
			c.check(t, e.Update.Diff)

			// Held across a restart, and confirmed only as it was seen.
			s = Open(s.dir, t.Logf)
			if got := only(t, s); got.Version != "1.0.0" || got.Update == nil || got.Update.State != StateHeld {
				t.Fatalf("Load after a restart: %+v", got)
			}
			if _, err := s.Confirm("ingress-latency", "1.1.0", Hash([]byte(validManifest))); !errors.Is(err, ErrNothingHeld) {
				t.Errorf("Confirm with another sha256: %v, want ErrNothingHeld", err)
			}
			got, err := s.Confirm("ingress-latency", "1.1.0", Hash(update))
			if err != nil {
				t.Fatalf("Confirm: %v", err)
			}
			if got.Version != "1.1.0" || got.State != StateActive || got.Update != nil {
				t.Errorf("after Confirm: %+v", got)
			}
		})
	}
}

// A held update whose file changes is not confirmed.
func TestAChangedHeldUpdateIsNotConfirmed(t *testing.T) {
	s := Open(t.TempDir(), t.Logf)
	install(t, s, []byte(validManifest))
	update := version(t, "2.0.0", func(m map[string]any) {
		at(m, "sources")["kinds"] = []any{map[string]any{"id": "ingresses", "version": "v1", "resource": "pods"}}
	})
	install(t, s, update)
	if err := os.WriteFile(s.ManifestPath("ingress-latency", "2.0.0"), append(update, ' '), 0o600); err != nil {
		t.Fatal(err)
	}
	if e := only(t, s); e.Update == nil || e.Update.State != StateModified || e.Update.Manifest != nil {
		t.Errorf("Load: %+v", e.Update)
	}
	if _, err := s.Confirm("ingress-latency", "2.0.0", Hash(update)); !errors.Is(err, ErrModified) {
		t.Errorf("Confirm: %v, want ErrModified", err)
	}
	if e := only(t, s); e.Version != "1.0.0" {
		t.Errorf("the installed version is %s, want 1.0.0", e.Version)
	}
}

func TestAVersionIsNeverChanged(t *testing.T) {
	s := Open(t.TempDir(), t.Logf)
	install(t, s, []byte(validManifest))
	if e := install(t, s, []byte(validManifest)); e.State != StateActive {
		t.Errorf("installing the same bytes again: %+v", e)
	}
	if _, err := s.Install(version(t, "1.0.0", func(m map[string]any) { m["name"] = "Other" })); !errors.Is(err, ErrSameVersion) {
		t.Errorf("other bytes under 1.0.0: %v, want ErrSameVersion", err)
	}
	if _, err := s.Install(version(t, "0.9.0", nil)); !errors.Is(err, ErrNotNewer) {
		t.Errorf("0.9.0 over 1.0.0: %v, want ErrNotNewer", err)
	}
	if e := only(t, s); e.Version != "1.0.0" || e.SHA256 != Hash([]byte(validManifest)) {
		t.Errorf("Load: %+v", e)
	}
}

// A state file this build cannot read loads nothing and is not overwritten.
func TestAnUnreadableStateFileIsLeftAlone(t *testing.T) {
	for name, content := range map[string]string{
		"not JSON": "{",
		"newer":    `{"format":2,"extras":{}}`,
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			writeState(t, dir, content)
			s := Open(dir, t.Logf)
			if got := s.Load(); got != nil {
				t.Errorf("Load: %+v", got)
			}
			if _, err := s.Install([]byte(validManifest)); !errors.Is(err, ErrStateUnreadable) {
				t.Errorf("Install: %v, want ErrStateUnreadable", err)
			}
			if raw, _ := os.ReadFile(filepath.Join(dir, FileName)); string(raw) != content {
				t.Errorf("the state file now reads %q", raw)
			}
		})
	}
}

// Nil is the server profile's Store: nothing loads, nothing installs.
func TestANilStoreHoldsNothing(t *testing.T) {
	var s *Store
	if got := s.Load(); got != nil {
		t.Errorf("Load: %+v", got)
	}
	if _, err := s.Install([]byte(validManifest)); !errors.Is(err, ErrUnavailable) {
		t.Errorf("Install: %v", err)
	}
	if _, err := s.Confirm("ingress-latency", "1.0.0", ""); !errors.Is(err, ErrUnavailable) {
		t.Errorf("Confirm: %v", err)
	}
	if s.Path() != "" {
		t.Errorf("Path: %q", s.Path())
	}
}

// A window lengthened in the text widens, however large the count.
func TestALengthenedWindowWidensInEveryUnit(t *testing.T) {
	week := &Manifest{Sources: Sources{Prometheus: []PromQuery{{ID: "q", Query: "up", Range: "7d", Step: "1h"}}}}
	for _, rng := range []string{"8d", "2w", "106752d", "213504d", "15251w", "30501w", "99999999999999999999w"} {
		update := &Manifest{Sources: Sources{Prometheus: []PromQuery{{ID: "q", Query: "up", Range: rng, Step: "1h"}}}}
		if !Compare(week, update).Widens() {
			t.Errorf("7d -> %s does not widen", rng)
		}
	}
}

// Any change to a query's text is shown to the person: spacing, a newline
// or a comment can change what PromQL reads, so none is judged equivalent.
// Each case is a pair that a normalising comparison would call the same.
func TestAnyChangeToAQueryWidens(t *testing.T) {
	q := func(text string) *Manifest {
		return &Manifest{Sources: Sources{Prometheus: []PromQuery{{ID: "q", Query: text}}}}
	}
	cases := []struct{ name, before, after string }{
		// The comment runs to the end of the line: after the newline, `or`
		// is read, and with it a series the installed version never read.
		{"a comment ended by a newline", "sum(up) # x or node_secret_metric", "sum(up) # x\nor node_secret_metric"},
		{"a comment holding a quote", `sum(up) # it's "x" or y`, "sum(up) # it's \"x\"\nor y"},
		{"a comment at the end, no newline", "sum(up) # a", "sum(up) # b"},
		{"CRLF and LF", "sum(up)\r\nor y", "sum(up)\nor y"},
		{"spaces inside a literal", `sum(up{job="a b"})`, `sum(up{job="a  b"})`},
		{"spaces outside a literal", `sum (up)`, `sum  (up)`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if !Compare(q(c.before), q(c.after)).Widens() {
				t.Errorf("%q -> %q does not widen", c.before, c.after)
			}
			if Compare(q(c.after), q(c.after)).Widens() {
				t.Errorf("%q widens itself", c.after)
			}
		})
	}
}

// The reviewer's pair through the store: 1.1.0 reads a series 1.0.0 did not,
// and is held rather than installed.
func TestACommentTurnedIntoAQueryIsHeld(t *testing.T) {
	s := Open(t.TempDir(), t.Logf)
	query := func(text string) func(m map[string]any) {
		return func(m map[string]any) { at(m, "sources", "prometheus", 1)["query"] = text }
	}
	install(t, s, edit(t, query("sum(up) # x or node_secret_metric")))
	e := install(t, s, version(t, "1.1.0", query("sum(up) # x\nor node_secret_metric")))
	if e.Version != "1.0.0" || e.Update == nil || e.Update.State != StateHeld ||
		len(e.Update.Diff.AddedQueries) != 1 {
		t.Errorf("Install: version %s, update %+v; want 1.0.0 with 1.1.0 held", e.Version, e.Update)
	}
}

// A held version never changes either: other bytes under it are refused, and
// the held pin is the one the person was shown.
func TestAHeldVersionIsNeverChanged(t *testing.T) {
	s := Open(t.TempDir(), t.Logf)
	install(t, s, []byte(validManifest))
	widen := func(resource string) func(m map[string]any) {
		return func(m map[string]any) {
			at(m, "sources")["kinds"] = []any{map[string]any{"id": "ingresses", "version": "v1", "resource": resource}}
		}
	}
	held := version(t, "1.1.0", widen("pods"))
	install(t, s, held)
	if _, err := s.Install(version(t, "1.1.0", widen("services"))); !errors.Is(err, ErrSameVersion) {
		t.Errorf("other bytes under the held 1.1.0: %v, want ErrSameVersion", err)
	}
	if e := install(t, s, held); e.Update == nil || e.Update.SHA256 != Hash(held) || e.Update.State != StateHeld {
		t.Errorf("the same held bytes again: %+v", e.Update)
	}
	if e := only(t, s); e.Update == nil || e.Update.SHA256 != Hash(held) {
		t.Errorf("Load: the held pin is %+v, want %s", e.Update, Hash(held))
	}
}

// An update is newer than the held version too: an older one would move the
// held version down, and the held one could then come back with other bytes.
func TestAnUpdateOlderThanTheHeldOneIsRefused(t *testing.T) {
	dir := t.TempDir()
	s := Open(dir, t.Logf)
	install(t, s, []byte(validManifest))
	widen := func(resource string) func(m map[string]any) {
		return func(m map[string]any) {
			at(m, "sources")["kinds"] = []any{map[string]any{"id": "ingresses", "version": "v1", "resource": resource}}
		}
	}
	held := version(t, "1.2.0", widen("pods"))
	if e := install(t, s, held); e.Update == nil || e.Update.State != StateHeld {
		t.Fatalf("1.2.0 is not held: %+v", e.Update)
	}
	for _, older := range [][]byte{version(t, "1.1.0", widen("pods")), version(t, "1.1.0", nil)} {
		if _, err := s.Install(older); !errors.Is(err, ErrNotNewer) {
			t.Errorf("1.1.0 under the held 1.2.0: %v, want ErrNotNewer", err)
		}
	}
	if _, err := s.Install(version(t, "1.2.0", widen("services"))); !errors.Is(err, ErrSameVersion) {
		t.Errorf("other bytes under the held 1.2.0: %v, want ErrSameVersion", err)
	}
	e := only(t, Open(dir, t.Logf))
	if e.Version != "1.0.0" || e.Update == nil || e.Update.Version != "1.2.0" || e.Update.SHA256 != Hash(held) {
		t.Errorf("Load: %s with update %+v, want 1.0.0 with 1.2.0 held at %s", e.Version, e.Update, Hash(held))
	}
	if _, err := s.Propose(version(t, "1.1.0", nil), OriginFile); !errors.Is(err, ErrNotNewer) {
		t.Errorf("a proposal of 1.1.0 under the held 1.2.0: %v, want ErrNotNewer", err)
	}
}

// A state directory that cannot be made refuses the install, and the error
// names it as it was given, its trailing separator included.
func TestAnInstallNamesTheStateDirectoryItCannotMake(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state")
	dir := path + string(os.PathSeparator)
	s := Open(dir, t.Logf)
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := s.Install([]byte(validManifest))
	if !errors.Is(err, statefile.ErrNotSaved) || !strings.Contains(err.Error(), dir+" cannot be created") {
		t.Errorf("Install: %v, want ErrNotSaved naming %s", err, dir)
	}
}

// Installing the same bytes again puts back a file lost or changed since.
func TestReinstallingTheSameBytesRepairsTheFile(t *testing.T) {
	for name, damage := range map[string]func(path string) error{
		"modified": func(path string) error { return os.WriteFile(path, []byte(validManifest+" "), 0o600) },
		"missing":  os.Remove,
	} {
		t.Run(name, func(t *testing.T) {
			s := Open(t.TempDir(), t.Logf)
			install(t, s, []byte(validManifest))
			path := s.ManifestPath("ingress-latency", "1.0.0")
			if err := damage(path); err != nil {
				t.Fatal(err)
			}
			if e := only(t, s); e.State == StateActive {
				t.Fatalf("the damage did not show: %+v", e)
			}
			if e := install(t, s, []byte(validManifest)); e.State != StateActive || e.Manifest == nil {
				t.Errorf("after reinstalling: %+v", e)
			}
			if raw, _ := os.ReadFile(path); string(raw) != validManifest {
				t.Error("the file on disk is not the bytes installed")
			}
		})
	}
}

// Two versions differing only by case are one directory where case is
// ignored: the second is refused, against the installed and the held one.
func TestAVersionDifferingOnlyByCaseIsRefused(t *testing.T) {
	s := Open(t.TempDir(), t.Logf)
	installedRaw := version(t, "1.0.0-RC", nil)
	install(t, s, installedRaw)
	if _, err := s.Install(version(t, "1.0.0-rc", nil)); !errors.Is(err, ErrVersionCase) {
		t.Errorf("1.0.0-rc over 1.0.0-RC: %v, want ErrVersionCase", err)
	}
	held := version(t, "2.0.0-Beta", func(m map[string]any) {
		at(m, "sources")["kinds"] = []any{map[string]any{"id": "ingresses", "version": "v1", "resource": "pods"}}
	})
	if e := install(t, s, held); e.Update == nil || e.Update.State != StateHeld {
		t.Fatalf("2.0.0-Beta is not held: %+v", e.Update)
	}
	if _, err := s.Install(version(t, "2.0.0-beta", nil)); !errors.Is(err, ErrVersionCase) {
		t.Errorf("2.0.0-beta beside a held 2.0.0-Beta: %v, want ErrVersionCase", err)
	}
	e := only(t, s)
	if e.Version != "1.0.0-RC" || e.State != StateActive || e.SHA256 != Hash(installedRaw) ||
		e.Update == nil || e.Update.Version != "2.0.0-Beta" || e.Update.State != StateHeld {
		t.Errorf("Load: %+v", e)
	}
}
