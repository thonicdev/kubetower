package netinspect

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"go.uber.org/goleak"
	"google.golang.org/protobuf/encoding/protowire"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/thonicdev/kubetower/extension"
)

// testFlow is one flow the fake Relay sends.
type testFlow struct {
	srcNS, srcPod, dstNS, dstPod string
	srcIP, dstIP                 string
	port                         uint32
	udp                          bool
	verdict                      int
	reason                       int
	reply                        bool
	deniedBy                     string // "namespace/name"
	at                           time.Time
	node                         string // Flow.node_name
}

func (t testFlow) encode() []byte {
	end := func(ns, pod string) []byte {
		var b []byte
		if ns != "" {
			b = protowire.AppendTag(b, 3, protowire.BytesType)
			b = protowire.AppendString(b, ns)
		}
		if pod != "" {
			b = protowire.AppendTag(b, 5, protowire.BytesType)
			b = protowire.AppendString(b, pod)
		}
		return b
	}
	var f []byte
	var ts []byte
	ts = protowire.AppendTag(ts, 1, protowire.VarintType)
	at := t.at
	if at.IsZero() {
		// Inside every period the page may ask for.
		at = time.Now().Add(-10 * time.Second)
	}
	ts = protowire.AppendVarint(ts, uint64(at.Unix()))
	if ns := at.Nanosecond(); ns != 0 {
		ts = protowire.AppendTag(ts, 2, protowire.VarintType)
		ts = protowire.AppendVarint(ts, uint64(ns))
	}
	f = protowire.AppendTag(f, 1, protowire.BytesType)
	f = protowire.AppendBytes(f, ts)
	f = protowire.AppendTag(f, 2, protowire.VarintType)
	f = protowire.AppendVarint(f, uint64(t.verdict))
	if t.node != "" {
		f = protowire.AppendTag(f, 11, protowire.BytesType)
		f = protowire.AppendString(f, t.node)
	}
	var ip []byte
	ip = protowire.AppendTag(ip, 1, protowire.BytesType)
	ip = protowire.AppendString(ip, t.srcIP)
	ip = protowire.AppendTag(ip, 2, protowire.BytesType)
	ip = protowire.AppendString(ip, t.dstIP)
	f = protowire.AppendTag(f, 5, protowire.BytesType)
	f = protowire.AppendBytes(f, ip)
	var ports []byte
	ports = protowire.AppendTag(ports, 2, protowire.VarintType)
	ports = protowire.AppendVarint(ports, uint64(t.port))
	var l4 []byte
	which := protowire.Number(1)
	if t.udp {
		which = 2
	}
	l4 = protowire.AppendTag(l4, which, protowire.BytesType)
	l4 = protowire.AppendBytes(l4, ports)
	f = protowire.AppendTag(f, 6, protowire.BytesType)
	f = protowire.AppendBytes(f, l4)
	f = protowire.AppendTag(f, 8, protowire.BytesType)
	f = protowire.AppendBytes(f, end(t.srcNS, t.srcPod))
	f = protowire.AppendTag(f, 9, protowire.BytesType)
	f = protowire.AppendBytes(f, end(t.dstNS, t.dstPod))
	if t.reason != 0 {
		f = protowire.AppendTag(f, 25, protowire.VarintType)
		f = protowire.AppendVarint(f, uint64(t.reason))
	}
	if t.reply {
		var bv []byte
		bv = protowire.AppendTag(bv, 1, protowire.VarintType)
		bv = protowire.AppendVarint(bv, 1)
		f = protowire.AppendTag(f, 26, protowire.BytesType)
		f = protowire.AppendBytes(f, bv)
	}
	if t.deniedBy != "" {
		ns, name, _ := strings.Cut(t.deniedBy, "/")
		var p []byte
		p = protowire.AppendTag(p, 1, protowire.BytesType)
		p = protowire.AppendString(p, name)
		p = protowire.AppendTag(p, 2, protowire.BytesType)
		p = protowire.AppendString(p, ns)
		f = protowire.AppendTag(f, 21005, protowire.BytesType)
		f = protowire.AppendBytes(f, p)
	}
	var resp []byte
	resp = protowire.AppendTag(resp, 1, protowire.BytesType)
	resp = protowire.AppendBytes(resp, f)
	return resp
}

// testStatus is a GetFlowsResponse carrying a node status event: a
// NodeState (relay.proto: 1 connected, 2 unavailable, 3 gone, 4 error) and
// the nodes it is about.
type testStatus struct {
	state int
	nodes []string
}

func (t testStatus) encode() []byte {
	var ev []byte
	ev = protowire.AppendTag(ev, 1, protowire.VarintType)
	ev = protowire.AppendVarint(ev, uint64(t.state))
	for _, n := range t.nodes {
		ev = protowire.AppendTag(ev, 2, protowire.BytesType)
		ev = protowire.AppendString(ev, n)
	}
	var resp []byte
	resp = protowire.AppendTag(resp, 2, protowire.BytesType)
	return protowire.AppendBytes(resp, ev)
}

// fakeRelay is Hubble Relay's GetFlows over plaintext HTTP/2: it records
// the request and streams the flows, framed as gRPC does, with a status in
// the trailers.
type fakeRelay struct {
	mu    sync.Mutex
	flows []testFlow
	// nodes, when set, stands for a Relay of several nodes in place of
	// flows: each node answers its last `number` flows - or, asked a since,
	// its first `number` from since on, as a Hubble node reads forward from
	// it - never cut back to
	// `number` in all, and they come node after node, in the order the nodes
	// answer - not sorted across nodes, as Relay's window of a hundred is
	// not.
	nodes [][]testFlow
	// hang keeps the stream open once its flows are sent, as a node too slow
	// to finish does, until the client goes away.
	hang bool
	// statuses are the node status events sent before any flow, as Relay
	// says which nodes it reads and which it cannot.
	statuses []testStatus
	asked    [][]byte
	status   string
	server   *httptest.Server
	streams  int
}

func startRelay(t *testing.T, flows ...testFlow) *fakeRelay {
	t.Helper()
	fr := &fakeRelay{flows: flows, status: "0"}
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fr.mu.Lock()
		fr.streams++
		fr.mu.Unlock()
		if r.URL.Path != "/observer.Observer/GetFlows" || r.Header.Get("Content-Type") != "application/grpc" {
			http.Error(w, "not GetFlows", http.StatusNotFound)
			return
		}
		body, _ := io.ReadAll(r.Body)
		fr.mu.Lock()
		fr.asked = append(fr.asked, body)
		status := fr.status
		flows := fr.flows
		if fr.nodes != nil {
			flows = fr.merged(body)
		}
		var msgs [][]byte
		for _, st := range fr.statuses {
			msgs = append(msgs, st.encode())
		}
		fr.mu.Unlock()
		for _, f := range flows {
			msgs = append(msgs, f.encode())
		}
		w.Header().Set("Content-Type", "application/grpc")
		w.Header().Set("Trailer", "Grpc-Status, Grpc-Message")
		w.WriteHeader(http.StatusOK)
		for _, msg := range msgs {
			head := make([]byte, 5)
			binary.BigEndian.PutUint32(head[1:], uint32(len(msg)))
			if _, err := w.Write(append(head, msg...)); err != nil {
				return // the client went away: what a cap or a cancel does
			}
		}
		if fr.hang {
			w.(http.Flusher).Flush()
			<-r.Context().Done()
			return
		}
		w.Header().Set("Grpc-Status", status)
		w.Header().Set("Grpc-Message", "")
	})
	// Unencrypted HTTP/2 served by net/http itself, which keeps its
	// connections and closes them on Close: h2c.NewHandler hijacks each one,
	// and a hijacked connection outlives the server, its serving goroutine
	// with it.
	fr.server = httptest.NewUnstartedServer(handler)
	fr.server.Config.Protocols = new(http.Protocols)
	fr.server.Config.Protocols.SetUnencryptedHTTP2(true)
	fr.server.Start()
	t.Cleanup(fr.server.Close)
	return fr
}

