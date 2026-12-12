package resources

// The IP column of the Pods list: the address a pod answers on, both families
// on a dual-stack cluster, a reason where there is none yet, and a badge where
// the address is not the pod's own.

import (
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/runtime"
)

func withIPs(p *corev1.Pod, ips ...string) *corev1.Pod {
	for _, ip := range ips {
		p.Status.PodIPs = append(p.Status.PodIPs, corev1.PodIP{IP: ip})
	}
	if len(ips) > 0 {
		p.Status.PodIP = ips[0]
	}
	return p
}

func ipPods() []*corev1.Pod {
	running := func(name string) *corev1.Pod {
		return pod(name, corev1.PodRunning, container("app", waiting(""), true))
	}

	single := withIPs(running("single"), "10.244.1.7")
	dual := withIPs(running("dual"), "10.244.1.8", "fd00:10:244:1::8")

	// Only podIP: what an API server that predates podIPs writes.
	legacy := running("legacy")
	legacy.Status.PodIP = "10.244.1.9"

	unscheduled := pod("unscheduled", corev1.PodPending, container("app", waiting("ContainerCreating"), false))
	unscheduled.Spec.NodeName = ""

	scheduled := pod("scheduled", corev1.PodPending, container("app", waiting("ContainerCreating"), false))

	finished := pod("finished", corev1.PodSucceeded, container("app", waiting(""), false))

	// The kubelet may leave the addresses on a pod that has terminated.
	stale := withIPs(pod("stale", corev1.PodFailed, container("app", waiting(""), false)), "10.244.1.7")

	host := withIPs(running("host"), "192.168.1.27")
	host.Spec.HostNetwork = true

	return []*corev1.Pod{single, dual, legacy, unscheduled, scheduled, finished, stale, host}
}

func ipTable(t *testing.T, query string) Table {
	t.Helper()
	objects := make([]runtime.Object, 0, 8)
	for _, p := range ipPods() {
		objects = append(objects, p)
	}
	table, err := listing(client(objects...), "pods", "", query)
	if err != nil {
		t.Fatalf("listing pods: %v", err)
	}
	return table
}

func TestThePodsListShowsEachPodsIP(t *testing.T) {
	table := ipTable(t, "")

	for _, c := range []struct {
		row, text, copy, badge, hint string
	}{
		{row: "single", text: "10.244.1.7", copy: "10.244.1.7"},
		// Both families, in the kubelet's order, and both on the clipboard.
		{row: "dual", text: "10.244.1.8, fd00:10:244:1::8", copy: "10.244.1.8, fd00:10:244:1::8"},
		{row: "legacy", text: "10.244.1.9", copy: "10.244.1.9"},
		// No address yet: the em dash, nothing to copy, and why on the hover.
		{row: "unscheduled", text: Missing, hint: "Not scheduled yet"},
		{row: "scheduled", text: Missing, hint: "No IP assigned yet"},
		{row: "finished", text: Missing, hint: "Finished: its IP was released"},
		// Addresses left on a finished pod are released, not its own: no
		// copy, and the pod holding that IP now is the only one found by it.
		{row: "stale", text: Missing, hint: "Finished: its IP was released"},
		// The node's address: shown like any other, and marked so it is not
		// read as the pod's own.
		{row: "host", text: "192.168.1.27", copy: "192.168.1.27", badge: "host", hint: "hostNetwork: the node's IP"},
	} {
		t.Run(c.row, func(t *testing.T) {
			cell := cellOf(t, table, c.row, "IP")
			if cell.Text != c.text {
				t.Errorf("IP = %q, want %q", cell.Text, c.text)
			}
			if cell.Copy != c.copy {
				t.Errorf("Copy = %q, want %q", cell.Copy, c.copy)
			}
			if cell.Badge != c.badge {
				t.Errorf("Badge = %q, want %q", cell.Badge, c.badge)
			}
			if cell.Hint != c.hint {
				t.Errorf("Hint = %q, want %q", cell.Hint, c.hint)
			}
		})
	}
}

// Offered in Columns and hidden by default (the operator's decision on #490),
// beside Node when shown; and only IP and Controlled by are hidden.
func TestThePodsIPColumnIsOfferedHiddenByDefaultBeforeNode(t *testing.T) {
	var titles, hidden []string
	for _, c := range ColumnsOf("pods") {
		if c.Secondary {
			hidden = append(hidden, c.Title)
		}
		titles = append(titles, c.Title)
	}
	if strings.Join(hidden, ",") != "Controlled by,IP" {
		t.Errorf("hidden by default: %v, want [Controlled by IP]", hidden)
	}
	joined := strings.Join(titles, ",")
	if !strings.Contains(joined, "Controlled by,IP,Node,") {
		t.Errorf("columns = %s, want IP between Controlled by and Node", joined)
	}
}

// The box finds a pod by its address, as it finds a Service by its Cluster IP.
// Exactness (10.244.1.7 against 10.244.1.70) is not decided here.
func TestTheBoxFindsAPodByItsIP(t *testing.T) {
	for _, c := range []struct {
		query string
		want  []string
	}{
		{query: "10.244.1.7", want: []string{"single"}},
		{query: "fd00:10:244:1::8", want: []string{"dual"}},
		{query: "10.244.1.9", want: []string{"legacy"}},
		{query: "192.168.1.27", want: []string{"host"}},
	} {
		t.Run(c.query, func(t *testing.T) {
			got := names(ipTable(t, c.query))
			if strings.Join(got, ",") != strings.Join(c.want, ",") {
				t.Errorf("rows for %q = %v, want %v", c.query, got, c.want)
			}
		})
	}
}

// A finished pod, Succeeded as well as Failed, has no address for the search;
// a pod in any other phase keeps every address it lists.
func TestAFinishedPodHasNoAddressToSearch(t *testing.T) {
	for _, c := range []struct {
		phase corev1.PodPhase
		want  string
	}{
		{phase: corev1.PodSucceeded, want: ""},
		{phase: corev1.PodFailed, want: ""},
		{phase: corev1.PodRunning, want: "10.244.1.7,fd00::7,10.244.1.7"},
		{phase: corev1.PodPending, want: "10.244.1.7,fd00::7,10.244.1.7"},
		{phase: corev1.PodUnknown, want: "10.244.1.7,fd00::7,10.244.1.7"},
	} {
		t.Run(string(c.phase), func(t *testing.T) {
			pod := &corev1.Pod{Status: corev1.PodStatus{
				Phase:  c.phase,
				PodIP:  "10.244.1.7",
				PodIPs: []corev1.PodIP{{IP: "10.244.1.7"}, {IP: "fd00::7"}},
			}}
			if got := strings.Join(podAddresses(pod), ","); got != c.want {
				t.Errorf("addresses = %q, want %q", got, c.want)
			}
		})
	}
}
