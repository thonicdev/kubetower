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
//     (shells, pod execs, debug containers, port-forwards, log sockets), and
//     every socket channel's address with or without the upgrade, is refused
//     403 `mcp_read_only`; so is every route that reveals a masked value, and
//     every address outside `/api/` but the extensions' read views
//     (ExtensionReads): GET routes that read through the person's own access
//     and run no command. Those on CredentialRoutes also use a credential to
//     reach a backend, through a tunnel or a call outside the console. An
//     extension's other GETs are refused, as is any address whose
//     segments step up or aside (`..`, `.`, an escaped slash, but in a
//     policy's namespace/name, last on the policy route). The audit
//     records (`/api/audit`) are refused too: the person reads them in
//     Settings, their assistant never does. Four POSTs are let through. Two
//     name a cluster: CloudNativePG's statement route (SQLRoute), which runs
//     one read-only statement and refuses any other itself, its record naming
//     the database the body asks for (Target), never the statement; and the
//     custom extras' preview, which runs one query of a draft against the
//     cluster's Prometheus and keeps nothing. The two others are the custom
//     extras' too (CustomExtraRoute): the validator, which keeps nothing, and
//     the proposals, which keep a manifest for the person to review and
//     install nothing; installing is the person's, in the console. The custom
//     extras' three are served on the desktop only.
//   - **Credentials used, never returned.** An MCP session reveals no Secret,
//     except on CredentialRoutes, where the console's extension host
//     (internal/web, mcpCredential) lets the route read the token or password
//     it reaches its backend with: Postgres, Argo CD's API, the KubeCron
//     collector. Each read is reviewed and recorded as a reveal; the value goes
//     to that backend only, never into the answer, a record, a log or an
//     error. No command runs in a container for an MCP session, whatever the
//     route (internal/web, errMCPExec).
//   - **Logs, bounded.** The log stream is read only as a tail that ends:
//     GET, `follow=false` and `tailLines` from 1 to MaxLogLines, no paging. At
//     most LogReadsPerMinute such reads per person in any minute; past it, 429
//     `rate_limited`. A read refused because its record could not be written
//     takes none of them.
//   - **Drafts' queries, bounded.** At most PreviewsPerMinute previews per
//     person in any minute, counted apart from the logs and refused the same
//     way: nobody has reviewed these queries yet.
//   - **Recorded.** Every request of an MCP session, let through or refused,
//     is one audit record (audit.MCP, phase Once): the person, the tool, the
//     route's cluster and object, and the decision. A record that cannot be
//     written refuses the read. Never what was read.
//
// A session that is not an MCP session passes through untouched.
package mcpgate

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/thonicdev/kubetower/internal/api"
	"github.com/thonicdev/kubetower/internal/audit"
	"github.com/thonicdev/kubetower/internal/identity"
)

// ToolHeader names the MCP tool a request is made for, so the record says
// which. A name that is not a tool's shape is recorded as none.
const ToolHeader = "X-KubeTower-MCP-Tool"

// toolName is the shape of a tool's name: what `kubetower mcp` registers.
var toolName = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)

// ExtensionReads are the extensions' routes an MCP session may read: by
// extension key, patterns of that extension's own GET routes, spelt as it
// declares them (extension.Route.Pattern). Each reads the cluster through the
// person's own access and runs no command. Those on CredentialRoutes also use
// a credential to reach their backend, through a tunnel or a call outside the
// console; the others open nothing. Every other extension address is
// refused, the same extensions' others included; cmd/kubetower's test holds
// each pattern to a GET route its extension declares, and every GET route of
// every extension to this list or to the reason it is not on it.
var ExtensionReads = map[string][]string{
	"argocd":      {"/{$}", "/applications/{namespace}/{name}", "/flux", "/report", "/resource"},
	"certmanager": {"/{$}"},
	"cnpg": {"/{$}", "/clusters/{namespace}/{name}", "/clusters/{namespace}/{name}/stats",
		"/clusters/{namespace}/{name}/tables", "/clusters/{namespace}/{name}/statement"},
	"kubecron": {"/{$}", "/cronjobs/{namespace}/{name}", "/runs/{id}", "/jobs/{namespace}/{name}",
		"/pods/{namespace}/{name}", "/daily", "/days/{day}", "/status"},
	"kubeadjust": {"/{$}", "/node/{name}", "/workload/{kind}/{namespace}/{name}"},
	"netinspect": {"/{$}", "/verdict", "/pods/{namespace}/{name}"},
	"pending":    {"/{$}", "/pod/{namespace}/{name}", "/workload/{kind}/{namespace}/{name}"},
	"redis":      {"/{$}", "/services/{namespace}/{name}"},
	"runtime":    {"/{$}", "/pod/{namespace}/{name}", "/pod/{namespace}/{name}/history"},
	"security": {"/{$}", "/workload/{namespace}/{kind}/{name}", "/workload/{namespace}/{kind}/{name}/sbom",
		"/policies", "/policies/{engine}/{name}", "/cluster", "/rbac", "/compliance"},
}

