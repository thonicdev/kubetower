package events

import (
	"net/http"
	"testing"
	"time"

	"github.com/thonicdev/kubetower/extension"
)

func warnedHost(t *testing.T) *fakeHost {
	h := newHost(t)
	h.add("events",
		oldEvent("shop", "Pod", "web-1", "BackOff", "Back-off restarting", "Warning", 7, testNow.Add(-20*time.Minute), testNow.Add(-time.Minute)),
		newEvent("pay", "Pod", "job-1", "FailedScheduling", "0/3 nodes", "Warning", testNow.Add(-5*time.Minute), 2),
		oldEvent("shop", "Pod", "web-1", "Pulled", "Pulled", "Normal", 4, testNow.Add(-2*time.Minute), testNow.Add(-time.Minute)),
		oldEvent("shop", "Pod", "old-1", "BackOff", "Back-off restarting", "Warning", 9, testNow.Add(-5*time.Hour), testNow.Add(-3*time.Hour)))
	return h
}

func TestTheHomesWarningsAreCountedAsThePageCountsThem(t *testing.T) {
	h := warnedHost(t)
	got := decode[Home](t, serve(t, newExt(), h, "/home", ""))
	page := decode[Response](t, serve(t, newExt(), h, "/", ""))
	if got.Warnings == 0 || got.Warnings != page.Tiles.Warnings.Count || !got.Complete || got.Window != DefaultWindow {
		t.Errorf("counted %+v, the page %d", got, page.Tiles.Warnings.Count)
	}
}

// A cluster of any size costs the home one request for at most MaxHomeEvents.
func TestTheHomeCostsOneRequestOnALargeCluster(t *testing.T) {
	h := newHost(t)
	for i := range 20000 {
		h.add("events", loadEvent(i))
	}
	got := decode[Home](t, serve(t, newExt(), h, "/home", ""))
	if len(h.queries) != 1 {
		t.Fatalf("%d lists, want 1", len(h.queries))
	}
	if q := h.queries[0]; q.GVR != eventsGVR || q.FieldSelector != "type=Warning" || q.Limit != MaxHomeEvents || !q.Once {
		t.Errorf("read %+v", q)
	}
	if got.Complete || got.Warnings < MaxHomeEvents/2 {
		t.Errorf("got %+v, want a floor", got)
	}
}

func TestTheHomesWarningsSayAFloorWhereNamespacesAreLeftOut(t *testing.T) {
	h := warnedHost(t)
	h.allowed = []string{"pay"}
	got := decode[Home](t, serve(t, newExt(), h, "/home", ""))
	if got.Complete || got.Note == "" || got.Warnings == 0 {
		t.Errorf("got %+v, want a partial count with its note", got)
	}
}

func TestTheHomesWarningsRefusedOrUnreadAreNeverZero(t *testing.T) {
	h := warnedHost(t)
	h.denied["events"] = true
	if rec := serve(t, newExt(), h, "/home", ""); rec.Code != http.StatusForbidden {
		t.Errorf("refused: %d %s", rec.Code, rec.Body)
	}
	h = warnedHost(t)
	h.unreviewable["events"] = true
	if rec := serve(t, newExt(), h, "/home", ""); rec.Code != http.StatusServiceUnavailable {
		t.Errorf("unreviewable: %d %s", rec.Code, rec.Body)
	}
}

// Two people on one console: neither is served, nor counted, what the other
// may read.
func TestTheHomeCountsForEachPersonWhatTheyMayRead(t *testing.T) {
	h, e := warnedHost(t), newExt()
	h.allowedTo = map[string]map[string][]string{"alice": {"events": {"shop"}}, "bob": {"events": {"pay"}}}
	for _, who := range []string{"alice", "bob", "alice", "bob"} {
		got := decode[Home](t, serve(t, e, h, "/home", who))
		if want := map[string]int{"alice": 7, "bob": 2}[who]; got.Warnings != want || got.Complete {
			t.Errorf("%s: %+v, want a floor of %d", who, got, want)
		}
	}
}

// withinHost answers every list read once as one of the only namespace the
// person may list.
type withinHost struct{ extension.Host }

func (w withinHost) List(r *http.Request, cluster string, q extension.ListQuery) (extension.Page, error) {
	page, err := w.Host.List(r, cluster, q)
	if q.Once {
		page.Within = "shop"
	}
	return page, err
}

func TestTheHomeNamesTheOnlyNamespaceItCounts(t *testing.T) {
	if got := decode[Home](t, serve(t, newExt(), withinHost{warnedHost(t)}, "/home", "")); got.Namespace != "shop" {
		t.Errorf("got %+v, want it to name shop", got)
	}
}

// uncountedHost answers every list read once as one whose rows may not be counted.
type uncountedHost struct{ extension.Host }

func (u uncountedHost) List(r *http.Request, cluster string, q extension.ListQuery) (extension.Page, error) {
	if q.Once {
		return extension.Page{Uncounted: true, Note: "Not counted."}, nil
	}
	return u.Host.List(r, cluster, q)
}

func TestTheHomeSaysWhatMayNotBeCounted(t *testing.T) {
	h := warnedHost(t)
	got := decode[Home](t, serve(t, newExt(), uncountedHost{h}, "/home", ""))
	if !got.Uncounted || got.Complete || got.Note == "" {
		t.Errorf("got %+v, want it said uncounted", got)
	}
}
