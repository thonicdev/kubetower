package overview

import (
	"context"
	"fmt"

	rbacv1 "k8s.io/api/rbac/v1"

	"github.com/thonicdev/kubetower/internal/access"
	"github.com/thonicdev/kubetower/internal/cluster"
	"github.com/thonicdev/kubetower/internal/resources"
)

const rbacGroup = "rbac.authorization.k8s.io"

// clusterAdmin is the role that may do everything.
const clusterAdmin = "cluster-admin"

// bootstrapped marks what the API server writes itself. Its bindings name the
// accounts of controllers a cluster may well not run.
const (
	bootstrapped = "kubernetes.io/bootstrapping"
	rbacDefaults = "rbac-defaults"
)

// AccessControlGroup reads the page of the menu's Access Control heading: the
// bindings to a role or for a ServiceAccount that does not exist. Only the
// bindings are read; of the roles and the accounts, their names.
func AccessControlGroup(ctx context.Context, gate *access.Gate, client *cluster.Client, scope resources.Scope, kinds []GroupKind) (Group, error) {
	var (
		roles, clusterRoles, accounts []resources.Named
		bindings                      []rbacv1.RoleBinding
		clusterBindings               []rbacv1.ClusterRoleBinding
	)
	g, err := readGroup(ctx, gate, client, scope, kinds, func(r resources.Reader, ns string) map[string]groupList {
		names := func(into *[]resources.Named, q resources.Question) groupList {
			where := func(n *resources.Named) string { return n.Namespace }
			if !q.Namespaced {
				where = nil
			}
			return shown(into, scope, where, func() ([]resources.Named, access.Visible, error) { return resources.Names(ctx, r, q) })
		}
		return map[string]groupList{
			"roles":           names(&roles, resources.InNamespace(rbacGroup, "v1", "roles", ns)),
			"clusterroles":    names(&clusterRoles, resources.ClusterScoped(rbacGroup, "v1", "clusterroles")),
			"serviceaccounts": names(&accounts, resources.InNamespace("", "v1", "serviceaccounts", ns)),
			"rolebindings": shown(&bindings, scope, func(b *rbacv1.RoleBinding) string { return b.Namespace },
				func() ([]rbacv1.RoleBinding, access.Visible, error) {
					return resources.Listed(ctx, r, resources.InNamespace(rbacGroup, "v1", "rolebindings", ns), all(),
						r.Clients.RbacV1().RoleBindings(ns).List, func(l *rbacv1.RoleBindingList) []rbacv1.RoleBinding { return l.Items })
				}),
			"clusterrolebindings": shown(&clusterBindings, scope, nil,
				func() ([]rbacv1.ClusterRoleBinding, access.Visible, error) {
					return resources.Listed(ctx, r, resources.ClusterScoped(rbacGroup, "v1", "clusterrolebindings"), all(),
						r.Clients.RbacV1().ClusterRoleBindings().List,
						func(l *rbacv1.ClusterRoleBindingList) []rbacv1.ClusterRoleBinding { return l.Items })
				}),
		}
	})
	if err != nil {
		return Group{}, err
	}

	exists := map[string]func(namespace, name string) bool{
		"roles": g.exists("roles", roles), "clusterroles": g.exists("clusterroles", clusterRoles), "serviceaccounts": g.exists("serviceaccounts", accounts),
	}
	// missing is what a binding names and the cluster does not have, the role first.
	missing := func(namespace string, labels map[string]string, role rbacv1.RoleRef, subjects []rbacv1.Subject) (word, detail string) {
		if labels[bootstrapped] == rbacDefaults {
			return "", ""
		}
		slug, in := "clusterroles", ""
		if role.Kind == "Role" {
			slug, in = "roles", namespace
		}
		if !exists[slug](in, role.Name) {
			return "no role", role.Kind + " " + role.Name + " not found"
		}
		for _, who := range subjects {
			if who.Kind != rbacv1.ServiceAccountKind || exists["serviceaccounts"](who.Namespace, who.Name) {
				continue
			}
			name := who.Name
			if who.Namespace != namespace {
				name = who.Namespace + "/" + name
			}
			return "no account", "ServiceAccount " + name + " not found"
		}
		return "", ""
	}
	// Neither list says since when the other side is gone: the rows have no date.
	g.answered("rolebindings", func(t *GroupTile) []Trouble {
		var found []Trouble
		for i := range bindings {
			b := &bindings[i]
			if word, detail := missing(b.Namespace, b.Labels, b.RoleRef, b.Subjects); word != "" {
				found = append(found, Trouble{Kind: "RoleBinding", Namespace: b.Namespace, Name: b.Name, Word: word, Detail: detail, Class: ClassWarn})
			}
		}
		t.Total, t.Wrong, t.Unread = len(bindings), byWord(found, rowWord), g.unreadBeside("roles", "clusterroles", "serviceaccounts")
		return found
	})
	g.answered("clusterrolebindings", func(t *GroupTile) []Trouble {
		var found []Trouble
		admins := 0
		for i := range clusterBindings {
			b := &clusterBindings[i]
			if b.RoleRef.Name == clusterAdmin {
				admins++
			}
			if word, detail := missing("", b.Labels, b.RoleRef, b.Subjects); word != "" {
				found = append(found, Trouble{Kind: "ClusterRoleBinding", Name: b.Name, Word: word, Detail: detail, Class: ClassWarn})
			}
		}
		t.Total, t.Wrong, t.Unread = len(clusterBindings), byWord(found, rowWord), g.unreadBeside("clusterroles", "serviceaccounts")
		if admins > 0 {
			t.Note = fmt.Sprintf("%d to %s", admins, clusterAdmin)
		}
		return found
	})
	for slug, list := range map[string][]resources.Named{"roles": roles, "clusterroles": clusterRoles, "serviceaccounts": accounts} {
		g.answered(slug, func(t *GroupTile) []Trouble {
			t.Total = len(list)
			return nil
		})
	}
	return g.done(), nil
}

// exists is whether an object is in a list, and true wherever the list cannot
// say that it is not.
func (g *groupReading) exists(slug string, list []resources.Named) func(namespace, name string) bool {
	held, in := make(map[resources.Named]bool, len(list)), map[string]bool{}
	for _, one := range list {
		held[one], in[one.Namespace] = true, true
	}
	return func(namespace, name string) bool {
		return held[resources.Named{Namespace: namespace, Name: name}] || !g.knows(slug, namespace, in)
	}
}

// unreadBeside is which of the lists a binding is judged by this page could not
// read, the first of them.
func (g *groupReading) unreadBeside(needs ...string) string {
	for _, slug := range needs {
		switch {
		case !g.unread(slug):
		case slug == "serviceaccounts":
			return "accounts not read"
		default:
			return "roles not read"
		}
	}
	return ""
}