// CredentialRoutes are the routes, by extension key, method and pattern, for
// which the console reads a credential on an MCP session's behalf: a token or
// a password the route uses inside the console to reach a backend (Postgres,
// Argo CD's API, the KubeCron collector), through Host.Reveal or
// Host.ConfiguredSecret. Decided 2026-12-07: everything but a command run in a
// container. The value is never handed back, never logged and never
// recorded; each read is reviewed and recorded as a reveal, as for a person at
// a browser. Every other route of every extension reads no credential for an
// MCP session (internal/web, mcpCredential), and CloudNativePG's lag, which
// runs psql in the primary, is not readable at all.
var CredentialRoutes = map[string][]string{
	"argocd": {"GET /resource"},
	"cnpg": {"POST /clusters/{namespace}/{name}/statement", "GET /clusters/{namespace}/{name}/statement",
		"GET /clusters/{namespace}/{name}/stats", "GET /clusters/{namespace}/{name}/tables"},
	"kubecron": {"GET /{$}", "GET /cronjobs/{namespace}/{name}", "GET /runs/{id}", "GET /jobs/{namespace}/{name}",
		"GET /pods/{namespace}/{name}", "GET /daily", "GET /days/{day}", "GET /status"},
}

// routers is one router per extension key holding patterns, each prefixed by
// prefix ("GET " for reads, "" for patterns that name their method).
func routers(table map[string][]string, prefix string) map[string]*http.ServeMux {
	out := map[string]*http.ServeMux{}
	for key, patterns := range table {
		mux := http.NewServeMux()
		for _, pattern := range patterns {
			mux.HandleFunc(prefix+pattern, func(http.ResponseWriter, *http.Request) {})
		}
		out[key] = mux
	}
	return out
}

// extensionReads and credentialRoutes match an address under an extension
// as the console's own router would.
var (
	extensionReads   = routers(ExtensionReads, http.MethodGet+" ")
	credentialRoutes = routers(CredentialRoutes, "")
)

// extensionRoute matches r, an address `/x/{cluster}/{key}/...`, to one of
// muxes: the key, and whether it matched. A segment that is a step up or
// aside never matches, nor one that held an escaped slash: it would be
// matched here as one thing and routed by the console as another. The one
// exception is a policy's name, namespace/name, last on the route that
// ends in api.PolicyPattern and admitted by api.PolicyName, as the console
// admits it: matched as the one segment it is.
func extensionRoute(r *http.Request, muxes map[string]*http.ServeMux) (string, bool) {
	parts := segments(r)
	if len(parts) < 4 || parts[0] != "x" {
		return "", false
	}
	mux, ok := muxes[parts[2]]
	if !ok {
		return "", false
	}
	rest := parts[3:]
	slashed := false
	for i, part := range rest {
		switch {
		case part == "." || part == ".." || (part == "" && i != len(rest)-1):
			return "", false
		case strings.Contains(part, "/"):
			if i != len(rest)-1 || !api.PolicyName(part) {
				return "", false
			}
			slashed = true
		}
	}
	escaped := make([]string, len(rest))
	for i, part := range rest {
		escaped[i] = url.PathEscape(part)
	}
	at := &url.URL{Path: "/" + strings.Join(rest, "/"), RawPath: "/" + strings.Join(escaped, "/")}
	_, pattern := mux.Handler(&http.Request{Method: r.Method, URL: at})
	if slashed && !strings.HasSuffix(pattern, api.PolicyPattern) {
		return "", false
	}
	return parts[2], pattern != ""
}

// UsesCredential is whether r, asked by the extension ext, is one of
// CredentialRoutes: an MCP session's request for which the console may read
// a credential.
func UsesCredential(ext string, r *http.Request) bool {
	key, ok := extensionRoute(r, credentialRoutes)
	return ok && key == ext
}

// SQLExtension is the extension whose statement route an MCP session may
// post to: `/x/{cluster}/cnpg/clusters/{namespace}/{name}/statement`.
const SQLExtension = "cnpg"