// merged is what Relay sends for the request framed in body: each node's
// last `number` flows, node after node.
func (fr *fakeRelay) merged(body []byte) []testFlow {
	var number uint64
	var since time.Time
	if len(body) > 5 {
		each(body[5:], func(num protowire.Number, _ protowire.Type, b []byte, n uint64) {
			switch num {
			case 1:
				number = n
			case 7:
				each(b, func(n protowire.Number, _ protowire.Type, _ []byte, v uint64) {
					if n == 1 {
						since = time.Unix(int64(v), 0)
					}
				})
			}
		})
	}
	var out []testFlow
	for _, node := range fr.nodes {
		if !since.IsZero() {
			from := len(node)
			for i, f := range node {
				if !f.at.Before(since) {
					from = i
					break
				}
			}
			node = node[from:]
			if number > 0 && uint64(len(node)) > number {
				node = node[:number]
			}
		} else if number > 0 && uint64(len(node)) > number {
			node = node[uint64(len(node))-number:]
		}
		out = append(out, node...)
	}
	return out
}

func (fr *fakeRelay) addr() string { return strings.TrimPrefix(fr.server.URL, "http://") }

// withRelay is the shop scene with a Hubble Relay Service and a tunnel to fr.
func withRelay(t *testing.T, fr *fakeRelay) *fakeHost {
	h := shop(t)
	h.add(t, "services", &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{Namespace: "kube-system", Name: "hubble-relay"},
		Spec:       corev1.ServiceSpec{Ports: []corev1.ServicePort{{Name: "grpc", Port: 80}}},
	})
	if fr != nil {
		h.tunnelTo = fr.addr()
	}
	return h
}

func flowsOf(t *testing.T, h *fakeHost, query string) Flows {
	t.Helper()
	w := serve(t, h, "/x/kind/netinspect/flows"+query)
	if w.Code != http.StatusOK {
		t.Fatalf("answered %d: %s", w.Code, w.Body.String())
	}
	return decode[Flows](t, w)
}

func TestObservedFlowsAreAggregatedAndSaid(t *testing.T) {
	fr := startRelay(t,
		testFlow{srcNS: "shop", srcPod: "web", dstNS: "shop", dstPod: "api", port: 80, verdict: 1},
		testFlow{srcNS: "shop", srcPod: "web", dstNS: "shop", dstPod: "api", port: 80, verdict: 1},
		testFlow{srcNS: "shop", srcPod: "api", dstNS: "shop", dstPod: "web", port: 41000, verdict: 1, reply: true},
		testFlow{srcNS: "ops", srcPod: "probe", dstNS: "shop", dstPod: "api", port: 80, verdict: 2, reason: 133, deniedBy: "shop/default-deny-ingress"},
		testFlow{srcNS: "shop", srcPod: "web", dstIP: "198.51.100.7", port: 443, verdict: 1},
		testFlow{srcNS: "secret", srcPod: "vault", dstNS: "shop", dstPod: "api", port: 80, verdict: 1},
	)
	h := withRelay(t, fr)
	got := flowsOf(t, h, "")
	// The flow from "secret" is neither counted nor read: the answer says only
	// that it was narrowed, never how much traffic the person may not see.
	if got.Mode != "observed" || got.State != flowsRead || got.Read != 5 || !got.Narrowed || got.Forwarded != 3 || got.Dropped != 1 {
		t.Fatalf("flows: %+v", got)
	}
	var dropped *FlowRow
	for i := range got.Rows {
		if got.Rows[i].Verdict == "DROPPED" {
			dropped = &got.Rows[i]
		}
		if strings.Contains(got.Rows[i].From, "secret") {
			t.Errorf("a flow from a namespace the person may not list is shown: %+v", got.Rows[i])
		}
	}
	if dropped == nil || dropped.Reason != "POLICY_DENIED" || strings.Join(dropped.DeniedBy, ",") != "shop/default-deny-ingress" || dropped.From != "ops/probe" {
		t.Errorf("dropped row: %+v", dropped)
	}
	edges := map[string]FlowEdge{}
	for _, e := range got.Edges {
		edges[e.From+">"+e.To] = e
	}
	if e := edges["ns:ops>ns:shop"]; e.Dropped != 1 || strings.Join(e.DeniedBy, ",") != "shop/default-deny-ingress" {
		t.Errorf("ops → shop edge: %+v", edges)
	}
	if e := edges["ns:shop>entity:world"]; e.Forwarded != 1 {
		t.Errorf("shop → world edge: %+v", edges)
	}
	// One namespace's view names its workloads as the rule graph does.
	ns := flowsOf(t, h, "?ns=shop")
	found := false
	for _, e := range ns.Edges {
		if e.From == "wl:shop/web" && e.To == "wl:shop/api" && e.Forwarded == 2 {
			found = true
		}
	}
	if !found {
		t.Errorf("shop's edges: %+v", ns.Edges)
	}
	// The request: a cap, a window, and the person's namespaces.
	fr.mu.Lock()
	asked := fr.asked[0][5:] // past the gRPC frame header
	fr.mu.Unlock()
	var number uint64
	var filters int
	each(asked, func(num protowire.Number, _ protowire.Type, _ []byte, n uint64) {
		switch num {
		case 1:
			number = n
		case 6:
			filters++
		}
	})
	if number != flowCap || filters != 4 { // shop and ops, each as source and as destination
		t.Errorf("asked number %d with %d filters", number, filters)
	}
	if h.tunnels != h.stopped || h.tunnels != 2 {
		t.Errorf("%d tunnels opened, %d stopped", h.tunnels, h.stopped)
	}
	// A namespace the person may not list, asked by name: an empty answer,
	// said narrowed, with nothing of it.
	hidden := flowsOf(t, h, "?ns=secret")
	if hidden.State != flowsEmpty || hidden.Forwarded != 0 || hidden.Dropped != 0 || len(hidden.Rows) != 0 || len(hidden.Edges) != 0 || !hidden.Narrowed {
		t.Errorf("?ns=secret: %+v", hidden)
	}
	fr.mu.Lock()
	last := fr.asked[len(fr.asked)-1]
	fr.mu.Unlock()
	if strings.Contains(string(last), "secret") {
		t.Errorf("the relay was asked for a namespace the person may not list")
	}
}

func TestEachWayRelayFailsIsItsOwnState(t *testing.T) {
	t.Run("absent", func(t *testing.T) {
		h := shop(t)
		if got := flowsOf(t, h, ""); got.State != flowsAbsent || got.Detail == "" {
			t.Errorf("%+v", got)
		}
	})
	t.Run("tls", func(t *testing.T) {
		h := shop(t)
		h.add(t, "services", &corev1.Service{ObjectMeta: metav1.ObjectMeta{Namespace: "kube-system", Name: "hubble-relay"},
			Spec: corev1.ServiceSpec{Ports: []corev1.ServicePort{{Name: "grpc-tls", Port: 443}}}})
		if got := flowsOf(t, h, ""); got.State != flowsTLS {
			t.Errorf("%+v", got)
		}
	})
	t.Run("refused", func(t *testing.T) {
		h := withRelay(t, nil)
		h.tunnelErr = fmt.Errorf("portforward: %w", extension.ErrDenied)
		if got := flowsOf(t, h, ""); got.State != flowsRefused {
			t.Errorf("%+v", got)
		}
	})
	t.Run("unreachable", func(t *testing.T) {
		h := withRelay(t, nil)
		h.tunnelTo = "127.0.0.1:1"
		if got := flowsOf(t, h, ""); got.State != flowsUnreachable || h.tunnels != h.stopped {
			t.Errorf("%+v, %d tunnels, %d stopped", got, h.tunnels, h.stopped)
		}
	})
	t.Run("grpc error", func(t *testing.T) {
		fr := startRelay(t)
		fr.status = "7"
		h := withRelay(t, fr)
		if got := flowsOf(t, h, ""); got.State != flowsUnreachable || !strings.Contains(got.Detail, "status 7") {
			t.Errorf("%+v", got)
		}
	})
	t.Run("empty", func(t *testing.T) {
		h := withRelay(t, startRelay(t))
		if got := flowsOf(t, h, ""); got.State != flowsEmpty || got.Read != 0 {
			t.Errorf("%+v", got)
		}
	})
	t.Run("the page itself refused", func(t *testing.T) {
		h := withRelay(t, startRelay(t))
		h.listErr["pods"] = fmt.Errorf("list: %w", extension.ErrDenied)
		w := serve(t, h, "/x/kind/netinspect/flows")
		if w.Code != http.StatusForbidden || h.tunnels != 0 {
			t.Errorf("answered %d after %d tunnels: the person's listing comes before the tunnel", w.Code, h.tunnels)
		}
	})
}

