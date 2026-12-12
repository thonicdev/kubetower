package launch

import (
	"fmt"
	"log"
	"strings"

	"github.com/thonicdev/kubetower/internal/extras/custom"
)

// openCustomExtras opens the custom extras installed in the state directory
// and says at startup what each one is: active, or why it is not loaded.
//
// **Nil under the server profile, and nothing read.** A custom extra sends
// the queries it declares, as written, to a Prometheus, which has no RBAC: on
// the desktop the person already holds the kubeconfig that reaches it, so
// nothing is exposed that they could not read themselves; a console serving
// several people from one pod would read for each of them what only the pod
// may. So there is no store at all there, rather than one that refuses.
func openCustomExtras(inCluster bool, dir string, logf func(string, ...any)) *custom.Store {
	if inCluster {
		return nil
	}
	store := custom.Open(dir, logf)
	all := store.Load()
	if len(all) == 0 {
		return store
	}
	log.Printf("[kubetower] custom extras: %d installed, pinned in %s", len(all), store.Path())
	for _, e := range all {
		log.Printf("[kubetower] custom extra %s", customExtraLine(e))
	}
	return store
}

// customExtraLine is one installed extra at startup: `<id> <version>: <state>`,
// with the reasons when it is not active and the update waiting, if any.
func customExtraLine(e custom.Extra) string {
	line := fmt.Sprintf("%s %s: %s", e.ID, e.Version, e.State)
	if len(e.Reasons) > 0 {
		line += " (" + reasonsText(e.Reasons) + ")"
	}
	if u := e.Update; u != nil {
		line += fmt.Sprintf("; update %s: %s", u.Version, u.State)
		if len(u.Reasons) > 0 {
			line += " (" + reasonsText(u.Reasons) + ")"
		}
	}
	return line
}

func reasonsText(reasons []custom.Reason) string {
	parts := make([]string, len(reasons))
	for i, r := range reasons {
		parts[i] = r.String()
	}
	return strings.Join(parts, "; ")
}
