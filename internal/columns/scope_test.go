package columns

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

var deploymentTitles = []string{"Name", "Ready", "Image", "Age"}

func hiddenIn(layout Layout) []string {
	var out []string
	for _, c := range layout.Columns {
		if c.Hidden {
			out = append(out, c.Title)
		}
	}
	return out
}

// An export imported on a clean store restores the same layouts and density,
// and imported again changes nothing.
func TestAnExportImportedOnACleanStoreRestoresTheSameLayouts(t *testing.T) {
	store := New(t.TempDir(), t.Logf)
	if _, err := store.SetVisible("deployments", "Image", false, false, deploymentTitles); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetLabel("deployments", "Ready", "Up", deploymentTitles); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetDensity(Compact); err != nil {
		t.Fatal(err)
	}
	raw, err := store.Export()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), `"clusters"`) {
		t.Fatalf("an export wrote per-cluster layouts:\n%s", raw)
	}

	dir := t.TempDir()
	clean := New(dir, t.Logf)
	preview, err := clean.Import(raw, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := []Change{{Kind: "deployments", What: "add"}, {What: "density"}}
	if !slices.Equal(preview, want) {
		t.Fatalf("preview %v, want %v", preview, want)
	}
	if len(clean.Kinds()) != 0 {
		t.Fatal("a preview changed the store")
	}
	if _, err := clean.Import(raw, true, nil); err != nil {
		t.Fatal(err)
	}
	clean = New(dir, t.Logf)
	again, err := clean.Export()
	if err != nil {
		t.Fatal(err)
	}
	if string(again) != string(raw) {
		t.Fatalf("the round trip differs:\n%s\n---\n%s", raw, again)
	}
	if got, err := clean.Import(raw, false, nil); err != nil || len(got) != 1 || got[0].What != "same" {
		t.Fatalf("a second import of the same file: %v %v", got, err)
	}
}

// A file that is not an export is refused whole, and nothing changes.
func TestAMalformedOrUnknownFileIsRefusedAndNothingChanges(t *testing.T) {
	store := New(t.TempDir(), t.Logf)
	if _, err := store.SetVisible("pods", "Age", false, false, []string{"Name", "Age"}); err != nil {
		t.Fatal(err)
	}
	before, _ := store.Export()
	refuse := func(name, file string, check func(string, []string) error) {
		t.Helper()
		if _, err := store.Import([]byte(file), true, check); err == nil {
			t.Errorf("%s was imported", name)
		}
		if after, _ := store.Export(); string(after) != string(before) {
			t.Errorf("%s changed the store", name)
		}
	}
	refuse("not JSON", "hello", nil)
	refuse("no format", `{"kinds":{"pods":{"hidden":["Name"]}}}`, nil)
	refuse("another format", `{"format":"something/v2","kinds":{}}`, nil)
	refuse("an unknown field", `{"format":"`+ExportFormat+`","kinds":{},"extra":1}`, nil)
	refuse("a bad density", `{"format":"`+ExportFormat+`","density":"tiny"}`, nil)
	refuse("a kind with @", `{"format":"`+ExportFormat+`","kinds":{"pods@x":{}}}`, nil)
	refuse("a bad cluster", `{"format":"`+ExportFormat+`","clusters":{"a\u0001b":{"pods":{}}}}`, nil)
	refuse("two documents", `{"format":"`+ExportFormat+`"}{}`, nil)
	refuse("a field the console refuses", `{"format":"`+ExportFormat+`","kinds":{"secrets":{"fields":["value:.data.password"]}}}`,
		func(kind string, fields []string) error {
			for _, f := range fields {
				if strings.Contains(f, ".data") {
					return errors.New("reads a Secret's values")
				}
			}
			return nil
		})
}

// A refused file changes nothing, its density included.
func TestARefusedFileLeavesTheDensityAlone(t *testing.T) {
	store := New(t.TempDir(), t.Logf)
	file := `{"format":"` + ExportFormat + `","density":"compact","kinds":{"pods@x":{}}}`
	if _, err := store.Import([]byte(file), true, nil); err == nil {
		t.Fatal("a kind with @ was imported")
	}
	if store.Density() != "" {
		t.Fatalf("a refused file set the density to %q", store.Density())
	}
	preview, err := store.Import([]byte(`{"format":"`+ExportFormat+`","density":"compact"}`), false, nil)
	if err != nil || !slices.Equal(preview, []Change{{What: "density"}}) {
		t.Fatalf("a file changing the density alone previews as %v %v", preview, err)
	}
}

