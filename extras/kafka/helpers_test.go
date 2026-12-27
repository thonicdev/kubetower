package kafka

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/thonicdev/kubetower/extension"
)

// registry is a custom-resource catalog: the kinds in served resolve, unless
// err answers for all of them.
type registry struct {
	served []string
	err    error
}

func (g registry) All(context.Context) ([]extension.CRD, error) { return nil, errors.New("not used") }

func (g registry) Lookup(_ context.Context, kind string) (extension.CRD, error) {
	if g.err != nil {
		return extension.CRD{}, g.err
	}
	if !slices.Contains(g.served, kind) {
		return extension.CRD{}, fmt.Errorf("%s: %w", kind, extension.ErrUnknownKind)
	}
	plural, grp, _ := strings.Cut(kind, ".")
	return extension.CRD{Group: grp, Version: "v1", Plural: plural, Namespaced: true}, nil
}

// fakeHost answers Definitions and List from what it holds, and ForwardPod
// with a relay to a fake broker, and Reveal from secrets. Any other method of
// extension.Host is nil and panics: this extra uses none, Client included.
type fakeHost struct {
	extension.Host
	reg     registry
	defErr  error
	objects map[string][]map[string]any
	listErr map[string]error
	// listed is every List asked for.
	listed []extension.ListQuery
	// setting is the Messages setting.
	setting string

	addrs map[string]string // pod -> broker address
	// refuse is the error a tunnel to a pod answers.
	refuse map[string]error
	// astray changes what a tunnel says of itself.
	astray func(*extension.Tunnel)
	// fragile is a tunnel that ends with the first connection cut short.
	fragile bool

	// secrets is what Reveal answers, by "namespace/name#key", and revealErr
	// what it answers instead. revealed is what was asked for, and early what
	// was before a tunnel had opened.
	secrets   map[string]string
	revealErr error

	mu              sync.Mutex
	revealed, early []string
	opened          []string
	ports           map[int]bool
	active, peak    int
}

func (h *fakeHost) Definitions(*http.Request, string) (extension.CRDRegistry, error) {
	return h.reg, h.defErr
}

func (h *fakeHost) Setting(_ *http.Request, _, name string) string {
	if name != SettingMessages {
		return ""
	}
	return h.setting
}

func (h *fakeHost) Reveal(_ *http.Request, _, namespace, name, key string) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	at := namespace + "/" + name + "#" + key
	h.revealed = append(h.revealed, at)
	if h.active == 0 {
		h.early = append(h.early, at)
	}
	if h.revealErr != nil {
		return "", h.revealErr
	}
	value, ok := h.secrets[at]
	if !ok {
		return "", extension.ErrNoSuchKey
	}
	return value, nil
}

func (h *fakeHost) List(_ *http.Request, _ string, q extension.ListQuery) (extension.Page, error) {
	h.mu.Lock()
	h.listed = append(h.listed, q)
	h.mu.Unlock()
	if err := h.listErr[q.GVR.Resource]; err != nil {
		return extension.Page{}, err
	}
	out := extension.Page{Complete: true}
	for _, d := range h.objects[q.GVR.Resource] {
		o := unstructured.Unstructured{Object: d}
		name, named := strings.CutPrefix(q.FieldSelector, "metadata.name=")
		k, v, labelled := strings.Cut(q.LabelSelector, "=")
		if (q.Namespace != "" && o.GetNamespace() != q.Namespace) || (named && o.GetName() != name) || (labelled && o.GetLabels()[k] != v) {
			continue
		}
		out.Items = append(out.Items, o)
	}
	return out, nil
}

func (h *fakeHost) ForwardPod(_ *http.Request, _, namespace, pod string, port int) (extension.Tunnel, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.opened = append(h.opened, pod)
	h.ports[port] = true
	if err := h.refuse[pod]; err != nil {
		return extension.Tunnel{}, err
	}
	addr, stop, err := relay(h.addrs[pod], h.fragile)
	if err != nil {
		return extension.Tunnel{}, err
	}
	h.active++
	h.peak = max(h.peak, h.active)
	var once sync.Once
	out := extension.Tunnel{Addr: addr, Pod: pod, PodKnown: true, Stop: func() {
		once.Do(func() {
			stop()
			h.mu.Lock()
			h.active--
			h.mu.Unlock()
		})
	}}
	if h.astray != nil {
		h.astray(&out)
	}
	return out, nil
}

