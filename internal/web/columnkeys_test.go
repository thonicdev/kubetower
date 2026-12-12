package web

// A column added to a kind does not renumber the keys of the columns after it.
// A browser files its stored widths, order and hidden flags by key
// (columnMemory.ts), so a renumbered key silently drops them.

import (
	"strings"
	"testing"

	"github.com/thonicdev/kubetower/internal/columns"
	"github.com/thonicdev/kubetower/internal/fieldpath"
	"github.com/thonicdev/kubetower/internal/resources"
)

func TestThePodsKeysAreTheOnesStoredArrangementsHold(t *testing.T) {
	page := arrangedColumns(resources.ColumnsOf("pods"), columns.Layout{}, nil, false)

	byLabel := map[string]string{}
	order := map[string]int{}
	for _, column := range page {
		byLabel[column.Label] = column.Key
		order[column.Label] = column.Order
	}
	// The keys of the Pods list before IP was added, as browsers have stored them.
	for label, key := range map[string]string{
		"Name": "name-0", "Namespace": "namespace-1", "Ready": "ready-2", "Status": "status-3",
		"Restarts": "restarts-4", "CPU": "cpu-5", "Memory": "memory-6", "Containers": "containers-7",
		"Controlled by": "controlled-by-8", "Node": "node-9", "QoS": "qos-10", "Age": "age-11",
	} {
		if byLabel[label] != key {
			t.Errorf("%s is keyed %q, want %q: an arrangement stored under it no longer applies",
				label, byLabel[label], key)
		}
	}
	// IP is keyed after them, and still drawn before Node.
	if byLabel["IP"] != "ip-12" {
		t.Errorf("IP is keyed %q, want ip-12, after the original columns", byLabel["IP"])
	}
	if !(order["Controlled by"] < order["IP"] && order["IP"] < order["Node"]) {
		t.Errorf("orders: Controlled by %d, IP %d, Node %d; IP belongs between them",
			order["Controlled by"], order["IP"], order["Node"])
	}

	// And every key resolves back to its column, which is what a write names.
	for _, column := range page {
		title, err := columnTitle("pods", column.Key)
		if err != nil || title != column.Label {
			t.Errorf("key %q resolves to %q (%v), want %q", column.Key, title, err, column.Label)
		}
	}
}

// Two appended columns take the keys after the originals, in declared order;
// none of the originals moves.
func TestAppendedColumnsAreKeyedAfterTheOriginals(t *testing.T) {
	declared := []resources.Column{
		{Title: "Name"}, {Title: "New", Appended: true}, {Title: "Status"},
		{Title: "Later", Appended: true}, {Title: "Age"},
	}
	got := strings.Join(columnKeys(declared), ",")
	want := "name-0,new-3,status-1,later-4,age-2"
	if got != want {
		t.Errorf("keys = %s, want %s", got, want)
	}
}

// A custom or an extension's column beside the declared ones changes none of
// their keys, IP's included, and every key the list sends resolves back through
// columnTitle, which is what a resize, a move, a hide or a rename names.
func TestAddedColumnsLeaveTheDeclaredKeysAlone(t *testing.T) {
	field, err := fieldpath.Parse("value:.spec.priority")
	if err != nil {
		t.Fatal(err)
	}
	table := resources.Table{Kind: "pods", Columns: resources.ColumnsOf("pods")}
	for _, c := range []struct {
		name   string
		fields []fieldpath.Field
		extras []string
	}{
		{name: "none"},
		{name: "one extension column", extras: []string{"x.netinspect.flows"}},
		{name: "a custom and an extension column", fields: []fieldpath.Field{field}, extras: []string{"x.netinspect.flows"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			grown := withAddedColumns(table, c.fields, c.extras)
			page := arrangedColumns(grown.Columns, columns.Layout{}, nil, false)
			byLabel := map[string]string{}
			for _, column := range page {
				byLabel[column.Label] = column.Key
				title, err := columnTitle("pods", column.Key)
				if err != nil {
					t.Errorf("key %q of the list does not resolve: %v", column.Key, err)
					continue
				}
				if want := column.Label; !added(column.Key) && title != want {
					t.Errorf("key %q resolves to %q, want %q", column.Key, title, want)
				}
			}
			if byLabel["IP"] != "ip-12" || byLabel["Node"] != "node-9" || byLabel["Age"] != "age-11" {
				t.Errorf("IP %q, Node %q, Age %q; want ip-12, node-9, age-11 whatever is added",
					byLabel["IP"], byLabel["Node"], byLabel["Age"])
			}
			// The added columns keep the keys they have on main: their own titles.
			extra := page[len(table.Columns):]
			var want []string
			for _, f := range c.fields {
				want = append(want, f.Key())
			}
			want = append(want, c.extras...)
			if len(extra) != len(want) {
				t.Fatalf("%d added columns, want %d", len(extra), len(want))
			}
			for i, column := range extra {
				if column.Key != want[i] {
					t.Errorf("added column %d keyed %q, want %q", i, column.Key, want[i])
				}
			}
		})
	}
}

// The Helm list's client builds its default keys as the label and the raw index
// (HelmList.tsx DEFAULT_COLUMNS). That agrees with columnKeys as long as no Helm
// column is Appended, which this holds.
func TestTheHelmKeysAreTheLabelAndTheIndex(t *testing.T) {
	for i, key := range columnKeys(helmColumns) {
		if want := columnKey(helmColumns[i].Title, i); key != want {
			t.Errorf("Helm column %d keyed %q, the client builds %q", i, key, want)
		}
	}
}
