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
	// Health is healthy, degraded, progressing, stopped or unknown: unknown
	// where a part it is read from could not be read (Unread) and nothing
	// read is degraded; progressing where a workload rolls out and nothing
	// else is amiss.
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
	// Measured is how many of its Pods CPU and Memory are summed over, both
	// present only where that is fewer than all of them.
	Measured *int `json:"measured,omitempty"`
	Pods     *int `json:"pods,omitempty"`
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

// AppKey names one application: the source it was read from, its name, and
// the namespace that scopes the name.
type AppKey struct {
	Origin    string `json:"origin"`
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
}

// AppQuery is the page of one application: which, and the namespaces to read
// it in beyond the one that scopes its name (a Helm release's objects in
// another namespace).
type AppQuery struct {
	Cluster    string
	Key        AppKey
	Namespaces []string
}

// AppDetail is the page of one application: its card, what it is made of,
// the parts its health is aggregated over, and every entry point.
type AppDetail struct {
	App        AppSummary     `json:"app"`
	Components []AppComponent `json:"components"`
	Health     []AppCheck     `json:"health"`
	Entries    []AppEntry     `json:"entries"`
	// Unread is the kinds that were not read: their objects are missing from
	// Components. AccessNote is a list the access review narrowed.
	Unread     []AppPart `json:"unread,omitempty"`
	AccessNote string    `json:"accessNote,omitempty"`
	// Actions are Stop and Start where each has something to do, permitted
	// or disabled with the reason: a read-only cluster, a right missing on an
	// object, a delivery tool that would undo it. Absent where this console
	// has no write path.
	Actions []DetailAction `json:"actions,omitempty"`
}

// AppComponent is one object an application is made of.
type AppComponent struct {
	Kind      string `json:"kind"`
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
	// Resource is its kind as the console's addresses spell it
	// ("deployments", "certificates.cert-manager.io"); absent where the
	// console has no page for it.
	Resource string `json:"resource,omitempty"`
	// Via is how it joined: claim, namespace, selector or reference.
	Via string `json:"via"`
	// SharedWith is the other applications it is part of.
	SharedWith []AppKey `json:"sharedWith,omitempty"`
	// Ready and Desired are a workload's pods ready and wanted.
	Ready   *int `json:"ready,omitempty"`
	Desired *int `json:"desired,omitempty"`
	// Pods is how its pods stand: ok, progressing while it rolls out, or
	// failing.
	Pods   string   `json:"pods,omitempty"`
	Images []string `json:"images,omitempty"`
	Chart  string   `json:"chart,omitempty"`
	// State is a short reading of a kind without pods.
	State string   `json:"state,omitempty"`
	Hosts []string `json:"hosts,omitempty"`
	// Check is its part of the health: a rollout, a Certificate, a database
	// cluster.
	Check *AppCheckItem `json:"check,omitempty"`
}

// AppCheck is one part an application's health is aggregated over: its
// pods, its workloads' rollouts, its Certificates, its database clusters.
type AppCheck struct {
	Part string `json:"part"`
	// Health is the pods' part as the card reads it; absent on the others,
	// whose items say it.
	Health string         `json:"health,omitempty"`
	Items  []AppCheckItem `json:"items"`
	// Unread is what the part could not be read from: set, the part is
	// unreadable, never healthy.
	Unread []AppPart `json:"unread,omitempty"`
}

// AppCheckItem is one item of a part: ok, progressing or failing.
type AppCheckItem struct {
	Kind      string `json:"kind"`
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
	State     string `json:"state"`
	Text      string `json:"text,omitempty"`
}
