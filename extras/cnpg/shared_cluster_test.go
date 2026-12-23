package cnpg

import (
	"context"
	"crypto/tls"
	"net/http"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/thonicdev/kubetower/extension"
)

// sharedCluster is a cluster several applications share: its bootstrap makes
// the operator's default database, and each application has a Database, named
// after a resource with a dash, whose owner is a managed role with its Secret.
func sharedCluster() *fakeHost {
	h := sqlHost()
	role := func(name, secret string) map[string]any {
		return map[string]any{"name": name, "login": true, "passwordSecret": map[string]any{"name": secret}}
	}
	h.objects["clusters"] = nil
	h.add("clusters", pgCluster("db", "pg", 3, map[string]any{
		"bootstrap": map[string]any{"initdb": map[string]any{"database": "app", "owner": "app"}},
		"managed":   map[string]any{"roles": []any{role("web_shop", "db-web-shop"), role("crm", "db-crm")}},
	}, nil))
	for _, d := range [][2]string{{"web-shop", "web_shop"}, {"crm", "crm"}} {
		h.add("databases", map[string]any{"metadata": map[string]any{"namespace": "db", "name": d[0]},
			"spec": map[string]any{"cluster": map[string]any{"name": "pg"}, "name": d[1], "owner": d[1]}})
	}
	h.secrets = map[string]string{
		"db/pg-app#username": "app", "db/pg-app#password": "x", "db/pg-app#dbname": "app",
		"db/db-web-shop#username": "web_shop", "db/db-web-shop#password": "y", "db/db-web-shop#dbname": "web_shop",
		"db/db-crm#username": "crm", "db/db-crm#password": "z", "db/db-crm#dbname": "crm",
	}
	return h
}

const pgPath = "/x/kind/cnpg/clusters/db/pg"

func names(list []Openable) string {
	out := make([]string, len(list))
	for i, o := range list {
		out[i] = o.Name + "/" + o.Owner
		if o.Bootstrap {
			out[i] += "*"
		}
	}
	return strings.Join(out, " ")
}

// The page lists what Connect may open without reading a Secret: a declared
// database first where the bootstrap's is the operator's default, the
// bootstrap's first where its spec names one.
func TestTheClusterListsTheDatabasesToOpen(t *testing.T) {
	for name, c := range map[string]struct {
		set  func(h *fakeHost)
		want string
	}{
		"the default bootstrap beside declared ones": {func(*fakeHost) {}, "crm/crm web_shop/web_shop app/*"},
		"a bootstrap that names its database": {func(h *fakeHost) {
			h.objects["clusters"] = nil
			h.add("clusters", pgCluster("db", "pg", 3, map[string]any{"bootstrap": map[string]any{"initdb": map[string]any{"database": "shop"}}}, nil))
		}, "shop/* crm/crm web_shop/web_shop"},
		"no bootstrap": {func(h *fakeHost) {
			h.objects["clusters"] = nil
			h.add("clusters", pgCluster("db", "pg", 3, nil, nil))
		}, "crm/crm web_shop/web_shop app/*"},
		"the default, declared": {func(h *fakeHost) {
			h.add("databases", map[string]any{"metadata": map[string]any{"namespace": "db", "name": "app"},
				"spec": map[string]any{"cluster": map[string]any{"name": "pg"}, "name": "app", "owner": "crm"}})
		}, "app/crm* crm/crm web_shop/web_shop"},
		"one asked to be removed, and another cluster's": {func(h *fakeHost) {
			h.objects["databases"][0].Object["spec"].(map[string]any)["ensure"] = "absent"
			h.objects["databases"][1].Object["spec"].(map[string]any)["cluster"] = map[string]any{"name": "other"}
		}, "app/*"},
		"the Databases refused": {func(h *fakeHost) { h.listErr["databases"] = extension.ErrDenied }, "app/*"},
	} {
		t.Run(name, func(t *testing.T) {
			h := sharedCluster()
			c.set(h)
			rec := serveWith(t, testExtra(), h, pgPath)
			if got := names(decode[Detail](t, rec).Databases); rec.Code != http.StatusOK || got != c.want {
				t.Errorf("answered %d, databases %q, want %q", rec.Code, got, c.want)
			}
			if len(h.revealed) != 0 || len(h.forwarded) != 0 {
				t.Errorf("the page read %v and opened %v", h.revealed, h.forwarded)
			}
		})
	}
}

// Each database the page lists opens as its owner, for its tables and for the
// statistics.
func TestEveryListedDatabaseOpensAsItsOwner(t *testing.T) {
	for _, o := range decode[Detail](t, serveWith(t, testExtra(), sharedCluster(), pgPath)).Databases {
		for _, route := range []string{"/tables", "/stats"} {
			query := "?db=" + o.Name
			if o.Bootstrap {
				query = ""
			}
			var cred credential
			rec := serveWith(t, withDB(&fakeDB{}, &cred), sharedCluster(), pgPath+route+query)
			if rec.Code != http.StatusOK || cred.database != o.Name || cred.user != o.Name {
				t.Errorf("%s%s answered %d as %s on %s", route, query, rec.Code, cred.user, cred.database)
			}
		}
	}
}

// A refused list of the resources that name a database's owner is a note of
// the page, and the reason of the refusal that follows from it. An operator
// that does not serve them says nothing.
func TestAnUnreadDeclarationIsSaid(t *testing.T) {
	notOwner := func() CNPG {
		return withDB(&fakeDB{answers: answers{sqlTrust: rowsOf([]string{"false", "crm", "false"})}}, nil)
	}
	for _, resource := range []string{"databases", "databaseroles"} {
		h := sharedCluster()
		h.listErr[resource] = extension.ErrDenied
		note := "You may not list " + resource + "." + group + "."
		found := false
		for _, s := range decode[Detail](t, serveWith(t, testExtra(), h, pgPath)).Sources {
			found = found || s.Kind == resource+"."+group && s.State == "refused" && s.Note == note
		}
		if !found {
			t.Errorf("%s: the page does not say that it was refused", resource)
		}
		for _, route := range []string{"/tables", "/stats"} {
			// The operator lets only a declared database's owner connect to it.
			shut := testExtra()
			shut.dial = func(context.Context, string, credential, *tls.Config) (querier, error) {
				return nil, &pgconn.PgError{Code: "42501", Message: "permission denied for database"}
			}
			rec := serveWith(t, shut, h, pgPath+route+"?db=crm")
			if got := decode[problem](t, rec); got.Code != CodeDatabaseDenied || !strings.HasSuffix(got.Message, " crm. "+note) {
				t.Errorf("%s%s: answered %d %+v", resource, route, rec.Code, got)
			}
		}
		rec := serveWith(t, notOwner(), h, pgPath+"/tables?db=crm")
		if got := decode[problem](t, rec); rec.Code != http.StatusForbidden || got.Code != CodeNotOwner || !strings.HasSuffix(got.Message, ": not read. "+note) {
			t.Errorf("%s: answered %d %+v", resource, rec.Code, got)
		}
	}
	h := sharedCluster()
	h.reg.served[DatabaseRoleKind] = false
	if got := decode[problem](t, serveWith(t, notOwner(), h, pgPath+"/tables?db=crm")); !strings.HasSuffix(got.Message, ": not read.") {
		t.Errorf("nothing refused: %q", got.Message)
	}
}
