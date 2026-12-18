package web

import (
	"context"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/thonicdev/kubetower/internal/api"
	"github.com/thonicdev/kubetower/internal/health"
)

func disconnectedEntry(t *testing.T, entry api.Cluster) {
	t.Helper()
	if entry.State != api.StateUnreachable || entry.Reason == nil || entry.Reason.Code != api.CodeClusterDisconnected {
		t.Fatalf("the entry is %q %+v; want unreachable, cluster_disconnected", entry.State, entry.Reason)
	}
	if entry.Remedy != nil || entry.CheckedAt != nil {
		t.Errorf("a disconnected entry carries the last probe's remedy %+v or time %v", entry.Remedy, entry.CheckedAt)
	}
	if entry.Reason.Retryable == nil || *entry.Reason.Retryable {
		t.Errorf("a disconnected entry is retryable: asking again sends nothing")
	}
}

// Disconnect draws the cluster disconnected everywhere the list is read, asks
// it nothing (not even Refresh), and every read of it says disconnected
// rather than down. Connect asks it again, now.
func TestDisconnectThenConnectFromTheRail(t *testing.T) {
	server := navFixture(t, "prod")
	probe := &recordingProbe{
		probeFixture: probeFixture{rows: []health.Cluster{
			{Name: "prod", State: health.StateTimeout, Detail: timedOut, CheckedAt: time.Now()},
		}},
		answer: health.Cluster{State: health.StateOK, CheckedAt: time.Now()},
	}
	server.health = probe
	clusters := apiClusters{server}
	ctx := context.Background()

	entry, fail := clusters.Connection(ctx, "prod", api.ActDisconnect)
	if fail != nil {
		t.Fatalf("disconnect failed: %+v", fail.Reason)
	}
	disconnectedEntry(t, entry)

	listed, fail := clusters.List(ctx)
	if fail != nil || len(listed) != 1 {
		t.Fatalf("list: %v %+v", listed, fail)
	}
	disconnectedEntry(t, listed[0])

	refreshed, fail := clusters.Probe(ctx, "prod")
	if fail != nil {
		t.Fatalf("refresh failed: %+v", fail.Reason)
	}
	disconnectedEntry(t, refreshed)
	if len(probe.asked) != 0 {
		t.Fatalf("a disconnected cluster was probed: %v", probe.asked)
	}

	// A read of it: refused before it leaves, and said so.
	if _, fail := (apiReads{server}).Namespaces(ctx, "prod"); fail == nil ||
		fail.Reason.Code != api.CodeClusterDisconnected {
		t.Fatalf("the namespaces of a disconnected cluster answered %+v; want cluster_disconnected", fail)
	}
	if _, fail := (apiReads{server}).ListResources(ctx, api.ListQuery{Cluster: "prod", Kind: "pods"}); fail == nil ||
		fail.Reason.Code != api.CodeClusterDisconnected {
		t.Fatalf("a list on a disconnected cluster answered %+v; want cluster_disconnected", fail)
	}

	entry, fail = clusters.Connection(ctx, "prod", api.ActConnect)
	if fail != nil {
		t.Fatalf("connect failed: %+v", fail.Reason)
	}
	if len(probe.asked) != 1 || probe.asked[0] != "prod" || !probe.forced[0] {
		t.Fatalf("connect asked %v forced %v; want prod, forced", probe.asked, probe.forced)
	}
	if entry.State != api.StateOK {
		t.Fatalf("after connect the entry is %q %+v; want the probe's ok", entry.State, entry.Reason)
	}
	if server.clusters.Disconnected("prod") {
		t.Fatal("still disconnected after connect")
	}
}

// Reconnect goes through a disconnect: what was held is dropped, and the
// cluster is asked again.
func TestReconnectDisconnectsThenAsksAgain(t *testing.T) {
	server := navFixture(t, "prod")
	probe := &recordingProbe{answer: health.Cluster{State: health.StateOK, CheckedAt: time.Now()}}
	server.health = probe
	gone := server.clusters.Gone("prod")

	entry, fail := (apiClusters{server}).Connection(context.Background(), "prod", api.ActReconnect)
	if fail != nil {
		t.Fatalf("reconnect failed: %+v", fail.Reason)
	}
	select {
	case <-gone:
	default:
		t.Fatal("reconnect did not end what was open on the cluster")
	}
	if entry.State != api.StateOK || len(probe.asked) != 1 {
		t.Fatalf("reconnect: %q, asked %v", entry.State, probe.asked)
	}
}

// Under the server profile nothing is disconnected: it would be everybody's.
func TestTheServerProfileDisconnectsNothing(t *testing.T) {
	server := navFixture(t, "prod")
	server.inCluster = true
	for _, act := range []api.ConnectionAct{api.ActDisconnect, api.ActConnect, api.ActReconnect} {
		if _, fail := (apiClusters{server}).Connection(context.Background(), "prod", act); fail == nil {
			t.Errorf("%s answered under the server profile", act)
		}
	}
	if server.clusters.Disconnected("prod") {
		t.Fatal("disconnected under the server profile")
	}
}

