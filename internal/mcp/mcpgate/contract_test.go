package mcpgate

import (
	"encoding/json"
	"net/http"
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"

	"sigs.k8s.io/yaml"

	"github.com/thonicdev/kubetower/internal/api"
)

// specPath is the contract, from this package's directory.
const specPath = "../../../api/openapi.yaml"

// sessionOperation is one operation of the contract that needs a session,
// which is every one the gate stands in front of: an operation that needs
// none (`security: []`) is served outside the session guard, where no
// request carries an MCP identity.
type sessionOperation struct {
	id, method, path string
	declares403      bool
}

func sessionOperations(t *testing.T) []sessionOperation {
	t.Helper()
	raw, err := os.ReadFile(specPath)
	if err != nil {
		t.Fatalf("the contract could not be read: %v", err)
	}
	converted, err := yaml.YAMLToJSON(raw)
	if err != nil {
		t.Fatalf("the contract is not YAML: %v", err)
	}
	var spec struct {
		Paths map[string]map[string]json.RawMessage `json:"paths"`
	}
	if err := json.Unmarshal(converted, &spec); err != nil {
		t.Fatalf("the contract is not an object: %v", err)
	}
	var out []sessionOperation
	for path, item := range spec.Paths {
		for method, raw := range item {
			var op struct {
				ID        string                     `json:"operationId"`
				Security  *[]any                     `json:"security"`
				Responses map[string]json.RawMessage `json:"responses"`
			}
			if json.Unmarshal(raw, &op) != nil || op.ID == "" {
				continue // `parameters` and other keys beside the methods
			}
			if op.Security != nil && len(*op.Security) == 0 {
				continue
			}
			_, declares := op.Responses["403"]
			out = append(out, sessionOperation{id: op.ID, method: strings.ToUpper(method), path: path, declares403: declares})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].id < out[j].id })
	return out
}

var templated = regexp.MustCompile(`\{[^}]+\}`)

// TestEveryOperationAnMCPSessionReachesDeclaresItsRefusal sends every
// operation that needs a session as a `kubetower mcp` session with the switch
// off: each is refused 403 `mcp_off`, so each must declare the 403, or a
// client generated from the contract meets a refusal it was never told of.
func TestEveryOperationAnMCPSessionReachesDeclaresItsRefusal(t *testing.T) {
	ops := sessionOperations(t)
	// Pinned, as the origin guard's count is: an operation that leaves the set
	// by declaring `security: []` is one this test stops sending, and the
	// change has to be seen here.
	const sessionOps = 108
	if len(ops) != sessionOps {
		t.Fatalf("the contract lists %d operations behind a session, not %d: a public one added or one made public is decided here", len(ops), sessionOps)
	}
	h := newHarness()
	h.on = false
	for _, op := range ops {
		target := templated.ReplaceAllString(op.path, "x")
		rec := h.do(mcpSession, op.method, target, nil)
		if rec.Code != http.StatusForbidden || codeOf(t, rec) != api.ProblemMCPOff {
			t.Errorf("%s (%s %s) as an MCP session with the switch off answered %d, not 403 mcp_off", op.id, op.method, op.path, rec.Code)
			continue
		}
		if !op.declares403 {
			t.Errorf("%s (%s %s) is refused 403 to an MCP session and declares no 403", op.id, op.method, op.path)
		}
	}
	if h.reached != 0 {
		t.Errorf("%d requests reached a route with the switch off", h.reached)
	}
}
