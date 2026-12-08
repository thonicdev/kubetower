package resources

import (
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// A row's object is converted for its custom columns only when the projector
// reads it: one that draws nothing (its read's client left) costs no
// conversion.
func TestAnObjectIsConvertedOnlyWhenAProjectorReadsIt(t *testing.T) {
	conversions := 0
	was := projected
	projected = func(object metav1.Object) map[string]any {
		conversions++
		return was(object)
	}
	t.Cleanup(func() { projected = was })

	var objects []object
	for _, name := range []string{"cart", "ledger", "storefront"} {
		objects = append(objects, object{
			meta: &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "shop"}},
			row:  func(time.Time, *Usage) []Cell { return []Cell{{Text: name}} },
		})
	}
	skip := func(func() map[string]any, time.Time) []Cell { return []Cell{{Text: Missing}} }
	if rows := build(objects, Matcher{}, nil, "", nil, time.Now(), skip); len(rows) != 3 {
		t.Fatalf("%d rows, want 3", len(rows))
	}
	if conversions != 0 {
		t.Errorf("a projector that read nothing cost %d conversions, want 0", conversions)
	}
	read := func(object func() map[string]any, _ time.Time) []Cell {
		return []Cell{{Text: object()["metadata"].(map[string]any)["name"].(string)}}
	}
	rows := build(objects, Matcher{}, nil, "", nil, time.Now(), read)
	if conversions != 3 || rows[1].Cells[1].Text != "ledger" {
		t.Errorf("%d conversions, row %+v; want 3 and each object's own name", conversions, rows[1].Cells)
	}
}
