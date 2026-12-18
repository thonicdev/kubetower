package web

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/thonicdev/kubetower/extension"
	"github.com/thonicdev/kubetower/internal/access"
	"github.com/thonicdev/kubetower/internal/audit"
	"github.com/thonicdev/kubetower/internal/identity"
	"github.com/thonicdev/kubetower/internal/mcp/mcpgate"
	"github.com/thonicdev/kubetower/internal/registry"
)

// Each route of mcpgate.CredentialRoutes, one by one: there an MCP session's
// request lets its extension read a credential, reviewed and recorded as a
// reveal, and the same address under another method or another extension
// reads nothing. Decided 2026-12-07.

// credentialAddress is a route's address on cluster prod: each wildcard
// filled, `{$}` the extension's root.
func credentialAddress(key, pattern string) string {
	var parts []string
	for _, part := range strings.Split(strings.TrimPrefix(pattern, "/"), "/") {
		switch {
		case part == "{$}":
			part = ""
		case strings.HasPrefix(part, "{"):
			part = "w-" + strings.Trim(part, "{}")
		}
		parts = append(parts, part)
	}
	return "/x/prod/" + key + "/" + strings.Join(parts, "/")
}

func TestEachCredentialRouteLetsItsExtensionRevealForAnMCPSessionAndNoOther(t *testing.T) {
	routes := 0
	for key, entries := range mcpgate.CredentialRoutes {
		for _, entry := range entries {
			method, pattern, _ := strings.Cut(entry, " ")
			address := credentialAddress(key, pattern)
			routes++
			t.Run(key+" "+entry, func(t *testing.T) {
				sink := &revealSink{}
				s, fake := hostRevealServer(t, allowSecrets, sink)
				req := httptest.NewRequest(method, address, nil).WithContext(asMCP())
				value, err := s.hostFor(key).Reveal(req, "prod", "shop", "db", "password")
				if err != nil || value != "hunter2" || !readTheSecret(fake) {
					t.Fatalf("Reveal on %s %s answered %q, %v", method, address, value, err)
				}
				reveals := 0
				for _, r := range sink.records(t) {
					if r.Act == audit.Reveal && r.Extension == key && r.Name == "db" && r.Key == "password" {
						reveals++
					}
				}
				if reveals != 2 || strings.Contains(sink.buf.String(), "hunter2") {
					t.Fatalf("the reveal was recorded %d times: %s", reveals, sink.buf.String())
				}
				// ConfiguredSecret lets the session through to its own checks: no
				// configuration names this Secret, whatever fixture another test
				// registered under the key (the Secret shop/db).
				_, err = s.hostFor(key).ConfiguredSecret(req, "prod", "shop", "unnamed", "password")
				if errors.Is(err, errMCPReveal) || !errors.Is(err, extension.ErrNotConfigured) {
					t.Fatalf("ConfiguredSecret on %s %s answered %v", method, address, err)
				}

				other := http.MethodPost
				if method == http.MethodPost {
					other = http.MethodGet
				}
				for _, refused := range []struct {
					ext, method string
				}{{key, other}, {"alfa", method}} {
					if refused.ext == key && slices.Contains(entries, refused.method+" "+pattern) {
						continue // both methods are listed: CloudNativePG's statement
					}
					sink := &revealSink{}
					s, fake := hostRevealServer(t, allowSecrets, sink)
					req := httptest.NewRequest(refused.method, address, nil).WithContext(asMCP())
					if value, err := s.hostFor(refused.ext).Reveal(req, "prod", "shop", "db", "password"); !errors.Is(err, errMCPReveal) ||
						value != "" || readTheSecret(fake) || len(sink.records(t)) != 0 {
						t.Errorf("Reveal by %s on %s %s answered %q, %v", refused.ext, refused.method, address, value, err)
					}
					if _, err := s.hostFor(refused.ext).ConfiguredSecret(req, "prod", "shop", "db", "password"); !errors.Is(err, errMCPReveal) {
						t.Errorf("ConfiguredSecret by %s on %s %s answered %v", refused.ext, refused.method, address, err)
					}
				}
			})
		}
	}
	if routes != 13 {
		t.Fatalf("%d credential routes; the decision of 2026-12-07 names 13", routes)
	}
}

// No command runs and no tool container is added for an MCP session,
// whatever route asks: CloudNativePG's lag, which runs psql, included.
func TestAnMCPSessionRunsNoCommand(t *testing.T) {
	s, fake := hostRevealServer(t, allowSecrets, &revealSink{})
	req := httptest.NewRequest(http.MethodGet, "/x/prod/cnpg/clusters/db/pg/lag", nil).WithContext(asMCP())
	q := extension.ExecQuery{Namespace: "db", Pod: "pg-1", Container: "postgres", Command: []string{"psql", "-c", "select 1"}}
	if _, err := s.hostFor("cnpg").Exec(req, "prod", q); !errors.Is(err, errMCPExec) || !errors.Is(err, extension.ErrDenied) {
		t.Errorf("Exec answered %v", err)
	}
	if _, err := s.hostFor("cnpg").(extension.ExecStreamer).ExecStream(req, "prod", q, &strings.Builder{}, 1<<10); !errors.Is(err, errMCPExec) {
		t.Errorf("ExecStream answered %v", err)
	}
	if _, err := s.hostFor("runtime").Tools(req, "prod", extension.ToolQuery{}); !errors.Is(err, errMCPExec) {
		t.Errorf("Tools answered %v", err)
	}
	if got := fake.asked(); len(got) != 0 {
		t.Errorf("the cluster was asked %v", got)
	}
}

