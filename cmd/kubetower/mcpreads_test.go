package main

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/thonicdev/kubetower/internal/mcp/mcpgate"
	"github.com/thonicdev/kubetower/internal/mcp/mcpserver"
)

// notReadByMCP is every GET route of this binary's extras that a session of
// `kubetower mcp` may not read, by extension key and pattern, with why. A GET
// route an extension adds is on ExtensionReads or here, or this test fails:
// whether an assistant may read it is decided, never inherited.
var notReadByMCP = map[string]map[string]string{
	"argocd": {
		"/settings": "the page's own settings, for the page",
		"/column":   "a column of the console's lists",
	},
	"certmanager": {
		"/cells":                             "a column of the console's lists",
		"/objects/{kind}/{namespace}/{name}": "a tab and a shortcut of the console's panel",
	},
	"cnpg": {
		"/pods":                            "a column of the console's lists",
		"/pods/{namespace}/{name}":         "a badge of the console's panel",
		"/clusters/{namespace}/{name}/lag": "runs psql in the primary: no command runs for an MCP session",
	},
	"dns":     {"*": "not a read view of the MCP server yet"},
	"events":  {"*": "not a read view of the MCP server yet"},
	"storage": {"*": "not a read view of the MCP server yet"},
	"kubeadjust": {
		"/window": "the page's own Prometheus window state",
	},
	"netinspect": {
		"/cells": "a column of the console's lists",
		"/uis":   "the page's links to the Hubble and Whisker interfaces",
	},
	"pending": {
		"/brief/{namespace}/{name}": "a summary of the console's panel",
		"/cells":                    "a column of the console's lists",
	},
	"runtime": {
		"/column": "a column of the console's lists",
	},
	"security": {
		"/brief/{namespace}/{name}": "a summary of the console's panel",
		"/cells":                    "a column of the console's lists",
		"/config":                   "counts for the console's list column",
	},
}

// Every extension route an MCP session may read is a GET route its
// extension declares, every GET route is either readable or refused for a
// reason, and every tool of an extra reads one of the readable ones: no tool
// reaches a route that writes, tunnels, runs or reveals.
func TestEveryExtraRouteAnMCPSessionMayReadIsADeclaredRead(t *testing.T) {
	declared := map[string]map[string]string{}
	declaredRoutes := map[string][][2]string{}
	for _, e := range extras() {
		routes := map[string]string{}
		for _, r := range e.Routes(nil) {
			declaredRoutes[e.Key()] = append(declaredRoutes[e.Key()], [2]string{r.Method, r.Pattern})
			if previous, ok := routes[r.Pattern]; ok && previous == http.MethodGet {
				continue
			}
			routes[r.Pattern] = r.Method
		}
		declared[e.Key()] = routes
	}
	for key, patterns := range mcpgate.ExtensionReads {
		routes, ok := declared[key]
		if !ok {
			t.Errorf("ExtensionReads names %q, which this binary does not carry", key)
			continue
		}
		for _, pattern := range patterns {
			if routes[pattern] != http.MethodGet {
				t.Errorf("ExtensionReads lets %s %s through, declared %q", key, pattern, routes[pattern])
			}
			if _, refused := notReadByMCP[key][pattern]; refused {
				t.Errorf("%s %s is both readable and refused", key, pattern)
			}
		}
	}
	for key, routes := range declared {
		for pattern, method := range routes {
			readable := slices.Contains(mcpgate.ExtensionReads[key], pattern)
			_, refused := notReadByMCP[key][pattern]
			_, all := notReadByMCP[key]["*"]
			if method == http.MethodGet && !readable && !refused && !all {
				t.Errorf("%s GET %s is neither readable by an MCP session nor refused for a reason", key, pattern)
			}
			if all && readable {
				t.Errorf("%s is refused whole, and ExtensionReads lets %s through", key, pattern)
			}
		}
	}
	// Each route the console may read a credential on for an MCP session is a
	// route its extension declares at that method, and a GET one is readable.
	for key, entries := range mcpgate.CredentialRoutes {
		for _, entry := range entries {
			method, pattern, _ := strings.Cut(entry, " ")
			if !slices.ContainsFunc(declaredRoutes[key], func(r [2]string) bool { return r == [2]string{method, pattern} }) {
				t.Errorf("CredentialRoutes names %s %s %s, which %s does not declare", key, method, pattern, key)
			}
			if method == http.MethodGet && !slices.Contains(mcpgate.ExtensionReads[key], pattern) {
				t.Errorf("CredentialRoutes names %s GET %s, which no MCP session may read", key, pattern)
			}
		}
	}
	for _, v := range mcpserver.ExtraViews {
		if !slices.Contains(mcpgate.ExtensionReads[v.Extension], v.Pattern) {
			t.Errorf("the tool %s reads %s %s, which no MCP session may read", v.Tool, v.Extension, v.Pattern)
		}
		if declared[v.Extension][v.Pattern] != http.MethodGet {
			t.Errorf("the tool %s reads %s %s, declared %q", v.Tool, v.Extension, v.Pattern, declared[v.Extension][v.Pattern])
		}
	}
	if !slices.Contains(mcpgate.ExtensionReads["argocd"], "/{$}") || mcpserver.ToolExtension(mcpserver.ToolArgoApplications) != "argocd" {
		t.Error("argocd_applications reads the Delivery Center's list, which no MCP session may read")
	}
}
