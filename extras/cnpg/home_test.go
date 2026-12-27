package cnpg

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/thonicdev/kubetower/extension"
)

const homePath = "/x/prod/cnpg/home"

// A cluster of any size costs the home one request, for at most
// MaxHomeClusters: no Backup, ScheduledBackup nor Pooler.
func TestTheHomeCostsOneRequestOnALargeCluster(t *testing.T) {
	h := bigHost()
	for i := range 400 {
		h.add("clusters", pgCluster("more", fmt.Sprintf("pg-%03d", i), 3, nil, nil))
	}
	h.listed = nil
	got := decode[Home](t, serve(t, h, homePath))
	if len(h.listed) != 1 {
		t.Fatalf("%d lists, want 1: %+v", len(h.listed), h.listed)
	}
	if q := h.listed[0]; q.GVR.Resource != "clusters" || q.Limit != MaxHomeClusters || !q.Once {
		t.Errorf("read %+v", q)
	}
	if got.Clusters != MaxHomeClusters || got.Complete {
		t.Errorf("got %+v, want a floor of %d", got, MaxHomeClusters)
	}
}

func TestTheHomeSaysOfBackupsOnlyWhatTheClusterSays(t *testing.T) {
	old := map[string]any{"lastSuccessfulBackup": rfc(testNow.Add(-30 * 24 * time.Hour))}
	plugin := map[string]any{"plugins": []any{map[string]any{"name": "barman-cloud.cloudnative-pg.io", "isWALArchiver": true}}}
	failed := map[string]any{"conditions": []any{map[string]any{"type": "LastBackupSucceeded", "status": "False", "message": "no space"}}}
	for name, c := range map[string]struct {
		spec, status map[string]any
		late, failed int
	}{
		"late by its status":             {barman(), old, 1, 0},
		"an old time beside a plugin":    {plugin, old, 0, 0},
		"no backup the Cluster tells of": {barman(), nil, 0, 0},
		"failed by its condition":        {barman(), failed, 0, 1},
	} {
		h := newHost()
		h.add("clusters", pgCluster("shop", "orders", 3, c.spec, c.status))
		got := decode[Home](t, serve(t, h, homePath))
		if got.BackupLate != c.late || got.BackupFailed != c.failed || got.Clusters != 1 {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

func TestTheHomeRefusedIsNotAnEmptyOne(t *testing.T) {
	h := newHost()
	h.listErr["clusters"] = extension.ErrDenied
	if rec := serve(t, h, homePath); rec.Code != http.StatusForbidden {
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
	h := newHost()
	if got := decode[Home](t, serve(t, withinHost{h}, homePath)); got.Namespace != "shop" {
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
	h := newHost()
	got := decode[Home](t, serve(t, uncountedHost{h}, homePath))
	if !got.Uncounted || got.Complete || got.Note == "" {
		t.Errorf("got %+v, want it said uncounted", got)
	}
}
