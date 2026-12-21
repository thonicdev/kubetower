package netinspect

import (
	"bufio"
	"bytes"
	"container/heap"
	"context"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/http2"
	"google.golang.org/protobuf/encoding/protowire"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/thonicdev/kubetower/extension"
)

// Observed traffic, from Hubble: what Cilium saw pass and drop, read from
// Hubble Relay's Observer API (`observer.Observer/GetFlows`), never
// confused with the rules. Every flow is something that happened; every
// rule is something that would.
//
// **No Cilium module and no gRPC library.** GetFlows is one server-streaming
// gRPC call: an HTTP/2 POST whose body and answer are protobuf messages, each
// framed by five bytes. It is spoken here on golang.org/x/net/http2 and
// google.golang.org/protobuf/encoding/protowire, which the console already
// links, with the field numbers of Cilium's `api/v1/flow/flow.proto` and
// `api/v1/observer/observer.proto` (Apache-2.0); nothing of those files is
// copied.
//
// **Bounded**: at most flowCap flows, from the last flowWindow (or, live, the
// last flowCap the buffers hold), within flowDeadline, through one tunnel
// opened and closed inside the request; nothing is kept between requests.
//
// **Filtered for the person** before anything is shown: a flow is served
// only when each of its ends is outside the cluster or in a namespace where
// the person may list pods, as their own reviewed listing says. That
// listing is made before the tunnel is opened.

// flowDeadline bounds one read, tunnel included. A var so a test can make a
// slow node outlast it.
var flowDeadline = 10 * time.Second

// errPartialRead is a read the deadline cut: what was read is answered,
// marked partial, rather than nothing.
var errPartialRead = errors.New("the deadline cut the read")

const (
	flowCap = 2_000
	// flowWindow is how far back the flows go when the page names no
	// window; flowWindows are the ones it may name (`?window=`, seconds).
	flowWindow = 5 * time.Minute
	// maxMessage is the largest one GetFlows answer may be: a flow is a few
	// hundred bytes; past this the stream is not read further.
	maxMessage = 1 << 20
	// maxFlowRows caps the aggregated rows an answer holds.
	maxFlowRows = 2_000
	// whitelistCap: up to this many namespaces, Relay is asked for their
	// flows only; past it, every flow is read and filtered here.
	whitelistCap = 100
	// maxNodesSaid bounds the nodes a read names: Kubernetes' largest supported
	// cluster.
	maxNodesSaid   = 5_000
	relayNamespace = "kube-system"
	relayService   = "hubble-relay"
)

var servicesGVR = schema.GroupVersionResource{Version: "v1", Resource: "services"}

// Flow states: each is a different answer, and "empty" is the only one that
// means Hubble was read and saw nothing.
const (
	flowsRead        = "read"
	flowsEmpty       = "empty"
	flowsAbsent      = "absent"      // no Hubble Relay Service
	flowsRefused     = "refused"     // the review refused the tunnel or the listing
	flowsTLS         = "tls"         // Relay asks for TLS, which is not spoken here
	flowsUnreachable = "unreachable" // the tunnel or the call failed
)

// Flows is `GET /flows?ns=`: observed traffic, aggregated.
type Flows struct {
	// Mode is "observed": what the network plugin saw, never a rule.
	Mode string `json:"mode"`
	// Source is who saw it: "hubble" (Cilium) or "calico" (Goldmane); empty
	// when no source was found.
	Source string `json:"source"`
	State  string `json:"state"`
	// Detail says why for any state but read and empty.
	Detail string `json:"detail,omitempty"`
	// Window is how far back the flows go, in seconds; 0 when Live.
	Window int `json:"window"`
	// Live says the source was asked for what it holds now, not for a
	// period: Hubble, whose buffers keep no history (`?window=live`).
	Live bool `json:"live"`
	// Oldest is the time of the oldest flow read whose every end the person
	// may see, RFC 3339: how far back the answer reaches. Empty when none
	// was read.
	Oldest string `json:"oldest,omitempty"`
	// Read is how many flows were read whose every end the person may see.
	// Narrowed says flows with an end in a namespace the person may not list
	// were left out: not how many, which would tell them how busy a namespace
	// they may not read is.
	Read     int  `json:"read"`
	Narrowed bool `json:"narrowed"`
	// Truncated says there may be more than is shown. Over a period: more than
	// flowCap flows came, or a node at its limit may hold older ones in it.
	// Live: more than flowCap came and the oldest were left out, or a node at
	// its limit answered some flows the person may not see, which took the
	// place of older ones they may, whatever the number shown. In both, also
	// more rows than maxFlowRows.
	Truncated bool `json:"truncated"`
	// Partial says a node's flows may be missing from what is shown: the
	// deadline cut the read (Cut), or Relay said a node could not be read
	// (Unavailable, or Unnamed where the person sees no flow of that node).
	Partial bool `json:"partial,omitempty"`
	Cut     bool `json:"cut,omitempty"`
	// Unavailable names the nodes Relay reported unavailable or in error that
	// the person may know of, sorted.
	Unavailable []string `json:"unavailable,omitempty"`
	// Unnamed says a node Unavailable does not name could not be read either:
	// neither which, nor how many.
	Unnamed bool `json:"unnamed,omitempty"`
	// Short names the nodes whose answer to a period read did not reach back
	// to its start, each with the time from which it covers the period: its
	// oldest flow the person may see. Oldest is then no earlier than the
	// latest of them.
	Short     []NodeStart `json:"short,omitempty"`
	Forwarded int         `json:"forwarded"`
	Dropped   int         `json:"dropped"`
	Rows      []FlowRow   `json:"rows"`
	Edges     []FlowEdge  `json:"edges"`
}

