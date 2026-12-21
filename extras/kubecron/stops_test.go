package kubecron

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"

	"github.com/thonicdev/kubetower/extension"
)

// The page's one line names the step whose sentence equals the state's
// (stoppedBy, InstallCollector.tsx). Every path that stops on a check sends
// the two equal, and the equality is held here, where it can be broken (#594).
// Two stops are composed rather than a check's, by design. A Service the
// environment names that is missing, with none found by its label either, is an
// absent collector: the line reads "Collector: not found" and the Service's
// name, and the state's sentence is only its tooltip and its screen-reader
// text. A collector that answers with a status, a version or a count of
// clusters this build cannot use is an unusable one: the line reads
// "Collector: not read" and the state's own sentence.

// stoppedHere is the check whose sentence is the state's, as the page looks
// for it: not ok, not skipped, the same detail.
func stoppedHere(s collectorState) (check, bool) {
	for _, c := range s.Checks {
		if c.State != checkOK && c.State != checkSkipped && c.Detail == s.Detail {
			return c, true
		}
	}
	return check{}, false
}

func TestEveryStopSendsTheStoppingChecksSentenceAsTheStates(t *testing.T) {
	forbidden := func(resource string) k8stesting.ReactionFunc {
		return func(k8stesting.Action) (bool, runtime.Object, error) {
			return true, nil, apierrors.NewForbidden(corev1.Resource(resource), "", errors.New("RBAC"))
		}
	}
	noKey := tokenSecret()
	noKey.Data = map[string][]byte{"other": []byte("x")}
	a, b := collectorService("none"), collectorService("none")
	a.Namespace, b.Namespace = "a", "b"
	noPort := collectorService("bearer")
	noPort.Spec.Ports = nil
	for _, c := range []struct {
		name    string
		clients func() *fake.Clientset
		want    wanted
	}{
		{"none in the cluster", func() *fake.Clientset { return fake.NewClientset() }, nothing},
		{"several labeled", func() *fake.Clientset { return fake.NewClientset(a, b) }, nothing},
		{"services cannot be listed", func() *fake.Clientset {
			c := fake.NewClientset()
			c.PrependReactor("list", "services", forbidden("services"))
			return c
		}, nothing},
		{"the set service missing", func() *fake.Clientset { return fake.NewClientset() }, resolve(collectorConfig{}, "ops/cron", "")},
		{"the set service forbidden", func() *fake.Clientset {
			c := fake.NewClientset()
			c.PrependReactor("get", "services", forbidden("services"))
			return c
		}, resolve(collectorConfig{}, "ops/cron", "")},
		{"no port", func() *fake.Clientset { return fake.NewClientset(noPort, tokenSecret()) }, nothing},
		{"secret missing", func() *fake.Clientset { return fake.NewClientset(collectorService("bearer")) }, nothing},
		{"secret forbidden", func() *fake.Clientset {
			c := fake.NewClientset(collectorService("bearer"), tokenSecret())
			c.PrependReactor("get", "secrets", forbidden("secrets"))
			return c
		}, nothing},
		{"no key in the secret", func() *fake.Clientset { return fake.NewClientset(collectorService("bearer"), noKey) }, nothing},
		{"unset where only the environment may name it", func() *fake.Clientset { return fake.NewClientset() }, resolveShared(collectorConfig{})},
		{"an invalid configuration", func() *fake.Clientset { return fake.NewClientset() }, wanted{Invalid: CollectorEnv + "=not a service"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := discover(context.Background(), viaClientset(c.clients()), c.want)
			if f.State == "ok" || f.Detail == "" {
				t.Fatalf("%+v: not a stop", f.collectorState)
			}
			if _, ok := stoppedHere(f.collectorState); !ok {
				t.Errorf("state %q says %q, and no check that stopped says it: %+v", f.State, f.Detail, f.Checks)
			}
		})
	}

	// Past discovery, the session's own stops (openSession's fail).
	for _, c := range []struct {
		name string
		set  func(*fakeHost, *fakeCollector)
	}{
		{"unreachable", func(h *fakeHost, _ *fakeCollector) { h.forwardErr = errors.New("no pod") }},
		{"an unreadable answer", func(_ *fakeHost, fc *fakeCollector) { fc.answers["/api/v1/collector"] = "not json" }},
		{"read-only", func(h *fakeHost, _ *fakeCollector) { h.forwardErr = extension.ErrReadOnly }},
		{"token refused", func(h *fakeHost, _ *fakeCollector) {
			s := tokenSecret()
			s.Data["api-token"] = []byte("wrong")
			if err := h.clients.Tracker().Update(corev1.SchemeGroupVersion.WithResource("secrets"), s, "kubecron"); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run("session: "+c.name, func(t *testing.T) {
			h, fc := hostWithCollector(t)
			c.set(h, fc)
			k := testExtra()
			k.collector = collectorConfig{}
			rec := serve(t, k.status(h), "/x/docker-desktop/kubecron/status", nil)
			var out statusAnswer
			if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || rec.Code != http.StatusOK {
				t.Fatalf("%d %s", rec.Code, rec.Body)
			}
			if out.Collector.State == "ok" {
				t.Fatalf("%+v: not a stop", out.Collector)
			}
			if _, ok := stoppedHere(out.Collector); !ok {
				t.Errorf("state %q says %q, and no check that stopped says it: %+v", out.Collector.State, out.Collector.Detail, out.Collector.Checks)
			}
		})
	}
}

// With no CronJob to show, /status still says why there is no collector: an
// absent collector keeps its own reason, which only an ok one trades for
// nothingToAsk.
func TestTheStatusWithNoCronJobKeepsAnAbsentCollectorsReason(t *testing.T) {
	h := &fakeHost{objects: map[string][]unstructured.Unstructured{}, clients: fake.NewClientset()}
	k := testExtra()
	k.collector = collectorConfig{}
	rec := serve(t, k.status(h), "/x/docker-desktop/kubecron/status", nil)
	var out statusAnswer
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if out.Collector.State != "absent" || out.Collector.Detail == nothingToAsk {
		t.Fatalf("%+v: the absent collector's reason was not kept", out.Collector)
	}
	if _, ok := stoppedHere(out.Collector); !ok {
		t.Errorf("state %q says %q, and no check that stopped says it", out.Collector.State, out.Collector.Detail)
	}
}