// Disconnect drops what the server held for the cluster.
func TestDisconnectForgetsWhatTheServerHeld(t *testing.T) {
	server := navFixture(t, "prod")
	server.namespaces.held["prod"] = namespaceHold{}
	server.menuAccess.slots = map[string]*accessSlot{"prod": {}}
	if err := server.clusters.Disconnect("prod"); err != nil {
		t.Fatal(err)
	}
	if _, ok := server.namespaces.held["prod"]; ok {
		t.Error("the namespace list was kept")
	}
	if _, ok := server.menuAccess.slots["prod"]; ok {
		t.Error("the menu verdicts were kept")
	}
}

// A Remove from another tab that lands while a Reconnect runs, between its
// Disconnect and its Connect, keeps its mark: no connect clears a mark. The
// Remove runs on its own goroutine, released by the Reconnect's Disconnect and
// awaited before its Connect.
func TestARemoveDuringAReconnectKeepsItsMark(t *testing.T) {
	for _, act := range []api.ConnectionAct{api.ActReconnect, api.ActConnect} {
		t.Run(string(act), func(t *testing.T) {
			server := navFixture(t, "prod")
			server.health = &recordingProbe{answer: health.Cluster{State: health.StateOK, CheckedAt: time.Now()}}
			prefs := apiPrefs{server}

			var once sync.Once
			removed := make(chan error, 1)
			during := func() {
				once.Do(func() {
					go func() { removed <- prefs.SetRailHidden("prod", true, true) }()
					if err := <-removed; err != nil {
						t.Error(err)
					}
				})
			}
			// Called by Disconnect for a Reconnect and by Connect for a
			// Connect, before the check that finds the mark.
			server.clusters.OnDisconnect(func(string) { during() })

			if _, fail := (apiClusters{server}).Connection(context.Background(), "prod", act); fail != nil {
				t.Fatalf("%s failed: %+v", act, fail.Reason)
			}
			if got := server.bars.Removed(server.clusters.Contexts()); !slices.Equal(got, []string{"prod"}) {
				t.Fatalf("removed %v after a Remove during the %s, want [prod]", got, act)
			}
			if !server.bars.Arrangement(server.clusters.Contexts()).IsHidden("prod") {
				t.Fatal("the removed cluster is on the rail")
			}
		})
	}
}

// A Remove from another tab that lands while a Reconnect or a Connect runs
// leaves the cluster disconnected: the act does not connect again a cluster
// that is now hidden and marked removed. The Remove is its mark, written where
// TestARemoveDuringAReconnectKeepsItsMark writes it; its own Disconnect would
// find the cluster already disconnected.
func TestARemoveDuringAReconnectLeavesItDisconnected(t *testing.T) {
	for _, act := range []api.ConnectionAct{api.ActReconnect, api.ActConnect} {
		t.Run(string(act), func(t *testing.T) {
			server := navFixture(t, "prod")
			server.health = &recordingProbe{answer: health.Cluster{State: health.StateOK, CheckedAt: time.Now()}}
			prefs := apiPrefs{server}
			if act == api.ActConnect {
				if _, fail := (apiClusters{server}).Connection(context.Background(), "prod", api.ActDisconnect); fail != nil {
					t.Fatalf("disconnect failed: %+v", fail.Reason)
				}
			}

			var once sync.Once
			var disconnects atomic.Int32
			server.clusters.OnDisconnect(func(string) {
				disconnects.Add(1)
				once.Do(func() {
					removed := make(chan error, 1)
					go func() { removed <- prefs.SetRailHidden("prod", true, true) }()
					if err := <-removed; err != nil {
						t.Error(err)
					}
				})
			})

			entry, fail := (apiClusters{server}).Connection(context.Background(), "prod", act)
			if fail != nil {
				t.Fatalf("%s failed: %+v", act, fail.Reason)
			}
			if !server.clusters.Disconnected("prod") {
				t.Fatalf("a cluster removed during the %s is connected", act)
			}
			disconnectedEntry(t, entry)
			// In a Reconnect the Remove lands at its Disconnect, so its mark is
			// there before the Connect is due, and stops it: nothing is
			// connected only to be disconnected again. In a Connect it lands
			// during the Connect, and the check after it disconnects.
			if got := disconnects.Load(); act == api.ActReconnect && got != 1 {
				t.Errorf("%d disconnects during the reconnect, want 1: the cluster was connected after the Remove", got)
			}
		})
	}
}

