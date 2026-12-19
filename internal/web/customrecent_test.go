package web

import (
	"net/http"
	"testing"

	"github.com/thonicdev/kubetower/internal/cluster/clustertest"
)

// The console's own engine remembers which view reads it recorded: without
// it, every 30 s refresh of every open view is one audit record.
func TestTheConsolesEngineRemembersRecordedViewReads(t *testing.T) {
	t.Setenv("KT_IN_CONTAINER", "0")
	s := serverOver(t, clustertest.Serve(t, "prod", http.NotFoundHandler()).Kubeconfig)
	if s.customEngine().Recent == nil {
		t.Fatal("the engine records every refresh: no memory of recorded reads")
	}
	if s.customEngine().Recent != s.customEngine().Recent {
		t.Error("each draw is handed another memory, so none is remembered")
	}
}