// The bounds of an MCP session's log reads, held here rather than by the
// client.
const (
	// MaxLogLines is the most lines one read may ask for.
	MaxLogLines = 500
	// LogReadsPerMinute is how many log reads one person makes in a minute.
	LogReadsPerMinute = 30
	// PreviewsPerMinute is how many queries of drafts one person's assistant
	// runs in a minute (api.CustomExtraPreviewPath).
	PreviewsPerMinute = 30
	// ProposalsPerMinute is how many custom extras one person's assistant
	// proposes in a minute (api.CustomExtraProposalsPath).
	ProposalsPerMinute = 6
)

// Decisions on a record.
const (
	// Allowed is a read let through by the gate, recorded before it is made:
	// not that it was answered. The path check behind the gate may still
	// refuse it 400, or the cluster.
	Allowed = "allowed"
)

// Gate is the middleware's state.
type Gate struct {
	on      func() bool
	records *audit.Log
	logf    func(string, ...any)

	// now is the clock the bounded reads' rate is counted on.
	now func() time.Time
	mu  sync.Mutex
	// When each person made their log reads, their previews and their
	// proposals, of the last minute.
	logReads, previews, proposals map[string][]time.Time
}

// New is a gate reading the switch through on and recording to records. A nil
// on is a switch that is off. A nil records keeps no record (audit.Log's nil).
func New(on func() bool, records *audit.Log, logf func(string, ...any)) *Gate {
	return &Gate{on: on, records: records, logf: logf, now: time.Now,
		logReads: map[string][]time.Time{}, previews: map[string][]time.Time{}, proposals: map[string][]time.Time{}}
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
		refuse := func(code api.ProblemCode, detail string) {
			record.Decision, record.Outcome, record.Reason = string(code), audit.Refused, string(code)
			if err := g.records.Once(record); err != nil {
				g.say(r, "mcp: the record of a refused request could not be written: %v", err)
			}
			status := http.StatusForbidden
			if code == api.ProblemRateLimited {
				status = http.StatusTooManyRequests
			}
			api.WriteProblem(w, status, code, "Not for kubetower mcp", detail)
		}
		code, detail, release := g.refusal(r)
		if code != "" {
			refuse(code, detail)
			return
		}
		record.Decision = Allowed
		// The body is read only for a statement let through: a refused one,
		// and every one while the switch is off, is never read.
		if r.Method == http.MethodPost && SQLRoute(r) {
			record.Target = statementDatabase(r)
			// A body comes in as slowly as its client likes: the switch is
			// read again once it is in, so a statement never runs after the
			// switch went off.
			if !g.switchedOn() {
				release()
				record.Target = ""
				refuse(api.ProblemMCPOff, mcpOffDetail)
				return
			}
		}
		if err := g.records.Once(record); err != nil {
			release()
			g.say(r, "mcp: a read was refused because its audit record could not be written: %v", err)
			api.WriteProblem(w, http.StatusServiceUnavailable, api.ProblemAccessUnreviewable,
				"Audit record could not be written", "the read was not made: its audit record could not be written")
			return
		}
		if r.Method == http.MethodPost && customProposal(segments(r)) {
			// A proposal refused as invalid is given back: the rate counts
			// what was proposed, not what was mistyped.
			seen := &statusOf{ResponseWriter: w}
			next.ServeHTTP(seen, r)
			if seen.status == http.StatusBadRequest || seen.status == http.StatusUnprocessableEntity {
				release()
			}
			return
		}
		next.ServeHTTP(w, r)
	})
}

// statusOf keeps the status a handler wrote.
type statusOf struct {
	http.ResponseWriter
	status int
}

func (s *statusOf) WriteHeader(status int) {
	if s.status == 0 {
		s.status = status
	}
	s.ResponseWriter.WriteHeader(status)
}

func (s *statusOf) Write(b []byte) (int, error) {
	if s.status == 0 {
		s.status = http.StatusOK
	}
	return s.ResponseWriter.Write(b)
}

func (g *Gate) say(r *http.Request, format string, args ...any) {
	if g.logf != nil {
		g.logf("%s", identity.Line(r.Context(), format, args...))
	}
}

// mcpOffDetail is the refusal's words while the switch is off.
const mcpOffDetail = "the MCP server is off in Settings"

// switchedOn is whether the switch is on; a gate with none is off.
func (g *Gate) switchedOn() bool { return g.on != nil && g.on() }

