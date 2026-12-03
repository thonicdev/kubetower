package columns

import (
	"errors"
	"fmt"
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

// A cluster's own layout starts as the shared one, takes that cluster's
// writes, leaves the shared layout and every other cluster alone, survives a
// restart, and once dropped gives the cluster the shared layout back.
func TestAClusterKeepsItsOwnLayoutAndFallsBackToTheSharedOne(t *testing.T) {
	dir := t.TempDir()
	store := New(dir, t.Logf)
	if _, err := store.SetVisible("deployments", "Image", false, false, deploymentTitles); err != nil {
		t.Fatal(err)
	}
	if err := store.SetOwnLayout("deployments", "admin@prod", true); err != nil {
		t.Fatal(err)
	}
	key := store.Key("deployments", "admin@prod")
	if key != ClusterKey("deployments", "admin@prod") || !store.OwnLayout("deployments", "admin@prod") {
		t.Fatalf("the cluster's writes go to %q", key)
	}
	if got := hiddenIn(store.Arrangement(key, deploymentTitles)); !slices.Equal(got, []string{"Image"}) {
		t.Fatalf("the cluster's layout did not start as the shared one: hidden %v", got)
	}
	// A write on that cluster changes its layout only.
	if _, err := store.SetVisible(key, "Ready", false, false, deploymentTitles); err != nil {
		t.Fatal(err)
	}
	if got := hiddenIn(store.Arrangement("deployments", deploymentTitles)); !slices.Equal(got, []string{"Image"}) {
		t.Fatalf("the shared layout changed: hidden %v", got)
	}
	if other := store.Key("deployments", "staging"); other != "deployments" {
		t.Fatalf("another cluster reads %q", other)
	}

	// A restart keeps it, and Kinds lists the shared layout alone.
	store = New(dir, t.Logf)
	if got := hiddenIn(store.Arrangement(store.Key("deployments", "admin@prod"), deploymentTitles)); !slices.Equal(got, []string{"Ready", "Image"}) {
		t.Fatalf("after a restart the cluster's layout hides %v", got)
	}
	if kinds := store.Kinds(); !slices.Equal(kinds, []string{"deployments"}) {
		t.Fatalf("Kinds: %v", kinds)
	}
	if scoped := store.ScopedKinds(); !slices.Equal(scoped, []Scoped{{Kind: "deployments", Cluster: "admin@prod"}}) {
		t.Fatalf("ScopedKinds: %v", scoped)
	}

	// Dropped: the shared layout again.
	if err := store.SetOwnLayout("deployments", "admin@prod", false); err != nil {
		t.Fatal(err)
	}
	if key := store.Key("deployments", "admin@prod"); key != "deployments" {
		t.Fatalf("after the drop the cluster reads %q", key)
	}
	store = New(dir, t.Logf)
	if store.OwnLayout("deployments", "admin@prod") {
		t.Fatal("the dropped layout came back after a restart")
	}
}

// An own layout with nothing in it is still the cluster's: it stands in for a
// shared layout that may change meanwhile.
func TestAnEmptyOwnLayoutSurvivesARestart(t *testing.T) {
	dir := t.TempDir()
	store := New(dir, t.Logf)
	if err := store.SetOwnLayout("pods", "prod", true); err != nil {
		t.Fatal(err)
	}
	if !New(dir, t.Logf).OwnLayout("pods", "prod") {
		t.Fatal("an empty own layout was dropped on restart")
	}
	if err := store.SetOwnLayout("pods@x", "prod", true); err == nil {
		t.Fatal("a kind holding @ was accepted")
	}
	if err := store.SetOwnLayout("pods", "", true); err == nil {
		t.Fatal("an empty cluster was accepted")
	}
}

// Export then Import on a clean store gives back every layout, shared and per
// cluster; Import without apply changes nothing and says what it would do.
func TestAnExportImportedOnACleanStoreRestoresTheSameLayouts(t *testing.T) {
	store := New(t.TempDir(), t.Logf)
	if _, err := store.SetVisible("deployments", "Image", false, false, deploymentTitles); err != nil {
		t.Fatal(err)
	}
	if err := store.SetOwnLayout("deployments", "prod", true); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetLabel(ClusterKey("deployments", "prod"), "Ready", "Up", deploymentTitles); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetDensity(Compact); err != nil {
		t.Fatal(err)
	}
	raw, err := store.Export()
	if err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	clean := New(dir, t.Logf)
	preview, err := clean.Import(raw, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := []Change{{Kind: "deployments", What: "add"}, {Kind: "deployments", Cluster: "prod", What: "add"}, {What: "density"}}
	if !slices.Equal(preview, want) {
		t.Fatalf("preview %v, want %v", preview, want)
	}
	if len(clean.Kinds()) != 0 || len(clean.ScopedKinds()) != 0 {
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
	if got, err := clean.Import(raw, false, nil); err != nil || got[0].What != "same" || got[1].What != "same" {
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

// A write addressed to a cluster's own layout that another tab took away
// meanwhile goes to the shared layout, and does not bring the own one back.
func TestAWriteToAnOwnLayoutTakenAwayMeanwhileGoesToTheSharedOne(t *testing.T) {
	dir := t.TempDir()
	store := New(dir, t.Logf)
	if err := store.SetOwnLayout("deployments", "prod", true); err != nil {
		t.Fatal(err)
	}
	key := store.Key("deployments", "prod")
	if err := store.SetOwnLayout("deployments", "prod", false); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetVisible(key, "Image", false, false, deploymentTitles); err != nil {
		t.Fatal(err)
	}
	if store.OwnLayout("deployments", "prod") || New(dir, t.Logf).OwnLayout("deployments", "prod") {
		t.Fatal("the own layout came back")
	}
	if got := hiddenIn(store.Arrangement("deployments", deploymentTitles)); !slices.Equal(got, []string{"Image"}) {
		t.Fatalf("the write did not reach the shared layout: hidden %v", got)
	}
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

// fill imports a file holding one hidden column for each of n kinds, so a test
// reaches MaxKinds with one write.
func fill(t *testing.T, store *Store, n int) {
	t.Helper()
	var file strings.Builder
	file.WriteString(`{"format":"` + ExportFormat + `","kinds":{`)
	for i := range n {
		if i > 0 {
			file.WriteString(",")
		}
		fmt.Fprintf(&file, `"things%d.example.com":{"hidden":["Age"]}`, i)
	}
	file.WriteString(`}}`)
	if _, err := store.Import([]byte(file.String()), true, nil); err != nil {
		t.Fatal(err)
	}
}

// A write addressed to a cluster's own layout that another tab took away
// meanwhile is judged on the shared layout it lands on: the last visible
// column is kept there, the shared entry it empties is forgotten, and at
// MaxKinds the shared layout, which the file holds, takes the write.
func TestAWriteRedirectedToTheSharedLayoutIsGuardedOnTheSharedKey(t *testing.T) {
	addressed := func(t *testing.T, store *Store) string {
		t.Helper()
		if err := store.SetOwnLayout("deployments", "prod", true); err != nil {
			t.Fatal(err)
		}
		key := store.Key("deployments", "prod")
		if err := store.SetOwnLayout("deployments", "prod", false); err != nil {
			t.Fatal(err)
		}
		return key
	}

	t.Run("the last visible column", func(t *testing.T) {
		store := New(t.TempDir(), t.Logf)
		file := `{"format":"` + ExportFormat + `","kinds":{"deployments":{"hidden":["Image","Name","Ready"]}}}`
		if _, err := store.Import([]byte(file), true, nil); err != nil {
			t.Fatal(err)
		}
		key := addressed(t, store)
		if _, err := store.SetVisible(key, "Age", false, false, deploymentTitles); err == nil || !strings.Contains(err.Error(), "only column left") {
			t.Fatalf("hiding the shared layout's last visible column = %v, want refused", err)
		}
		if got := hiddenIn(store.Arrangement("deployments", deploymentTitles)); slices.Contains(got, "Age") {
			t.Fatalf("the shared layout hides every column: %v", got)
		}
	})

	t.Run("forget", func(t *testing.T) {
		dir := t.TempDir()
		store := New(dir, t.Logf)
		if _, err := store.SetVisible("deployments", "Image", false, false, deploymentTitles); err != nil {
			t.Fatal(err)
		}
		key := addressed(t, store)
		layout, err := store.SetVisible(key, "Image", true, false, deploymentTitles)
		if err != nil {
			t.Fatal(err)
		}
		if layout.Custom || len(store.Kinds()) != 0 || len(New(dir, t.Logf).Kinds()) != 0 {
			t.Fatalf("the emptied shared layout is kept: custom %t, kinds %v", layout.Custom, store.Kinds())
		}
	})

	t.Run("room at MaxKinds", func(t *testing.T) {
		store := New(t.TempDir(), t.Logf)
		if _, err := store.SetVisible("deployments", "Image", false, false, deploymentTitles); err != nil {
			t.Fatal(err)
		}
		key := addressed(t, store)
		fill(t, store, MaxKinds-1)
		if _, err := store.SetVisible(key, "Ready", false, false, deploymentTitles); err != nil {
			t.Fatalf("a write the shared layout takes was refused at MaxKinds: %v", err)
		}
		if got := hiddenIn(store.Arrangement("deployments", deploymentTitles)); !slices.Equal(got, []string{"Ready", "Image"}) {
			t.Fatalf("the shared layout hides %v, want Ready and Image", got)
		}
	})
}

// Every write addressed to a cluster's own layout that another tab took away
// meanwhile lands on the shared layout, and does not bring the own one back:
// Resize, Place, AddField and SetLabel each resolve the key themselves.
func TestEveryWriteToAnOwnLayoutTakenAwayLandsOnTheSharedOne(t *testing.T) {
	shared := func(store *Store) Layout {
		return store.Arrangement("deployments", store.Own("deployments", deploymentTitles))
	}
	column := func(layout Layout, title string) Column {
		for _, c := range layout.Columns {
			if c.Title == title {
				return c
			}
		}
		return Column{}
	}
	for _, write := range []struct {
		name   string
		do     func(store *Store, key string) error
		landed func(store *Store) bool
	}{
		{"Resize", func(store *Store, key string) error {
			_, err := store.Resize(key, []Column{{Title: "Image", Width: 200}}, deploymentTitles)
			return err
		}, func(store *Store) bool { return column(shared(store), "Image").Width > 0 }},
		{"Place", func(store *Store, key string) error {
			_, err := store.Place(key, "Age", "Name", false, deploymentTitles)
			return err
		}, func(store *Store) bool {
			layout := shared(store)
			return len(layout.Columns) > 0 && layout.Columns[0].Title == "Age"
		}},
		{"AddField", func(store *Store, key string) error {
			_, err := store.AddField(key, "value:.spec.replicas", "", deploymentTitles)
			return err
		}, func(store *Store) bool {
			return slices.Equal(store.Fields("deployments"), []string{"value:.spec.replicas"})
		}},
		{"SetLabel", func(store *Store, key string) error {
			_, err := store.SetLabel(key, "Ready", "Up", deploymentTitles)
			return err
		}, func(store *Store) bool { return column(shared(store), "Ready").Label == "Up" }},
	} {
		t.Run(write.name, func(t *testing.T) {
			dir := t.TempDir()
			store := New(dir, t.Logf)
			if err := store.SetOwnLayout("deployments", "prod", true); err != nil {
				t.Fatal(err)
			}
			key := store.Key("deployments", "prod")
			if err := store.SetOwnLayout("deployments", "prod", false); err != nil {
				t.Fatal(err)
			}
			if err := write.do(store, key); err != nil {
				t.Fatalf("%s through the stale key = %v", write.name, err)
			}
			if store.OwnLayout("deployments", "prod") || New(dir, t.Logf).OwnLayout("deployments", "prod") {
				t.Fatalf("%s brought the cluster's own layout back", write.name)
			}
			if !write.landed(store) {
				t.Fatalf("%s did not reach the shared layout: %+v", write.name, shared(store))
			}
		})
	}
}
