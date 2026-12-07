package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/thonicdev/kubetower/internal/api"
	"github.com/thonicdev/kubetower/textutil"
)

// The extras' read views, one tool each. A view is one of an extension's GET
// routes the console lets an MCP session read (mcpgate.ExtensionReads): it
// lists through the person's own access and opens nothing on the cluster. The
// console answers whether the extra is on and available on that cluster; an
// extra that is not answers its reason, which the tool hands back.

// ExtraView is one read view of an extra, as a tool.
type ExtraView struct {
	Tool      string
	Extension string
	// Pattern is the extension's own route, as it declares it
	// (extension.Route.Pattern); each `{wildcard}` is a required argument of
	// the same name.
	Pattern string
	// Query maps an optional argument to the query parameter the route reads.
	Query       map[string]string
	Description string
}

// MaxExtraBytes bounds what one view hands back.
const MaxExtraBytes = 512 << 10

// argument descriptions, by name.
var argumentText = map[string]string{
	"cluster":   "The cluster's name, as list_clusters gives it.",
	"namespace": "The namespace.",
	"name":      "The object's name.",
	"kind":      "The workload's kind, such as Deployment.",
	"from":      "The source: namespace/pod, or an IP address.",
	"to":        "The destination: namespace/pod, svc:namespace/service, or an IP address.",
	"port":      "The port: a number, or a name the destination pod declares.",
	"protocol":  "TCP (the default), UDP or SCTP.",
}

// ExtraViews are the extras' read views. Every one is a GET route the
// console lets through for an MCP session; cmd/kubetower's test holds each to
// that.
var ExtraViews = []ExtraView{
	{"argocd_application", "argocd", "/applications/{namespace}/{name}", nil,
		"One Argo CD application: its sources, sync and health, its resources and events, through KubeTower's Delivery Center."},
	{"flux_resources", "argocd", "/flux", nil,
		"The Flux Kustomizations and HelmReleases of a cluster, ready or not, with their revision."},
	{"delivery_report", "argocd", "/report", nil,
		"The Delivery Center's report of a cluster: Argo CD applications, application sets, projects and the install's state."},
	{"certmanager_overview", "certmanager", "/{$}", map[string]string{"namespace": "ns"},
		"cert-manager's certificates and issuers on a cluster, with their problems."},
	{"cnpg_clusters", "cnpg", "/{$}", nil,
		"The CloudNativePG clusters of a cluster, with their state."},
	{"cnpg_cluster", "cnpg", "/clusters/{namespace}/{name}", nil,
		"One CloudNativePG cluster: its instances, backups, poolers and events."},
	{"kubeadjust_overview", "kubeadjust", "/{$}", map[string]string{"namespace": "ns"},
		"KubeAdjust's right-sizing table: each workload's requests and limits against what it uses."},
	{"kubeadjust_node", "kubeadjust", "/node/{name}", nil,
		"KubeAdjust's view of one node: what is requested on it and what is used."},
	{"kubeadjust_workload", "kubeadjust", "/workload/{kind}/{namespace}/{name}", nil,
		"KubeAdjust's suggestion for one workload's requests and limits."},
	{"netinspect_overview", "netinspect", "/{$}", map[string]string{"namespace": "ns"},
		"The Network Inspector's model of a cluster's NetworkPolicies: which pods are isolated, and by what."},
	{"netinspect_verdict", "netinspect", "/verdict",
		map[string]string{"from": "from", "to": "to", "port": "port", "protocol": "protocol"},
		"Whether the cluster's NetworkPolicies let one endpoint reach another on a port, and which policies decide."},
	{"netinspect_pod", "netinspect", "/pods/{namespace}/{name}", nil,
		"The Network Inspector's view of one pod: the policies that select it, what it may reach and what may reach it."},
	{"pending_pods", "pending", "/{$}", map[string]string{"namespace": "ns"},
		"Pod Debugging: the pods that are not running, and why."},
	{"pending_pod", "pending", "/pod/{namespace}/{name}", nil,
		"Pod Debugging: why one pod is not running, with its fit on each node and its events."},
	{"pending_workload", "pending", "/workload/{kind}/{namespace}/{name}", nil,
		"Pod Debugging: the pods of one workload that are not running, and why."},
	{"redis_overview", "redis", "/{$}", map[string]string{"namespace": "ns"},
		"The Redis and Valkey deployments KubeTower finds on a cluster, with their members. Never a key or a value."},
	{"redis_service", "redis", "/services/{namespace}/{name}", nil,
		"One Redis or Valkey Service: its deployment and members. Never a key or a value."},
	{"runtime_overview", "runtime", "/{$}", map[string]string{"namespace": "ns"},
		"The Runtime Inspector's pods: each container's runtime, memory and heap estimate. Adds nothing to a pod."},
	{"runtime_pod", "runtime", "/pod/{namespace}/{name}", nil,
		"The Runtime Inspector's view of one pod's containers and runtimes. Adds nothing to the pod."},
	{"runtime_history", "runtime", "/pod/{namespace}/{name}/history", nil,
		"One pod's CPU and memory over the last seven days, from the cluster's Prometheus."},
	{"security_overview", "security", "/{$}", map[string]string{"namespace": "ns"},
		"The Security Center's posture of a cluster: vulnerabilities, configuration findings and policies, by workload."},
	{"security_workload", "security", "/workload/{namespace}/{kind}/{name}", nil,
		"One workload's vulnerabilities, configuration findings and exposed-secret findings. Never the secret itself."},
	{"security_sbom", "security", "/workload/{namespace}/{kind}/{name}/sbom", nil,
		"One workload's software bill of materials."},
	{"security_policies", "security", "/policies", map[string]string{"namespace": "ns"},
		"The policy engines' policies and their results."},
	{"security_cluster_findings", "security", "/cluster", nil,
		"The Security Center's cluster-wide findings."},
	{"security_rbac_findings", "security", "/rbac", nil,
		"The Security Center's RBAC findings."},
	{"security_compliance", "security", "/compliance", nil,
		"The compliance reports of a cluster."},
}

