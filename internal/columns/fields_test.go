package columns

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// #232: custom columns (`f:<render>:<path>`) and an extension's columns
// (`x.<extension>.<column>`) are columns like the declared ones - shown or
// hidden, placed, sized and renamed - and the custom ones are kept per kind.

var deployments = []string{"Name", "Namespace", "Ready", "Up-to-date", "Available", "Image", "Age"}

const (
	pull  = "value:.spec.template.spec.containers[*].imagePullPolicy"
	env   = "count:.spec.template.spec.containers[*].env"
	probe = "present:.spec.template.spec.containers[*].readinessProbe"
	extra = "x.events.warnings"
)

func labelOf(t *testing.T, layout Layout, title string) string {
	t.Helper()
	for _, c := range layout.Columns {
		if c.Title == title {
			return c.Label
		}
	}
	t.Fatalf("no %q column in %v", title, titlesOf(layout))
	return ""
}

func TestACustomColumnIsKeptBeforeAgeAndSurvivesARestart(t *testing.T) {
	dir := t.TempDir()
	store := New(dir, t.Logf)
	if _, err := store.AddField("deployments", pull, "Pull policy", deployments); err != nil {
		t.Fatalf("AddField: %v", err)
	}
	if _, err := store.AddField("deployments", env, "", deployments); err != nil {
		t.Fatalf("AddField: %v", err)
	}

	again := New(dir, t.Logf)
	if got := again.Fields("deployments"); !same(got, []string{pull, env}) {
		t.Fatalf("after a restart the fields are %v, want both in the order added", got)
	}
	layout := again.Arrangement("deployments", again.Own("deployments", deployments))
	want := []string{"Name", "Namespace", "Ready", "Up-to-date", "Available", "Image", "f:" + pull, "f:" + env, "Age"}
	if got := titlesOf(layout); !same(got, want) {
		t.Errorf("order = %v, want the custom columns before Age: %v", got, want)
	}
	if got := labelOf(t, layout, "f:"+pull); got != "Pull policy" {
		t.Errorf("heading = %q, want the one given when it was added", got)
	}
	if got := labelOf(t, layout, "f:"+env); got != "" {
		t.Errorf("a column added with no heading has %q, want its own", got)
	}
	if layout.Custom {
		t.Error("custom columns alone offer a reset; a reset keeps them, so there is nothing to forget")
	}
}

func TestACustomColumnGoesBeforeAgeInAnArrangedTable(t *testing.T) {
	store := New(t.TempDir(), t.Logf)
	// Arranged first: Image dragged after Name.
	if _, err := store.Place("deployments", "Image", "Name", true, deployments); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddField("deployments", probe, "Readiness", deployments); err != nil {
		t.Fatal(err)
	}
	got := titlesOf(store.Arrangement("deployments", store.Own("deployments", deployments)))
	if got[len(got)-1] != "Age" || got[len(got)-2] != "f:"+probe {
		t.Errorf("order = %v, want the new column just before Age", got)
	}
}

func TestRemovingACustomColumnForgetsEverythingAboutIt(t *testing.T) {
	store := New(t.TempDir(), t.Logf)
	key := "f:" + pull
	if _, err := store.AddField("deployments", pull, "Pull", deployments); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Resize("deployments", []Column{{Title: key, Width: 140}}, deployments); err != nil {
		t.Fatalf("a width on a custom column: %v", err)
	}
	if _, err := store.SetVisible("deployments", key, false, false, deployments); err != nil {
		t.Fatalf("hiding a custom column: %v", err)
	}
	if _, err := store.RemoveField("deployments", key, deployments); err != nil {
		t.Fatalf("RemoveField: %v", err)
	}
	if got := store.Fields("deployments"); len(got) != 0 {
		t.Errorf("fields after removal = %v", got)
	}
	if kinds := store.Kinds(); len(kinds) != 0 {
		t.Errorf("a kind holding nothing is still stored: %v", kinds)
	}
	if _, err := store.RemoveField("deployments", key, deployments); err == nil {
		t.Error("removing a column the kind does not have answered no error")
	}
	if _, err := store.RemoveField("deployments", "Image", deployments); err == nil {
		t.Error("RemoveField took a declared column")
	}
}