// refusal is why an MCP session's request is refused, or "" when it is a read
// it may make. A log read or a preview it lets through has taken one of the
// person's of the minute; release gives it back, for a read that is then not made.
func (g *Gate) refusal(r *http.Request) (code api.ProblemCode, detail string, release func()) {
	release = func() {}
	if !g.switchedOn() {
		return api.ProblemMCPOff, mcpOffDetail, release
	}
	statement := r.Method == http.MethodPost && (SQLRoute(r) || CustomExtraRoute(r))
	if !statement && r.Method != http.MethodGet && r.Method != http.MethodHead {
		return api.ProblemMCPReadOnly, "kubetower mcp only reads: " + r.Method + " is refused", release
	}
	if upgrade(r) || channel(r) {
		return api.ProblemMCPReadOnly, "kubetower mcp only reads: no shell, exec, debug, port-forward or socket", release
	}
	logRead := streams(r)
	if logRead && !boundedLogRead(r) {
		return api.ProblemMCPReadOnly, "kubetower mcp reads logs only with GET, as a tail that ends: follow=false and tailLines from 1 to " +
			strconv.Itoa(MaxLogLines), release
	}
	if reveals(r) {
		return api.ProblemMCPReadOnly, "kubetower mcp never reads a masked value", release
	}
	if auditTrail(r) {
		return api.ProblemMCPReadOnly, "kubetower mcp never reads the audit records", release
	}
	if !statement && !readable(r) {
		return api.ProblemMCPReadOnly, "kubetower mcp reads the console's API only", release
	}
	if logRead {
		taken, ok := g.take(g.logReads, LogReadsPerMinute, r)
		if !ok {
			return api.ProblemRateLimited, "at most " + strconv.Itoa(LogReadsPerMinute) + " log reads a minute", release
		}
		release = taken
	}
	if customPreview(segments(r)) {
		taken, ok := g.take(g.previews, PreviewsPerMinute, r)
		if !ok {
			return api.ProblemRateLimited, "at most " + strconv.Itoa(PreviewsPerMinute) + " queries of a draft a minute", release
		}
		release = taken
	}
	if r.Method == http.MethodPost && customProposal(segments(r)) {
		taken, ok := g.take(g.proposals, ProposalsPerMinute, r)
		if !ok {
			return api.ProblemRateLimited, "at most " + strconv.Itoa(ProposalsPerMinute) + " proposals a minute", release
		}
		release = taken
	}
	return "", "", release
}

// customProposal is whether parts are api.CustomExtraProposalsPath's.
func customProposal(parts []string) bool {
	return slices.Equal(parts, strings.Split(strings.TrimPrefix(api.CustomExtraProposalsPath, "/"), "/"))
}

// boundedLogRead is a read of the log stream that ends and is bounded: the
// stream itself (not a page backwards, nor the container list), `follow`
// false and `tailLines` a whole number from 1 to MaxLogLines, each read as the
// console reads it (its first value).
func boundedLogRead(r *http.Request) bool {
	parts := segments(r)
	// GET only: a HEAD runs the same handler, and reads the log all the same.
	if len(parts) != 2 || r.Method != http.MethodGet {
		return false
	}
	q := r.URL.Query()
	if _, paging := q["before"]; paging {
		return false
	}
	follow, ok := q["follow"]
	if !ok || len(follow) == 0 {
		return false
	}
	if on, err := strconv.ParseBool(follow[0]); err != nil || on {
		return false
	}
	tail, ok := q["tailLines"]
	if !ok || len(tail) == 0 {
		return false
	}
	n, err := strconv.Atoi(tail[0])
	return err == nil && n >= 1 && n <= MaxLogLines
}

// take counts one read of made for the request's person, and answers how to
// give it back; false when they made most of them in the last minute.
func (g *Gate) take(made map[string][]time.Time, most int, r *http.Request) (release func(), ok bool) {
	who, _ := identity.From(r.Context())
	now := g.now()
	g.mu.Lock()
	defer g.mu.Unlock()
	kept := made[who.Name][:0]
	for _, at := range made[who.Name] {
		if now.Sub(at) < time.Minute {
			kept = append(kept, at)
		}
	}
	if len(kept) >= most {
		made[who.Name] = kept
		return nil, false
	}
	made[who.Name] = append(kept, now)
	var once sync.Once
	return func() {
		once.Do(func() {
			g.mu.Lock()
			defer g.mu.Unlock()
			reads := made[who.Name]
			for i := len(reads) - 1; i >= 0; i-- {
				if reads[i].Equal(now) {
					made[who.Name] = append(reads[:i:i], reads[i+1:]...)
					return
				}
			}
		})
	}, true
}

// SQLRoute is CloudNativePG's statement route, exactly:
// `/x/{cluster}/cnpg/clusters/{namespace}/{name}/statement`.
func SQLRoute(r *http.Request) bool {
	parts := segments(r)
	return len(parts) == 7 && parts[0] == "x" && parts[1] != "" && parts[2] == SQLExtension &&
		parts[3] == "clusters" && parts[4] != "" && parts[5] != "" && parts[6] == "statement"
}

