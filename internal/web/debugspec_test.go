package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/thonicdev/kubetower/internal/api"
	"github.com/thonicdev/kubetower/internal/terminal"
)

// fakeDebug records the spec a debug channel was handed.
type fakeDebug struct {
	Terminals
	got []terminal.DebugSpec
}

func (f *fakeDebug) FramedDebug(_ http.ResponseWriter, _ *http.Request, spec terminal.DebugSpec) {
	f.got = append(f.got, spec)
}

// The plan's pod, image and target reach the terminal as they were agreed,
// each in its own place, and the plan names the image and the target where
// they belong.
func TestTheDebugPlanReachesTheTerminalFieldForField(t *testing.T) {
	req := api.DebugRequest{Namespace: "shop", Pod: "api-1", Image: "busybox:1.36", Target: "app"}
	fake := &fakeDebug{}
	s := &Server{claude: fake}

	apiChannels{s: s}.ServeDebug(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil), "prod", req)
	want := terminal.DebugSpec{Namespace: "shop", Pod: "api-1", Image: "busybox:1.36", Target: "app"}
	if len(fake.got) != 1 || fake.got[0] != want {
		t.Fatalf("the terminal was handed %+v, want [%+v]", fake.got, want)
	}

	facts, err := apiActs{s: s}.PreviewDebug(context.Background(), "prod", req)
	if err != nil {
		t.Fatal(err)
	}
	if len(facts.Targets) != 1 || facts.Targets[0].Name != "api-1" || facts.Targets[0].Namespace != "shop" ||
		facts.Targets[0].Note != "an ephemeral container running busybox:1.36, seeing the processes of app" {
		t.Errorf("the plan's target is %+v", facts.Targets)
	}
	if !strings.Contains(facts.Headline, "running busybox:1.36 to pod shop/api-1") {
		t.Errorf("the headline is %q", facts.Headline)
	}
}