// NodeStart is a node and the time, RFC 3339, from which a read covers it.
type NodeStart struct {
	Node string `json:"node"`
	From string `json:"from"`
}

// FlowRow is the flows between two endpoints on one port with one verdict.
type FlowRow struct {
	From     string `json:"from"`
	To       string `json:"to"`
	Port     uint32 `json:"port"`
	Protocol string `json:"protocol"`
	// Verdict is FORWARDED, DROPPED, ERROR, AUDIT…
	Verdict string `json:"verdict"`
	// Reason is the drop reason, as Hubble names it.
	Reason string `json:"reason,omitempty"`
	// DeniedBy names the policies Hubble says dropped it, when it says.
	DeniedBy []string `json:"deniedBy"`
	Count    int      `json:"count"`
	Last     string   `json:"last"`
}

// FlowEdge is the flows between two graph nodes: the overview graph's own
// node names, so the page draws them over the rules.
type FlowEdge struct {
	From      string   `json:"from"`
	To        string   `json:"to"`
	Forwarded int      `json:"forwarded"`
	Dropped   int      `json:"dropped"`
	Ports     []string `json:"ports"`
	DeniedBy  []string `json:"deniedBy"`
}

// flow is one decoded Flow, reduced to what is shown.
type flow struct {
	time        time.Time
	verdict     int
	reason      int
	srcIP       string
	dstIP       string
	srcNS       string
	srcPod      string
	dstNS       string
	dstPod      string
	port        uint32
	protocol    string
	reply       bool
	deniedBy    []string
	srcIdentity uint32
	dstIdentity uint32
	// node is the Hubble node that saw it (Flow.node_name).
	node string
	// count is how many connections this record stands for: Goldmane
	// aggregates them, Hubble sends one record per flow (0 reads as 1).
	count int
	// reporter says which end measured it (Goldmane): 1 source, 2 destination.
	reporter int
}

var verdictNames = map[int]string{0: "UNKNOWN", 1: "FORWARDED", 2: "DROPPED", 3: "ERROR", 4: "AUDIT", 5: "REDIRECTED", 6: "TRACED", 7: "TRANSLATED"}

// reasonNames are the drop reasons a policy page meets; any other is said by
// its number.
var reasonNames = map[int]string{
	133: "POLICY_DENIED", 181: "POLICY_DENY", 189: "AUTH_REQUIRED", 158: "SERVICE_BACKEND_NOT_FOUND",
	151: "STALE_OR_UNROUTABLE_IP", 165: "NO_CONFIGURATION_AVAILABLE_TO_PERFORM_POLICY_DECISION",
	137: "CT_UNKNOWN_L4_PROTOCOL", 172: "UNKNOWN_SENDER", 196: "TTL_EXCEEDED", 198: "DROP_RATE_LIMITED",
}

// relay is how to reach Hubble Relay, or why it cannot be reached.
type relay struct {
	port   int
	state  string
	detail string
}

// findRelay reads the Relay Service for the person: absent, TLS-only, or its
// plaintext port.
func findRelay(r *http.Request, h extension.Host, cluster string) relay {
	page, err := h.List(r, cluster, extension.ListQuery{GVR: servicesGVR, Namespace: relayNamespace,
		FieldSelector: "metadata.name=" + relayService, Limit: 1})
	if err != nil {
		if _, refused := extension.RefusedRead(err, ""); refused {
			return relay{state: flowsRefused, detail: "You may not read the " + relayNamespace + "/" + relayService + " Service."}
		}
		return relay{state: flowsUnreachable, detail: "The " + relayNamespace + "/" + relayService + " Service could not be read: " + short(err)}
	}
	if len(page.Items) == 0 {
		return relay{state: flowsAbsent, detail: "No " + relayNamespace + "/" + relayService + " Service: Hubble Relay is not installed."}
	}
	var svc corev1.Service
	if err := convert(&page.Items[0], &svc); err != nil {
		return relay{state: flowsUnreachable, detail: "The Hubble Relay Service could not be read: " + short(err)}
	}
	for _, p := range svc.Spec.Ports {
		if p.Port == 80 || p.Name == "grpc" {
			return relay{port: int(p.Port)}
		}
	}
	for _, p := range svc.Spec.Ports {
		if p.Port == 443 || strings.Contains(p.Name, "tls") || strings.Contains(p.Name, "https") {
			return relay{state: flowsTLS, detail: "Hubble Relay serves TLS only (port " + strconv.Itoa(int(p.Port)) + "), which this version does not speak."}
		}
	}
	if len(svc.Spec.Ports) > 0 {
		return relay{port: int(svc.Spec.Ports[0].Port)}
	}
	return relay{state: flowsUnreachable, detail: "The Hubble Relay Service has no port."}
}

