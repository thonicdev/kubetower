// Package mcpgate holds a session of `kubetower mcp` to reads, in the console,
// whatever its client does.
//
// `kubetower mcp` is started by a person's own assistant and reaches the
// running console through its local API, with a session the console opened for
// it (internal/auth, identity.Who.MCP). The client offers read-only tools, but
// a client is a promise; this is the guarantee. One middleware, inside the
// session guard and in front of every route, so nothing registered later
// escapes it:
//
//   - **The switch.** While the Settings switch is off every request of an MCP
//     session is refused 403 `mcp_off`, so turning it off ends every MCP
//     session at once.
//   - **Reads only.** Any method but GET and HEAD, and any protocol upgrade
//     (shells, pod execs, debug containers, port-forwards, log sockets), every
//     socket channel's address with or without the upgrade, and the log stream,
//     is refused 403 `mcp_read_only`; so is every route that reveals a masked
//     value, and every address outside `/api/` but the one extension read the
//     tools use (an extension's GET can open a tunnel or run a command).
//   - **Recorded.** Every request of an MCP session, let through or refused,
//     is one audit record (audit.MCP, phase Once): the person, the tool, the
//     route's cluster and object, and the decision. A record that cannot be
//     written refuses the read. Never what was read.
//
// A session that is not an MCP session passes through untouched.
package mcpgate

import (
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/thonicdev/kubetower/internal/api"
	"github.com/thonicdev/kubetower/internal/audit"
	"github.com/thonicdev/kubetower/internal/identity"
)

// ToolHeader names the MCP tool a request is made for, so the record says
// which. A name that is not a tool's shape is recorded as none.
const ToolHeader = "X-KubeTower-MCP-Tool"

// toolName is the shape of a tool's name: what `kubetower mcp` registers.
var toolName = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)

// ExtensionReads are the extensions' routes an MCP session may read, by
// extension key and the path under it: the Delivery Center's list of Argo CD
// applications, their sync and health. Every other extension address is
// refused, the Delivery Center's others included.
var ExtensionReads = map[string]string{"argocd": "/"}

// Decisions on a record.
const (
	// Allowed is a read let through.
	Allowed = "allowed"
)

// Gate is the middleware's state.
type Gate struct {
	on      func() bool
	records *audit.Log
	logf    func(string, ...any)
}

// New is a gate reading the switch through on and recording to records. A nil
// on is a switch that is off. A nil records keeps no record (audit.Log's nil).
func New(on func() bool, records *audit.Log, logf func(string, ...any)) *Gate {
	return &Gate{on: on, records: records, logf: logf}
}