// Re-importing the console's own export changes nothing, its row height
// included: a preview lists every layout as "same" and no density change.
func TestReimportingTheOwnExportListsNoDensityChange(t *testing.T) {
	store := New(t.TempDir(), t.Logf)
	if _, err := store.SetVisible("deployments", "Image", false, false, deploymentTitles); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetDensity(Compact); err != nil {
		t.Fatal(err)
	}
	raw, err := store.Export()
	if err != nil {
		t.Fatal(err)
	}
	preview, err := store.Import(raw, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if want := []Change{{Kind: "deployments", What: "same"}}; !slices.Equal(preview, want) {
		t.Fatalf("re-importing the own export previews %v, want %v", preview, want)
	}
}

// A file refused for holding more than MaxKinds layouts sets no density: every
// refusal in Import comes before any write.
func TestAFileOverMaxKindsLeavesTheDensityAlone(t *testing.T) {
	dir := t.TempDir()
	store := New(dir, t.Logf)
	var file strings.Builder
	file.WriteString(`{"format":"` + ExportFormat + `","density":"compact","kinds":{`)
	for i := range MaxKinds + 1 {
		if i > 0 {
			file.WriteString(",")
		}
		fmt.Fprintf(&file, `"things%d.example.com":{"hidden":["Age"]}`, i)
	}
	file.WriteString(`}}`)
	if _, err := store.Import([]byte(file.String()), true, nil); err == nil || !strings.Contains(err.Error(), "more than") {
		t.Fatalf("a file over MaxKinds = %v, want refused", err)
	}
	if store.Density() != "" || New(dir, t.Logf).Density() != "" {
		t.Fatalf("a file refused over MaxKinds set the density to %q", store.Density())
	}
	if len(store.Kinds()) != 0 {
		t.Fatalf("a refused file kept %d kinds", len(store.Kinds()))
	}
}

// earlierFile is a state file an earlier build wrote, with per-cluster
// layouts: deployments has a shared layout and two clusters' own; services
// has none shared and two clusters' own; pods only one cluster's.
const earlierFile = `{
  "kinds": {"deployments": {"hidden": ["Image"]}},
  "clusters": {
    "prod": {"deployments": {"hidden": ["Age"]}, "services": {"hidden": ["Ports"]}},
    "lab": {"services": {"hidden": ["Type"]}, "pods": {"hidden": ["Node"]}}
  },
  "widthsAreDeliberate": true
}`

// Per-cluster layouts are folded on every load until a write: a shared layout
// stays, a kind without one takes the first cluster's by name, each is said,
// a second load folds and says the same, and the next write saves the file
// without them.
func TestPerClusterLayoutsAreFoldedOnEveryLoadUntilAWrite(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, FileName)
	if err := os.WriteFile(path, []byte(earlierFile), 0o600); err != nil {
		t.Fatal(err)
	}
	var said []string
	store := New(dir, func(format string, args ...any) { said = append(said, fmt.Sprintf(format, args...)) })

	if got := store.Kinds(); !slices.Equal(got, []string{"deployments", "pods", "services"}) {
		t.Fatalf("kinds %v", got)
	}
	if got := hiddenIn(store.Arrangement("deployments", deploymentTitles)); !slices.Equal(got, []string{"Image"}) {
		t.Fatalf("deployments: the shared layout did not win, hidden %v", got)
	}
	if got := hiddenIn(store.Arrangement("services", []string{"Name", "Type", "Ports"})); !slices.Equal(got, []string{"Type"}) {
		t.Fatalf("services: not the first cluster by name (lab), hidden %v", got)
	}
	if got := hiddenIn(store.Arrangement("pods", []string{"Name", "Node"})); !slices.Equal(got, []string{"Node"}) {
		t.Fatalf("pods: the only cluster's layout was lost, hidden %v", got)
	}
	for _, line := range []string{
		"deployments@prod dropped", "services@lab kept", "services@prod dropped", "pods@lab kept",
	} {
		if !slices.ContainsFunc(said, func(s string) bool { return strings.Contains(s, line) }) {
			t.Errorf("not said: %q in %q", line, said)
		}
	}

	if !slices.ContainsFunc(said, func(s string) bool {
		return strings.Contains(s, "services@prod dropped") && strings.Contains(s, "the layout of lab")
	}) {
		t.Errorf("the dropped line does not name the cluster whose layout won: %q", said)
	}

	// Not written on load: a profile that never writes columns leaves the
	// file as it was. The first write saves the shared layouts alone.
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != earlierFile {
		t.Fatalf("the file was rewritten on load:\n%s", raw)
	}
	first := slices.Clone(said)
	said = nil
	New(dir, func(format string, args ...any) { said = append(said, fmt.Sprintf(format, args...)) })
	if !slices.Equal(said, first) {
		t.Fatalf("a second load before a write did not fold the same: said %q, first %q", said, first)
	}
	if _, err := store.SetDensity(Compact); err != nil {
		t.Fatal(err)
	}
	raw, err = os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), `"clusters"`) {
		t.Fatalf("the file still holds per-cluster layouts after a write:\n%s", raw)
	}
	said = nil
	again := New(dir, func(format string, args ...any) { said = append(said, fmt.Sprintf(format, args...)) })
	if len(said) != 0 || !slices.Equal(again.Kinds(), store.Kinds()) {
		t.Fatalf("a start after the write folded again or changed: said %q, kinds %v", said, again.Kinds())
	}
}