// wildcards are a pattern's `{name}` segments, in order.
func wildcards(pattern string) []string {
	var out []string
	for _, part := range strings.Split(pattern, "/") {
		if strings.HasPrefix(part, "{") && strings.HasSuffix(part, "}") && part != "{$}" {
			out = append(out, strings.TrimSuffix(strings.TrimPrefix(part, "{"), "}"))
		}
	}
	return out
}

// inputSchema is a view's arguments: the cluster and the route's wildcards,
// required; its query's arguments, optional.
func (v ExtraView) inputSchema() *jsonschema.Schema {
	s := &jsonschema.Schema{Type: "object", Properties: map[string]*jsonschema.Schema{},
		Required: append([]string{"cluster"}, wildcards(v.Pattern)...)}
	for _, name := range s.Required {
		s.Properties[name] = &jsonschema.Schema{Type: "string", Description: argumentText[name]}
	}
	for name := range v.Query {
		text := argumentText[name]
		if name == "namespace" {
			text = "Only this namespace; every namespace the person may list when empty."
		}
		s.Properties[name] = &jsonschema.Schema{Type: "string", Description: text}
	}
	return s
}

// ExtraOut is an extra's view, as the extension answers it.
type ExtraOut struct {
	Cluster   string `json:"cluster"`
	Extension string `json:"extension"`
	// URL opens the extra's page on that cluster in the console.
	URL string `json:"url,omitempty"`
	// Data is the extension's answer, every address in it without its user
	// and password.
	Data any `json:"data"`
}

var extraOutSchema = &jsonschema.Schema{Type: "object", Required: []string{"cluster", "extension", "data"},
	Properties: map[string]*jsonschema.Schema{
		"cluster": {Type: "string"}, "extension": {Type: "string"}, "url": {Type: "string"}, "data": {},
	}}

