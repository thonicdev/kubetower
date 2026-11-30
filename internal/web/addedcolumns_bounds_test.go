package web

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/thonicdev/kubetower/internal/api"
	"github.com/thonicdev/kubetower/internal/customresources"
	"github.com/thonicdev/kubetower/internal/fieldpath"
)

// The bounds the review of #255 asked for before the merge: no recursive
// descent on any kind, cells that stop once the client has left, and no
// arrangement kept for a kind no list can have.

func TestARecursiveDescentIsRefusedOnEveryKindBeforeAnyRead(t *testing.T) {
	server, fake := recordedServer(t)
	for _, field := range []string{"value:..name", "count:.spec..containers..env", "present:.spec.template..readinessProbe"} {
		_, fail := apiReads{server}.ListResources(context.Background(), api.ListQuery{
			Cluster: "prod", Kind: "deployments", Fields: []string{field},
		})
		if !fail.Invalid() {
			t.Errorf("%s: the list read answered %+v, want an invalid request", field, fail)
		}
		if err := (apiPrefs{server}).AddColumnField("deployments", field, ""); !errors.Is(err, api.ErrInvalid) {
			t.Errorf("%s: AddColumnField = %v, want ErrInvalid", field, err)
		}
		if _, fail := (apiReads{server}).Fields(context.Background(), api.FieldsQuery{
			Cluster: "prod", Kind: "deployments", Preview: field,
		}); !fail.Invalid() {
			t.Errorf("%s: the preview answered %+v, want a bad request", field, fail)
		}
	}
	if got := fake.requests(); len(got) != 0 {
		t.Errorf("the cluster was asked %v; a refused field reads nothing", got)
	}
	if got := server.columns.Fields("deployments"); len(got) != 0 {
		t.Errorf("the store kept %v", got)
	}
}

func TestThePickerOffersNoPrinterColumnWithADescent(t *testing.T) {
	offered := offeredPrinterColumns([]customresources.PrinterColumn{
		{Name: "Ready", JSONPath: ".status.conditions[?(@.type==\"Ready\")].status", Type: "string"},
		{Name: "Images", JSONPath: "..image", Type: "string", Priority: 1},
		{Name: "Phase", JSONPath: ".status.phase", Type: "string", Priority: 1},
	})
	if len(offered) != 2 || offered[0].Name != "Ready" || !offered[0].Shown || offered[1].Name != "Phase" || offered[1].Shown {
		t.Errorf("offered = %+v, want Ready (shown) and Phase (wide), never Images", offered)
	}
}

// A list read whose client leaves stops reading fields: every object after the
// context ends gets em dashes, with no path evaluated.
func TestCellsStopOnceTheReadsContextEnds(t *testing.T) {
	field, err := fieldpath.Parse("value:.spec.replicas")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	project := projector(ctx, []fieldpath.Field{field}, false)
	object := map[string]any{"metadata": map[string]any{"name": "cart"}, "spec": map[string]any{"replicas": int64(3)}}
	if cells := project(object, time.Now()); len(cells) != 1 || cells[0].Text != "3" {
		t.Fatalf("before the end = %+v, want 3", cells)
	}
	cancel()
	if cells := project(object, time.Now()); len(cells) != 1 || cells[0].Text != fieldpath.Missing {
		t.Errorf("after the end = %+v, want one em dash", cells)
	}
}

// The review of #255 stored a heading for 200 made-up kinds out of 200.
func TestColumnsAreKeptOnlyForAKindAListCanHave(t *testing.T) {
	server, _ := recordedServer(t)
	prefs := apiPrefs{server}
	width := 120
	for _, kind := range []string{"made-up", "Made.Up", "x", "a..b", "spaces here.example.com", ""} {
		for name, err := range map[string]error{
			"AddColumnField":    prefs.AddColumnField(kind, pullField, ""),
			"RemoveColumnField": prefs.RemoveColumnField(kind, "f:"+pullField),
			"SetColumnLabel":    prefs.SetColumnLabel(kind, "x.made.up", "W"),
			"SetColumnWidth":    prefs.SetColumnWidth(kind, "x.made.up", &width),
			"SetColumnVisible":  prefs.SetColumnVisible(kind, "x.made.up", false),
			"SetColumnPlace":    prefs.SetColumnPlace(kind, "x.made.up", "x.made.other", true),
			"SetColumnOrder":    prefs.SetColumnOrder(kind, "x.made.up", 0),
			"ResetColumns":      prefs.ResetColumns(kind, "all"),
		} {
			if !errors.Is(err, api.ErrInvalid) {
				t.Errorf("%s(%q) = %v, want ErrInvalid", name, kind, err)
			}
		}
	}
	if got := server.columns.Kinds(); len(got) != 0 {
		t.Errorf("the store holds %v, want no made-up kind", got)
	}
	for _, kind := range []string{"deployments", "deploy", "helm", "clusters.cluster.x-k8s.io"} {
		if err := prefs.SetColumnLabel(kind, "x.events.warnings", "Warnings"); err != nil {
			t.Errorf("SetColumnLabel(%q) = %v, want it kept", kind, err)
		}
	}
}