// 10 000 flows streamed: the cap stops the read at flowCap, the stream is
// closed, and the answer is bounded in time and memory.
func TestLoadTenThousandFlows(t *testing.T) {
	if testing.Short() {
		t.Skip("streams 10 000 flows")
	}
	flows := make([]testFlow, 10_000)
	for i := range flows {
		flows[i] = testFlow{srcNS: "shop", srcPod: fmt.Sprintf("web-%d", i%300), dstNS: "ops", dstPod: fmt.Sprintf("probe-%d", i%40),
			port: uint32(8000 + i%50), verdict: 1 + i%2, reason: 133 * (i % 2), deniedBy: map[bool]string{true: "ops/deny", false: ""}[i%2 == 1]}
	}
	h := withRelay(t, startRelay(t, flows...))
	limit := loadTime
	allocLimit := uint64(loadAllocated)
	if raceEnabled {
		limit *= raceSlowdown
		allocLimit *= raceAllocation
	}
	took, allocated, retained, size := measureRequest(t, h, "/x/kind/netinspect/flows")
	t.Logf("10 000 flows streamed: %v, %.1f MiB allocated, %.2f MiB retained, %d KiB answer", took, float64(allocated)/(1<<20), float64(retained)/(1<<20), size>>10)
	if took > limit || allocated > allocLimit || retained > loadRetained || size > loadAnswerBytes {
		t.Errorf("over a ceiling")
	}
	got := flowsOf(t, h, "")
	if got.Read != flowCap || !got.Truncated || len(got.Rows) > maxFlowRows {
		t.Errorf("read %d, truncated %v, %d rows", got.Read, got.Truncated, len(got.Rows))
	}
	if h.tunnels != h.stopped {
		t.Errorf("%d tunnels, %d stopped", h.tunnels, h.stopped)
	}
}

// A person who may list no pod is asked nothing of Hubble: the tunnel is the
// console's, and every flow it brought back would be dropped for them.
func TestNoPodToShowOpensNoTunnel(t *testing.T) {
	fr := startRelay(t, testFlow{srcNS: "secret", srcPod: "vault", dstNS: "secret", dstPod: "db", port: 5432, verdict: 1})
	h := newHost()
	h.namespace(t, "secret", nil)
	h.add(t, "services", &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{Namespace: "kube-system", Name: "hubble-relay"},
		Spec:       corev1.ServiceSpec{Ports: []corev1.ServicePort{{Name: "grpc", Port: 80}}},
	})
	h.tunnelTo = fr.addr()
	h.narrowed["pods"] = true
	got := flowsOf(t, h, "")
	if got.State != flowsEmpty || got.Read != 0 || !got.Narrowed || len(got.Rows) != 0 {
		t.Errorf("flows: %+v", got)
	}
	if h.tunnels != 0 {
		t.Errorf("%d tunnels opened to Hubble Relay for a person who may see no pod", h.tunnels)
	}
}

// The page may ask for one of four periods; five minutes when it names none,
// and anything else is refused before a tunnel is dug.
func TestFlowsTakeTheWindowAsked(t *testing.T) {
	fr := startRelay(t, testFlow{srcNS: "shop", srcPod: "web", dstNS: "shop", dstPod: "api", port: 80, verdict: 1})
	h := withRelay(t, fr)
	sinceOf := func(i int) int64 {
		t.Helper()
		fr.mu.Lock()
		asked := fr.asked[i][5:]
		fr.mu.Unlock()
		var since int64
		each(asked, func(num protowire.Number, _ protowire.Type, b []byte, _ uint64) {
			if num == 7 {
				each(b, func(n protowire.Number, _ protowire.Type, _ []byte, v uint64) {
					if n == 1 {
						since = int64(v)
					}
				})
			}
		})
		return since
	}
	if got := flowsOf(t, h, ""); got.Window != 300 || got.State != flowsRead {
		t.Fatalf("no window: %d (%s)", got.Window, got.State)
	}
	// Relay is never given since (#253): the period is cut from what the
	// nodes answer.
	if since := sinceOf(0); since != 0 {
		t.Errorf("no window asked Relay for since %d", since)
	}
	for i, window := range []int{60, 900, 3600} {
		got := flowsOf(t, h, fmt.Sprintf("?ns=shop&window=%d", window))
		if got.Window != window || got.State != flowsRead {
			t.Errorf("window %d: answered %d (%s)", window, got.Window, got.State)
		}
		if since := sinceOf(i + 1); since != 0 {
			t.Errorf("window %d asked Relay for since %d", window, since)
		}
	}
	before := h.tunnels
	for _, bad := range []string{"7", "-60", "1h", "86400", "Live", "live=1"} {
		if w := serve(t, h, "/x/kind/netinspect/flows?window="+bad); w.Code != http.StatusBadRequest {
			t.Errorf("window=%s: %d, want 400", bad, w.Code)
		}
	}
	if h.tunnels != before {
		t.Errorf("a refused window dug %d tunnels", h.tunnels-before)
	}
}

// One namespace's read asks Relay for that namespace only, as source and as
// destination; the cluster's read asks for every namespace the person sees.
func TestRelayIsAskedForTheNamespaceRead(t *testing.T) {
	fr := startRelay(t,
		testFlow{srcNS: "shop", srcPod: "web", dstNS: "shop", dstPod: "api", port: 80, verdict: 1},
		testFlow{srcNS: "ops", srcPod: "probe", dstNS: "ops", dstPod: "db", port: 5432, verdict: 1})
	h := withRelay(t, fr)
	filters := func(i int) []string {
		t.Helper()
		fr.mu.Lock()
		asked := fr.asked[i][5:]
		fr.mu.Unlock()
		var out []string
		each(asked, func(num protowire.Number, _ protowire.Type, b []byte, _ uint64) {
			if num == 6 {
				each(b, func(n protowire.Number, _ protowire.Type, v []byte, _ uint64) {
					out = append(out, fmt.Sprintf("%d:%s", n, v))
				})
			}
		})
		return out
	}
	flowsOf(t, h, "")
	if got := strings.Join(filters(0), ","); got != "2:ops/,4:ops/,2:shop/,4:shop/" {
		t.Errorf("cluster read filters %s", got)
	}
	flowsOf(t, h, "?ns=shop&window=3600")
	if got := strings.Join(filters(1), ","); got != "2:shop/,4:shop/" {
		t.Errorf("shop read filters %s, want shop only", got)
	}
}