// A reveal on a credential route made for an MCP session says so, in both
// its records and its log line; the same reveal for a window's session does
// not (#445).
func TestARevealForAnMCPSessionIsMarkedAndOneForAWindowIsNot(t *testing.T) {
	const address = "/x/prod/cnpg/clusters/db/pg/tables"
	for _, c := range []struct {
		session string
		ctx     context.Context
		marked  bool
	}{
		{"mcp", asMCP(), true},
		{"window", identity.With(context.Background(), identity.Who{Name: "operator", Method: identity.Launch, Window: true}), false},
		{"sso", identity.With(context.Background(), alice), false},
	} {
		t.Run(c.session, func(t *testing.T) {
			logged := captureLog(t)
			sink := &revealSink{}
			s, _ := hostRevealServer(t, allowSecrets, sink)
			req := httptest.NewRequest(http.MethodGet, address, nil).WithContext(c.ctx)
			if _, err := s.hostFor("cnpg").Reveal(req, "prod", "shop", "db", "password"); err != nil {
				t.Fatal(err)
			}
			records := sink.records(t)
			if len(records) != 2 {
				t.Fatalf("%d records: %s", len(records), sink.buf.String())
			}
			for _, r := range records {
				if r.Act != audit.Reveal || r.MCP != c.marked {
					t.Errorf("record %+v, want mcp %v", r, c.marked)
				}
			}
			if got := strings.Contains(sink.buf.String(), `"mcp":true`); got != c.marked {
				t.Errorf("the records carry mcp: %v, want %v\n%s", got, c.marked, sink.buf.String())
			}
			line := ""
			for _, l := range strings.Split(logged.String(), "\n") {
				if strings.Contains(l, "reveal: ") {
					line = l
				}
			}
			if line == "" || strings.Contains(line, " mcp=true") != c.marked {
				t.Errorf("the log line %q, want mcp=true %v", line, c.marked)
			}
		})
	}
}

// The console's own read on a person's behalf (ConfiguredSecret: Argo CD's
// token, KubeCron's) says `via=console` and carries `mcp=true` only when the
// person is a session of `kubetower mcp`.
func TestAConsoleReadsLineIsMarkedForAnMCPSessionOnly(t *testing.T) {
	for _, c := range []struct {
		session string
		ctx     context.Context
		marked  bool
	}{
		{"mcp", asMCP(), true},
		{"sso", identity.With(context.Background(), alice), false},
		{"nobody", context.Background(), false},
	} {
		logged := captureLog(t)
		said := revealSaid{ctx: c.ctx, s: &Server{}, cluster: "prod", key: "token", ext: "argocd", console: true,
			attrs: access.Attributes{Verb: "get", Resource: "secrets", Namespace: "argocd", Name: "argocd-token"}}
		said.line(access.Allowed, "ok", "")
		line := logged.String()
		if !strings.Contains(line, " via=console") || strings.Contains(line, " mcp=true") != c.marked {
			t.Errorf("%s: the console's line %q, want mcp=true %v", c.session, line, c.marked)
		}
	}
}

// registerCredentialFixture registers, once, a fixture under the key of an
// extension whose credential routes mcpgate lists, configured as every
// fixture is (the Secret shop/db): the routes are matched by key, and the
// configuration by the registered extension.
var registerCredentialFixture = sync.OnceValue(func() error {
	return registry.Register(fixtureExtension{key: "argocd", label: "Credential fixture"})
})

// The console's read on an MCP session's behalf, driven through the MCP gate
// to ConfiguredSecret on Argo CD's credential route (`GET /resource`) with a
// configuration naming the Secret: the gate lets the request through, the
// value is read, and its line says `via=console`, `mcp=true` and who asked.
// The same read for a browser session's says who asked and no `mcp=true`.
func TestTheConsolesReadOnACredentialRouteIsMarkedForAnMCPSession(t *testing.T) {
	if err := registerCredentialFixture(); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		session string
		ctx     context.Context
		marked  bool
	}{
		{"mcp", asMCP(), true},
		{"browser", identity.With(context.Background(), alice), false},
	} {
		t.Run(c.session, func(t *testing.T) {
			logged := processLog(t)
			s, fake, _ := configuredServer(t, consoleOnly, false, &revealSink{})
			var value string
			var err error
			ran := false
			gate := mcpgate.New(func() bool { return true }, audit.New(&bytes.Buffer{}), nil)
			route := gate.Wrap(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				ran = true
				value, err = s.hostFor("argocd").ConfiguredSecret(r, "prod", "shop", "db", "password")
			}))
			rec := httptest.NewRecorder()
			route.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/x/prod/argocd/resource", nil).WithContext(c.ctx))
			if !ran {
				t.Fatalf("the MCP gate answered %d %s; want the route to run", rec.Code, rec.Body.String())
			}
			if err != nil || value != "hunter2" || len(askedFor(fake, "/secrets/db")) == 0 {
				t.Fatalf("ConfiguredSecret answered %q, %v", value, err)
			}
			line := ""
			for _, l := range strings.Split(logged.String(), "\n") {
				if strings.Contains(l, "reveal: ") && strings.Contains(l, " via=console") {
					line = l
				}
			}
			if line == "" || strings.Contains(line, " mcp=true") != c.marked {
				t.Errorf("the console's line %q, want mcp=true %v\n%s", line, c.marked, logged.String())
			}
			if who := identity.Fields(c.ctx); who == "" || !strings.Contains(line, who) {
				t.Errorf("the console's line %q does not say who asked (%q)", line, who)
			}
		})
	}
}