// CustomExtraRoute is one of the three custom extras' routes an MCP session
// may post to, exactly: the validator, which keeps nothing, the proposals,
// which keep a manifest for the person to review
// (`/api/extras/custom/validate`, `/api/extras/custom/proposals`), and the
// preview of a draft's query on a cluster, which reads
// (`/api/c/{cluster}/extras/custom/preview`). No route that installs, enables
// or removes a custom extra is ever one of them.
func CustomExtraRoute(r *http.Request) bool {
	// Segment by segment: an escaped slash stays inside its segment, so
	// `custom%2Fproposals` is one segment here as it is to the router.
	parts := segments(r)
	for _, path := range []string{api.CustomExtraValidatePath, api.CustomExtraProposalsPath} {
		if slices.Equal(parts, strings.Split(strings.TrimPrefix(path, "/"), "/")) {
			return true
		}
	}
	return customPreview(parts)
}

// customPreview is whether parts are api.CustomExtraPreviewPath's, its
// cluster named.
func customPreview(parts []string) bool {
	want := strings.Split(strings.TrimPrefix(api.CustomExtraPreviewPath, "/"), "/")
	if len(parts) != len(want) {
		return false
	}
	for i, part := range parts {
		if want[i] == "{cluster}" {
			if part == "" || part == "." || part == ".." {
				return false
			}
		} else if part != want[i] {
			return false
		}
	}
	return true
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

// auditTrail is the audit view's route, `/api/audit`, and anything under it:
// what the person did, the assistant's own calls included, is theirs to read
// in Settings, never their assistant's. Empty segments are passed over, so a
// doubled slash does not step around it.
func auditTrail(r *http.Request) bool {
	var parts []string
	for _, part := range segments(r) {
		if part != "" {
			parts = append(parts, part)
		}
	}
	return len(parts) >= 2 && parts[0] == "api" && parts[1] == "audit"
}

// readable is an address an MCP session may read: under `/api/`, or one of
// ExtensionReads.
func readable(r *http.Request) bool {
	parts := segments(r)
	if len(parts) >= 2 && parts[0] == "api" {
		return true
	}
	// `/x/{cluster}/{key}/...`, matched as a GET: the method is checked first.
	_, ok := extensionRoute(&http.Request{Method: http.MethodGet, URL: r.URL}, extensionReads)
	return ok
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
	case SQLRoute(r):
		// A statement: the CloudNativePG cluster it runs on. Its database is
		// Target (statementDatabase, once it is let through); the statement
		// itself is never recorded.
		record.Cluster, record.Extension = parts[1], parts[2]
		record.Resource, record.Namespace, record.Name, record.Subresource = parts[3], parts[4], parts[5], parts[6]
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
	if record.Cluster == "" {
		record.Cluster = q.Get("cluster")
	}
	if record.Namespace == "" {
		record.Namespace = q.Get("namespace")
	}
	if record.Name == "" {
		record.Name = q.Get("name")
	}
	return record
}

// maxPeek bounds what is read of a statement's body for its record: more than
// the statement route itself takes, which refuses the rest.
const maxPeek = 256 << 10

// maxDatabase is the longest database name Postgres keeps.
const maxDatabase = 63

// DefaultDatabase is the record's Target for a statement that names no
// database: the route then opens the cluster's own (its bootstrap database,
// else its Secret's dbname, else app), which the gate does not read. Longer
// than any name Postgres keeps (maxDatabase), so no database is ever recorded
// as it.
const DefaultDatabase = "none named: the cluster's own, its bootstrap database, else its Secret's dbname, else app"

// statementDatabase is the database a statement's body names, for its record,
// and puts the body back for the route, byte for byte: DefaultDatabase when
// the body names none. A body past maxPeek, or not the route's JSON, names
// nothing here; the route answers it.
func statementDatabase(r *http.Request) string {
	if r.Body == nil || r.Body == http.NoBody {
		return ""
	}
	head, err := io.ReadAll(io.LimitReader(r.Body, maxPeek))
	r.Body = struct {
		io.Reader
		io.Closer
	}{io.MultiReader(bytes.NewReader(head), r.Body), r.Body}
	if err != nil || len(head) == maxPeek {
		return ""
	}
	var ask struct {
		Database string `json:"database"`
	}
	if json.Unmarshal(head, &ask) != nil || len(ask.Database) > maxDatabase || !utf8.ValidString(ask.Database) {
		return ""
	}
	if ask.Database == "" {
		return DefaultDatabase
	}
	return ask.Database
}