// An empty layout - This cluster only with nothing changed, as 0.4.0 wrote
// it - never wins: the next cluster's, or the shared one, is kept.
func TestAnEmptyLayoutNeverWinsTheFold(t *testing.T) {
	dir := t.TempDir()
	file := `{"widthsAreDeliberate":true,
  "kinds":{"pods":{}},
  "clusters":{"a":{"services":{},"pods":{}},"b":{"services":{"hidden":["Type"]},"pods":{"hidden":["Node"]}}}}`
	if err := os.WriteFile(filepath.Join(dir, FileName), []byte(file), 0o600); err != nil {
		t.Fatal(err)
	}
	store := New(dir, t.Logf)
	if got := hiddenIn(store.Arrangement("services", []string{"Name", "Type"})); !slices.Equal(got, []string{"Type"}) {
		t.Fatalf("services hidden %v, want b's [Type]: a's empty layout won", got)
	}
	if got := hiddenIn(store.Arrangement("pods", []string{"Name", "Node"})); !slices.Equal(got, []string{"Node"}) {
		t.Fatalf("pods hidden %v, want b's [Node]: an empty shared layout won", got)
	}
	imported := New(t.TempDir(), t.Logf)
	if _, err := imported.Import([]byte(strings.Replace(file, "{", `{"format":"`+ExportFormat+`",`, 1)), true, nil); err != nil {
		t.Fatal(err)
	}
	if got := hiddenIn(imported.Arrangement("services", []string{"Name", "Type"})); !slices.Equal(got, []string{"Type"}) {
		t.Fatalf("import: services hidden %v, want [Type]", got)
	}
}

