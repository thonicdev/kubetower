package api

import (
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

// dnsLabel is RFC 1123's label, as Kubernetes checks a namespace.
var dnsLabel = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?$`)

// PathValueProblem is why r's path, under `/api/` or `/x/`, is not one a
// route could have meant, or "": a segment that is empty, `.` or `..` once
// decoded, or a value of the route routes matches that names no object.
// http.ServeMux cleans only a literal `..`; written `%2e%2e` it reaches the
// handler as `..`, and a namespace or a name built into an API path, a
// Secret's name or a file path could then resolve outside the object it
// names.
//
//   - {namespace} and {ns} are DNS labels, as every namespace is.
//   - {name} and {node} hold no `/` and no `%`, as Kubernetes requires of a
//     name in a path, except an application's (`/apps/{origin}/`), whose name
//     is free text a person chose (`team/shop`, `100% done?`).
//   - {cluster} and {c} are a kubeconfig's context names, which may hold a
//     `/` (an EKS ARN): only the rule on every segment applies to them.
//
// Every other value is the route's own to read. The API checks its own
// routes (API.ServeHTTP); the console checks the extensions'
// (web.RefusePathValues).
func PathValueProblem(routes *http.ServeMux, r *http.Request) string {
	escaped := r.URL.EscapedPath()
	if !strings.HasPrefix(escaped, "/api/") && !strings.HasPrefix(escaped, "/x/") {
		return ""
	}
	_, pattern := routes.Handler(r)
	// A route ending in `/` (a subtree, an extension's root), and the bare
	// prefix, which is a miss rather than a value, are the places a last
	// segment may be empty.
	trailing := strings.HasSuffix(pattern, "/") || strings.HasSuffix(pattern, "/{$}") ||
		escaped == "/api/" || escaped == "/x/"
	segments := strings.Split(escaped[1:], "/")
	values := make([]string, len(segments))
	for i, segment := range segments {
		value, err := url.PathUnescape(segment)
		if err != nil {
			return "a segment of the path is not escaped as an address is"
		}
		if value == "." || value == ".." ||
			(strings.Trim(value, "/") == "" && (value != "" || i < len(segments)-1 || !trailing)) {
			return "a segment of the path is empty, ., .. or only /"
		}
		values[i] = value
	}
	_, path, found := strings.Cut(pattern, "/")
	if !found {
		return ""
	}
	for i, part := range strings.Split(path, "/") {
		if i >= len(values) || !strings.HasPrefix(part, "{") || !strings.HasSuffix(part, "}") {
			continue
		}
		value := values[i]
		switch strings.Trim(part, "{}") {
		case "namespace", "ns":
			if !dnsLabel.MatchString(value) {
				return "the namespace is not a DNS label"
			}
		case "name", "node":
			if strings.ContainsAny(value, "/%") && !strings.Contains(pattern, "/apps/{origin}/") {
				return "the name holds a / or a %"
			}
		}
	}
	return ""
}
