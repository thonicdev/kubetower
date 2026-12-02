package web

import (
	"context"
	"errors"
	"testing"

	"github.com/thonicdev/kubetower/internal/api"
)

func columnVisible(t *testing.T, page api.ListPage, label string) bool {
	t.Helper()
	for _, column := range page.Columns {
		if column.Label == label {
			return column.Visible
		}
	}
	t.Fatalf("no %q column in %+v", label, page.Columns)
	return false
}

// imageKey is the Image column's key on the deployments list, as a write names it.
func imageKey(t *testing.T) string {
	t.Helper()
	for i, column := range declaredColumns("deployments") {
		if column.Title == "Image" || column.Title == "Images" {
			return columnKey(column.Title, i)
		}
	}
	t.Fatal("the deployments list declares no Image column")
	return ""
}

func listDeployments(t *testing.T, server *Server) api.ListPage {
	t.Helper()
	page, fail := apiReads{server}.ListResources(context.Background(), api.ListQuery{Cluster: "prod", Kind: "deployments"})
	if fail != nil {
		t.Fatalf("the list failed: %+v", fail.Reason)
	}
	return page
}

// A cluster's own layout is what its lists draw, a write made on it changes
// that layout only, and its reset of everything gives it the shared layout
// back (#283).
func TestAClustersOwnLayoutIsWhatItsListsDrawAndItsResetFallsBack(t *testing.T) {
	server, _ := recordedServer(t)
	prefs := apiPrefs{server}
	on := "prod"
	scoped := api.ScopedKind("deployments", &on)

	if err := prefs.SetColumnScope("deployments", "prod", true); err != nil {
		t.Fatal(err)
	}
	if err := prefs.SetColumnVisible(scoped, imageKey(t), false); err != nil {
		t.Fatal(err)
	}
	if columnVisible(t, listDeployments(t, server), "Image") {
		t.Fatal("the cluster's own layout hides Image and its list draws it")
	}
	if server.columns.Kinds() != nil && len(server.columns.Kinds()) != 0 {
		t.Fatalf("a write on the cluster's own layout reached the shared one: %v", server.columns.Kinds())
	}
	answer := apiPrefs{server}.Preferences()
	if _, ok := answer.Columns.Clusters["prod"]["deployments"]; !ok {
		t.Fatalf("the preferences read does not carry the cluster's layout: %+v", answer.Columns.Clusters)
	}

	if err := prefs.ResetColumns(scoped, "all"); err != nil {
		t.Fatal(err)
	}
	if server.columns.OwnLayout("deployments", "prod") {
		t.Fatal("a reset of everything kept the cluster's own layout")
	}
	if !columnVisible(t, listDeployments(t, server), "Image") {
		t.Fatal("after the reset the list does not draw the shared layout")
	}
}

// A write naming a cluster that keeps no layout of its own writes the shared
// one; a cluster this console does not serve is refused.
func TestAWriteOnAClusterWithoutItsOwnLayoutIsTheSharedOne(t *testing.T) {
	server, _ := recordedServer(t)
	prefs := apiPrefs{server}
	on := "prod"
	if err := prefs.SetColumnVisible(api.ScopedKind("deployments", &on), imageKey(t), false); err != nil {
		t.Fatal(err)
	}
	if got := server.columns.Kinds(); len(got) != 1 || got[0] != "deployments" {
		t.Fatalf("the shared layouts are %v", got)
	}
	nowhere := "nowhere"
	if err := prefs.SetColumnVisible(api.ScopedKind("deployments", &nowhere), imageKey(t), false); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("a write on an unknown cluster: %v", err)
	}
	if err := prefs.SetColumnScope("deployments", "nowhere", true); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("an own layout for an unknown cluster: %v", err)
	}
}

// An import holds a custom column to a column write's rules: a Secret's values
// are refused, and nothing is changed.
func TestAnImportIsHeldToTheColumnWritesRules(t *testing.T) {
	server, _ := recordedServer(t)
	prefs := apiPrefs{server}
	for name, file := range map[string]string{
		"a Secret's values":          `{"format":"kubetower.columns/v1","kinds":{"secrets":{"fields":["value:.data.password"]}}}`,
		"a kind no list has":         `{"format":"kubetower.columns/v1","kinds":{"Made.Up":{"hidden":["Name"]}}}`,
		"a path that does not parse": `{"format":"kubetower.columns/v1","kinds":{"pods":{"fields":["value:..x"]}}}`,
	} {
		if _, err := prefs.ImportColumns([]byte(file), true); !errors.Is(err, api.ErrInvalid) {
			t.Errorf("%s was imported: %v", name, err)
		}
	}
	if len(server.columns.Kinds()) != 0 {
		t.Fatalf("a refused import changed the store: %v", server.columns.Kinds())
	}
	good := `{"format":"kubetower.columns/v1","kinds":{"pods":{"hidden":["Age"]}},"clusters":{"prod":{"deployments":{"hidden":["Image"]}}}}`
	answer, err := prefs.ImportColumns([]byte(good), false)
	if err != nil || answer.Applied || len(answer.Changes) != 2 || len(server.columns.Kinds()) != 0 {
		t.Fatalf("a preview: %+v %v, store %v", answer, err, server.columns.Kinds())
	}
	if _, err := prefs.ImportColumns([]byte(good), true); err != nil {
		t.Fatal(err)
	}
	if columnVisible(t, listDeployments(t, server), "Image") {
		t.Fatal("the imported cluster layout is not drawn on that cluster")
	}
}