// An export from an earlier build, per-cluster layouts included, still
// imports: folded as the state file is.
func TestAnEarlierExportWithPerClusterLayoutsImportsFolded(t *testing.T) {
	store := New(t.TempDir(), t.Logf)
	file := strings.Replace(earlierFile, "{\n", "{\n  \"format\": \""+ExportFormat+"\",\n", 1)
	changes, err := store.Import([]byte(file), true, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := []Change{{Kind: "deployments", What: "add"}, {Kind: "pods", What: "add"}, {Kind: "services", What: "add"}}
	if !slices.Equal(changes, want) {
		t.Fatalf("changes %v, want %v", changes, want)
	}
	if got := hiddenIn(store.Arrangement("services", []string{"Name", "Type", "Ports"})); !slices.Equal(got, []string{"Type"}) {
		t.Fatalf("services hidden %v", got)
	}
}

// A file past MaxKinds once folded keeps MaxKinds, the shared ones first in
// name order.
func TestFoldingStaysWithinMaxKinds(t *testing.T) {
	dir := t.TempDir()
	var file strings.Builder
	file.WriteString(`{"widthsAreDeliberate":true,"kinds":{`)
	for i := range MaxKinds {
		if i > 0 {
			file.WriteString(",")
		}
		fmt.Fprintf(&file, `"a%04d.example.com":{"hidden":["Age"]}`, i)
	}
	// A folded name that sorts first: the cap keeps the shared ones all the same.
	file.WriteString(`},"clusters":{"prod":{"0.example.com":{"hidden":["Age"]}}}}`)
	if err := os.WriteFile(filepath.Join(dir, FileName), []byte(file.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	var said []string
	store := New(dir, func(format string, args ...any) { said = append(said, fmt.Sprintf(format, args...)) })
	if n := len(store.Kinds()); n != MaxKinds {
		t.Fatalf("%d kinds kept, want %d", n, MaxKinds)
	}
	if slices.Contains(store.Kinds(), "0.example.com") {
		t.Fatal("a folded layout pushed a shared one out")
	}
	// The folded kind the cap drops is said as dropped, with the cap, and
	// never as kept.
	var lines []string
	for _, line := range said {
		if strings.Contains(line, "0.example.com@prod") {
			lines = append(lines, line)
		}
	}
	want := fmt.Sprintf("%d kinds", MaxKinds)
	if len(lines) != 1 || !strings.Contains(lines[0], "dropped") || !strings.Contains(lines[0], want) {
		t.Fatalf("the folded kind the cap drops: said %q, want one dropped line naming %q", lines, want)
	}
}

// Every per-cluster layout gets one line, an empty one or one that names no
// kind included: kept or dropped.
func TestEveryPerClusterLayoutIsSaidOnce(t *testing.T) {
	dir := t.TempDir()
	file := `{"widthsAreDeliberate":true,
  "clusters":{"a":{"services":{},"pods":{"hidden":["Node"]},"x@y":{"hidden":["Age"]}}}}`
	if err := os.WriteFile(filepath.Join(dir, FileName), []byte(file), 0o600); err != nil {
		t.Fatal(err)
	}
	var said []string
	New(dir, func(format string, args ...any) { said = append(said, fmt.Sprintf(format, args...)) })
	for _, tc := range []struct{ layout, word string }{
		{"services@a", "dropped"}, {"pods@a", "kept"}, {"x@y@a", "dropped"},
	} {
		var lines []string
		for _, line := range said {
			if strings.Contains(line, tc.layout+" ") {
				lines = append(lines, line)
			}
		}
		if len(lines) != 1 || !strings.Contains(lines[0], tc.word) {
			t.Errorf("%s: said %q, want one %s line", tc.layout, lines, tc.word)
		}
	}
}

// A folded layout that holds only widths, in a file whose widths are dropped,
// leaves nothing: it is said as dropped, never as kept.
func TestAFoldedLayoutLeftEmptyByTheWidthDropIsSaidDropped(t *testing.T) {
	dir := t.TempDir()
	file := `{"clusters":{"a":{"pods":{"widths":{"Name":200}}}}}`
	if err := os.WriteFile(filepath.Join(dir, FileName), []byte(file), 0o600); err != nil {
		t.Fatal(err)
	}
	var said []string
	store := New(dir, func(format string, args ...any) { said = append(said, fmt.Sprintf(format, args...)) })
	if len(store.Kinds()) != 0 {
		t.Fatalf("kinds %v, want none", store.Kinds())
	}
	if !slices.ContainsFunc(said, func(s string) bool { return strings.Contains(s, "pods@a dropped") }) ||
		slices.ContainsFunc(said, func(s string) bool { return strings.Contains(s, "pods@a kept") }) {
		t.Fatalf("said %q, want pods@a dropped and never kept", said)
	}
}

// A layout that holds only widths the load drops holds nothing: it never wins
// the fold over a cluster's real layout, whether it is a cluster's or the
// shared one.
func TestALayoutOfDroppedWidthsNeverWinsTheFold(t *testing.T) {
	for name, file := range map[string]string{
		"a cluster's": `{"clusters":{"a":{"pods":{"widths":{"Name":200}}},"b":{"pods":{"hidden":["Node"]}}}}`,
		"the shared":  `{"kinds":{"pods":{"widths":{"Name":200}}},"clusters":{"b":{"pods":{"hidden":["Node"]}}}}`,
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, FileName), []byte(file), 0o600); err != nil {
				t.Fatal(err)
			}
			var said []string
			store := New(dir, func(format string, args ...any) { said = append(said, fmt.Sprintf(format, args...)) })
			if got := hiddenIn(store.Arrangement("pods", []string{"Name", "Node"})); !slices.Equal(got, []string{"Node"}) {
				t.Fatalf("pods hidden %v, want b's [Node]; said %q", got, said)
			}
			if !slices.ContainsFunc(said, func(s string) bool { return strings.Contains(s, "pods@b kept") }) ||
				slices.ContainsFunc(said, func(s string) bool { return strings.Contains(s, "pods@b dropped") }) {
				t.Fatalf("said %q, want pods@b kept and never dropped", said)
			}
		})
	}
}
