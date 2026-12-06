package extension

import (
	"k8s.io/apimachinery/pkg/runtime/schema"
)

// Requirer is an Extension that says what a cluster must serve for it to run
// there. The console checks it per cluster through discovery, cached as
// discovery is, and where it does not hold the extension is unavailable on
// that cluster: an Unavailable badge on its tile naming what is missing, no
// menu entry, and its pages answering that state rather than an error.
//
// **Optional**, as Configurable is: an extension that reads only what every
// cluster serves declares nothing and is available wherever it is on.
type Requirer interface {
	Extension
	// Requires is every requirement, each of which must hold. Read once, when
	// the extension is registered.
	Requires() []Requirement
}

// Requirement is one thing an extension needs: at least one of Any served by
// the cluster. Whether the person may list it is not asked here: a person
// whose Role covers some namespaces only keeps the page, which answers
// forbidden where they may not read. Several
// alternatives are the case of an extension that reads either of two tools'
// resources (Argo CD's applications or Flux's kustomizations).
type Requirement struct {
	Any []schema.GroupResource
}