// addExtraViews registers a tool per view.
func addExtraViews(server *mcp.Server, t tools, readOnly *mcp.ToolAnnotations) {
	for _, v := range ExtraViews {
		mcp.AddTool(server, &mcp.Tool{Name: v.Tool, Annotations: readOnly, Description: v.Description,
			InputSchema: v.inputSchema(), OutputSchema: extraOutSchema}, t.extraView(v))
	}
}

func (t tools) extraView(v ExtraView) mcp.ToolHandlerFor[map[string]any, ExtraOut] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in map[string]any) (*mcp.CallToolResult, ExtraOut, error) {
		arg := func(name string) string {
			s, _ := in[name].(string)
			return strings.TrimSpace(s)
		}
		cluster := arg("cluster")
		if cluster == "" {
			return nil, ExtraOut{}, errors.New("cluster is required")
		}
		path := "/x/" + url.PathEscape(cluster) + "/" + v.Extension
		for _, part := range strings.Split(strings.TrimPrefix(v.Pattern, "/"), "/") {
			switch {
			case part == "{$}":
				path += "/"
			case strings.HasPrefix(part, "{"):
				name := strings.TrimSuffix(strings.TrimPrefix(part, "{"), "}")
				value := arg(name)
				if value == "" {
					return nil, ExtraOut{}, fmt.Errorf("%s is required", name)
				}
				path += "/" + url.PathEscape(value)
			default:
				path += "/" + part
			}
		}
		query := url.Values{}
		names := make([]string, 0, len(v.Query))
		for name := range v.Query {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			if value := arg(name); value != "" {
				query.Set(v.Query[name], value)
			}
		}
		body, more, err := t.console.Read(ctx, v.Tool, path, query, MaxExtraBytes)
		if err != nil {
			return nil, ExtraOut{}, err
		}
		if more {
			return nil, ExtraOut{}, fmt.Errorf("the answer is larger than %d KiB; narrow it to one namespace or object",
				MaxExtraBytes>>10)
		}
		var data any
		if err := json.Unmarshal(body, &data); err != nil {
			return nil, ExtraOut{}, errors.New("the extra's answer could not be read")
		}
		return nil, ExtraOut{Cluster: cluster, Extension: v.Extension, Data: withoutCredentials(data),
			URL: extraURL(t.console.Base(), cluster, v.Extension)}, nil
	}
}

// extraURL is an extra's page on a cluster: `/c/{cluster}/x/{key}`.
func extraURL(base, cluster, key string) string {
	if base == "" || cluster == "" {
		return ""
	}
	return base + api.ClusterPath(cluster) + "/x/" + url.PathEscape(key)
}

// withoutCredentials is v with every address that names a user, and perhaps
// a password, written without them: a repository's URL in an Argo CD
// application can carry a token, and an extension hands it on as it reads it.
func withoutCredentials(v any) any {
	switch node := v.(type) {
	case map[string]any:
		for key, child := range node {
			node[key] = withoutCredentials(child)
		}
	case []any:
		for i, child := range node {
			node[i] = withoutCredentials(child)
		}
	case string:
		return withoutUserinfo(node)
	}
	return v
}

// withoutUserinfo drops the user and password of every address in s: what
// stands between a scheme's `://` and the last `@` before the host ends.
func withoutUserinfo(s string) string {
	if !strings.Contains(s, "@") || !strings.Contains(s, "://") {
		return s
	}
	var out strings.Builder
	for {
		at := strings.Index(s, "://")
		if at < 0 {
			out.WriteString(s)
			return out.String()
		}
		out.WriteString(s[:at+3])
		s = s[at+3:]
		end := strings.IndexAny(s, "/?#\t\n\r \"'<>")
		if end < 0 {
			end = len(s)
		}
		if host := strings.LastIndex(s[:end], "@"); host >= 0 {
			s = s[host+1:]
		}
	}
}

// ToolExtension is the extra a tool reads through, or "" for the console's
// own tools.
func ToolExtension(tool string) string {
	if tool == ToolArgoApplications {
		return "argocd"
	}
	for _, v := range ExtraViews {
		if v.Tool == tool {
			return v.Extension
		}
	}
	return ""
}

