package cnpg

import (
	"net/http"
	"sort"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/thonicdev/kubetower/extension"
)

// Which role reads which database. A cluster whose databases are declared by
// `Database` resources, each owned by a role a `DatabaseRole` (or the
// cluster's `spec.managed.roles`) declares, keeps their tables from the
// bootstrap's owner: read as that owner, every such database looks empty. So
// a database declared that way is read as its own owner, through the Secret
// its role names; anything else keeps the bootstrap's chain (openSQL).

// DatabaseRoleKind is the operator's declarative role.
const DatabaseRoleKind = "databaseroles." + group

// declared is what the cluster's declarative objects say about its
// databases: each database's owner, each role's password Secret, and the
// databases in the order a person reads them. A refused or absent read
// leaves it empty, and the bootstrap's chain answers; unread then says why.
type declared struct {
	owners    map[string]string // database -> owner role
	secrets   map[string]string // role -> password Secret
	databases []string
	unread    []string
}

// Openable is one database a person may ask Connect to open.
type Openable struct {
	Name string `json:"name"`
	// Owner is the role a Database resource gives it, "" where none does.
	Owner string `json:"owner,omitempty"`
	// Bootstrap marks the cluster's own database, asked without a name: the
	// application Secret may name another (openSQL).
	Bootstrap bool `json:"bootstrap,omitempty"`
}

// defaultDatabase is the database the operator makes where the bootstrap
// names none.
const defaultDatabase = "app"

// openables lists the bootstrap's database and the declared ones, the one to
// open first at the head: the bootstrap's where its spec names one, else a
// declared one, as a shared cluster leaves the operator's default empty.
func openables(c *unstructured.Unstructured, owners map[string]string) []Openable {
	_, boot := bootstrapped(c.Object)
	if boot == "" {
		boot = defaultDatabase
	}
	own := Openable{Name: boot, Owner: owners[boot], Bootstrap: true}
	out := make([]Openable, 0, len(owners)+1)
	for db, owner := range owners {
		if db != boot {
			out = append(out, Openable{Name: db, Owner: owner})
		}
	}
	sort.Slice(out, func(a, b int) bool { return out[a].Name < out[b].Name })
	if _, declared := owners[boot]; declared || boot != defaultDatabase {
		return append([]Openable{own}, out...)
	}
	return append(out, own)
}

// declaredDatabase is the database a Database resource declares and its
// owner, "" for one it asks the operator to remove.
func declaredDatabase(o *unstructured.Unstructured) (name, owner string) {
	if str(o.Object, "spec", "ensure") == "absent" {
		return "", ""
	}
	return str(o.Object, "spec", "name"), str(o.Object, "spec", "owner")
}

// readDeclared reads the cluster's Database and DatabaseRole resources and
// its managed roles, in its namespace, as the person may.
func readDeclared(r *http.Request, h extension.Host, cluster string, k kinds, namespace, name string, c *unstructured.Unstructured) declared {
	d := declared{owners: map[string]string{}, secrets: map[string]string{}}
	if roles, ok := nested(c.Object, "spec", "managed", "roles").([]any); ok {
		for _, raw := range roles {
			role, _ := raw.(map[string]any)
			if role == nil || str(role, "ensure") == "absent" {
				continue
			}
			if n, s := str(role, "name"), str(role, "passwordSecret", "name"); n != "" && s != "" {
				d.secrets[n] = s
			}
		}
	}
	// A DatabaseRole is the operator's newer word for the same role, and
	// wins over a managed entry of that name.
	roles := readOwned(r, h, cluster, namespace, k, name, DatabaseRoleKind, MaxSmall, func(_ string, o *unstructured.Unstructured) {
		if str(o.Object, "spec", "ensure") == "absent" {
			return
		}
		if n, s := str(o.Object, "spec", "name"), str(o.Object, "spec", "passwordSecret", "name"); n != "" && s != "" {
			d.secrets[n] = s
		}
	})
	databases := readOwned(r, h, cluster, namespace, k, name, DatabaseKind, MaxSmall, func(_ string, o *unstructured.Unstructured) {
		if db, owner := declaredDatabase(o); db != "" {
			d.owners[db] = owner
			d.databases = append(d.databases, db)
		}
	})
	for _, s := range []Source{databases, roles} {
		if s.Note != "" && (s.State != "read" || !s.Complete) {
			d.unread = append(d.unread, s.Note)
		}
	}
	sort.Strings(d.databases)
	return d
}

// secretFor is the Secret the database is read through: its owner's, when a
// Database declares the database and a role declares that owner's password;
// "" otherwise.
func (d declared) secretFor(database string) string {
	owner := d.owners[database]
	if owner == "" {
		return ""
	}
	return d.secrets[owner]
}