// relay stands for a port-forward: stopping it ends its connections.
func relay(to string, fragile bool) (string, func(), error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", nil, err
	}
	var mu sync.Mutex
	var conns []net.Conn
	stop := func() {
		_ = l.Close()
		mu.Lock()
		defer mu.Unlock()
		for _, c := range conns {
			_ = c.Close()
		}
	}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			up, err := net.Dial("tcp", to)
			if err != nil {
				_ = c.Close()
				continue
			}
			mu.Lock()
			conns = append(conns, c, up)
			mu.Unlock()
			go func() { _, _ = io.Copy(up, c); _ = up.Close() }()
			go func() {
				_, err := io.Copy(c, up)
				_ = c.Close()
				if err != nil && fragile {
					stop()
				}
			}()
		}
	}()
	return l.Addr().String(), stop, nil
}

// rig is a Kafka cluster of n brokers as Strimzi would run it, and what its
// brokers received.
type rig struct {
	host    *fakeHost
	fake    *kfake.Cluster
	brokers int

	mu   sync.Mutex
	seen map[int16]int
}

func (g *rig) received() map[int16]int {
	g.mu.Lock()
	defer g.mu.Unlock()
	out := g.seen
	g.seen = map[int16]int{}
	return out
}

func openRig(t *testing.T, n int, opts ...kfake.Opt) *rig {
	t.Helper()
	fake, err := kfake.NewCluster(append([]kfake.Opt{kfake.NumBrokers(n), kfake.SeedTopics(14, "orders"),
		kfake.SeedTopics(1, "empty", "__consumer_offsets")}, opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fake.Close)
	// Partition p is led by broker p modulo n.
	for p := range int32(14) {
		if err := fake.MoveTopicPartition("orders", p, p%int32(n)); err != nil {
			t.Fatal(err)
		}
	}
	g := &rig{fake: fake, brokers: n, seen: map[int16]int{}}
	g.host = strimzi(n, fake.ListenAddrs())
	return g
}

// fill writes one message to each partition of orders, then starts recording.
func (g *rig) fill(t *testing.T) {
	t.Helper()
	cl, err := kgo.NewClient(kgo.SeedBrokers(g.fake.ListenAddrs()...), kgo.RecordPartitioner(kgo.ManualPartitioner()), kgo.DisableClientMetrics())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	for p := range int32(14) {
		if err := cl.ProduceSync(ctx, &kgo.Record{Topic: "orders", Partition: p, Value: []byte("hello")}).FirstErr(); err != nil {
			t.Fatal(err)
		}
	}
	// Closed before the recording starts: what is recorded is the extra's.
	cl.Close()
	g.record()
}

// silence makes brokers take connections and answer nothing, or nothing to the
// requests of one key where only is not negative.
func (g *rig) silence(t *testing.T, only int16, brokers ...int) {
	t.Helper()
	for _, id := range brokers {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = l.Close() })
		pod := fmt.Sprintf("demo-main-%d", id)
		to := g.host.addrs[pod]
		g.host.addrs[pod] = l.Addr().String()
		go func() {
			for {
				c, err := l.Accept()
				if err != nil {
					return
				}
				go mute(c, to, only)
			}
		}()
	}
}

// mute hands on the requests of c to the broker at to, until the first it is
// to say nothing to.
func mute(c net.Conn, to string, only int16) {
	defer func() { _ = c.Close() }()
	up, err := net.Dial("tcp", to)
	if err != nil {
		return
	}
	defer func() { _ = up.Close() }()
	go func() { _, _ = io.Copy(c, up); _ = c.Close() }()
	for {
		head := make([]byte, 6)
		if _, err := io.ReadFull(c, head); err != nil {
			return
		}
		if only < 0 || int16(binary.BigEndian.Uint16(head[4:])) == only {
			_, _ = io.Copy(io.Discard, c)
			return
		}
		if _, err := up.Write(head); err != nil {
			return
		}
		if _, err := io.CopyN(up, c, int64(binary.BigEndian.Uint32(head))-2); err != nil {
			return
		}
	}
}

func (g *rig) record() {
	g.fake.Control(func(r kmsg.Request) (kmsg.Response, error, bool) {
		g.fake.KeepControl()
		g.mu.Lock()
		defer g.mu.Unlock()
		g.seen[r.Key()]++
		return nil, nil, false
	})
}