// flowWindows are the periods a read may ask for, as the metrics' span
// buttons offer them. Goldmane keeps an hour: 242 buckets of
// AGGREGATION_WINDOW, 15 s by default (Calico's goldmane/pkg/goldmane
// numBuckets, goldmane/pkg/daemon AggregationWindow).
var flowWindows = []time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute, time.Hour}

// liveWindow is `?window=live`: what the source holds now rather than a
// period. Hubble keeps one ring buffer per node and no history, so a period
// promises a reach its buffers may not have; live asks Relay for the last
// flowCap flows they hold. A source that does keep history (feed.history)
// reads its default period instead.
const liveWindow time.Duration = 0

// windowOf is the period `?window=` names, in seconds: flowWindow when it is
// absent, liveWindow for "live", and false when it names anything else.
func windowOf(r *http.Request) (time.Duration, bool) {
	raw := r.URL.Query().Get("window")
	if raw == "" {
		return flowWindow, true
	}
	if raw == "live" {
		return liveWindow, true
	}
	for _, w := range flowWindows {
		if raw == strconv.Itoa(int(w/time.Second)) {
			return w, true
		}
	}
	return 0, false
}

// fetcher reads the flows through the tunnel at addr: at most flowCap, from
// the window asked (or what the source holds, live), and what the read says
// of itself.
type fetcher func(ctx context.Context, addr string) ([]flow, flowRead, error)

// flowRead is what a read says of itself beside its flows.
type flowRead struct {
	// truncated says there may be more flows than were answered.
	truncated bool
	// down says Relay could not read a node, named or not.
	down bool
	// unavailable names those nodes, sorted: the ones the person may know of.
	unavailable []string
	// unnamed says one of those nodes is not in unavailable.
	unnamed bool
	// short holds the nodes of a period read whose answer stopped well inside
	// the period: their buffer did not reach back to its start.
	short map[string]bool
	// narrowed says flows with an end the person may not see were read and
	// left out before the cap.
	narrowed bool
}

// feed is one source of observed traffic, found and ready to be dug to: the
// Service the console's tunnel leads to, and how to read flows from it. A
// feed with a state is one that cannot be read, and says why.
type feed struct {
	source, namespace, service string
	port                       int
	state, detail              string
	// history says the source keeps the periods of flowWindows (Goldmane),
	// so a live read is its default period rather than its buffers.
	history bool
	// prepare makes what the read needs from the person before any tunnel is
	// dug: nothing for Hubble Relay's plaintext, a client certificate for
	// Goldmane. It answers the fetcher for window, or the state that says why
	// not.
	prepare func(r *http.Request, h extension.Host, cluster string, allowed map[string]bool, window time.Duration) (fetcher, string, string)
}

// hubbleFeed is Hubble Relay as findRelay found it.
func hubbleFeed(rl relay) feed {
	return feed{source: "hubble", namespace: relayNamespace, service: relayService, port: rl.port, state: rl.state, detail: rl.detail,
		prepare: func(r *http.Request, _ extension.Host, _ string, allowed map[string]bool, window time.Duration) (fetcher, string, string) {
			var whitelist []string
			if ns := r.URL.Query().Get("ns"); ns != "" {
				// One namespace's read asks Relay for that namespace only:
				// otherwise the cap is spent on the rest of the cluster, and a
				// longer window reads no further back than a short one.
				whitelist = []string{ns}
			} else if len(allowed) <= whitelistCap {
				for ns := range allowed {
					whitelist = append(whitelist, ns)
				}
				sort.Strings(whitelist)
			}
			// Relay is never given since (#253): each node answers the last
			// flowCap flows its buffer holds, and getFlows keeps the newest
			// flowCap of those inside the period - all of them, live.
			var since time.Time
			if window != liveWindow {
				since = time.Now().Add(-window)
			}
			// Past whitelistCap Relay is asked for every namespace, so what
			// getFlows says of a node is decided over the flows the person may
			// see only.
			sees := func(f *flow) bool { return seesEveryEnd(f, allowed) }
			return func(ctx context.Context, addr string) ([]flow, flowRead, error) {
				return getFlows(ctx, addr, flowCap, since, whitelist, sees)
			}, "", ""
		}}
}

// findFeed looks for Hubble Relay first, then Calico's Goldmane when Relay
// cannot be read; both missing is one answer, absent. Hubble's own refusal or
// failure stands when Goldmane is not there either.
func findFeed(r *http.Request, h extension.Host, cluster string) feed {
	rl := findRelay(r, h, cluster)
	hubble := hubbleFeed(rl)
	if rl.state == "" || rl.state == flowsTLS {
		return hubble
	}
	gm := findGoldmane(r, h, cluster)
	if gm.state == flowsAbsent {
		if rl.state == flowsAbsent {
			hubble.detail = "No " + relayNamespace + "/" + relayService + " or " + goldmaneNamespace + "/" + goldmaneService +
				" Service: neither Hubble Relay nor Calico Goldmane is installed."
		}
		return hubble
	}
	return gm
}

