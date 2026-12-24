package kafka

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/thonicdev/kubetower/extension"
)

// suggestLimit is how many Kafka clusters the suggestion counts before it says
// "at least": it runs whenever a cluster's pages are opened.
const suggestLimit = 100

// Suggest is whether the cluster runs Kafka clusters the person may read, for
// the banner that offers to turn the extra on (extension.Suggester).
func (Kafka) Suggest(r *http.Request, h extension.Host, cluster string) (string, error) {
	registry, err := h.Definitions(r, cluster)
	if err != nil {
		return "", err
	}
	crd, err := registry.Lookup(r.Context(), ClusterKind)
	if errors.Is(err, extension.ErrUnknownKind) || errors.Is(err, extension.ErrNotServed) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	page, err := h.List(r, cluster, extension.ListQuery{GVR: crd.GVR(), Limit: suggestLimit})
	if err != nil || len(page.Items) == 0 {
		return "", err
	}
	at, word := "", "clusters"
	if !page.Complete {
		at = "At least "
	}
	if len(page.Items) == 1 {
		word = "cluster"
	}
	return fmt.Sprintf("%s%d Kafka %s run by Strimzi", at, len(page.Items), word), nil
}

// Component names what Suggest looks for (extension.Component).
func (Kafka) Component() string { return "Strimzi" }

var (
	_ extension.Suggester = Kafka{}
	_ extension.Component = Kafka{}
	_ extension.Requirer  = Kafka{}
)
