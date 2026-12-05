package web

import (
	"context"
	"strings"
	"testing"

	"github.com/thonicdev/kubetower/internal/api"
	"github.com/thonicdev/kubetower/internal/cluster"
	"github.com/thonicdev/kubetower/internal/cluster/clustertest"
)

// twoClusters serves two clusters, prod and staging, behind one console, each
// with its own recorded API server.
func twoClusters(t *testing.T) (*Server, *recordingCluster, *recordingCluster) {
	t.Helper()
	t.Setenv("KT_IN_CONTAINER", "0")
	prod, staging := &recordingCluster{}, &recordingCluster{}
	first := clustertest.Serve(t, "prod", prod)
	second := clustertest.Serve(t, "staging", staging)
	manager, err := cluster.NewManager(first.Kubeconfig, second.Kubeconfig)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	server, err := New(Options{Clusters: manager})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return server, prod, staging
}

// listOn reads cluster's Deployments list as a client does: asking for the
// custom columns the preferences hold, one layout for every cluster.
func listOn(t *testing.T, server *Server, cluster string) api.ListPage {
	t.Helper()
	columns := apiPrefs{server}.Preferences().Columns
	kept := columns.Kinds["deployments"]
	var fields []string
	for _, field := range kept.Fields {
		fields = append(fields, field.Render+":"+field.Path)
	}
	page, fail := apiReads{server}.ListResources(context.Background(),
		api.ListQuery{Cluster: cluster, Kind: "deployments", Fields: fields})
	if fail != nil {
		t.Fatalf("the list on %s failed: %+v", cluster, fail.Reason)
	}
	return page
}

// hasField reports whether the list draws a visible custom column for spec.
func hasField(page api.ListPage, spec string) bool {
	for _, column := range page.Columns {
		if column.Key == "f:"+spec {
			return column.Visible
		}
	}
	return false
}

// nothingWritten fails on any request a cluster was sent that is not a read.
// An access review is the one POST allowed: a question nothing keeps.
func nothingWritten(t *testing.T, name string, fake *recordingCluster) {
	t.Helper()
	for _, request := range fake.requests() {
		if request == "POST /apis/authorization.k8s.io/v1/selfsubjectaccessreviews" {
			continue
		}
		if !strings.HasPrefix(request, "GET ") {
			t.Errorf("%s was sent %s while columns were edited", name, request)
		}
	}
}

// Columns set on one cluster's Deployments list are drawn on a second
// cluster's without being set again, and the other way round: one layout.
func TestColumnsSetOnOneClusterAreDrawnOnTheOther(t *testing.T) {
	server, _, _ := twoClusters(t)
	prefs := apiPrefs{server}
	prod, staging := "prod", "staging"
	// What a page writes from either cluster: the kind, the same layout.
	onProd, onStaging := "deployments", "deployments"

	if err := prefs.SetColumnVisible(onProd, imageKey(t), false); err != nil {
		t.Fatal(err)
	}
	for _, spec := range []string{pullField, envField, probeField} {
		if err := prefs.AddColumnField(onProd, spec, ""); err != nil {
			t.Fatal(err)
		}
	}
	for _, cluster := range []string{prod, staging} {
		page := listOn(t, server, cluster)
		if columnVisible(t, page, "Image") {
			t.Errorf("%s draws Image, hidden on prod's list", cluster)
		}
		for _, spec := range []string{pullField, envField, probeField} {
			if !hasField(page, spec) {
				t.Errorf("%s does not draw %s, added on prod's list", cluster, spec)
			}
		}
	}

	// A change made on staging is prod's too.
	if err := prefs.SetColumnVisible(onStaging, imageKey(t), true); err != nil {
		t.Fatal(err)
	}
	for _, cluster := range []string{prod, staging} {
		if !columnVisible(t, listOn(t, server, cluster), "Image") {
			t.Errorf("%s hides Image, shown again on staging's list", cluster)
		}
	}
}

// Every column edit, export and import included, is the console's own
// preference: neither cluster is sent anything but reads.
func TestEditingColumnsSendsTheClustersNothingButReads(t *testing.T) {
	server, prodFake, stagingFake := twoClusters(t)
	prefs := apiPrefs{server}
	prod, staging := "prod", "staging"
	// What a page writes from either cluster: the kind, the same layout.
	onProd, onStaging := "deployments", "deployments"
	image := imageKey(t)
	ready := keyOf(t, "Ready")
	width := 180

	edits := []struct {
		name string
		run  func() error
	}{
		{"hide", func() error { return prefs.SetColumnVisible(onProd, image, false) }},
		{"width", func() error { return prefs.SetColumnWidth(onProd, image, &width) }},
		{"order", func() error { return prefs.SetColumnOrder(onProd, image, 0) }},
		// What a drag in the header sends (setColumnBeside).
		{"place", func() error { return prefs.SetColumnPlace(onProd, image, ready, true) }},
		{"label", func() error { return prefs.SetColumnLabel(onProd, image, "Img") }},
		{"add", func() error { return prefs.AddColumnField(onProd, pullField, "") }},
		{"remove", func() error { return prefs.RemoveColumnField(onProd, "f:"+pullField) }},
		{"density", func() error { return prefs.SetColumnDensity("compact") }},
		{"write on staging", func() error { return prefs.SetColumnVisible(onStaging, image, true) }},
		{"place on staging", func() error { return prefs.SetColumnPlace(onStaging, image, ready, false) }},
		// API coverage, not a gesture: the page sends no scope, so a reset of
		// the widths or of the order alone comes only from a client of the API.
		{"reset widths on staging", func() error { return prefs.ResetColumns(onStaging, "widths") }},
		{"reset order", func() error { return prefs.ResetColumns(onProd, "order") }},
		// What the page's Reset sends.
		{"reset on staging", func() error { return prefs.ResetColumns(onStaging, "all") }},
		{"reset", func() error { return prefs.ResetColumns(onProd, "all") }},
		{"import preview", func() error {
			file, err := prefs.ExportColumns()
			if err != nil {
				return err
			}
			_, err = prefs.ImportColumns(file, false)
			return err
		}},
		{"import", func() error {
			file, err := prefs.ExportColumns()
			if err != nil {
				return err
			}
			_, err = prefs.ImportColumns(file, true)
			return err
		}},
	}
	for _, edit := range edits {
		if err := edit.run(); err != nil {
			t.Fatalf("%s: %v", edit.name, err)
		}
		listOn(t, server, prod)
		listOn(t, server, staging)
	}
	if len(prodFake.requests()) == 0 || len(stagingFake.requests()) == 0 {
		t.Fatal("a cluster was asked nothing: the lists did not reach it")
	}
	nothingWritten(t, "prod", prodFake)
	nothingWritten(t, "staging", stagingFake)
}

// keyOf is the key of the deployments list's column titled title.
func keyOf(t *testing.T, title string) string {
	t.Helper()
	for i, column := range declaredColumns("deployments") {
		if column.Title == title {
			return columnKey(column.Title, i)
		}
	}
	t.Fatalf("the deployments list declares no %s column", title)
	return ""
}
