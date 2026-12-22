package redis

import (
	"errors"
	"slices"
	"testing"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

// What a deployment's pods say about it, with no tunnel: health from their
// readiness, engine and version from their image.

type statusBody struct {
	Name       string `json:"name"`
	Health     string `json:"health"`
	Ready      int    `json:"ready"`
	Total      int    `json:"total"`
	Engine     string `json:"engine"`
	EngineFrom string `json:"engineFrom"`
	Version    string `json:"version"`
	Image      string `json:"image"`
	Primary    string `json:"primary"`
	Nodes      []struct {
		Name  string `json:"name"`
		Role  string `json:"role"`
		State string `json:"state"`
	} `json:"nodes"`
}

type statusFold struct {
	Namespaces []struct {
		Name        string       `json:"name"`
		Deployments []statusBody `json:"deployments"`
	} `json:"namespaces"`
}

// runPods gives every pod of the namespace a server container on image (an
// exporter beside it, which must not count), ready unless named in notReady.
func (h *fakeHost) runPods(t *testing.T, namespace, image string, notReady ...string) {
	t.Helper()
	for i := range h.objects["pods"] {
		pod := &h.objects["pods"][i]
		if pod.GetNamespace() != namespace {
			continue
		}
		containers := []any{
			map[string]any{"name": "metrics", "image": "docker.io/bitnami/redis-exporter:1.62.0"},
			map[string]any{"name": "redis", "image": image},
		}
		if err := unstructured.SetNestedSlice(pod.Object, containers, "spec", "containers"); err != nil {
			t.Fatal(err)
		}
		ready := "True"
		if slices.Contains(notReady, pod.GetName()) {
			ready = "False"
		}
		conditions := []any{map[string]any{"type": "Ready", "status": ready}}
		if err := unstructured.SetNestedSlice(pod.Object, conditions, "status", "conditions"); err != nil {
			t.Fatal(err)
		}
	}
}

func statusIn(t *testing.T, h *fakeHost, namespace string) []statusBody {
	t.Helper()
	w := serve(t, h, "/x/kind/redis/")
	if h.forwards != 0 {
		t.Fatalf("the inventory opened %d tunnel(s); status is read from the API server only", h.forwards)
	}
	body := decode[statusFold](t, w)
	for _, ns := range body.Namespaces {
		if ns.Name == namespace {
			return ns.Deployments
		}
	}
	t.Fatalf("no namespace %q", namespace)
	return nil
}

func TestEveryPodReadyIsHealthyWithTheImagesEngineAndVersion(t *testing.T) {
	h := newHost()
	bitnamiRedis(t, h, "apps", "cache", "replication")
	h.runPods(t, "apps", "docker.io/bitnami/redis:7.4.2-debian-12-r0")
	got := statusIn(t, h, "apps")
	if len(got) != 1 {
		t.Fatalf("apps = %+v, want one deployment", got)
	}
	d := got[0]
	if d.Health != healthHealthy || d.Ready != 4 || d.Total != 4 {
		t.Fatalf("health %q %d/%d, want healthy 4/4: the headless Service's pods are counted once", d.Health, d.Ready, d.Total)
	}
	if d.Engine != "Redis" || d.EngineFrom != "image" || d.Version != "7.4" || d.Image != "docker.io/bitnami/redis:7.4.2-debian-12-r0" {
		t.Fatalf("engine %q from %q, version %q, image %q; want Redis from image, 7.4, the server's image and not the exporter's",
			d.Engine, d.EngineFrom, d.Version, d.Image)
	}
	if d.Primary != "cache-redis-master-0" {
		t.Fatalf("primary = %q, want cache-redis-master-0", d.Primary)
	}
	if len(d.Nodes) != 4 || d.Nodes[0].Name != "cache-redis-master-0" || d.Nodes[0].Role != rolePrimary || d.Nodes[1].Role != roleReplica {
		t.Fatalf("nodes = %+v, want the primary first, then three replicas", d.Nodes)
	}
}

func TestSomePodsNotReadyIsDegradedAndNoneIsDown(t *testing.T) {
	h := newHost()
	bitnamiValkey(t, h, "apps", "kv")
	h.runPods(t, "apps", "valkey/valkey:8.1.1-alpine", "kv-valkey-replicas-1")
	d := statusIn(t, h, "apps")[0]
	if d.Health != healthDegraded || d.Ready != 2 || d.Total != 3 || d.Engine != "Valkey" || d.Version != "8.1" {
		t.Fatalf("got %+v, want degraded 2/3 Valkey 8.1", d)
	}
	var state string
	for _, n := range d.Nodes {
		if n.Name == "kv-valkey-replicas-1" {
			state = n.State
		}
	}
	if state != stateNotReady {
		t.Fatalf("kv-valkey-replicas-1 is %q, want notready", state)
	}

	h = newHost()
	bitnamiValkey(t, h, "apps", "kv")
	h.runPods(t, "apps", "valkey/valkey:8.1.1", "kv-valkey-primary-0", "kv-valkey-replicas-0", "kv-valkey-replicas-1")
	if d := statusIn(t, h, "apps")[0]; d.Health != healthDown || d.Ready != 0 || d.Total != 3 {
		t.Fatalf("got %s %d/%d, want down 0/3", d.Health, d.Ready, d.Total)
	}
}

func TestPodsNotReadAreUnknownNeverDown(t *testing.T) {
	h := newHost()
	bitnamiRedis(t, h, "apps", "cache", "replication")
	h.listErr["pods"] = errors.New(`pods is forbidden: User "ana" cannot list resource "pods"`)
	d := statusIn(t, h, "apps")[0]
	if d.Health != healthUnknown || d.Total != 4 || d.Ready != 0 {
		t.Fatalf("got %s %d/%d, want unknown over 4 pods", d.Health, d.Ready, d.Total)
	}
	// No image was read: the chart's name still says the engine, and no version.
	if d.Engine != "Redis" || d.EngineFrom != "chart" || d.Version != "" {
		t.Fatalf("engine %q from %q, version %q; want Redis from the chart, no version", d.Engine, d.EngineFrom, d.Version)
	}
	for _, n := range d.Nodes {
		if n.State != stateUnread {
			t.Fatalf("node %+v, want unknown", n)
		}
	}
}

func TestSentinelsAreNotCountedAsServers(t *testing.T) {
	h := newHost()
	redisFailover(t, h, "apps", "ha")
	h.runPods(t, "apps", "redis:7.2.5")
	d := statusIn(t, h, "apps")[0]
	if d.Total != 3 || d.Health != healthHealthy {
		t.Fatalf("got %s %d/%d, want healthy 3/3: the two Sentinel pods hold no keys", d.Health, d.Ready, d.Total)
	}
	if d.Primary != "rfr-ha-0" || d.Version != "7.2" {
		t.Fatalf("primary %q version %q, want rfr-ha-0 and 7.2", d.Primary, d.Version)
	}
}

func TestPodsOnTwoVersionsSayBoth(t *testing.T) {
	h := newHost()
	bitnamiValkey(t, h, "apps", "kv")
	h.runPods(t, "apps", "valkey/valkey:8.0.2")
	for i := range h.objects["pods"] {
		if h.objects["pods"][i].GetName() == "kv-valkey-replicas-1" {
			containers := []any{map[string]any{"name": "valkey", "image": "valkey/valkey:8.1.1"}}
			if err := unstructured.SetNestedSlice(h.objects["pods"][i].Object, containers, "spec", "containers"); err != nil {
				t.Fatal(err)
			}
		}
	}
	if d := statusIn(t, h, "apps")[0]; d.Version != "8.0 / 8.1" {
		t.Fatalf("version = %q, want 8.0 / 8.1 during an upgrade", d.Version)
	}
}

func TestImageVersion(t *testing.T) {
	for image, want := range map[string]string{
		"redis:7.4.2-alpine":                          "7.4",
		"docker.io/bitnami/valkey:8.1.1-debian-12-r0": "8.1",
		"valkey/valkey:8-alpine":                      "8",
		"redis:v7.2.4":                                "7.2",
		"registry.internal:5000/infra/redis:7.0.15":   "7.0",
		"registry.internal:5000/infra/redis":          "",
		"redis:latest":                                "",
		"redis@sha256:0123456789abcdef":               "",
		"redis:7.4.2@sha256:0123456789abcdef":         "7.4",
		"redis":                                       "",
		"redis:20240101":                              "",
		"redis:2024.01":                               "",
		"redis:123":                                   "",
	} {
		if got := imageVersion(image); got != want {
			t.Errorf("imageVersion(%q) = %q, want %q", image, got, want)
		}
	}
}

func TestAModuleImageSaysRedisAndNoVersion(t *testing.T) {
	for image, want := range map[string]string{
		"redislabs/rejson:2.6.6":            "",
		"redislabs/redistimeseries:1.10.11": "",
		"redislabs/redisearch:2.8.4":        "",
		"redislabs/redisgears:1.2.5":        "",
		"redislabs/redisai:1.2.7":           "",
		"redislabs/redisml:0.99.1":          "",
		"redislabs/rebloom:2.2.18":          "",
		"redislabs/redisgraph:2.12.10":      "",
		"redislabs/redisbloom:2.6.3":        "",
		"redislabs/redisjson:2.6.6":         "",
		"redislabs/redismod:1.0":            "",
		// Redis Edge and Redis Raft, tagged by their own version or a commit.
		"redislabs/redisedge-bionic:0.1":         "",
		"redislabs/redisedgevision-bionic:0.1.1": "",
		"redislabs/ng-redis-raft:74b43ad":        "",
		// Not a module image: redis-stack-server's tag is the server's.
		"redis/redis-stack-server:7.4.0-v1": "7.4",
	} {
		h := newHost()
		bitnamiRedis(t, h, "apps", "cache", "standalone")
		h.runPods(t, "apps", image)
		d := statusIn(t, h, "apps")[0]
		if d.Engine != "Redis" || d.Version != want {
			t.Errorf("%s: engine %q version %q, want Redis and %q: a module image's tag is the module's version", image, d.Engine, d.Version, want)
		}
	}
}