// Live asks Relay for what its buffers hold - its last flowCap flows, with no
// since - and the answer says it is live and how far back the flows it read
// reach: the oldest one the person may see, not one they may not.
func TestLiveReadAsksRelayForItsBuffers(t *testing.T) {
	base := time.Now().UTC().Truncate(time.Minute).Add(-30 * time.Minute)
	at := func(m int) time.Time { return base.Add(time.Duration(m) * time.Minute) }
	stamp := func(m int) string { return at(m).Format(time.RFC3339) }
	fr := startRelay(t,
		testFlow{srcNS: "shop", srcPod: "web", dstNS: "shop", dstPod: "api", port: 80, verdict: 1, at: at(30)},
		testFlow{srcNS: "secret", srcPod: "vault", dstNS: "shop", dstPod: "api", port: 80, verdict: 1, at: at(2)},
		testFlow{srcNS: "shop", srcPod: "web", dstNS: "shop", dstPod: "api", port: 80, verdict: 1, at: at(17)},
		testFlow{srcNS: "shop", srcPod: "api", dstNS: "shop", dstPod: "web", port: 41000, verdict: 1, reply: true, at: at(9)},
	)
	h := withRelay(t, fr)
	got := flowsOf(t, h, "?ns=shop&window=live")
	if !got.Live || got.Window != 0 || got.State != flowsRead || got.Source != "hubble" {
		t.Fatalf("live read: live %v, window %d, %s from %q", got.Live, got.Window, got.State, got.Source)
	}
	// The reply is a flow the buffers held and the person may see; the one
	// from "secret", older still, is not.
	if got.Oldest != stamp(9) {
		t.Errorf("oldest %q, want %s", got.Oldest, stamp(9))
	}
	fr.mu.Lock()
	asked := fr.asked[0][5:]
	fr.mu.Unlock()
	var number uint64
	since := false
	each(asked, func(num protowire.Number, _ protowire.Type, _ []byte, n uint64) {
		switch num {
		case 1:
			number = n
		case 7:
			since = true
		}
	})
	if number != flowCap || since {
		t.Errorf("live asked Relay for %d flows, since %v; want %d and no since", number, since, flowCap)
	}
	// A period is not live, and keeps only what is inside it: the reply, 21
	// minutes old, is not in the last 15.
	if got := flowsOf(t, h, "?ns=shop&window=900"); got.Live || got.Window != 900 || got.Oldest != stamp(17) {
		t.Errorf("15 min read: live %v, window %d, oldest %q, want %s", got.Live, got.Window, got.Oldest, stamp(17))
	}
	// Nothing read, nothing to reach back to.
	empty := withRelay(t, startRelay(t))
	if got := flowsOf(t, empty, "?ns=shop&window=live"); got.State != flowsEmpty || !got.Live || got.Oldest != "" {
		t.Errorf("empty live read: %s, live %v, oldest %q", got.State, got.Live, got.Oldest)
	}
}

// busyAndQuiet is a busy node that answers first, 2 000 flows over its last
// 20 s, then a quiet one holding 2 001 over the last two hours, its last
// 2 000 sent; a third, smaller node answers last with 1 001 over an hour that
// ended ten minutes ago, all older than what is kept. 5 001 flows in all: the
// newest 2 000 by time are the busy node's and the quiet one's last, not the
// last 2 000 to arrive.
func busyAndQuiet() [][]testFlow {
	end := time.Date(2026, 3, 11, 11, 0, 0, 0, time.UTC)
	node := func(pod string, n int, span, ago time.Duration) []testFlow {
		out := make([]testFlow, n)
		for i := range out {
			at := end.Add(-ago - span + time.Duration(i+1)*span/time.Duration(n)).Add(time.Duration(len(pod)) * time.Millisecond)
			out[i] = testFlow{srcNS: "shop", srcPod: pod, dstNS: "shop", dstPod: "api", port: 80, verdict: 1, at: at}
		}
		return out
	}
	return [][]testFlow{node("busy", flowCap, 20*time.Second, 0), node("quiet", flowCap+1, 2*time.Hour, 0), node("calm", 1_001, time.Hour, 10*time.Minute)}
}

// newestOf is the reference: what each node sends, the newest limit by time.
func newestOf(nodes [][]testFlow, limit int) []testFlow {
	var all []testFlow
	for _, n := range nodes {
		if len(n) > limit {
			n = n[len(n)-limit:]
		}
		all = append(all, n...)
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].at.Before(all[j].at) })
	return all[len(all)-limit:]
}

func TestLiveReadOnSeveralNodesKeepsTheNewestFlowsByTime(t *testing.T) {
	fr := startRelay(t)
	fr.nodes = busyAndQuiet()
	want := newestOf(fr.nodes, flowCap)
	kept := map[string]int{}
	for _, f := range want {
		kept[f.srcPod]++
	}
	if kept["busy"] == flowCap || kept["quiet"] == 0 || kept["calm"] != 0 {
		t.Fatalf("the scene does not mix the nodes: %v", kept)
	}

	// Straight from the read: the newest flowCap, oldest first.
	got, rd, err := getFlows(context.Background(), fr.addr(), flowCap, time.Time{}, nil, seesAll)
	if err != nil || !rd.truncated || len(got) != flowCap {
		t.Fatalf("read %d, truncated %v, err %v", len(got), rd.truncated, err)
	}
	for i := range got {
		if !got[i].time.Equal(want[i].at) {
			t.Fatalf("flow %d at %s, want %s", i, got[i].time, want[i].at)
		}
	}

	// And through the page: since is the oldest kept, each node's share is
	// what it holds of the newest.
	page := flowsOf(t, withRelay(t, fr), "?ns=shop&window=live")
	if page.Read != flowCap || !page.Truncated || page.Partial || page.Oldest != want[0].at.Truncate(time.Second).Format(time.RFC3339) {
		t.Errorf("read %d, truncated %v, partial %v, oldest %q; want %s", page.Read, page.Truncated, page.Partial, page.Oldest, want[0].at)
	}
	for _, r := range page.Rows {
		pod := strings.TrimPrefix(r.From, "shop/")
		if r.Count != kept[pod] {
			t.Errorf("%s: %d flows, want %d", pod, r.Count, kept[pod])
		}
	}

	// Less than flowCap in all: all of it, in order, nothing left out.
	small := startRelay(t)
	small.nodes = [][]testFlow{fr.nodes[2][:700], fr.nodes[0][:601]}
	got, rd, err = getFlows(context.Background(), small.addr(), flowCap, time.Time{}, nil, seesAll)
	if err != nil || rd.truncated || len(got) != 1_301 {
		t.Fatalf("small: read %d, truncated %v, err %v", len(got), rd.truncated, err)
	}
	if !sort.SliceIsSorted(got, func(i, j int) bool { return got[i].time.Before(got[j].time) }) {
		t.Error("small: not oldest first")
	}
	// Exactly flowCap: all of it, nothing left out.
	exact := startRelay(t)
	exact.nodes = [][]testFlow{fr.nodes[2][:1_000], fr.nodes[0][:1_000]}
	if got, rd, err := getFlows(context.Background(), exact.addr(), flowCap, time.Time{}, nil, seesAll); err != nil || rd.truncated || len(got) != flowCap {
		t.Errorf("exact: read %d, truncated %v, err %v", len(got), rd.truncated, err)
	}
}

// A node too slow to finish within the deadline: a read answers what it
// read, marked partial, live or over a period.
func TestAReadTheDeadlineCutsIsPartialNotFailed(t *testing.T) {
	was := flowDeadline
	flowDeadline = 500 * time.Millisecond
	t.Cleanup(func() { flowDeadline = was })
	fr := startRelay(t)
	fresh := make([]testFlow, 300)
	for i := range fresh {
		fresh[i] = testFlow{srcNS: "shop", srcPod: "web", dstNS: "shop", dstPod: "api", port: 80, verdict: 1,
			at: time.Now().Add(-time.Minute + time.Duration(i)*100*time.Millisecond)}
	}
	fr.nodes = [][]testFlow{fresh}
	fr.hang = true
	h := withRelay(t, fr)
	got := flowsOf(t, h, "?ns=shop&window=live")
	if got.State != flowsRead || !got.Partial || got.Read != 300 || got.Truncated {
		t.Errorf("live: %s, partial %v, read %d, truncated %v", got.State, got.Partial, got.Read, got.Truncated)
	}
	if got := flowsOf(t, h, "?ns=shop&window=300"); got.State != flowsRead || !got.Partial || got.Read != 300 {
		t.Errorf("period: %s, partial %v, read %d", got.State, got.Partial, got.Read)
	}
	// Nothing read before the deadline is a failure, not an empty read.
	none := startRelay(t)
	none.nodes, none.hang = [][]testFlow{{}}, true
	if got := flowsOf(t, withRelay(t, none), "?ns=shop&window=live"); got.State != flowsUnreachable {
		t.Errorf("nothing read: %s", got.State)
	}
}