func TestAnExtensionsColumnIsPlacedShownAndSizedLikeAnyOther(t *testing.T) {
	store := New(t.TempDir(), t.Logf)
	// The caller's titles do not have it: extensions declare their columns in
	// the browser. Place takes it anyway.
	layout, err := store.Place("deployments", extra, "Ready", true, deployments)
	if err != nil {
		t.Fatalf("Place of %s: %v", extra, err)
	}
	got := titlesOf(layout)
	if got[3] != extra {
		t.Errorf("order = %v, want %s right after Ready", got, extra)
	}
	if _, err := store.SetVisible("deployments", extra, false, false, deployments); err != nil {
		t.Fatalf("hiding %s: %v", extra, err)
	}
	if _, err := store.Resize("deployments", []Column{{Title: extra, Width: 90}}, deployments); err != nil {
		t.Fatalf("sizing %s: %v", extra, err)
	}
	// A later drag of a declared column keeps it where it was put.
	if _, err := store.Place("deployments", "Image", "Name", true, deployments); err != nil {
		t.Fatal(err)
	}
	layout = store.Arrangement("deployments", BeforeAge(deployments, []string{extra}))
	order := titlesOf(layout)
	at := -1
	for i, title := range order {
		if title == extra {
			at = i
		}
	}
	if at < 0 || order[at-1] != "Ready" {
		t.Errorf("after another drag the order is %v, want %s still after Ready", order, extra)
	}
	for _, c := range layout.Columns {
		if c.Title == extra && (!c.Hidden || c.Width != 90) {
			t.Errorf("%s = %+v, want hidden with its width", extra, c)
		}
	}

	for _, bad := range []string{"x.", "x.events", "x..warnings", "Warnings", "f:value:.spec"} {
		if _, err := store.Place("deployments", bad, "Ready", true, deployments); err == nil {
			t.Errorf("Place took %q, which is neither declared nor an extension's column", bad)
		}
	}
}

func TestEveryKindOfColumnIsRenamedAndTakenBack(t *testing.T) {
	store := New(t.TempDir(), t.Logf)
	if _, err := store.AddField("deployments", env, "", deployments); err != nil {
		t.Fatal(err)
	}
	for title, label := range map[string]string{"Image": "Images", "f:" + env: "Env", extra: "Warnings"} {
		layout, err := store.SetLabel("deployments", title, "  "+label+" ", deployments)
		if err != nil {
			t.Fatalf("SetLabel(%s): %v", title, err)
		}
		if got := labelOf(t, layout, title); got != label {
			t.Errorf("%s's heading = %q, want %q, trimmed", title, got, label)
		}
	}
	layout := store.Arrangement("deployments", store.Own("deployments", deployments))
	if !layout.Custom {
		t.Error("a renamed column offers no reset")
	}

	// Empty, or the column's own title, is the original heading.
	if _, err := store.SetLabel("deployments", "Image", "", deployments); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetLabel("deployments", extra, extra, deployments); err != nil {
		t.Fatal(err)
	}
	layout = store.Arrangement("deployments", store.Own("deployments", deployments))
	if got := labelOf(t, layout, "Image"); got != "" {
		t.Errorf("Image after an empty heading = %q, want its own", got)
	}

	long := strings.Repeat("é", MaxLabel+10)
	layout, _ = store.SetLabel("deployments", "Ready", long, deployments)
	if got := []rune(labelOf(t, layout, "Ready")); len(got) != MaxLabel {
		t.Errorf("a long heading kept %d characters, want %d", len(got), MaxLabel)
	}
	if _, err := store.SetLabel("deployments", "Colour", "x", deployments); err == nil {
		t.Error("SetLabel took a column the kind does not have")
	}
}

func TestAResetKeepsTheCustomColumns(t *testing.T) {
	store := New(t.TempDir(), t.Logf)
	if _, err := store.AddField("deployments", pull, "Pull", deployments); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetLabel("deployments", "Image", "Images", deployments); err != nil {
		t.Fatal(err)
	}
	layout, err := store.Reset("deployments", ScopeAll, deployments)
	if err != nil {
		t.Fatal(err)
	}
	if layout.Custom {
		t.Error("still customised after a reset")
	}
	if got := store.Fields("deployments"); !same(got, []string{pull}) {
		t.Errorf("fields after a reset = %v, want the custom column kept", got)
	}
	layout = store.Arrangement("deployments", store.Own("deployments", deployments))
	if got := labelOf(t, layout, "f:"+pull); got != "Pull" {
		t.Errorf("the custom column's heading after a reset = %q, want the one it was added with", got)
	}
	if got := labelOf(t, layout, "Image"); got != "" {
		t.Errorf("a declared column's heading after a reset = %q, want its own", got)
	}
}

func TestAKindHoldsABoundedNumberOfCustomColumns(t *testing.T) {
	store := New(t.TempDir(), t.Logf)
	for i := range MaxFields {
		if _, err := store.AddField("pods", "value:.metadata.labels.l"+strings.Repeat("x", i), "", nil); err != nil {
			t.Fatalf("field %d: %v", i, err)
		}
	}
	if _, err := store.AddField("pods", "value:.spec.nodeName", "", nil); err == nil {
		t.Errorf("a %dth custom column was kept", MaxFields+1)
	}
	// Adding one it already has is a heading change, not a new column.
	if _, err := store.AddField("pods", "value:.metadata.labels.l", "L", nil); err != nil {
		t.Errorf("re-adding a column: %v", err)
	}
	if got := len(store.Fields("pods")); got != MaxFields {
		t.Errorf("%d fields, want %d", got, MaxFields)
	}
}

func TestAPlacedExtensionColumnKeepsItsPlaceThroughAnotherDrag(t *testing.T) {
	store := New(t.TempDir(), t.Logf)
	if _, err := store.Place("deployments", extra, "Ready", true, deployments); err != nil {
		t.Fatal(err)
	}
	// Only its place is stored: no width, no visibility, no heading.
	if _, err := store.Place("deployments", "Image", "Name", true, deployments); err != nil {
		t.Fatal(err)
	}
	order := titlesOf(store.Arrangement("deployments", BeforeAge(deployments, []string{extra})))
	for i, title := range order {
		if title == extra && order[i-1] != "Ready" {
			t.Errorf("order = %v, want %s still after Ready", order, extra)
		}
	}
}

