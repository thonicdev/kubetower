package web

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/thonicdev/kubetower/internal/api"
	"github.com/thonicdev/kubetower/internal/columns"
	"github.com/thonicdev/kubetower/internal/customresources"
	"github.com/thonicdev/kubetower/internal/fieldpath"
)

// The bounds on custom columns: no recursive descent on any kind, cells that
// stop once the client has left, and no arrangement kept for a malformed kind.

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

func TestThePickerOffersOnlyPrinterColumnsAFieldReads(t *testing.T) {
	offered := offeredPrinterColumns([]customresources.PrinterColumn{
		{Name: "Ready", JSONPath: ".status.conditions[?(@.type==\"Ready\")].status", Type: "string"},
		{Name: "Images", JSONPath: "..image", Type: "string", Priority: 1},
		{Name: "Phase", JSONPath: ".status.phase", Type: "string", Priority: 1},
		{Name: "Synced", JSONPath: ".status.conditions[?(@.type!=\"Ready\")].status", Type: "string"},
	})
	// Ready reads through the one filter a field takes, an equality; Images
	// descends and Synced filters on `!=`: neither is a path a custom column
	// reads, and the list still draws both by their own paths.
	names := []string{}
	for _, column := range offered {
		names = append(names, column.Name)
	}
	if !slices.Equal(names, []string{"Ready", "Phase"}) || !offered[0].Shown || offered[1].Shown {
		t.Errorf("offered = %+v, want Ready (shown) and Phase (wide)", offered)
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
	reads := 0
	object := func() map[string]any {
		reads++
		return map[string]any{"metadata": map[string]any{"name": "cart"}, "spec": map[string]any{"replicas": int64(3)}}
	}
	if cells := project(object, time.Now()); len(cells) != 1 || cells[0].Text != "3" {
		t.Fatalf("before the end = %+v, want 3", cells)
	}
	cancel()
	if cells := project(object, time.Now()); len(cells) != 1 || cells[0].Text != fieldpath.Missing {
		t.Errorf("after the end = %+v, want one em dash", cells)
	}
	if reads != 1 {
		t.Errorf("the object was converted %d times, want once: not after the end", reads)
	}
}

func TestColumnsAreKeptOnlyForAKindAListCanHave(t *testing.T) {
	server, _ := recordedServer(t)
	prefs := apiPrefs{server}
	width := 120
	for _, kind := range []string{"Made.Up", "Podtemplates", "a..b", "spaces here.example.com", "x/y", "-bad", ""} {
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
		t.Errorf("the store holds %v, want no malformed kind", got)
	}
	// The core kinds discovery serves without a group are lists the console
	// offers, and arranged like any other.
	for _, kind := range []string{"deployments", "deploy", "helm", "clusters.cluster.x-k8s.io", "podtemplates", "componentstatuses"} {
		if err := prefs.SetColumnLabel(kind, "x.events.warnings", "Warnings"); err != nil {
			t.Errorf("SetColumnLabel(%q) = %v, want it kept", kind, err)
		}
		if err := prefs.AddColumnField(kind, pullField, ""); err != nil {
			t.Errorf("AddColumnField(%q) = %v, want it kept", kind, err)
		}
		if err := prefs.SetColumnVisible(kind, "x.events.warnings", false); err != nil {
			t.Errorf("SetColumnVisible(%q) = %v, want it kept", kind, err)
		}
		if err := prefs.ResetColumns(kind, "all"); err != nil {
			t.Errorf("ResetColumns(%q) = %v, want it done", kind, err)
		}
	}
}

// The list read builds its fetch with its own request's context: a client that
// left gets no field read.
func TestAListReadsFetchStopsReadingFieldsOnceItsClientLeft(t *testing.T) {
	fields, err := parseFields("deployments", []string{"value:.spec.replicas"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	ask := listAskOf(ctx, api.ListQuery{Kind: "deployments", Selector: "app=cart"}, "shop", nil, fields)
	if ask.namespace != "shop" || ask.selector != "app=cart" {
		t.Errorf("ask = %+v, want the query's namespace and selector", ask)
	}
	object := func() map[string]any { return map[string]any{"spec": map[string]any{"replicas": int64(3)}} }
	if cells := ask.project(object, time.Now()); len(cells) != 1 || cells[0].Text != fieldpath.Missing {
		t.Errorf("a read whose client left drew %+v, want one em dash", cells)
	}
}

// A list read spends at most projectionBudget on its custom columns, across
// every object: past it, an object's cells are the em dash marked unread,
// saying why, whatever path was asked for.
func TestAListReadsTimeForCustomColumnsIsBounded(t *testing.T) {
	was := projectionBudget
	projectionBudget = time.Nanosecond
	t.Cleanup(func() { projectionBudget = was })
	field, err := fieldpath.Parse("value:.spec.replicas")
	if err != nil {
		t.Fatal(err)
	}
	project := projector(context.Background(), []fieldpath.Field{field}, false)
	object := func() map[string]any { return map[string]any{"spec": map[string]any{"replicas": int64(3)}} }
	if cells := project(object, time.Now()); cells[0].Text != "3" {
		t.Fatalf("the first object = %+v, want 3: the budget is spent by reading", cells)
	}
	for range 3 {
		if cells := project(object, time.Now()); cells[0].Text != fieldpath.Missing || cells[0].Unread != notReadInTime {
			t.Errorf("past the budget = %+v, want an em dash marked unread, saying why", cells)
		}
	}
}

// The order arm of a column's place takes an extension's column the store has
// never held, as the target arm does.
func TestAnExtensionsColumnIsPlacedByOrder(t *testing.T) {
	server, _ := recordedServer(t)
	prefs := apiPrefs{server}
	if err := prefs.SetColumnOrder("deployments", "x.events.warnings", 1); err != nil {
		t.Fatalf("SetColumnOrder = %v", err)
	}
	layout := server.columns.Arrangement("deployments", server.columns.Own("deployments", titlesOf("deployments")))
	if len(layout.Columns) < 2 || layout.Columns[1].Title != "x.events.warnings" {
		t.Errorf("columns = %+v, want the extension's second", layout.Columns)
	}
}

// The order arm takes a new extension's column only while the kind holds
// fewer than MaxExtras, as the target arm does: past it, a 400 and nothing
// stored.
func TestTheOrderArmKeepsAtMostMaxExtras(t *testing.T) {
	server, _ := recordedServer(t)
	prefs := apiPrefs{server}
	for i := range columns.MaxExtras + 8 {
		err := prefs.SetColumnOrder("deployments", fmt.Sprintf("x.e.c%d", i), 1)
		if i < columns.MaxExtras && err != nil {
			t.Fatalf("column %d: SetColumnOrder = %v, want it placed", i, err)
		}
		if i >= columns.MaxExtras && !errors.Is(err, api.ErrInvalid) {
			t.Errorf("column %d: SetColumnOrder = %v, want a 400 past MaxExtras", i, err)
		}
	}
	stored := 0
	for _, title := range server.columns.Own("deployments", titlesOf("deployments")) {
		if columns.ExtraKey(title) {
			stored++
		}
	}
	if stored != columns.MaxExtras {
		t.Errorf("the store keeps %d extension columns, want %d", stored, columns.MaxExtras)
	}
}

// Hiding and resizing take a new extension's column only while the kind holds
// fewer than MaxExtras, as placing it does: past it, a 400 and nothing stored.
func TestHidingAndResizingKeepAtMostMaxExtras(t *testing.T) {
	width := 120
	for name, gesture := range map[string]func(apiPrefs, string) error{
		"hide":   func(p apiPrefs, key string) error { return p.SetColumnVisible("deployments", key, false) },
		"resize": func(p apiPrefs, key string) error { return p.SetColumnWidth("deployments", key, &width) },
	} {
		server, _ := recordedServer(t)
		prefs := apiPrefs{server}
		for i := range columns.MaxExtras + 8 {
			err := gesture(prefs, fmt.Sprintf("x.e.c%d", i))
			if i < columns.MaxExtras && err != nil {
				t.Fatalf("%s column %d = %v, want it stored", name, i, err)
			}
			if i >= columns.MaxExtras && !errors.Is(err, api.ErrInvalid) {
				t.Errorf("%s column %d = %v, want a 400 past MaxExtras", name, i, err)
			}
		}
		stored := 0
		for _, title := range server.columns.Own("deployments", titlesOf("deployments")) {
			if columns.ExtraKey(title) {
				stored++
			}
		}
		if stored != columns.MaxExtras {
			t.Errorf("%s: the store keeps %d extension columns, want %d", name, stored, columns.MaxExtras)
		}
	}
}

// Hiding a custom column the kind does not hold is a 400, not a stored flag.
func TestHidingACustomColumnTheKindDoesNotHoldIsRefused(t *testing.T) {
	server, _ := recordedServer(t)
	prefs := apiPrefs{server}
	if err := prefs.SetColumnVisible("deployments", "f:value:.spec.replicas", false); !errors.Is(err, api.ErrInvalid) {
		t.Errorf("SetColumnVisible = %v, want a 400", err)
	}
	if layout := server.columns.Arrangement("deployments", titlesOf("deployments")); layout.Custom {
		t.Errorf("the store kept %+v", layout)
	}
}

// The order arm places only a custom column the kind holds: a refused path, or
// one never added, is a 400 rather than a silent success.
func TestTheOrderArmRefusesACustomColumnTheKindDoesNotHold(t *testing.T) {
	server, _ := recordedServer(t)
	prefs := apiPrefs{server}
	for _, key := range []string{"f:value:..name", "f:value:.spec.replicas"} {
		if err := prefs.SetColumnOrder("deployments", key, 1); !errors.Is(err, api.ErrInvalid) {
			t.Errorf("SetColumnOrder(%s) = %v, want a 400", key, err)
		}
	}
	if got := server.columns.Fields("deployments"); len(got) != 0 {
		t.Errorf("the store kept %v", got)
	}
}

// Two seconds a read: what a 5 s refresh can afford per open tab.
func TestTheProjectionBudgetIsTwoSeconds(t *testing.T) {
	if projectionBudget != 2*time.Second {
		t.Errorf("projectionBudget = %v, want 2s", projectionBudget)
	}
}