// periodNode is a node's buffer: n flows, one every step, the newest a
// second ago.
func periodNode(pod string, n int, step time.Duration) []testFlow {
	end := time.Now().Add(-time.Second)
	out := make([]testFlow, n)
	for i := range out {
		out[i] = testFlow{srcNS: "shop", srcPod: pod, dstNS: "shop", dstPod: "api", port: 80, verdict: 1,
			at: end.Add(-time.Duration(n-1-i) * step), node: "node-" + pod}
	}
	return out
}

// A period holding more flows than the cap answers its newest, and says it
// was cut (#253). A node reading forward from the period's start, as Relay
// does when given since, would answer its oldest.
func TestAPeriodReadOverTheCapKeepsItsNewestFlows(t *testing.T) {
	fr := startRelay(t)
	// 5 000 flows over the last 250 s, all inside 5 minutes.
	fr.nodes = [][]testFlow{periodNode("web", 5_000, 50*time.Millisecond)}
	node := fr.nodes[0]
	got, rd, err := getFlows(context.Background(), fr.addr(), flowCap, time.Now().Add(-5*time.Minute), nil, seesAll)
	if err != nil || !rd.truncated || len(got) != flowCap {
		t.Fatalf("read %d, truncated %v, err %v", len(got), rd.truncated, err)
	}
	newest := node[len(node)-flowCap:]
	for i := range got {
		if !got[i].time.Equal(newest[i].at) {
			t.Fatalf("flow %d at %s, want %s", i, got[i].time, newest[i].at)
		}
	}
	page := flowsOf(t, withRelay(t, fr), "?ns=shop&window=300")
	want := newest[0].at.UTC().Format(time.RFC3339)
	if page.Read != flowCap || !page.Truncated || page.Oldest != want {
		t.Errorf("page: read %d, truncated %v, oldest %q; want %d, true, %q", page.Read, page.Truncated, page.Oldest, flowCap, want)
	}
}

// A period the nodes answer whole is not truncated, and keeps nothing older
// than its start: a node whose answer reaches past the start has given all
// of the period it holds, even when it answered the cap.
func TestAPeriodReadTheNodesCoverIsWholeAndBounded(t *testing.T) {
	fr := startRelay(t)
	// 3 000 flows over the last 10 min: its last 2 000 reach back 400 s, past
	// a 5 min start, so the 1 500 of the period are all there. A quiet node
	// holds 3 flows, one an hour old.
	busy := periodNode("web", 3_000, 200*time.Millisecond)
	quiet := []testFlow{
		{srcNS: "shop", srcPod: "cron", dstNS: "shop", dstPod: "api", port: 80, verdict: 1, at: time.Now().Add(-time.Hour)},
		{srcNS: "shop", srcPod: "cron", dstNS: "shop", dstPod: "api", port: 80, verdict: 1, at: time.Now().Add(-2 * time.Minute)},
		{srcNS: "shop", srcPod: "cron", dstNS: "shop", dstPod: "api", port: 80, verdict: 1, at: time.Now().Add(-time.Minute)},
	}
	fr.nodes = [][]testFlow{busy, quiet}
	since := time.Now().Add(-5 * time.Minute)
	got, rd, err := getFlows(context.Background(), fr.addr(), flowCap, since, nil, seesAll)
	if err != nil || rd.truncated {
		t.Fatalf("read %d, truncated %v, err %v", len(got), rd.truncated, err)
	}
	inside := 0
	for _, f := range append(append([]testFlow{}, busy...), quiet...) {
		if !f.at.Before(since) {
			inside++
		}
	}
	if len(got) != inside {
		t.Errorf("read %d, want the %d inside the period", len(got), inside)
	}
	for _, f := range got {
		if f.time.Before(since) {
			t.Fatalf("a flow from %s, before the period's start %s", f.time, since)
		}
	}
	if !sort.SliceIsSorted(got, func(i, j int) bool { return got[i].time.Before(got[j].time) }) {
		t.Error("not oldest first")
	}
	// A node that answered the cap with every flow inside the period may hold
	// older ones in it: truncated, though nothing read was left out - even
	// when another node's answer reaches past the start, which says nothing
	// of this one.
	full := startRelay(t)
	old := periodNode("cron", 2, 10*time.Minute)[:1] // ten minutes old
	full.nodes = [][]testFlow{periodNode("web", flowCap, 100*time.Millisecond), old}
	if got, rd, err := getFlows(context.Background(), full.addr(), flowCap, since, nil, seesAll); err != nil || !rd.truncated || len(got) != flowCap {
		t.Errorf("full node: read %d, truncated %v, err %v", len(got), rd.truncated, err)
	}
	// One node less than the cap, all inside: whole.
	few := startRelay(t)
	few.nodes = [][]testFlow{periodNode("web", 1_999, 100*time.Millisecond)}
	if got, rd, err := getFlows(context.Background(), few.addr(), flowCap, since, nil, seesAll); err != nil || rd.truncated || len(got) != 1_999 {
		t.Errorf("few: read %d, truncated %v, err %v", len(got), rd.truncated, err)
	}
}

// A gRPC error after some flows (Grpc-Status 14, unavailable) fails the read,
// live or over a period: only the deadline makes a read partial.
func TestAnErrorMidStreamFailsTheReadRatherThanCuttingIt(t *testing.T) {
	fr := startRelay(t)
	fr.nodes = [][]testFlow{periodNode("web", 300, 100*time.Millisecond)}
	fr.status = "14"
	h := withRelay(t, fr)
	for _, window := range []string{"live", "300"} {
		if got := flowsOf(t, h, "?ns=shop&window="+window); got.State != flowsUnreachable || got.Partial {
			t.Errorf("%s: %s, partial %v", window, got.State, got.Partial)
		}
	}
}

// The period's start is inclusive: a flow at since is in it, one a moment
// before is not.
func TestThePeriodStartsAtSince(t *testing.T) {
	since := time.Now().Add(-time.Minute).Truncate(time.Second)
	fr := startRelay(t)
	fr.nodes = [][]testFlow{{
		{srcNS: "shop", srcPod: "web", dstNS: "shop", dstPod: "api", port: 80, verdict: 1, at: since.Add(-time.Millisecond)},
		{srcNS: "shop", srcPod: "web", dstNS: "shop", dstPod: "api", port: 80, verdict: 1, at: since},
	}}
	got, _, err := getFlows(context.Background(), fr.addr(), flowCap, since, nil, seesAll)
	if err != nil || len(got) != 1 || !got[0].time.Equal(since) {
		t.Errorf("read %v, err %v; want the one flow at %s", got, err, since)
	}
}

// A read of no flows is refused, not a panic.
func TestAReadOfNoFlowsIsRefused(t *testing.T) {
	fr := startRelay(t, testFlow{srcNS: "shop", srcPod: "web", dstNS: "shop", dstPod: "api", port: 80, verdict: 1})
	if _, _, err := getFlows(context.Background(), fr.addr(), 0, time.Now().Add(-time.Minute), nil, seesAll); err == nil {
		t.Error("a read of 0 flows was not refused")
	}
}

// Without node_name, flows of every node share one bucket: one node reaching
// past the start says nothing of another at the cap, so the cap reached there
// is truncated.
func TestWithoutNodeNamesTheCapReachedIsTruncated(t *testing.T) {
	since := time.Now().Add(-5 * time.Minute)
	busy := periodNode("web", flowCap, 100*time.Millisecond)
	for i := range busy {
		busy[i].node = ""
	}
	old := periodNode("cron", 2, 10*time.Minute)[:1]
	old[0].node = ""
	fr := startRelay(t)
	fr.nodes = [][]testFlow{busy, old}
	if got, rd, err := getFlows(context.Background(), fr.addr(), flowCap, since, nil, seesAll); err != nil || !rd.truncated || len(got) != flowCap {
		t.Errorf("read %d, truncated %v, err %v", len(got), rd.truncated, err)
	}
}