// observe reads the flows for namespace ("" for the cluster), filtered for
// the person through rd, whose listing was made before this is called.
func (rd *read) observe(r *http.Request, h extension.Host, cluster, namespace string) Flows {
	window, _ := windowOf(r)
	fd := findFeed(r, h, cluster)
	if window == liveWindow && fd.history {
		window = flowWindow
	}
	out := Flows{Mode: "observed", Window: int(window / time.Second), Live: window == liveWindow, Rows: []FlowRow{}, Edges: []FlowEdge{}}
	if fd.state != "" {
		if fd.state != flowsAbsent {
			out.Source = fd.source
		}
		out.State, out.Detail = fd.state, fd.detail
		return out
	}
	out.Source = fd.source
	allowed := map[string]bool{}
	for i := range rd.model.Pods {
		allowed[rd.model.Pods[i].Namespace] = true
	}
	if len(allowed) == 0 {
		// No flow could be shown: the console's tunnel is not dug, and the
		// source is not asked for a cluster's traffic only to drop all of it.
		out.State, out.Narrowed = flowsEmpty, !rd.complete
		return out
	}
	if namespace != "" && !allowed[namespace] {
		// A namespace the person may not list, asked by name: the source is
		// not asked for it, so not even how much it carried is read.
		out.State, out.Narrowed = flowsEmpty, true
		return out
	}
	// What the read needs from the person is read before the tunnel: a
	// refusal costs no tunnel.
	fetch, state, detail := fd.prepare(r, h, cluster, allowed, window)
	if state != "" {
		out.State, out.Detail = state, detail
		return out
	}
	ctx, cancel := context.WithTimeout(r.Context(), flowDeadline)
	defer cancel()
	name := fd.namespace + "/" + fd.service
	tunnel, err := h.ForwardAsConsole(r.WithContext(ctx), cluster, fd.namespace, fd.service, fd.port)
	if err != nil {
		if errors.Is(err, extension.ErrUnknownCluster) {
			out.State, out.Detail = flowsUnreachable, extension.UnknownClusterText(cluster)
		} else if _, refused := extension.RefusedRead(err, ""); refused {
			out.State, out.Detail = flowsRefused, "The tunnel to "+name+" was refused: "+short(err)
		} else {
			out.State, out.Detail = flowsUnreachable, name+" could not be reached: "+short(err)
		}
		return out
	}
	defer tunnel.Stop()
	flows, fr, err := fetch(ctx, tunnel.Addr)
	if errors.Is(err, errPartialRead) {
		out.Partial, out.Cut, err = true, true, nil
	}
	if err != nil {
		if fd.source == "calico" && isTLSFailure(err) {
			out.State, out.Detail = flowsTLS, "Goldmane did not accept the TLS handshake: "+short(err)
		} else {
			out.State, out.Detail = flowsUnreachable, name+" did not answer: "+short(err)
		}
		return out
	}
	out.Truncated, out.Narrowed = fr.truncated, fr.narrowed
	// A node not named still makes the read partial: an empty answer would
	// otherwise read as a quiet cluster.
	if fr.down {
		out.Partial, out.Unavailable, out.Unnamed = true, fr.unavailable, fr.unnamed
	}
	rd.aggregate(&out, flows, allowed, namespace, fr.short)
	if len(out.Rows) == 0 {
		out.State = flowsEmpty
	} else {
		out.State = flowsRead
	}
	return out
}

