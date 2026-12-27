package kafka

import (
	"net/http"

	"github.com/thonicdev/kubetower/extension"
)

// Home is the extras' home's figures: how many Kafka clusters are in each
// state, as the list draws them.
type Home struct {
	NotReady int `json:"notReady"`
	Unknown  int `json:"unknown"`
	Paused   int `json:"paused"`
	Ready    int `json:"ready"`
	// Warned is how many carry a warning, whatever their state.
	Warned int `json:"warned"`
	// Complete is false where clusters were left out: the figures are then
	// the least there is.
	Complete bool `json:"complete"`
	// Uncounted is that no figure here says anything: the person may list in
	// some namespaces only, and the read was cut short (extension.Page).
	Uncounted bool `json:"uncounted,omitempty"`
	// Namespace is the only one counted, where the person may list no other.
	Namespace string `json:"namespace,omitempty"`
	Note      string `json:"note,omitempty"`
}

// home answers `GET /home` from one request for the Kafkas: a state is the
// resource's own to say, and their node pools are not read.
func (Kafka) home(h extension.Host) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		inPlace(w, r, listing, func(r *http.Request) (Home, *problem) { return readHome(r, h, r.PathValue("cluster")) })
	})
}

func readHome(r *http.Request, h extension.Host, cluster string) (Home, *problem) {
	_, crd, p := kindOf(r, h, cluster)
	if p != nil {
		return Home{}, p
	}
	page, err := h.List(r, cluster, extension.ListQuery{GVR: crd.GVR(), Limit: maxClusters, Once: true})
	if err != nil {
		return Home{}, listProblem(err)
	}
	out := Home{Complete: page.Complete, Uncounted: page.Uncounted, Note: page.Note, Namespace: page.Within}
	for i := range page.Items {
		s := summarise(&page.Items[i], nil, false)
		switch s.Health {
		case HealthNotReady:
			out.NotReady++
		case HealthPaused:
			out.Paused++
		case HealthReady:
			out.Ready++
		default:
			out.Unknown++
		}
		if len(s.Warnings) > 0 {
			out.Warned++
		}
	}
	return out, nil
}