// A read ended by a cancel, a stream the node never finishes, leaves no
// connection behind once it returns: neither the client's read loop nor the
// server's side of the connection.
func TestACancelledReadLeavesNoConnection(t *testing.T) {
	fr := startRelay(t)
	fr.nodes = [][]testFlow{periodNode("web", 50, time.Second)}
	fr.hang = true
	before := goleak.IgnoreCurrent()
	for i := range 200 {
		ctx, cancel := context.WithCancel(context.Background())
		stop := time.AfterFunc(time.Duration(i%20)*time.Millisecond, cancel)
		if _, _, err := getFlows(ctx, fr.addr(), flowCap, time.Time{}, nil, seesAll); err == nil {
			t.Error("a cancelled read answered no error")
		}
		stop.Stop()
		cancel()
	}
	goleak.VerifyNone(t, before)
}

// A node Relay reports unavailable or in error is missing from the read: the
// read is partial and names it, live or over a period. Nodes it reports
// connected, or gone from the cluster, leave it whole.
func TestANodeRelayCannotReadMakesTheReadPartial(t *testing.T) {
	fr := startRelay(t)
	fr.nodes = [][]testFlow{periodNode("web", 20, time.Second)}
	fr.statuses = []testStatus{
		{state: 1, nodes: []string{"node-web"}},
		{state: 2, nodes: []string{"node-c", "node-b"}},
		{state: 4, nodes: []string{"node-a"}},
	}
	h := withRelay(t, fr)
	for _, window := range []string{"live", "300"} {
		got := flowsOf(t, h, "?ns=shop&window="+window)
		if got.State != flowsRead || !got.Partial || got.Cut || got.Read != 20 || strings.Join(got.Unavailable, ",") != "node-a,node-b,node-c" {
			t.Errorf("%s: %s, partial %v, cut %v, read %d, unavailable %v", window, got.State, got.Partial, got.Cut, got.Read, got.Unavailable)
		}
	}
	fr.mu.Lock()
	fr.statuses = []testStatus{{state: 1, nodes: []string{"node-web", "node-b"}}, {state: 3, nodes: []string{"node-old"}}}
	fr.mu.Unlock()
	for _, window := range []string{"live", "300"} {
		if got := flowsOf(t, h, "?ns=shop&window="+window); got.State != flowsRead || got.Partial || got.Unavailable != nil || got.Read != 20 {
			t.Errorf("%s, every node read: %s, partial %v, unavailable %v, read %d", window, got.State, got.Partial, got.Unavailable, got.Read)
		}
	}
}

// seesAll is a person who may see every flow, for the reads that are not
// about who sees what.
func seesAll(*flow) bool { return true }

// Past whitelistCap namespaces Relay is asked for every one, so a node answers
// flows of namespaces the person may not read. Its short mark is decided from
// the flows they may see: a node whose only early flows are hidden is short of
// the period from its first visible one, and one that reached past the start
// only through hidden flows is not said to cover it.
func TestAShortNodeIsDecidedFromTheFlowsThePersonMaySee(t *testing.T) {
	h := teams(t, whitelistCap+1, false)
	h.add(t, "services", &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{Namespace: "kube-system", Name: "hubble-relay"},
		Spec:       corev1.ServiceSpec{Ports: []corev1.ServicePort{{Name: "grpc", Port: 80}}},
	})
	// 50 flows of team-000 over the last minute, after hidden ones: two
	// 50 minutes ago (inside the hour), for the late start, and one two hours
	// ago, past it, for the reach.
	late := periodNode("web", 50, time.Second)
	for i := range late {
		late[i].srcNS, late[i].dstNS = "team-000", "team-000"
	}
	hidden := func(at time.Time) testFlow {
		return testFlow{srcNS: "secret", srcPod: "vault", dstNS: "team-000", dstPod: "api", port: 80, verdict: 1, at: at, node: "node-web"}
	}
	from := late[0].at.UTC().Format(time.RFC3339)
	for name, early := range map[string][]testFlow{
		"inside the period": {hidden(time.Now().Add(-50 * time.Minute)), hidden(time.Now().Add(-49 * time.Minute))},
		"past its start":    {hidden(time.Now().Add(-2 * time.Hour))},
	} {
		fr := startRelay(t)
		fr.nodes = [][]testFlow{append(append([]testFlow(nil), early...), late...)}
		h.tunnelTo = fr.addr()
		page := flowsOf(t, h, "?window=3600")
		if len(page.Short) != 1 || page.Short[0] != (NodeStart{Node: "node-web", From: from}) || page.Oldest != from {
			t.Errorf("%s: short %+v, oldest %q; want node-web from %s", name, page.Short, page.Oldest, from)
		}
		// The condition: Relay was asked for every namespace, not filtered.
		fr.mu.Lock()
		asked := fr.asked[len(fr.asked)-1][5:]
		fr.mu.Unlock()
		filters := 0
		each(asked, func(num protowire.Number, _ protowire.Type, _ []byte, _ uint64) {
			if num == 6 {
				filters++
			}
		})
		if filters != 0 {
			t.Errorf("%s: Relay asked with %d filters past %d namespaces", name, filters, whitelistCap)
		}
	}
}

// A node that answered the cap is truncated, not short, even when the flows
// the person may see start late: the cap counts every flow Relay answered,
// and a node at it may hold older ones of any namespace. A node they see no
// flow of, under the cap, is never short either.
func TestANodeAtTheCapIsTruncatedWhateverThePersonMaySee(t *testing.T) {
	const limit = 10
	since := time.Now().Add(-time.Hour)
	// Ten flows: five hidden ones 50 minutes ago, then five the person may
	// see in the last seconds, which alone would read as a late start.
	flows := periodNode("web", limit, time.Second)
	for i := range flows[:5] {
		flows[i].srcNS, flows[i].srcPod, flows[i].at = "secret", "vault", time.Now().Add(-50*time.Minute+time.Duration(i)*time.Second)
	}
	seesShop := func(f *flow) bool { return f.srcNS == "shop" && f.dstNS == "shop" }
	fr := startRelay(t)
	fr.nodes = [][]testFlow{flows}
	if _, rd, err := getFlows(context.Background(), fr.addr(), limit, since, nil, seesShop); err != nil || !rd.truncated || rd.short != nil {
		t.Errorf("at the cap: truncated %v, short %v, err %v; want truncated and no short node", rd.truncated, rd.short, err)
	}
	// Under the cap with every flow hidden: no visible oldest, never short.
	quiet := startRelay(t)
	quiet.nodes = [][]testFlow{flows[:5]}
	if _, rd, err := getFlows(context.Background(), quiet.addr(), limit, since, nil, seesShop); err != nil || rd.truncated || rd.short != nil {
		t.Errorf("no visible flow: truncated %v, short %v, err %v; want neither", rd.truncated, rd.short, err)
	}
}