// aggregate folds flows into rows and graph edges, keeping only those whose
// every end the person may see. short are the nodes whose answer stopped
// inside the period: each is said with its oldest flow the person may see,
// never one they may not.
func (rd *read) aggregate(out *Flows, flows []flow, allowed map[string]bool, namespace string, short map[string]bool) {
	type rowKey struct {
		from, to, proto, verdict, reason string
		port                             uint32
	}
	rows := map[rowKey]*FlowRow{}
	edges := map[[2]string]*FlowEdge{}
	edgePorts := map[[2]string]map[string]bool{}
	edgeDenied := map[[2]string]map[string]bool{}
	var oldest time.Time
	starts := map[string]time.Time{}
	for i := range flows {
		f := &flows[i]
		if !seesEveryEnd(f, allowed) {
			out.Narrowed = true
			continue
		}
		w := max(f.count, 1)
		out.Read += w
		if !f.time.IsZero() && (oldest.IsZero() || f.time.Before(oldest)) {
			oldest = f.time
		}
		if short[f.node] && !f.time.IsZero() {
			if at, ok := starts[f.node]; !ok || f.time.Before(at) {
				starts[f.node] = f.time
			}
		}
		if f.reply {
			continue
		}
		if namespace != "" && f.srcNS != namespace && f.dstNS != namespace {
			continue
		}
		verdict := verdictNames[f.verdict]
		if verdict == "" {
			verdict = strconv.Itoa(f.verdict)
		}
		switch f.verdict {
		case 1:
			out.Forwarded += w
		case 2:
			out.Dropped += w
		}
		reason := ""
		if f.verdict == 2 {
			reason = reasonNames[f.reason]
			if reason == "" && f.reason != 0 {
				reason = "reason " + strconv.Itoa(f.reason)
			}
		}
		from, to := endName(f.srcNS, f.srcPod, f.srcIP), endName(f.dstNS, f.dstPod, f.dstIP)
		k := rowKey{from, to, f.protocol, verdict, reason, f.port}
		row, ok := rows[k]
		if !ok {
			if len(rows) >= maxFlowRows {
				out.Truncated = true
				continue
			}
			row = &FlowRow{From: from, To: to, Port: f.port, Protocol: f.protocol, Verdict: verdict, Reason: reason, DeniedBy: []string{}}
			rows[k] = row
		}
		row.Count += w
		if t := f.time.UTC().Format(time.RFC3339); t > row.Last {
			row.Last = t
		}
		for _, p := range f.deniedBy {
			if !contains(row.DeniedBy, p) && len(row.DeniedBy) < labelsPerEdge {
				row.DeniedBy = append(row.DeniedBy, p)
			}
		}
		ek := [2]string{rd.flowNode(f.srcNS, f.srcPod, namespace), rd.flowNode(f.dstNS, f.dstPod, namespace)}
		if ek[0] == ek[1] {
			continue
		}
		e, ok := edges[ek]
		if !ok {
			e = &FlowEdge{From: ek[0], To: ek[1], Ports: []string{}, DeniedBy: []string{}}
			edges[ek] = e
			edgePorts[ek] = map[string]bool{}
			edgeDenied[ek] = map[string]bool{}
		}
		if f.verdict == 2 {
			e.Dropped += w
		} else {
			e.Forwarded += w
		}
		if f.port != 0 && len(edgePorts[ek]) < labelsPerEdge {
			edgePorts[ek][fmt.Sprintf("%d/%s", f.port, f.protocol)] = true
		}
		for _, p := range f.deniedBy {
			if len(edgeDenied[ek]) < labelsPerEdge {
				edgeDenied[ek][p] = true
			}
		}
	}
	// The read covers every node only from the latest start of a short one:
	// how far back the answer reaches is no earlier than that.
	for node, at := range starts {
		out.Short = append(out.Short, NodeStart{Node: node, From: at.UTC().Format(time.RFC3339)})
		if at.After(oldest) {
			oldest = at
		}
	}
	sort.Slice(out.Short, func(i, j int) bool { return out.Short[i].Node < out.Short[j].Node })
	if !oldest.IsZero() {
		out.Oldest = oldest.UTC().Format(time.RFC3339)
	}
	for _, row := range rows {
		out.Rows = append(out.Rows, *row)
	}
	sort.Slice(out.Rows, func(i, j int) bool {
		a, b := out.Rows[i], out.Rows[j]
		if a.Count != b.Count {
			return a.Count > b.Count
		}
		if a.From != b.From {
			return a.From < b.From
		}
		return a.To < b.To
	})
	for k, e := range edges {
		e.Ports, e.DeniedBy = sortedKeys(edgePorts[k]), sortedKeys(edgeDenied[k])
		out.Edges = append(out.Edges, *e)
	}
	sort.Slice(out.Edges, func(i, j int) bool {
		a, b := out.Edges[i], out.Edges[j]
		if a.From != b.From {
			return a.From < b.From
		}
		return a.To < b.To
	})
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// endName is a flow end as the table shows it: namespace/pod, or the address.
func endName(ns, pod, ip string) string {
	switch {
	case ns != "" && pod != "":
		return ns + "/" + pod
	case ns != "":
		return ns
	case ip != "":
		return ip
	}
	return "unknown"
}

// flowNode is a flow end as the overview graph names its nodes: the
// namespace in the cluster's view; in one namespace's, its pod's workload,
// and other namespaces whole; outside the cluster, "world" (Cilium's name
// for it).
func (rd *read) flowNode(ns, pod, focus string) string {
	if ns == "" {
		return "entity:world"
	}
	if focus != "" && ns == focus {
		if i, ok := rd.model.podIndex[ns+"/"+pod]; ok {
			return "wl:" + ns + "/" + rd.model.Pods[i].Workload
		}
		// Goldmane names a group of pods, `<generateName>*`, not a pod.
		if w := rd.workloadOfGroup(ns, pod); w != "" {
			return "wl:" + ns + "/" + w
		}
	}
	return "ns:" + ns
}

// seesEveryEnd says the person may see both ends of f: each is outside the
// cluster or in a namespace they may list.
func seesEveryEnd(f *flow, allowed map[string]bool) bool {
	return (f.srcNS == "" || allowed[f.srcNS]) && (f.dstNS == "" || allowed[f.dstNS])
}

// --- the call -----------------------------------------------------------------

// getFlows calls observer.Observer/GetFlows on addr (a plaintext HTTP/2
// listener, Hubble Relay's default) and answers the newest limit flows it
// read that are not older than since (all of them, with a zero since: live),
// oldest first. namespaces, when not empty, asks Relay for flows touching
// them only.
//
// **Relay is asked for `number` with no `since`, and the stream is read to
// its end.** With `since`, each node reads forward from it, so a period
// holding more than `number` would answer its oldest flows (#253). Without,
// each node answers its last `number`; Relay does not cut what they answer
// back to `number`, and orders it only inside a sort window of a hundred, so
// across nodes flows come in the order the nodes answer. So the newest limit
// by time are kept (a min-heap).
//
// truncated says flows of the period may be missing: some were read and left
// out, or a node answered `number` flows all inside the period, so it may
// hold older ones in it. unavailable names the nodes Relay said it could not
// read, which answered nothing or stopped answering; short, the nodes whose
// answer stopped well inside the period. When the deadline cuts the read,
// what was read is answered with errPartialRead.
//
// sees says the person may see both ends of a flow. The newest limit are
// taken over those flows only, and truncated says one of them was left out:
// past whitelistCap Relay is asked for every namespace, and flows of
// namespaces the person may not read would otherwise fill the cap and cut
// theirs short. Asked for every namespace (no namespaces), a node Relay said
// it could not read is named only when the person sees a flow of it; the read
// is down whether or not it is named. Whether a node is short is decided over
// those flows only too: a node's oldest flow, or its one older than since,
// taken over all of them would say whether its buffer starts late from flows
// of namespaces the person may not read. A node they see no flow of is never
// said short; aggregate could not say from when anyway.
//
// One count is still taken over every flow, and comes first: a node that
// answered limit flows says the read is truncated, not short, whatever share
// of them the person may see. The cap is what Relay answered, and a node at
// it may hold older flows of any namespace, so short could not be said of it
// from the visible ones without claiming more than was read. Live, such a node
// says it only where some of its flows are hidden: they took, in Relay's
// answer, the place of older ones the person may see. Truncated names no node;
// it is the read's.
func getFlows(ctx context.Context, addr string, limit int, since time.Time, namespaces []string, sees func(*flow) bool) ([]flow, flowRead, error) {
	var conns dialed
	defer conns.close()
	transport := &http2.Transport{
		AllowHTTP: true,
		DialTLSContext: func(ctx context.Context, network, address string, _ *tls.Config) (net.Conn, error) {
			var d net.Dialer
			return conns.keep(d.DialContext(ctx, network, address))
		},
	}
	if limit < 1 {
		return nil, flowRead{}, fmt.Errorf("a read of %d flows", limit)
	}
	type node struct {
		read int
		// seen says the node answered a flow the person may see, hidden that it
		// answered one they may not.
		seen, hidden bool
		// reached says the node answered a flow older than since that the
		// person may see: its answer covers the period from its start.
		reached bool
		// oldest is the oldest flow it answered that the person may see.
		oldest time.Time
	}
	nodes := map[string]*node{}
	down := map[string]bool{}
	newest := &flowHeap{}
	left, narrowed := false, false
	_, err := grpcStream(ctx, transport, "http://"+addr+"/observer.Observer/GetFlows",
		flowsRequest(uint64(limit), namespaces), maxMessage, func(msg []byte) bool {
			f, isFlow, unavailable := decodeResponse(msg)
			for _, name := range unavailable {
				if len(down) < maxNodesSaid {
					down[name] = true
				}
			}
			if !isFlow {
				return true
			}
			n := nodes[f.node]
			if n == nil {
				n = &node{}
				nodes[f.node] = n
			}
			n.read++
			seen := sees(&f)
			n.seen, n.hidden = n.seen || seen, n.hidden || !seen
			if seen && (n.oldest.IsZero() || f.time.Before(n.oldest)) {
				n.oldest = f.time
			}
			if !since.IsZero() && f.time.Before(since) {
				n.reached = n.reached || seen
				return true
			}
			if !seen {
				// The cap is taken over the flows the person may see: a
				// flow they may not see never takes a visible one's place.
				narrowed = true
				return true
			}
			switch {
			case newest.Len() < limit:
				heap.Push(newest, f)
			case f.time.After((*newest)[0].time):
				(*newest)[0] = f
				heap.Fix(newest, 0)
				left = true
			default:
				left = true
			}
			return true
		})
	// Partial only when the deadline is what ended the stream: a reset, an
	// oversized message or a gRPC error arriving as the deadline passes is a
	// failure, not a cut. Flows that were all hidden are an answer too: Relay
	// was reached.
	if err != nil && (newest.Len() == 0 && !narrowed || !errors.Is(err, context.DeadlineExceeded)) {
		return nil, flowRead{}, err
	}
	end := time.Now()
	out := append([]flow(nil), *newest...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].time.Before(out[j].time) })
	read := flowRead{truncated: left, narrowed: narrowed, down: len(down) > 0}
	for name := range down {
		// Asked for every namespace, Relay's unavailable nodes are named
		// only when the person sees a flow of theirs: one that carries only
		// namespaces they may not read is not theirs to know of. Asked for
		// theirs only, every node named may hold some.
		if len(namespaces) > 0 || nodes[name] != nil && nodes[name].seen {
			read.unavailable = append(read.unavailable, name)
		} else {
			read.unnamed = true
		}
	}
	sort.Strings(read.unavailable)
	for name, n := range nodes {
		if since.IsZero() {
			read.truncated = read.truncated || n.hidden && n.read >= limit
			continue
		}
		if n.reached {
			continue
		}
		if n.read >= limit {
			// A node that answered the cap with every flow inside the period
			// may hold older ones in it.
			read.truncated = true
			continue
		}
		// Under the cap, a node answers all its buffer holds, back to the
		// buffer's start: when its oldest flow the person may see is nearer
		// the end of the period than its start, the buffer covers less than
		// half of it as far as they can tell, and the period is said covered
		// from there on that node. A quiet node whose first flow of the
		// period came late answers the same, and is said the same: nothing in
		// its answer tells them apart. Nor does a node whose earlier flows are
		// all of namespaces the person may not read, which is the point.
		if name != "" && n.oldest.Sub(since) > end.Sub(n.oldest) {
			if read.short == nil {
				read.short = map[string]bool{}
			}
			read.short[name] = true
		}
	}
	// Flows with no node_name (an older Hubble) share one bucket, where one
	// node reaching back says nothing of the others: the cap reached there is
	// enough to say truncated, and the bucket is never said short, having no
	// node to name.
	if n := nodes[""]; n != nil && !since.IsZero() && n.read >= limit {
		read.truncated = true
	}
	if err != nil {
		return out, read, errPartialRead
	}
	return out, read, nil
}

