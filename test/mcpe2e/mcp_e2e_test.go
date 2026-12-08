//go:build e2e

// Package mcpe2e drives `kubetower mcp` end to end: the binary started as an
// assistant starts it, over its standard input and output, against a desktop
// console already running on a cluster. Off the normal test run (the build
// tag): it needs that console. The smoke workflow runs it against kind:
//
//	KT_E2E_BINARY=/path/to/kubetower KT_STATE_DIR=<the console's> KT_LISTEN=<its address> \
//	  go test -tags e2e -count=1 -v ./test/mcpe2e/
//
// The console's MCP switch is on before it starts (mcp.json in its state
// directory), and its process log is in that directory, where each call's
// audit record is read back.
package mcpe2e

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// The console's process log, in its state directory (internal/launch).
const processLog = "kubetower.log"

type record struct {
	Phase    string `json:"phase"`
	Act      string `json:"act"`
	Tool     string `json:"tool"`
	Cluster  string `json:"cluster"`
	Who      string `json:"who"`
	Via      string `json:"via"`
	Decision string `json:"decision"`
}

func TestAnAssistantReadsThroughKubetowerMCP(t *testing.T) {
	binary, state := os.Getenv("KT_E2E_BINARY"), os.Getenv("KT_STATE_DIR")
	if binary == "" || state == "" || os.Getenv("KT_LISTEN") == "" {
		t.Fatal("KT_E2E_BINARY, KT_STATE_DIR and KT_LISTEN name the binary and the running console")
	}
	// Only what this run writes: the log keeps every run before it.
	logPath := filepath.Join(state, processLog)
	from := int64(0)
	if info, err := os.Stat(logPath); err == nil {
		from = info.Size()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	cmd := exec.CommandContext(ctx, binary, "mcp")
	cmd.Env = os.Environ()
	cmd.Stderr = os.Stderr
	client := mcp.NewClient(&mcp.Implementation{Name: "kubetower-e2e", Version: "0"}, nil)
	cs, err := client.Connect(ctx, &mcp.CommandTransport{Command: cmd}, nil)
	if err != nil {
		t.Fatalf("connecting to `kubetower mcp`: %v", err)
	}
	defer func() { _ = cs.Close() }()

	call := func(tool string, args map[string]any) map[string]any {
		t.Helper()
		res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: args})
		if err != nil {
			t.Fatalf("%s: %v", tool, err)
		}
		if res.IsError {
			t.Fatalf("%s answered an error: %s", tool, text(res))
		}
		var out map[string]any
		raw, _ := json.Marshal(res.StructuredContent)
		if err := json.Unmarshal(raw, &out); err != nil || out == nil {
			t.Fatalf("%s: no structured result (%v): %s", tool, err, text(res))
		}
		return out
	}

	clusters := call("list_clusters", nil)
	cluster := ""
	for _, one := range list(clusters["clusters"]) {
		if one["state"] == "ok" {
			cluster, _ = one["name"].(string)
			break
		}
	}
	if cluster == "" {
		t.Fatalf("list_clusters names no reachable cluster: %v", clusters)
	}

	ns := call("get_resource", map[string]any{"cluster": cluster, "kind": "namespaces", "name": "kube-system"})
	if ns["state"] != "ok" || ns["name"] != "kube-system" {
		t.Fatalf("get_resource of the namespace kube-system: %v", ns)
	}

	events := call("list_events", map[string]any{"cluster": cluster})
	if events["state"] != "ok" || len(list(events["events"])) == 0 {
		t.Fatalf("list_events on %s: state %v, %d events", cluster, events["state"], len(list(events["events"])))
	}

	// One record per call, the person's, with its tool and cluster. Read
	// once every call has answered: the console writes each record before it
	// answers the call.
	want := map[string]string{"list_clusters": "", "get_resource": cluster, "list_events": cluster}
	got := map[string][]record{}
	for _, r := range records(t, logPath, from) {
		if r.Act == "mcp" && r.Phase == "once" {
			got[r.Tool] = append(got[r.Tool], r)
		}
	}
	for tool, at := range want {
		rs := got[tool]
		if len(rs) != 1 {
			t.Errorf("%s: %d audit records, want 1: %+v", tool, len(rs), rs)
			continue
		}
		r := rs[0]
		if r.Cluster != at || r.Who == "" || r.Via == "" || r.Decision != "allowed" {
			t.Errorf("%s's record: %+v; want cluster %q, a person, how they came, allowed", tool, r, at)
		}
	}
}

func list(v any) []map[string]any {
	items, _ := v.([]any)
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		if m, ok := item.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

func text(res *mcp.CallToolResult) string {
	var b strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			b.WriteString(tc.Text)
		}
	}
	return b.String()
}

// records are the JSON lines of the process log from offset on; its other
// lines are prose.
func records(t *testing.T, path string, offset int64) []record {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("the console's process log: %v", err)
	}
	defer func() { _ = f.Close() }()
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	var out []record
	scan := bufio.NewScanner(f)
	scan.Buffer(make([]byte, 1<<20), 1<<20)
	for scan.Scan() {
		line := scan.Bytes()
		if i := strings.IndexByte(string(line), '{'); i >= 0 {
			var r record
			if json.Unmarshal(line[i:], &r) == nil && r.Act != "" {
				out = append(out, r)
			}
		}
	}
	if err := scan.Err(); err != nil {
		t.Fatalf("reading %s: %v", path, err)
	}
	return out
}