func condition(kind string) map[string]any { return map[string]any{"type": kind, "status": "True"} }

func kafkaDoc(ns, name string, listeners []any, status map[string]any) map[string]any {
	return map[string]any{"apiVersion": "kafka.strimzi.io/v1", "kind": "Kafka",
		"metadata": map[string]any{"namespace": ns, "name": name},
		"spec":     map[string]any{"kafka": map[string]any{"version": "4.4.0", "listeners": listeners}},
		"status":   status}
}

func listener(name string, port int64, tls bool, auth string) map[string]any {
	l := map[string]any{"name": name, "port": port, "type": "internal", "tls": tls}
	if auth != "" {
		l["authentication"] = map[string]any{"type": auth}
	}
	return l
}

func brokerPod(ns, cluster string, id int) map[string]any {
	return map[string]any{"apiVersion": "v1", "kind": "Pod",
		"metadata": map[string]any{"namespace": ns, "name": fmt.Sprintf("%s-main-%d", cluster, id), "labels": map[string]any{
			labelCluster: cluster, labelPool: "main", labelBroker: "true", labelController: "false"}},
		"spec":   map[string]any{"nodeName": "node-a"},
		"status": map[string]any{"conditions": []any{condition("Ready")}}}
}

// strimzi is a host holding one Kafka cluster shop/demo of n brokers.
func strimzi(n int, addrs []string) *fakeHost {
	h := &fakeHost{reg: registry{served: []string{ClusterKind, PoolKind, TopicKind, UserKind}}, listErr: map[string]error{},
		addrs: map[string]string{}, refuse: map[string]error{}, ports: map[int]bool{}}
	ids := []any{}
	pods := []map[string]any{}
	for i := range n {
		pod := brokerPod("shop", "demo", i)
		pods, ids = append(pods, pod), append(ids, int64(i))
		h.addrs[fmt.Sprintf("demo-main-%d", i)] = addrs[i]
	}
	h.objects = map[string][]map[string]any{
		"kafkas": {kafkaDoc("shop", "demo", []any{listener("plain", 9092, false, "")},
			map[string]any{"kafkaVersion": "4.4.0", "conditions": []any{condition("Ready")}})},
		"kafkanodepools": {{"metadata": map[string]any{"namespace": "shop", "name": "main", "labels": map[string]any{labelCluster: "demo"}},
			"spec": map[string]any{"replicas": int64(n), "roles": []any{"broker"}}, "status": map[string]any{"nodeIds": ids}}},
		"kafkatopics": {{"metadata": map[string]any{"namespace": "shop", "name": "orders", "labels": map[string]any{labelCluster: "demo"}},
			"spec": map[string]any{}, "status": map[string]any{"conditions": []any{condition("Ready")}}}},
		"pods": pods,
	}
	return h
}

func serve(h extension.Host, method, path, body string, with ...func(*http.Request)) *httptest.ResponseRecorder {
	mux := http.NewServeMux()
	for _, rt := range New().Routes(h) {
		mux.Handle(rt.Method+" /x/{cluster}/kafka"+rt.Pattern, rt.Handler)
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(method, "/x/prod/kafka"+path, strings.NewReader(body))
	for _, f := range with {
		f(req)
	}
	mux.ServeHTTP(rec, req)
	return rec
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var out T
	if rec.Code != http.StatusOK {
		t.Fatalf("answered %d %s", rec.Code, rec.Body)
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decoding %s: %v", rec.Body, err)
	}
	return out
}

const demo = "/clusters/shop/demo"

func readBrokers(t *testing.T, h extension.Host) State {
	t.Helper()
	return decode[State](t, serve(h, http.MethodPost, demo+"/brokers", ""))
}

func readOne(t *testing.T, h extension.Host, topic string) TopicDetail {
	t.Helper()
	return decode[TopicDetail](t, serve(h, http.MethodPost, demo+"/topic", `{"topic":"`+topic+`"}`))
}

// refusedWith asserts a route answers a problem, by status and code.
func refusedWith(t *testing.T, rec *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	var p struct {
		Code string `json:"code"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &p)
	if rec.Code != status || p.Code != code {
		t.Errorf("answered %d %s, want %d %s", rec.Code, rec.Body, status, code)
	}
}