// dialed is every connection one call's transport dialed, closed when the
// call returns. CloseIdleConnections is not enough: a stream ended by a
// cancel, a cut or the deadline is still being torn down when the call
// returns, so its connection is not idle yet and stays open with its read
// loop, until the far end closes it.
type dialed struct {
	mu     sync.Mutex
	conns  []net.Conn
	closed bool
}

// keep records conn, or closes it when the call has already returned: a dial
// the transport started can finish after the request that asked for it was
// cancelled.
func (d *dialed) keep(conn net.Conn, err error) (net.Conn, error) {
	if err != nil {
		return nil, err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		_ = conn.Close()
		return nil, net.ErrClosed
	}
	d.conns = append(d.conns, conn)
	return conn, nil
}

func (d *dialed) close() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.closed = true
	for _, c := range d.conns {
		_ = c.Close()
	}
	d.conns = nil
}

// flowHeap is a min-heap of flows by time: its root is the oldest kept.
type flowHeap []flow

func (h flowHeap) Len() int           { return len(h) }
func (h flowHeap) Less(i, j int) bool { return h[i].time.Before(h[j].time) }
func (h flowHeap) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }
func (h *flowHeap) Push(x any)        { *h = append(*h, x.(flow)) }
func (h *flowHeap) Pop() any {
	old := *h
	f := old[len(old)-1]
	*h = old[:len(old)-1]
	return f
}

