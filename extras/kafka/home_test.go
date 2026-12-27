package kafka

import (
	"net/http"
	"testing"

	"github.com/thonicdev/kubetower/extension"
)

func TestTheHomeCountsTheClustersInOneRequest(t *testing.T) {
	is := func(types ...string) map[string]any {
		out := []any{}
		for _, typ := range types {
			out = append(out, map[string]any{"type": typ, "status": "True", "message": "said"})
		}
		return map[string]any{"conditions": out}
	}
	h := strimzi(1, []string{""})
	h.objects["kafkas"] = nil
	for range 300 {
		h.objects["kafkas"] = append(h.objects["kafkas"], kafkaDoc("a", "ready", nil, is("Ready")))
	}
	h.objects["kafkas"] = append(h.objects["kafkas"],
		kafkaDoc("b", "down", nil, is("NotReady")), kafkaDoc("b", "warned", nil, is("Ready", "Warning")),
		kafkaDoc("b", "held", nil, is("Ready", "ReconciliationPaused")), kafkaDoc("b", "new", nil, nil))
	got := decode[Home](t, serve(h, http.MethodGet, "/home", ""))
	if want := (Home{NotReady: 1, Unknown: 1, Paused: 1, Ready: 301, Warned: 1, Complete: true}); got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
	if len(h.listed) != 1 {
		t.Fatalf("%d lists, want 1: %+v", len(h.listed), h.listed)
	}
	if q := h.listed[0]; q.GVR.Resource != "kafkas" || q.Limit != maxClusters || !q.Once {
		t.Errorf("read %+v", q)
	}
}

func TestTheHomeRefusedIsNotAnEmptyOne(t *testing.T) {
	h := strimzi(1, []string{""})
	h.listErr["kafkas"] = extension.ErrDenied
	if rec := serve(h, http.MethodGet, "/home", ""); rec.Code != http.StatusForbidden {
		t.Errorf("%d %s", rec.Code, rec.Body)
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
	h := strimzi(1, []string{""})
	if got := decode[Home](t, serve(withinHost{h}, http.MethodGet, "/home", "")); got.Namespace != "shop" {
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
	h := strimzi(1, []string{""})
	got := decode[Home](t, serve(uncountedHost{h}, http.MethodGet, "/home", ""))
	if !got.Uncounted || got.Complete || got.Note == "" {
		t.Errorf("got %+v, want it said uncounted", got)
	}
}
