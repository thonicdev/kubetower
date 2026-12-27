package cnpg

import (
	"net/http"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/thonicdev/kubetower/extension"
)

// MaxHomeClusters is the most Clusters the home's figures are counted from.
const MaxHomeClusters = 500

// Home is the extras' home's figures: how many Clusters are in each state by
// what the Cluster alone says. What only the Backups say - none made yet, a
// plugin's last one - is the page's, and is not said here.
type Home struct {
	Clusters       int `json:"clusters"`
	Degraded       int `json:"degraded"`
	Switchover     int `json:"switchover"`
	Progressing    int `json:"progressing"`
	Healthy        int `json:"healthy"`
	ArchiveFailing int `json:"archiveFailing"`
	BackupFailed   int `json:"backupFailed"`
	BackupLate     int `json:"backupLate"`
	CertsExpired   int `json:"certsExpired"`
	CertsExpiring  int `json:"certsExpiring"`
	// Complete is false where Clusters were left out: the figures are then
	// the least there is.
	Complete bool `json:"complete"`
	// Uncounted is that no figure here says anything: the person may list in
	// some namespaces only, and the read was cut short (extension.Page).
	Uncounted bool `json:"uncounted,omitempty"`
	// Namespace is the only one counted, where the person may list no other.
	Namespace string `json:"namespace,omitempty"`
	Note      string `json:"note,omitempty"`
}

// home answers `GET /home` from one request for the Clusters: no Backup,
// ScheduledBackup nor Pooler is read.
func (x CNPG) home(h extension.Host) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cluster := r.PathValue("cluster")
		_, crd, ok := resolveClusters(w, r, h, cluster)
		if !ok {
			return
		}
		page, err := h.List(r, cluster, extension.ListQuery{GVR: crd.GVR(), Limit: MaxHomeClusters, Once: true})
		if err != nil {
			if writeRefused(w, err) {
				return
			}
			writeProblem(w, http.StatusBadGateway, CodeListFailed, "CloudNativePG's Clusters could not be listed.", err)
			return
		}
		out := Home{Clusters: len(page.Items), Complete: page.Complete, Uncounted: page.Uncounted, Note: page.Note, Namespace: page.Within}
		now := x.clock().UTC()
		for i := range page.Items {
			out.add(&page.Items[i], summarise(&page.Items[i], nil, 0, 0, now))
		}
		writeJSON(w, http.StatusOK, out)
	})
}

func (o *Home) add(c *unstructured.Unstructured, s Summary) {
	switch s.Health {
	case HealthDegraded, HealthFailing:
		o.Degraded++
	case HealthSwitchover:
		o.Switchover++
	case HealthProgressing:
		o.Progressing++
	case HealthHealthy:
		o.Healthy++
	}
	if s.Archive.State == "failing" {
		o.ArchiveFailing++
	}
	switch s.Backup.State {
	case "failing":
		o.BackupFailed++
	case "late":
		// A plugin never writes status.lastSuccessfulBackup: with one, an old
		// time there says nothing of the last backup.
		if len(list(nested(c.Object, "spec", "plugins"))) == 0 {
			o.BackupLate++
		}
	}
	switch s.Certs.State {
	case "bad":
		o.CertsExpired++
	case "warn":
		o.CertsExpiring++
	}
}
