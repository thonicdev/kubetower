package events

import (
	"net/http"

	"github.com/thonicdev/kubetower/extension"
)

// MaxHomeEvents is the most Events the home's figure is counted from.
const MaxHomeEvents = 500

// Home is the extras' home's figure: how many Warnings the default window
// holds, as the page's own tile counts them.
type Home struct {
	Window   string `json:"window"`
	Warnings int    `json:"warnings"`
	// Complete is false where Events were left out: Warnings is then the
	// least there is.
	Complete bool `json:"complete"`
	// Uncounted is that no figure here says anything: the person may list in
	// some namespaces only, and the read was cut short (extension.Page).
	Uncounted bool `json:"uncounted,omitempty"`
	// Namespace is the only one counted, where the person may list no other.
	Namespace string `json:"namespace,omitempty"`
	Note      string `json:"note,omitempty"`
}

// home answers `GET /home` from one request for the Warnings alone. The page's
// answer reads eleven whole lists, which one figure is not worth.
func (e *Events) home(h extension.Host) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cluster := r.PathValue("cluster")
		page, err := h.List(r, cluster, extension.ListQuery{GVR: eventsGVR, FieldSelector: "type=Warning", Limit: MaxHomeEvents, Once: true})
		if err != nil {
			writeReadFailure(w, cluster, err)
			return
		}
		out := Home{Window: DefaultWindow, Complete: page.Complete, Uncounted: page.Uncounted, Note: page.Note, Namespace: page.Within}
		since := e.now().Add(-windows[DefaultWindow])
		for i := range page.Items {
			if ev := readEvent(&page.Items[i]); ev.typ == "Warning" && !ev.last.Before(since) {
				out.Warnings += ev.count
			}
		}
		writeJSON(w, http.StatusOK, out)
	})
}