// A period read whose node answered under the cap without reaching back to
// the start, its oldest flow late in the period, is short of the period on
// that node: said with the time it covers from, its oldest flow the person
// may see, and the read reaches back no further than that. A node answering
// as many flows that reach past the start leaves the read whole.
func TestAPeriodReadSaysTheNodeItCoversOnlyInPart(t *testing.T) {
	// 500 flows over the last 3 minutes, the first of them, half a minute
	// older, from a namespace the person may not list; beside it a node
	// reaching back past an hour.
	short := periodNode("web", 500, 360*time.Millisecond)
	short[0].srcNS, short[0].srcPod, short[0].at = "secret", "vault", short[0].at.Add(-30*time.Second)
	long := periodNode("cron", 10, 10*time.Minute)
	fr := startRelay(t)
	fr.nodes = [][]testFlow{short, long}
	got, rd, err := getFlows(context.Background(), fr.addr(), flowCap, time.Now().Add(-time.Hour), nil, seesAll)
	if err != nil || rd.truncated || len(rd.short) != 1 || !rd.short["node-web"] || len(got) != 500+6 {
		t.Fatalf("read %d, truncated %v, short %v, err %v", len(got), rd.truncated, rd.short, err)
	}
	h := withRelay(t, fr)
	page := flowsOf(t, h, "?ns=shop&window=3600")
	from := short[1].at.UTC().Format(time.RFC3339)
	if page.State != flowsRead || page.Truncated || page.Partial || len(page.Short) != 1 || page.Short[0] != (NodeStart{Node: "node-web", From: from}) || page.Oldest != from {
		t.Errorf("page: %s, truncated %v, partial %v, short %+v, oldest %q; want node-web from %s", page.State, page.Truncated, page.Partial, page.Short, page.Oldest, from)
	}
	// The same 500 flows spread over 75 minutes reach past the start.
	whole := startRelay(t)
	whole.nodes = [][]testFlow{periodNode("web", 500, 9*time.Second), long}
	if got, rd, err := getFlows(context.Background(), whole.addr(), flowCap, time.Now().Add(-time.Hour), nil, seesAll); err != nil || rd.truncated || rd.short != nil || len(got) == 0 {
		t.Errorf("whole: read %d, truncated %v, short %v, err %v", len(got), rd.truncated, rd.short, err)
	}
	if page := flowsOf(t, withRelay(t, whole), "?ns=shop&window=3600"); page.Short != nil || page.Truncated {
		t.Errorf("whole page: short %+v, truncated %v", page.Short, page.Truncated)
	}
	// 500 flows over the last 40 minutes, not reaching the start but covering
	// most of the period: not said short.
	most := startRelay(t)
	most.nodes = [][]testFlow{periodNode("web", 500, 5*time.Second), long}
	if got, rd, err := getFlows(context.Background(), most.addr(), flowCap, time.Now().Add(-time.Hour), nil, seesAll); err != nil || rd.truncated || rd.short != nil || len(got) == 0 {
		t.Errorf("most: read %d, truncated %v, short %v, err %v", len(got), rd.truncated, rd.short, err)
	}
	// Live has no period to fall short of.
	if page := flowsOf(t, h, "?ns=shop&window=live"); page.Short != nil {
		t.Errorf("live: short %+v", page.Short)
	}
}

// expired is a context that says its deadline passed but never ends the
// call: a stream that fails on its own as the deadline passes.
type expired struct{ context.Context }

func (expired) Err() error { return context.DeadlineExceeded }

// A read that fails with a gRPC status (14, unavailable) as the deadline
// passes is a failure, not a cut: what decides partial is the error that
// ended the stream, not the context.
func TestAFailureAsTheDeadlinePassesIsNotACut(t *testing.T) {
	fr := startRelay(t)
	fr.nodes = [][]testFlow{periodNode("web", 300, 100*time.Millisecond)}
	fr.status = "14"
	for _, since := range []time.Time{{}, time.Now().Add(-5 * time.Minute)} {
		got, _, err := getFlows(expired{context.Background()}, fr.addr(), flowCap, since, nil, seesAll)
		if err == nil || errors.Is(err, errPartialRead) || !strings.Contains(err.Error(), "status 14") || got != nil {
			t.Errorf("since %v: read %d, err %v; want the status 14 failure", since, len(got), err)
		}
	}
}

// Past whitelistCap Relay is asked for every namespace: the newest limit are
// taken over the flows the person may see, so hidden traffic newer than
// theirs and over the cap neither cuts theirs short nor says the read
// truncated (#590). A visible flow left out by a newer visible one still does.
func TestHiddenTrafficOverTheCapLeavesTheVisibleFlowsWhole(t *testing.T) {
	const limit = 10
	seesShop := func(f *flow) bool { return f.srcNS == "shop" && f.dstNS == "shop" }
	// Node web: eight flows the person may see, a minute old. Node vault:
	// nine hidden flows, newer. Seventeen in all, over the cap of ten; each
	// node under it.
	visible := periodNode("web", 8, time.Second)
	for i := range visible {
		visible[i].at = visible[i].at.Add(-time.Minute)
	}
	hidden := periodNode("vault", 9, time.Second)
	for i := range hidden {
		hidden[i].srcNS, hidden[i].dstNS = "secret", "secret"
	}
	for _, since := range []time.Time{{}, time.Now().Add(-5 * time.Minute)} {
		fr := startRelay(t)
		fr.nodes = [][]testFlow{visible, hidden}
		got, rd, err := getFlows(context.Background(), fr.addr(), limit, since, nil, seesShop)
		if err != nil || rd.truncated || !rd.narrowed || len(got) != len(visible) {
			t.Errorf("since %v: %d flows, truncated %v, narrowed %v, err %v; want the %d visible, not truncated, narrowed",
				since, len(got), rd.truncated, rd.narrowed, err, len(visible))
		}
		for _, f := range got {
			if !seesShop(&f) {
				t.Errorf("since %v: a hidden flow was answered: %+v", since, f)
			}
		}
	}
	// Twelve visible flows over the cap of ten, six on each of two nodes: the
	// oldest two are left out, and the read says so.
	fr := startRelay(t)
	fr.nodes = [][]testFlow{periodNode("web", 6, time.Second), periodNode("shop", 6, time.Second), hidden}
	if got, rd, err := getFlows(context.Background(), fr.addr(), limit, time.Time{}, nil, seesShop); err != nil || !rd.truncated || len(got) != limit {
		t.Errorf("visible over the cap: %d flows, truncated %v, err %v; want %d, truncated", len(got), rd.truncated, err, limit)
	}
}

// Asked for every namespace, a node Relay cannot read is named only when the
// person sees a flow of it: one that carries only namespaces they may not
// read, or answered nothing, is not theirs to know of (#590). Asked for their
// namespaces only, every node Relay names may hold theirs, and is named.
func TestAnUnavailableNodeIsNamedOnlyWhenThePersonSeesItsFlows(t *testing.T) {
	seesShop := func(f *flow) bool { return f.srcNS == "shop" && f.dstNS == "shop" }
	hidden := periodNode("vault", 3, time.Second)
	for i := range hidden {
		hidden[i].srcNS, hidden[i].dstNS = "secret", "secret"
	}
	fr := startRelay(t)
	fr.nodes = [][]testFlow{periodNode("web", 3, time.Second), hidden}
	fr.statuses = []testStatus{{state: 2, nodes: []string{"node-web", "node-vault", "node-silent"}}}
	_, rd, err := getFlows(context.Background(), fr.addr(), flowCap, time.Time{}, nil, seesShop)
	if err != nil || strings.Join(rd.unavailable, ",") != "node-web" || !rd.unnamed {
		t.Errorf("every namespace asked: unavailable %v, unnamed %v, err %v; want node-web only, and another unnamed", rd.unavailable, rd.unnamed, err)
	}
	_, rd, err = getFlows(context.Background(), fr.addr(), flowCap, time.Time{}, []string{"shop"}, seesShop)
	if err != nil || strings.Join(rd.unavailable, ",") != "node-silent,node-vault,node-web" || rd.unnamed {
		t.Errorf("shop asked: unavailable %v, unnamed %v, err %v; want all three, none unnamed", rd.unavailable, rd.unnamed, err)
	}
}