// grpcStream posts one gRPC request and hands each answer message to
// onMessage, until it returns false (stopped: the call is closed there and
// stopped is true), the answer ends, or something fails. A message over
// maxBytes is not read; a compressed one, which is not asked for, is an
// error; a status other than OK, in the headers or the trailers, is an error.
func grpcStream(ctx context.Context, transport *http2.Transport, url string, request []byte, maxBytes uint32, onMessage func([]byte) bool) (stopped bool, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(grpcFrame(request)))
	if err != nil {
		return false, err
	}
	req.Header.Set("Content-Type", "application/grpc")
	req.Header.Set("TE", "trailers")
	resp, err := transport.RoundTrip(req)
	if err != nil {
		return false, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return false, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	if status := resp.Header.Get("Grpc-Status"); status != "" && status != "0" {
		return false, fmt.Errorf("gRPC status %s: %s", status, resp.Header.Get("Grpc-Message"))
	}
	reader := bufio.NewReader(resp.Body)
	header := make([]byte, 5)
	for {
		if _, err := io.ReadFull(reader, header); err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return false, err
		}
		if header[0] != 0 {
			return false, errors.New("a compressed message, which was not asked for")
		}
		n := binary.BigEndian.Uint32(header[1:])
		if n > maxBytes {
			return false, fmt.Errorf("a message of %d bytes, over %d", n, maxBytes)
		}
		msg := make([]byte, n)
		if _, err := io.ReadFull(reader, msg); err != nil {
			return false, err
		}
		if !onMessage(msg) {
			return true, nil
		}
	}
	if status := resp.Trailer.Get("Grpc-Status"); status != "" && status != "0" {
		return false, fmt.Errorf("gRPC status %s: %s", status, resp.Trailer.Get("Grpc-Message"))
	}
	return false, nil
}

func grpcFrame(msg []byte) []byte {
	out := make([]byte, 5, 5+len(msg))
	binary.BigEndian.PutUint32(out[1:], uint32(len(msg)))
	return append(out, msg...)
}

// flowsRequest is a GetFlowsRequest: number (1), and one whitelist
// FlowFilter (6) per namespace and side, source_pod (2) or destination_pod (4)
// set to "<namespace>/", a prefix. It names no since (7): Relay then answers
// each node's most recent `number` flows (observer.proto, `number`).
func flowsRequest(number uint64, namespaces []string) []byte {
	var b []byte
	b = protowire.AppendTag(b, 1, protowire.VarintType)
	b = protowire.AppendVarint(b, number)
	for _, ns := range namespaces {
		for _, field := range []protowire.Number{2, 4} {
			var filter []byte
			filter = protowire.AppendTag(filter, field, protowire.BytesType)
			filter = protowire.AppendString(filter, ns+"/")
			b = protowire.AppendTag(b, 6, protowire.BytesType)
			b = protowire.AppendBytes(b, filter)
		}
	}
	return b
}

// Relay's NodeStatusEvent.state_change (relay.proto, NodeState) for a node it
// could not read: it could not reach it, or its answer failed.
const (
	nodeUnavailable = 2
	nodeError       = 4
)

