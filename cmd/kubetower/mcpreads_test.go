package main

import (
	"net/http"
	"slices"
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
		"/resource": "reads Argo CD's token, tunnels to Argo CD and calls its API",
		"/column":   "a column of the console's lists",
	},
	"certmanager": {
		"/cells":                             "a column of the console's lists",
		"/objects/{kind}/{namespace}/{name}": "a tab and a shortcut of the console's panel",
	},
	"cnpg": {
		"/pods":                                  "a column of the console's lists",
		"/pods/{namespace}/{name}":               "a badge of the console's panel",
		"/clusters/{namespace}/{name}/stats":     "tunnels to Postgres and reveals its credential",
		"/clusters/{namespace}/{name}/tables":    "tunnels to Postgres and reveals its credential",
		"/clusters/{namespace}/{name}/statement": "tunnels to Postgres and reveals its credential",
		"/clusters/{namespace}/{name}/lag":       "runs psql in the primary",
	},
	"dns":     {"*": "not a read view of the MCP server yet"},
	"events":  {"*": "not a read view of the MCP server yet"},
	"storage": {"*": "not a read view of the MCP server yet"},
	"kubecron": {
		"*": "reads the collector's token, tunnels to the collector and calls it",
	},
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
		"/policies/{engine}/{name}": "a policy's whole content, not reviewed for credentials",
	},
}

// Every extension route an MCP session may read is a GET route its
// extension declares, every GET route is either readable or refused for a
// reason, and every tool of an extra reads one of the readable ones: no tool
// reaches a route that writes, tunnels, runs or reveals.
func TestEveryExtraRouteAnMCPSessionMayReadIsADeclaredRead(t *testing.T) {
	declared := map[string]map[string]string{}
	for _, e := range extras() {
		routes := map[string]string{}
		for _, r := range e.Routes(nil) {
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
