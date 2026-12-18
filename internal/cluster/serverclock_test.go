package cluster

import (
	"net/http"
	"testing"
	"time"

	"github.com/thonicdev/kubetower/internal/cluster/clustertest"
)

// A client's ServerNow follows the Date its API server answers with: this
// process's time until an answer, then the server's, an hour ahead here.
func TestServerNowFollowsTheAPIServersDate(t *testing.T) {
	t.Setenv("KT_IN_CONTAINER", "0")
	ahead := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Date", time.Now().Add(time.Hour).UTC().Format(http.TimeFormat))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"major":"1","minor":"34","gitVersion":"v1.34.0"}`))
	})
	manager, err := NewManager(clustertest.Serve(t, "skewed", ahead).Kubeconfig)
	if err != nil {
		t.Fatal(err)
	}
	client, err := manager.Client("skewed")
	if err != nil {
		t.Fatal(err)
	}
	if d := client.ServerNow().Sub(time.Now()); d < -time.Second || d > time.Second {
		t.Fatalf("before any answer ServerNow is %v from this process's clock, want none", d)
	}
	if _, err := client.Clients.Discovery().ServerVersion(); err != nil {
		t.Fatal(err)
	}
	if d := client.ServerNow().Sub(time.Now()); d < time.Hour-2*time.Second || d > time.Hour+time.Second {
		t.Errorf("after an answer dated an hour ahead, ServerNow is %v ahead, want an hour", d)
	}
}