// decodeResponse reads a GetFlowsResponse: a flow (field 1), or a node status
// (2) naming the nodes Relay could not read; isFlow is false for anything but
// a flow, lost events included. A node that is connected, or gone from the
// cluster, is not said: Relay reads every node it still has.
func decodeResponse(b []byte) (f flow, isFlow bool, unavailable []string) {
	each(b, func(num protowire.Number, typ protowire.Type, v []byte, n uint64) {
		switch {
		case num == 1 && typ == protowire.BytesType:
			f, isFlow = decodeFlow(v), true
		case num == 2 && typ == protowire.BytesType:
			var state uint64
			var names []string
			each(v, func(num protowire.Number, typ protowire.Type, s []byte, n uint64) {
				switch {
				case num == 1 && typ == protowire.VarintType:
					state = n
				case num == 2 && typ == protowire.BytesType && len(s) > 0:
					names = append(names, string(s))
				}
			})
			if state == nodeUnavailable || state == nodeError {
				unavailable = append(unavailable, names...)
			}
		}
	})
	return f, isFlow, unavailable
}

// decodeFlow reads the fields of a Flow this page shows.
func decodeFlow(b []byte) flow {
	var f flow
	each(b, func(num protowire.Number, typ protowire.Type, v []byte, n uint64) {
		switch {
		case num == 1 && typ == protowire.BytesType: // time
			var sec, nsec uint64
			each(v, func(num protowire.Number, _ protowire.Type, _ []byte, n uint64) {
				if num == 1 {
					sec = n
				} else if num == 2 {
					nsec = n
				}
			})
			f.time = time.Unix(int64(sec), int64(nsec))
		case num == 11 && typ == protowire.BytesType: // node_name
			f.node = string(v)
		case num == 2 && typ == protowire.VarintType: // verdict
			f.verdict = int(n)
		case num == 25 && typ == protowire.VarintType: // drop_reason_desc
			f.reason = int(n)
		case num == 5 && typ == protowire.BytesType: // IP
			each(v, func(num protowire.Number, _ protowire.Type, s []byte, _ uint64) {
				if num == 1 {
					f.srcIP = string(s)
				} else if num == 2 {
					f.dstIP = string(s)
				}
			})
		case num == 6 && typ == protowire.BytesType: // l4
			each(v, func(num protowire.Number, typ protowire.Type, l []byte, _ uint64) {
				if typ != protowire.BytesType {
					return
				}
				switch num {
				case 1:
					f.protocol = "TCP"
				case 2:
					f.protocol = "UDP"
				case 3, 4:
					f.protocol = "ICMP"
				case 5:
					f.protocol = "SCTP"
				default:
					return
				}
				each(l, func(num protowire.Number, _ protowire.Type, _ []byte, n uint64) {
					if num == 2 && f.protocol != "ICMP" {
						f.port = uint32(n)
					}
				})
			})
		case (num == 8 || num == 9) && typ == protowire.BytesType: // source, destination
			var ns, pod string
			var id uint32
			each(v, func(num protowire.Number, _ protowire.Type, s []byte, n uint64) {
				switch num {
				case 2:
					id = uint32(n)
				case 3:
					ns = string(s)
				case 5:
					pod = string(s)
				}
			})
			if num == 8 {
				f.srcNS, f.srcPod, f.srcIdentity = ns, pod, id
			} else {
				f.dstNS, f.dstPod, f.dstIdentity = ns, pod, id
			}
		case num == 26 && typ == protowire.BytesType: // is_reply
			each(v, func(num protowire.Number, _ protowire.Type, _ []byte, n uint64) {
				if num == 1 {
					f.reply = n != 0
				}
			})
		case (num == 21004 || num == 21005) && typ == protowire.BytesType: // egress/ingress_denied_by
			var name, ns string
			each(v, func(num protowire.Number, _ protowire.Type, s []byte, _ uint64) {
				if num == 1 {
					name = string(s)
				} else if num == 2 {
					ns = string(s)
				}
			})
			if ns != "" {
				name = ns + "/" + name
			}
			if name != "" && len(f.deniedBy) < labelsPerEdge {
				f.deniedBy = append(f.deniedBy, name)
			}
		}
	})
	return f
}

// each walks a message's fields: v is a length-delimited field's bytes, n a
// varint's value. A malformed message stops the walk where it breaks.
func each(b []byte, f func(num protowire.Number, typ protowire.Type, v []byte, n uint64)) {
	for len(b) > 0 {
		num, typ, l := protowire.ConsumeTag(b)
		if l < 0 {
			return
		}
		b = b[l:]
		switch typ {
		case protowire.VarintType:
			n, l := protowire.ConsumeVarint(b)
			if l < 0 {
				return
			}
			f(num, typ, nil, n)
			b = b[l:]
		case protowire.BytesType:
			v, l := protowire.ConsumeBytes(b)
			if l < 0 {
				return
			}
			f(num, typ, v, 0)
			b = b[l:]
		default:
			l := protowire.ConsumeFieldValue(num, typ, b)
			if l < 0 {
				return
			}
			b = b[l:]
		}
	}
}
