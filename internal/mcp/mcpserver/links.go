package mcpserver

import (
	"net/url"

	"github.com/thonicdev/kubetower/internal/api"
)

// Every answer about an object carries the address of that object's page in
// the console, so the person can open what the assistant read. The addresses
// are the console's own (web/ui/src/router/routes.tsx): a cluster's overview
// at `/c/{cluster}`, an object at `/c/{cluster}/{kind}/{namespace}/{name}` (or
// without a namespace when the kind has none), an extension's object under
// `/c/{cluster}/x/{key}/...`. None before the first session: base is "".

// clusterURL is a cluster's overview.
func clusterURL(base, cluster string) string {
	if base == "" || cluster == "" {
		return ""
	}
	return base + api.ClusterPath(cluster)
}

// objectURL is one object's page; kind is plural and lower case, as the
// console names it.
func objectURL(base, cluster, kind, namespace, name string) string {
	if base == "" || cluster == "" || kind == "" || name == "" {
		return ""
	}
	out := base + api.ClusterPath(cluster) + "/" + url.PathEscape(kind)
	if namespace != "" {
		out += "/" + url.PathEscape(namespace)
	}
	return out + "/" + url.PathEscape(name)
}

// extensionURL is an extension's page of one namespaced object:
// `/c/{cluster}/x/{key}/{section}/{namespace}/{name}`.
func extensionURL(base, cluster, key, section, namespace, name string) string {
	if base == "" || cluster == "" || namespace == "" || name == "" {
		return ""
	}
	return base + api.ClusterPath(cluster) + "/x/" + url.PathEscape(key) + "/" + url.PathEscape(section) + "/" +
		url.PathEscape(namespace) + "/" + url.PathEscape(name)
}
