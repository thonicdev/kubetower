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
// leaves it empty, and the bootstrap's chain answers.
type declared struct {
	owners    map[string]string // database -> owner role
	secrets   map[string]string // role -> password Secret
	databases []string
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
	readOwned(r, h, cluster, namespace, k, name, DatabaseRoleKind, MaxSmall, func(_ string, o *unstructured.Unstructured) {
		if str(o.Object, "spec", "ensure") == "absent" {
			return
		}
		if n, s := str(o.Object, "spec", "name"), str(o.Object, "spec", "passwordSecret", "name"); n != "" && s != "" {
			d.secrets[n] = s
		}
	})
	readOwned(r, h, cluster, namespace, k, name, DatabaseKind, MaxSmall, func(_ string, o *unstructured.Unstructured) {
		if str(o.Object, "spec", "ensure") == "absent" {
			return
		}
		if db := str(o.Object, "spec", "name"); db != "" {
			d.owners[db] = str(o.Object, "spec", "owner")
			d.databases = append(d.databases, db)
		}
	})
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
