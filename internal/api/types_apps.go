package api

import "time"

// --- Applications -------------------------------------------------------------

// AppSummary is one application on the Applications list: what a person
// deployed as one thing (a Helm release, an Argo CD application, workloads
// labelled part of one system, or a namespace's leftovers), read off the
// labels and annotations the tools that deploy it leave (internal/apps).
type AppSummary struct {
	Name string `json:"name"`
	// Origin is the source it was read from: part-of, instance, helm, argo
	// or namespace.
	Origin string `json:"origin"`
	// Namespace scopes the name: the objects' namespace, or the release
	// namespace for Helm.
	Namespace string `json:"namespace"`
	// Namespaces is where its objects are, sorted.
	Namespaces []string `json:"namespaces"`
	// Health is healthy, degraded, stopped or unknown: unknown where a part
	// it is read from could not be read (Unread) and nothing read is
	// degraded.
	Health string `json:"health"`
	// Workloads is how many workloads it has; Ready and Desired the pods they
	// have ready and want.
	Workloads int `json:"workloads"`
	Ready     int `json:"ready"`
	Desired   int `json:"desired"`
	// Unread is what its health could not be read from.
	Unread []AppPart `json:"unread,omitempty"`
	// Entry is its first entry point; EntryUnread that none was found and the
	// kinds it is read from were not all read.
	Entry       *AppEntry `json:"entry,omitempty"`
	EntryUnread bool      `json:"entryUnread,omitempty"`
	// CPU and Memory are what its pods use, summed, in the lists' wording;
	// absent where nothing measured them.
	CPU    string `json:"cpu,omitempty"`
	Memory string `json:"memory,omitempty"`
	// DeployedAt is its workloads' most recent rollout, DeployedAge the same
	// in the server's wording, and DeployedBy the workload, "<Kind>/<name>".
	DeployedAt  *time.Time `json:"deployedAt,omitempty"`
	DeployedAge string     `json:"deployedAge,omitempty"`
	DeployedBy  string     `json:"deployedBy,omitempty"`
}

// AppPart is a part an application's health could not be read from: a whole
// kind (no name), or one workload whose wanted count is unknown.
type AppPart struct {
	Kind  string `json:"kind"`
	Name  string `json:"name,omitempty"`
	State string `json:"state,omitempty"`
	Note  string `json:"note,omitempty"`
}

// AppEntry is where an application is reached.
type AppEntry struct {
	Text string `json:"text"`
	Href string `json:"href,omitempty"`
	Kind string `json:"kind"`
	Name string `json:"name"`
}

// AppReading is what a backend answers about one cluster's applications: the
// applications, the kinds that were not read, and AccessNote where the
// access review narrowed a list.
type AppReading struct {
	Apps       []AppSummary
	Unread     []AppPart
	AccessNote string
}

// AppList is the Applications envelope: List[AppSummary], with `unread` and
// `accessNote` beside it.
type AppList struct {
	List[AppSummary]
	unread     []AppPart
	accessNote string
}