// Wrap is next behind the gate.
func (g *Gate) Wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		who, ok := identity.From(r.Context())
		if !ok || !who.MCP {
			next.ServeHTTP(w, r)
			return
		}
		record := recordOf(r)
		record.Attribute(r.Context())
		code, detail := g.refusal(r)
		if code != "" {
			record.Decision, record.Outcome, record.Reason = string(code), audit.Refused, string(code)
			if err := g.records.Once(record); err != nil {
				g.say(r, "mcp: the record of a refused request could not be written: %v", err)
			}
			api.WriteProblem(w, http.StatusForbidden, code, "Not for kubetower mcp", detail)
			return
		}
		record.Decision = Allowed
		if err := g.records.Once(record); err != nil {
			g.say(r, "mcp: a read was refused because its audit record could not be written: %v", err)
			api.WriteProblem(w, http.StatusServiceUnavailable, api.ProblemAccessUnreviewable,
				"Audit record could not be written", "the read was not made: its audit record could not be written")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (g *Gate) say(r *http.Request, format string, args ...any) {
	if g.logf != nil {
		g.logf("%s", identity.Line(r.Context(), format, args...))
	}
}

// refusal is why an MCP session's request is refused, or "" when it is a read
// it may make.
func (g *Gate) refusal(r *http.Request) (api.ProblemCode, string) {
	if g.on == nil || !g.on() {
		return api.ProblemMCPOff, "the MCP server is off in Settings"
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return api.ProblemMCPReadOnly, "kubetower mcp only reads: " + r.Method + " is refused"
	}
	if upgrade(r) || channel(r) {
		return api.ProblemMCPReadOnly, "kubetower mcp only reads: no shell, exec, debug, port-forward or socket"
	}
	if streams(r) {
		return api.ProblemMCPReadOnly, "kubetower mcp does not follow logs"
	}
	if reveals(r) {
		return api.ProblemMCPReadOnly, "kubetower mcp never reads a masked value"
	}
	if !readable(r) {
		return api.ProblemMCPReadOnly, "kubetower mcp reads the console's API only"
	}
	return "", ""
}

// upgrade is a request asking for another protocol: a WebSocket or a SPDY
// stream. Either header is enough.
func upgrade(r *http.Request) bool {
	return r.Header.Get("Upgrade") != "" || strings.Contains(strings.ToLower(r.Header.Get("Connection")), "upgrade")
}

// channel is a socket channel's address (`/api/ws/...`, `/api/c/{c}/ws/...`),
// refused by its path as well as by its headers: a channel's handler may act
// on the request before it upgrades it.
func channel(r *http.Request) bool {
	parts := segments(r)
	return len(parts) >= 2 && parts[0] == "api" &&
		(parts[1] == "ws" || (len(parts) >= 4 && parts[1] == "c" && parts[3] == "ws"))
}

// streams is the log stream (`/api/logs` and what is under it): a follow
// outlives the request that opened it, and with it the switch.
func streams(r *http.Request) bool {
	parts := segments(r)
	return len(parts) >= 2 && parts[0] == "api" && parts[1] == "logs"
}

// segments is the request's path, cut at each slash and each piece unescaped,
// so an escaped slash in a cluster's name stays inside its segment. A piece
// that does not unescape is kept as sent.
func segments(r *http.Request) []string {
	parts := strings.Split(strings.TrimPrefix(r.URL.EscapedPath(), "/"), "/")
	for i, part := range parts {
		if plain, err := url.PathUnescape(part); err == nil {
			parts[i] = plain
		}
	}
	return parts
}

// reveals is a route that hands over a masked value: an environment value,
// a Helm release's values or notes. Each is a GET.
func reveals(r *http.Request) bool {
	parts := segments(r)
	if len(parts) < 4 || parts[0] != "api" || parts[1] != "c" {
		return false
	}
	rest := parts[3:]
	switch {
	case len(rest) == 1 && rest[0] == "env":
		return true
	case len(rest) == 4 && rest[0] == "helm" && (rest[3] == "values" || rest[3] == "notes"):
		return true
	}
	return false
}

// readable is an address an MCP session may read: under `/api/`, or one of
// ExtensionReads.
func readable(r *http.Request) bool {
	parts := segments(r)
	if len(parts) >= 2 && parts[0] == "api" {
		return true
	}
	// `/x/{cluster}/{key}/...`
	if len(parts) < 4 || parts[0] != "x" {
		return false
	}
	path, ok := ExtensionReads[parts[2]]
	return ok && "/"+strings.Join(parts[3:], "/") == path
}

// recordOf is the record of one request: the act, the verb, the tool, and as
// much of the route's cluster and object as its address names. Never a value:
// only the path's segments and the `kind`, `namespace` and `name` parameters.
func recordOf(r *http.Request) audit.Record {
	record := audit.Record{Act: audit.MCP, Verb: strings.ToLower(r.Method)}
	if tool := r.Header.Get(ToolHeader); toolName.MatchString(tool) {
		record.Tool = tool
	}
	parts := segments(r)
	q := r.URL.Query()
	switch {
	case len(parts) >= 3 && parts[0] == "api" && parts[1] == "c":
		record.Cluster = parts[2]
		rest := parts[3:]
		if len(rest) >= 2 && rest[0] == "r" {
			record.Resource = rest[1]
			switch len(rest) {
			case 3:
				record.Name = rest[2]
			case 4:
				record.Namespace, record.Name = rest[2], rest[3]
			}
		} else if len(rest) > 0 {
			record.Resource = rest[0]
		}
	case len(parts) >= 3 && parts[0] == "x":
		record.Cluster, record.Extension = parts[1], parts[2]
		record.Resource = strings.Join(parts[3:], "/")
	case len(parts) >= 2 && parts[0] == "api":
		record.Resource = strings.Join(parts[1:], "/")
	default:
		record.Resource = strings.Join(parts, "/")
	}
	if record.Resource == "" {
		if kind := q.Get("kind"); kind != "" {
			record.Resource = kind
		}
	}
	if record.Namespace == "" {
		record.Namespace = q.Get("namespace")
	}
	if record.Name == "" {
		record.Name = q.Get("name")
	}
	return record
}