// The answer says that a node it does not name could not be read, beside one
// it names and on a read the deadline cut, and nothing else of it: neither its
// name nor how many there are.
func TestTheAnswerSaysAnUnnamedNodeCouldNotBeRead(t *testing.T) {
	was := flowDeadline
	flowDeadline = 500 * time.Millisecond
	t.Cleanup(func() { flowDeadline = was })
	ask := func(hang bool, down ...string) (Flows, string) {
		fr := startRelay(t)
		fr.nodes, fr.hang = [][]testFlow{inNS("team-000", periodNode("web", 3, time.Second))}, hang
		fr.statuses = []testStatus{{state: nodeUnavailable, nodes: down}}
		w := serve(t, manyTeams(t, fr), "/x/kind/netinspect/flows?window=live")
		if w.Code != http.StatusOK {
			t.Fatalf("answered %d: %s", w.Code, w.Body.String())
		}
		body := w.Body.String()
		return decode[Flows](t, w), body
	}
	got, one := ask(false, "node-web", "node-vault")
	if !got.Partial || got.Cut || strings.Join(got.Unavailable, ",") != "node-web" || !got.Unnamed {
		t.Errorf("one named, one not: partial %v, cut %v, unavailable %v, unnamed %v", got.Partial, got.Cut, got.Unavailable, got.Unnamed)
	}
	if strings.Contains(one, "node-vault") {
		t.Errorf("the hidden node is named: %s", one)
	}
	if got, _ := ask(false, "node-web"); !got.Partial || got.Unnamed {
		t.Errorf("one named only: partial %v, unnamed %v", got.Partial, got.Unnamed)
	}
	if got, _ := ask(true, "node-vault"); !got.Partial || !got.Cut || got.Unavailable != nil || !got.Unnamed {
		t.Errorf("a cut read, one unnamed: partial %v, cut %v, unavailable %v, unnamed %v", got.Partial, got.Cut, got.Unavailable, got.Unnamed)
	}
}

// manyTeams is a person who may read more namespaces than whitelistCap, so
// that fr is asked for every one.
func manyTeams(t *testing.T, fr *fakeRelay) *fakeHost {
	t.Helper()
	h := teams(t, whitelistCap+1, false)
	h.add(t, "services", &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{Namespace: "kube-system", Name: "hubble-relay"},
		Spec:       corev1.ServiceSpec{Ports: []corev1.ServicePort{{Name: "grpc", Port: 80}}},
	})
	h.tunnelTo = fr.addr()
	return h
}

// inNS is flows with both ends moved to ns.
func inNS(ns string, flows []testFlow) []testFlow {
	for i := range flows {
		flows[i].srcNS, flows[i].dstNS = ns, ns
	}
	return flows
}

// A node Relay could not read and that is not named still makes the read
// partial: with every node down, no flow is not a quiet cluster (#590).
func TestANodeNotNamedStillMakesTheReadPartial(t *testing.T) {
	for _, state := range []int{nodeUnavailable, nodeError} {
		down := startRelay(t)
		down.nodes = [][]testFlow{{}}
		down.statuses = []testStatus{{state: state, nodes: []string{"node-a", "node-b"}}}
		if got := flowsOf(t, manyTeams(t, down), "?window=300"); got.State != flowsEmpty || !got.Partial || got.Cut || got.Unavailable != nil {
			t.Errorf("state %d, every node down: %s, partial %v, cut %v, unavailable %v; want empty, partial, no name",
				state, got.State, got.Partial, got.Cut, got.Unavailable)
		}
		one := startRelay(t)
		one.nodes = [][]testFlow{inNS("team-000", periodNode("web", 3, time.Second))}
		one.statuses = []testStatus{{state: state, nodes: []string{"node-b"}}}
		if got := flowsOf(t, manyTeams(t, one), "?window=300"); got.State != flowsRead || got.Read != 3 || !got.Partial || got.Unavailable != nil {
			t.Errorf("state %d, one node down: %s, read %d, partial %v, unavailable %v; want read, partial, no name",
				state, got.State, got.Read, got.Partial, got.Unavailable)
		}
	}
}

// Relay answered before the deadline, with flows the person may not see only:
// the read is empty, partial and narrowed, not a Relay that did not answer.
func TestAReadCutAfterHiddenFlowsOnlyIsPartialNotFailed(t *testing.T) {
	was := flowDeadline
	flowDeadline = 500 * time.Millisecond
	t.Cleanup(func() { flowDeadline = was })
	fr := startRelay(t)
	fr.nodes, fr.hang = [][]testFlow{inNS("secret", periodNode("vault", 5, time.Second))}, true
	for _, window := range []string{"live", "300"} {
		if got := flowsOf(t, manyTeams(t, fr), "?window="+window); got.State != flowsEmpty || !got.Partial || !got.Cut || !got.Narrowed {
			t.Errorf("window %s: %s (%s), partial %v, cut %v, narrowed %v; want empty, partial, cut, narrowed",
				window, got.State, got.Detail, got.Partial, got.Cut, got.Narrowed)
		}
	}
}

// Live, each node answers its last limit flows of every namespace: hidden ones
// can take the place of older ones the person may see, before anything here
// can tell, and the read says it was cut. A node at the limit with nothing
// hidden answered what was asked, and one under it left nothing out.
func TestALiveReadIsCutWhereHiddenFlowsFilledANodesAnswer(t *testing.T) {
	const limit = 10
	seesShop := func(f *flow) bool { return f.srcNS == "shop" && f.dstNS == "shop" }
	mixed := func(visible, hidden int) []testFlow {
		all := periodNode("web", visible+hidden, time.Second)
		inNS("secret", all[visible:])
		return all
	}
	// At the limit, one hidden flow in the middle and a visible one last.
	middle := periodNode("web", limit, time.Second)
	inNS("secret", middle[4:5])
	for _, c := range []struct {
		name  string
		nodes [][]testFlow
		read  int
		cut   bool
	}{
		{"hidden flows fill the answer", [][]testFlow{mixed(5, limit)}, 0, true},
		{"hidden flows take some of it", [][]testFlow{mixed(8, 4)}, 6, true},
		{"a hidden flow before the last visible one", [][]testFlow{middle}, limit - 1, true},
		{"nothing hidden, at the limit", [][]testFlow{mixed(limit+5, 0)}, limit, false},
		{"hidden, under the limit", [][]testFlow{mixed(5, 4)}, 5, false},
	} {
		fr := startRelay(t)
		fr.nodes = c.nodes
		got, rd, err := getFlows(context.Background(), fr.addr(), limit, time.Time{}, nil, seesShop)
		if err != nil || len(got) != c.read || rd.truncated != c.cut {
			t.Errorf("%s: %d flows, truncated %v, err %v; want %d, %v", c.name, len(got), rd.truncated, err, c.read, c.cut)
		}
	}
}

// One visible flow is enough to name a node, wherever it stands among hidden
// ones and even from before the period. A hidden flow from before the period
// narrows nothing: it was not going to be shown.
func TestWhatOneFlowOfANodeSays(t *testing.T) {
	seesShop := func(f *flow) bool { return f.srcNS == "shop" && f.dstNS == "shop" }
	since := time.Now().Add(-5 * time.Minute)
	before := func(flows []testFlow) []testFlow {
		for i := range flows {
			flows[i].at = flows[i].at.Add(-time.Hour)
		}
		return flows
	}
	for _, c := range []struct {
		name     string
		flows    []testFlow
		named    bool
		narrowed bool
	}{
		{"visible, then hidden", append(periodNode("web", 1, time.Second), inNS("secret", periodNode("web", 2, time.Second))...), true, true},
		{"visible before the period only", before(periodNode("web", 1, time.Second)), true, false},
		{"hidden before the period only", before(inNS("secret", periodNode("web", 2, time.Second))), false, false},
	} {
		fr := startRelay(t)
		fr.nodes = [][]testFlow{c.flows}
		fr.statuses = []testStatus{{state: nodeUnavailable, nodes: []string{"node-web"}}}
		_, rd, err := getFlows(context.Background(), fr.addr(), flowCap, since, nil, seesShop)
		if err != nil || !rd.down || (len(rd.unavailable) == 1) != c.named || rd.narrowed != c.narrowed {
			t.Errorf("%s: down %v, unavailable %v, narrowed %v, err %v; want named %v, narrowed %v",
				c.name, rd.down, rd.unavailable, rd.narrowed, err, c.named, c.narrowed)
		}
	}
}