// extraState is what the console says of one extra on one cluster.
type extraState struct {
	enabled bool
	// unavailable is why it cannot run there, or "".
	unavailable string
}

// extraStates reads, for one cluster, each extra's switch and whether it can
// run there.
func (t tools) extraStates(ctx context.Context, tool, cluster string) (map[string]extraState, error) {
	e, err := t.read(ctx, tool, clusterPath(cluster)+"/extensions", nil)
	if err != nil {
		return nil, err
	}
	var items []api.Extension
	if len(e.Items) > 0 {
		if err := json.Unmarshal(e.Items, &items); err != nil {
			return nil, errors.New("KubeTower's list of extras could not be read")
		}
	}
	out := map[string]extraState{}
	for _, x := range items {
		state := extraState{enabled: x.Enabled}
		if x.Unavailable != nil {
			state.unavailable = textutil.FirstLine(x.Unavailable.Reason)
			if state.unavailable == "" {
				state.unavailable = x.Unavailable.Code
			}
		}
		out[x.Key] = state
	}
	return out, nil
}

// switchedOn is the extras switched on in Settings: one switch for every
// cluster, read from the first cluster that answers. None when no cluster
// answers, so no extra's tool is offered on a console that cannot say.
func (t tools) switchedOn(ctx context.Context) map[string]bool {
	on := map[string]bool{}
	e, err := t.read(ctx, "", "/api/clusters", nil)
	if err != nil {
		return on
	}
	var clusters []api.Cluster
	if json.Unmarshal(e.Items, &clusters) != nil {
		return on
	}
	for _, c := range clusters {
		states, err := t.extraStates(ctx, "", c.Name)
		if err != nil {
			continue
		}
		for key, state := range states {
			on[key] = state.enabled
		}
		return on
	}
	return on
}

// offeredTools leaves out of a tool list the tools of the extras switched
// off: an extra off in Settings has no tool. One that is on but cannot run on
// a cluster is listed, and list_clusters says where it runs; a call to it
// there is refused with the console's reason.
func (t tools) offeredTools(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		result, err := next(ctx, method, req)
		list, ok := result.(*mcp.ListToolsResult)
		if err != nil || method != "tools/list" || !ok {
			return result, err
		}
		on := t.switchedOn(ctx)
		kept := list.Tools[:0]
		for _, tool := range list.Tools {
			if key := ToolExtension(tool.Name); key == "" || on[key] {
				kept = append(kept, tool)
			}
		}
		list.Tools = kept
		return list, nil
	}
}

// ExtrasOut is list_extras' result: the extras switched on, on one cluster.
type ExtrasOut struct {
	Cluster string    `json:"cluster"`
	Extras  []ExtraOn `json:"extras"`
}

// ExtraOn is one extra switched on: whether it runs on the cluster, why not,
// and the tools that read through it.
type ExtraOn struct {
	Extension string   `json:"extension"`
	Available bool     `json:"available"`
	Reason    string   `json:"reason,omitempty"`
	Tools     []string `json:"tools"`
}

func (t tools) listExtras(ctx context.Context, _ *mcp.CallToolRequest, in ClusterIn) (*mcp.CallToolResult, ExtrasOut, error) {
	if err := required("cluster", in.Cluster); err != nil {
		return nil, ExtrasOut{}, err
	}
	states, err := t.extraStates(ctx, ToolListExtras, in.Cluster)
	if err != nil {
		return nil, ExtrasOut{}, err
	}
	out := ExtrasOut{Cluster: in.Cluster, Extras: []ExtraOn{}}
	keys := make([]string, 0, len(states))
	for key, state := range states {
		if state.enabled {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	for _, key := range keys {
		one := ExtraOn{Extension: key, Available: states[key].unavailable == "", Reason: states[key].unavailable,
			Tools: []string{}}
		if key == "argocd" {
			one.Tools = append(one.Tools, ToolArgoApplications)
		}
		for _, v := range ExtraViews {
			if v.Extension == key {
				one.Tools = append(one.Tools, v.Tool)
			}
		}
		out.Extras = append(out.Extras, one)
	}
	return nil, out, nil
}
