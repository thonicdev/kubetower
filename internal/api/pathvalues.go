package api

import (
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"unicode"
)

// dnsLabel is RFC 1123's label, as Kubernetes checks a namespace.
var dnsLabel = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?$`)

// PathValueProblem is why r's path, under `/api/` or `/x/`, is not one a
// route could have meant, or "": a segment that is empty, `.` or `..` once
// decoded (or holding a `.` or `..` between escaped `/`, or a control
// character), or a value of the route routes matches that names no object.
// http.ServeMux cleans only a literal `..`; written `%2e%2e` it reaches the
// handler as `..`, and a namespace or a name built into an API path, a
// Secret's name or a file path could then resolve outside the object it
// names.
//
//   - {namespace} and {ns} are DNS labels, as every namespace is.
//   - {name} and {node} hold no `/` and no `%`, as Kubernetes requires of a
//     name in a path, nor a `\`, with three exceptions. An object's own page
//     (`/r/{kind}/`) admits a `\`, which a ClusterRole's name may hold, but
//     for a `.` or `..` beside it. An application's
//     (`/apps/{origin}/`) is free text a person chose (`team/shop`,
//     `100% done?`). A policy's (`/policies/{engine}/{name}`, the security
//     extension) is the name its report gives, `namespace/name` for a
//     namespaced one: one `/` at most, between two parts neither empty, `.`
//     nor `..`, and no `%`.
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
		if strings.Trim(value, "/") == "" && (value != "" || i < len(segments)-1 || !trailing) {
			return "a segment of the path is empty, ., .. or only /"
		}
		// Written escaped, a segment may hold a `/`: none of its parts is `.`
		// or `..` either, whatever the route reads it as.
		for _, part := range strings.Split(value, "/") {
			if part == "." || part == ".." {
				return "a segment of the path is empty, ., .. or only /"
			}
		}
		if strings.IndexFunc(value, unicode.IsControl) >= 0 {
			return "a segment of the path holds a control character"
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
			switch {
			case strings.Contains(pattern, "/apps/{origin}/"):
			case strings.HasSuffix(pattern, PolicyPattern):
				if !PolicyName(value) {
					return "the policy is not a name or a namespace/name"
				}
			case strings.Contains(pattern, "/r/{kind}/"):
				if strings.ContainsAny(value, `/%`) || dotPart(value) {
					return "the name holds a /, a %, or a . or .. beside a \\"
				}
			case strings.ContainsAny(value, `/%\`):
				return "the name holds a /, a % or a \\"
			}
		}
	}
	return ""
}

// dotPart is whether a part of value between `\` is `.` or `..`.
func dotPart(value string) bool {
	for _, part := range strings.Split(value, `\`) {
		if part == "." || part == ".." {
			return true
		}
	}
	return false
}

// PolicyPattern ends the one extension route whose {name} may hold a /: a
// policy's, namespace/name (the security extension).
const PolicyPattern = "/policies/{engine}/{name}"

// PolicyName is whether value is a policy as its report names it: a name,
// or namespace/name. The MCP gate admits the same (mcpgate.extensionRoute).
func PolicyName(value string) bool {
	if strings.ContainsAny(value, `%\`) {
		return false
	}
	parts := strings.Split(value, "/")
	if len(parts) > 2 {
		return false
	}
	for _, part := range parts {
		if part == "" || part == "." || part == ".." {
			return false
		}
	}
	return true
}
