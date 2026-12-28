package overview

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"

	"github.com/thonicdev/kubetower/internal/access/accesstest"
	"github.com/thonicdev/kubetower/internal/cluster"
	"github.com/thonicdev/kubetower/internal/resources"
)

// An API group may hold dozens of kinds, and its page is read again while it is open.
func TestThePageOfAnAPIGroupReadsAFewKindsAtATime(t *testing.T) {
	var now, most atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		n := now.Add(1)
		defer now.Add(-1)
		for seen := most.Load(); n > seen && !most.CompareAndSwap(seen, n); seen = most.Load() {
		}
		time.Sleep(20 * time.Millisecond)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"kind":"PartialObjectMetadataList","apiVersion":"meta.k8s.io/v1","metadata":{},"items":[{"metadata":{"name":"one"}}]}`))
	}))
	t.Cleanup(server.Close)
	// Without the client's own pace, which would hide how many are asked at once.
	clients, err := kubernetes.NewForConfig(&rest.Config{Host: server.URL, QPS: -1})
	if err != nil {
		t.Fatal(err)
	}
	var kinds []GroupKind
	for i := range 3 * groupInFlight {
		plural := fmt.Sprintf("kind%ds", i)
		kinds = append(kinds, GroupKind{Slug: plural + ".example.com", Question: resources.ClusterScoped("example.com", "v1", plural)})
	}
	got, err := CustomKindsGroup(context.Background(), (&accesstest.Reviews{Answer: func(accesstest.Question) (bool, error) { return true, nil }}).Gate(),
		&cluster.Client{Context: "test", Clients: clients}, resources.Scope{}, kinds,
		[]Definition{{Name: kinds[1].Slug, APIGroup: "example.com", Unready: "Established: Installing"}}, true)
	if err != nil {
		t.Fatal(err)
	}
	for i, tile := range got.Tiles {
		if tile.Err != nil || tile.Total != 1 {
			t.Errorf("%s: total %d, error %v; want each kind read", tile.Slug, tile.Total, tile.Err)
		}
		var wrong []WrongCount
		if i == 1 {
			wrong = []WrongCount{{1, "not established", ClassBad}}
		}
		if !slices.Equal(tile.Wrong, wrong) {
			t.Errorf("%s: wrong %v; want %v, on its own tile alone", tile.Slug, tile.Wrong, wrong)
		}
	}
	if n := most.Load(); n > groupInFlight || n < 2 {
		t.Errorf("%d kinds read at once; want at most %d, and not one by one", n, groupInFlight)
	}
}