// A Remove from another tab writes its mark, then sends its own Disconnect.
// A Reconnect that begins between the two, its Disconnect overtaken by the
// Remove's, does not undo the Remove: the cluster ends disconnected and still
// marked removed, so the next start leaves it disconnected too. A Connect of a
// removed cluster, whatever the age of the mark, leaves it so as well.
func TestAReconnectAfterARemovesMarkKeepsItRemoved(t *testing.T) {
	for _, act := range []api.ConnectionAct{api.ActReconnect, api.ActConnect} {
		t.Run(string(act), func(t *testing.T) {
			server := navFixture(t, "prod")
			server.health = &recordingProbe{answer: health.Cluster{State: health.StateOK, CheckedAt: time.Now()}}
			// The Remove's mark, written before the act begins.
			if err := (apiPrefs{server}).SetRailHidden("prod", true, true); err != nil {
				t.Fatal(err)
			}
			// The Remove's own Disconnect, sent once the act has begun to
			// drop the cluster: started from the act's first forget, and not
			// awaited there, since a disconnect waits for the one under way.
			// A Connect of a removed cluster drops nothing, so for it the
			// Remove's Disconnect is sent once the act has returned.
			var once sync.Once
			removeDone := make(chan *api.Failure, 1)
			sendRemovesDisconnect := func() {
				once.Do(func() {
					go func() {
						_, fail := (apiClusters{server}).Connection(context.Background(), "prod", api.ActDisconnect)
						removeDone <- fail
					}()
				})
			}
			server.clusters.OnDisconnect(func(string) { sendRemovesDisconnect() })
			if _, fail := (apiClusters{server}).Connection(context.Background(), "prod", act); fail != nil {
				t.Fatalf("%s failed: %+v", act, fail.Reason)
			}
			sendRemovesDisconnect()
			select {
			case fail := <-removeDone:
				if fail != nil {
					t.Fatalf("the Remove's disconnect failed: %+v", fail.Reason)
				}
			case <-time.After(10 * time.Second):
				t.Fatal("the Remove's disconnect did not return")
			}
			if !server.clusters.Disconnected("prod") {
				t.Fatalf("the removed cluster is connected after a %s", act)
			}
			if got := server.bars.Removed(server.clusters.Contexts()); !slices.Equal(got, []string{"prod"}) {
				t.Fatalf("removed %v after a %s, want [prod]", got, act)
			}
			entry, fail := (apiClusters{server}).entry(context.Background(), "prod")
			if fail != nil {
				t.Fatal(fail.Reason)
			}
			disconnectedEntry(t, entry)
		})
	}
}

// Revealed, the cluster is no longer removed: Connect connects it again.
func TestARevealedClusterConnectsAgain(t *testing.T) {
	server := navFixture(t, "prod")
	server.health = &recordingProbe{answer: health.Cluster{State: health.StateOK, CheckedAt: time.Now()}}
	prefs := apiPrefs{server}
	if err := prefs.SetRailHidden("prod", true, true); err != nil {
		t.Fatal(err)
	}
	if _, fail := (apiClusters{server}).Connection(context.Background(), "prod", api.ActDisconnect); fail != nil {
		t.Fatalf("disconnect failed: %+v", fail.Reason)
	}
	if err := prefs.SetRailHidden("prod", false, false); err != nil {
		t.Fatal(err)
	}
	if _, fail := (apiClusters{server}).Connection(context.Background(), "prod", api.ActConnect); fail != nil {
		t.Fatalf("connect failed: %+v", fail.Reason)
	}
	if server.clusters.Disconnected("prod") {
		t.Fatal("a revealed cluster stayed disconnected after Connect")
	}
}

// A Reveal from another tab that lands while a Connect disconnects a cluster
// a Remove overtook - after the check that found the mark - is not undone by
// that Disconnect: the cluster, back on the rail, ends connected. The Remove
// lands during the Connect, the Reveal during the Disconnect that follows.
func TestARevealDuringTheLateDisconnectConnectsAgain(t *testing.T) {
	server := navFixture(t, "prod")
	server.health = &recordingProbe{answer: health.Cluster{State: health.StateOK, CheckedAt: time.Now()}}
	prefs := apiPrefs{server}
	if _, fail := (apiClusters{server}).Connection(context.Background(), "prod", api.ActDisconnect); fail != nil {
		t.Fatalf("disconnect failed: %+v", fail.Reason)
	}
	var calls atomic.Int32
	server.clusters.OnDisconnect(func(string) {
		hide := calls.Add(1) == 1
		done := make(chan error, 1)
		go func() { done <- prefs.SetRailHidden("prod", hide, hide) }()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	if _, fail := (apiClusters{server}).Connection(context.Background(), "prod", api.ActConnect); fail != nil {
		t.Fatalf("connect failed: %+v", fail.Reason)
	}
	if calls.Load() < 2 {
		t.Fatalf("%d disconnects, want the Connect's and the late one", calls.Load())
	}
	if server.clusters.Disconnected("prod") {
		t.Error("a cluster revealed during the late Disconnect was left disconnected")
	}
	if got := server.bars.Removed(server.clusters.Contexts()); len(got) != 0 {
		t.Errorf("removed %v, want none after the Reveal", got)
	}
}