func TestAKindStoresABoundedNumberOfExtensionColumns(t *testing.T) {
	store := New(t.TempDir(), t.Logf)
	for i := range MaxExtras {
		if _, err := store.SetLabel("deployments", "x.made-up.c"+strings.Repeat("x", i), "L", deployments); err != nil {
			t.Fatalf("extension column %d: %v", i, err)
		}
	}
	if _, err := store.SetLabel("deployments", "x.made-up.one-more", "L", deployments); err == nil {
		t.Errorf("a %dth extension column was stored", MaxExtras+1)
	}
	// One it already holds is still renamed.
	if _, err := store.SetLabel("deployments", "x.made-up.c", "M", deployments); err != nil {
		t.Errorf("renaming a stored extension column: %v", err)
	}
}

// A recursive descent is never kept: not added, not read back from a file
// written by hand, and not an extension's key.
func TestARecursiveDescentIsNeverKept(t *testing.T) {
	dir := t.TempDir()
	store := New(dir, t.Logf)
	if _, err := store.AddField("deployments", "value:..name", "", deployments); err == nil {
		t.Error("a field with `..` was kept")
	}
	if got := store.Fields("deployments"); len(got) != 0 {
		t.Errorf("fields = %v, want none", got)
	}
	raw := `{"kinds":{"deployments":{"fields":["value:.spec..name","` + pull + `"]}}}`
	if err := os.WriteFile(filepath.Join(dir, FileName), []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := New(dir, t.Logf).Fields("deployments"); !same(got, []string{pull}) {
		t.Errorf("read back = %v, want only %s", got, pull)
	}
	for _, key := range []string{"x.events..warnings", "x.events.warn..ings"} {
		if ExtraKey(key) {
			t.Errorf("%q is taken for an extension's column", key)
		}
	}
	if !ExtraKey(extra) {
		t.Errorf("%q is refused", extra)
	}
}

// The review of #255 stored a heading for 200 made-up kinds out of 200. A kind
// the file does not hold is taken only while it holds fewer than MaxKinds,
// whatever the gesture; one it holds is still arranged.
func TestTheFileKeepsAtMostMaxKinds(t *testing.T) {
	dir := t.TempDir()
	store := New(dir, t.Logf)
	for i := range MaxKinds {
		if _, err := store.SetLabel(fmt.Sprintf("things%d.example.com", i), extra, "W", nil); err != nil {
			t.Fatalf("kind %d: %v", i, err)
		}
	}
	one := "one-more.example.com"
	if _, err := store.SetLabel(one, extra, "W", nil); err == nil || !strings.Contains(err.Error(), "kinds already") {
		t.Error("SetLabel stored a kind past MaxKinds")
	}
	if _, err := store.AddField(one, pull, "", nil); err == nil || !strings.Contains(err.Error(), "kinds already") {
		t.Error("AddField stored a kind past MaxKinds")
	}
	if _, err := store.Resize(one, []Column{{Title: extra, Width: 120}}, nil); err == nil || !strings.Contains(err.Error(), "kinds already") {
		t.Error("Resize stored a kind past MaxKinds")
	}
	if _, err := store.Place(one, extra, extra, false, nil); err == nil || !strings.Contains(err.Error(), "kinds already") {
		t.Error("Place stored a kind past MaxKinds")
	}
	if _, err := store.SetVisible(one, extra, false, false, []string{"Name", "Age"}); err == nil || !strings.Contains(err.Error(), "kinds already") {
		t.Error("SetVisible stored a kind past MaxKinds")
	}
	if got := len(New(dir, t.Logf).Kinds()); got != MaxKinds {
		t.Errorf("the file holds %d kinds, want %d", got, MaxKinds)
	}
	if _, err := store.SetLabel("things0.example.com", extra, "Warnings", nil); err != nil {
		t.Errorf("a kind the file holds is refused: %v", err)
	}
	// A file written by hand past the bound is read up to it.
	var raw strings.Builder
	raw.WriteString(`{"kinds":{`)
	for i := range MaxKinds + 5 {
		if i > 0 {
			raw.WriteString(",")
		}
		fmt.Fprintf(&raw, `"k%d.example.com":{"fields":[%q]}`, i, pull)
	}
	raw.WriteString(`}}`)
	if err := os.WriteFile(filepath.Join(dir, FileName), []byte(raw.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	// The same kinds on every start: the first MaxKinds by name.
	var names []string
	for i := range MaxKinds + 5 {
		names = append(names, fmt.Sprintf("k%d.example.com", i))
	}
	slices.Sort(names)
	for range 5 {
		if got := New(dir, t.Logf).Kinds(); !same(got, names[:MaxKinds]) {
			t.Fatalf("a file of %d kinds is read as %d kinds, want the first %d by name", MaxKinds+5, len(got), MaxKinds)
		}
	}
}
