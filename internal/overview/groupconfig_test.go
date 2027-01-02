package overview

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	autoscalingv2 "k8s.io/api/autoscaling/v2"
	corev1 "k8s.io/api/core/v1"
	policyv1 "k8s.io/api/policy/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"

	"github.com/thonicdev/kubetower/internal/access"
	"github.com/thonicdev/kubetower/internal/access/accesstest"
	"github.com/thonicdev/kubetower/internal/cluster"
	"github.com/thonicdev/kubetower/internal/resources"
)

// The pages of the Configuration and Access Control headings.

// apiLists is an API server that answers the lists it holds, by resource, and
// remembers the ones it was asked for whole rather than as metadata.
type apiLists struct {
	held map[string][]metav1.Object
	// failing is the kind whose list the server does not answer.
	failing string

	mu    sync.Mutex
	asked map[string]bool
	whole map[string]bool
	paths []string
}

func (f *apiLists) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(r.URL.Path, "/")
	kind := parts[len(parts)-1]
	_, in, one := strings.Cut(r.URL.Path, "/namespaces/")
	in, _, _ = strings.Cut(in, "/")
	metadata := strings.Contains(r.Header.Get("Accept"), "as=PartialObjectMetadataList")
	f.mu.Lock()
	f.asked[kind] = true
	f.paths = append(f.paths, r.URL.Path)
	f.whole[kind] = f.whole[kind] || !metadata
	f.mu.Unlock()
	if kind == f.failing {
		http.Error(w, "no", http.StatusInternalServerError)
		return
	}
	items := []any{}
	for _, object := range f.held[kind] {
		if one && object.GetNamespace() != in {
			continue
		}
		if metadata {
			items = append(items, map[string]any{"metadata": map[string]any{"namespace": object.GetNamespace(), "name": object.GetName()}})
			continue
		}
		items = append(items, object)
	}
	answer := map[string]any{"metadata": map[string]any{}, "items": items}
	if metadata {
		answer["kind"], answer["apiVersion"] = "PartialObjectMetadataList", "meta.k8s.io/v1"
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(answer)
}

func holding(held map[string][]metav1.Object) *apiLists {
	return &apiLists{held: held, asked: map[string]bool{}, whole: map[string]bool{}}
}

type groupPage func(context.Context, *access.Gate, *cluster.Client, resources.Scope, []GroupKind) (Group, error)

var (
	configurationKinds = []GroupKind{
		{Slug: "configmaps", Question: resources.InNamespace("", "v1", "configmaps", "")},
		{Slug: "secrets", Question: resources.InNamespace("", "v1", "secrets", "")},
		{Slug: "resourcequotas", Question: resources.InNamespace("", "v1", "resourcequotas", "")},
		{Slug: "horizontalpodautoscalers", Question: resources.InNamespace("autoscaling", "v2", "horizontalpodautoscalers", "")},
		{Slug: "poddisruptionbudgets", Question: resources.InNamespace("policy", "v1", "poddisruptionbudgets", "")},
		{Slug: "priorityclasses", Question: resources.ClusterScoped("scheduling.k8s.io", "v1", "priorityclasses")},
	}
	accessControlKinds = []GroupKind{
		{Slug: "serviceaccounts", Question: resources.InNamespace("", "v1", "serviceaccounts", "")},
		{Slug: "clusterroles", Question: resources.ClusterScoped(rbacGroup, "v1", "clusterroles")},
		{Slug: "clusterrolebindings", Question: resources.ClusterScoped(rbacGroup, "v1", "clusterrolebindings")},
		{Slug: "roles", Question: resources.InNamespace(rbacGroup, "v1", "roles", "")},
		{Slug: "rolebindings", Question: resources.InNamespace(rbacGroup, "v1", "rolebindings", "")},
	}
)

// pageFrom reads a page for a person whose lists may answers for.
func pageFrom(t *testing.T, page groupPage, kinds []GroupKind, held *apiLists, may func(resource, namespace string) bool, chosen ...string) Group {
	t.Helper()
	server := httptest.NewServer(held)
	t.Cleanup(server.Close)
	clients, err := kubernetes.NewForConfig(&rest.Config{Host: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	gate := (&accesstest.Reviews{Answer: func(q accesstest.Question) (bool, error) {
		return may(q.Attributes.Resource, q.Attributes.Namespace), nil
	}}).Gate()
	got, err := page(context.Background(), gate, &cluster.Client{Context: "test", Clients: clients},
		resources.Scope{Chosen: chosen, All: func() []string { return []string{"billing", "shop"} }}, kinds)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func anyone(string, string) bool { return true }

func refusedTile(t *testing.T, g Group, slug string) bool {
	t.Helper()
	var refused *access.Refused
	return errors.As(tileOf(t, g, slug).Err, &refused)
}

func in(namespace, name string) metav1.ObjectMeta {
	return metav1.ObjectMeta{Namespace: namespace, Name: name}
}

func quota(name string, hard, used corev1.ResourceList) *corev1.ResourceQuota {
	return &corev1.ResourceQuota{ObjectMeta: in("billing", name), Status: corev1.ResourceQuotaStatus{Hard: hard, Used: used}}
}

func list(pairs ...string) corev1.ResourceList {
	out := corev1.ResourceList{}
	for i := 0; i < len(pairs); i += 2 {
		out[corev1.ResourceName(pairs[i])] = resource.MustParse(pairs[i+1])
	}
	return out
}

func scaler(name string, kind autoscalingv2.HorizontalPodAutoscalerConditionType, status corev1.ConditionStatus, reason string) *autoscalingv2.HorizontalPodAutoscaler {
	target, current := int32(70), int32(94)
	return &autoscalingv2.HorizontalPodAutoscaler{ObjectMeta: in("shop", name),
		Spec: autoscalingv2.HorizontalPodAutoscalerSpec{MaxReplicas: 6, Metrics: []autoscalingv2.MetricSpec{{Type: autoscalingv2.ResourceMetricSourceType,
			Resource: &autoscalingv2.ResourceMetricSource{Name: "cpu", Target: autoscalingv2.MetricTarget{AverageUtilization: &target}}}}},
		Status: autoscalingv2.HorizontalPodAutoscalerStatus{CurrentReplicas: 6,
			CurrentMetrics: []autoscalingv2.MetricStatus{{Type: autoscalingv2.ResourceMetricSourceType,
				Resource: &autoscalingv2.ResourceMetricStatus{Name: "cpu", Current: autoscalingv2.MetricValueStatus{AverageUtilization: &current}}}},
			Conditions: []autoscalingv2.HorizontalPodAutoscalerCondition{{Type: kind, Status: status, Reason: reason, LastTransitionTime: metav1.Now()}}}}
}

func budget(name string, generation int64, status policyv1.PodDisruptionBudgetStatus) *policyv1.PodDisruptionBudget {
	meta := in("shop", name)
	meta.Generation = generation
	return &policyv1.PodDisruptionBudget{ObjectMeta: meta, Status: status}
}

func configuration() *apiLists {
	return holding(map[string][]metav1.Object{
		"configmaps":      {&corev1.ConfigMap{ObjectMeta: in("shop", "settings")}, &corev1.ConfigMap{ObjectMeta: in("billing", "settings")}},
		"secrets":         {&corev1.Secret{ObjectMeta: in("shop", "token"), Data: map[string][]byte{"value": []byte("hidden")}}},
		"priorityclasses": {&corev1.Namespace{ObjectMeta: in("", "high")}},
		"resourcequotas": {
			quota("memory", list("requests.memory", "64Gi", "pods", "80"), list("requests.memory", "64Gi", "pods", "12")),
			quota("two", list("pods", "80", "services", "5"), list("pods", "80", "services", "6")),
			quota("units", list("requests.cpu", "1"), list("requests.cpu", "1000m")),
			quota("room", list("pods", "80"), list("pods", "79")),
			quota("forbids", list("services.nodeports", "0"), list("services.nodeports", "0")),
			quota("unmeasured", list("pods", "1"), nil),
		},
		"horizontalpodautoscalers": {
			scaler("blind", autoscalingv2.ScalingActive, corev1.ConditionFalse, "FailedGetResourceMetric"),
			scaler("full", autoscalingv2.ScalingLimited, corev1.ConditionTrue, "TooManyReplicas"),
			scaler("idle", autoscalingv2.ScalingLimited, corev1.ConditionTrue, "TooFewReplicas"),
			scaler("stopped", autoscalingv2.ScalingActive, corev1.ConditionFalse, "ScalingDisabled"),
			scaler("fine", autoscalingv2.ScalingActive, corev1.ConditionTrue, "ValidMetricFound"),
		},
		"poddisruptionbudgets": {
			budget("tight", 1, policyv1.PodDisruptionBudgetStatus{ObservedGeneration: 1, ExpectedPods: 2, CurrentHealthy: 2, DesiredHealthy: 2}),
			budget("loose", 1, policyv1.PodDisruptionBudgetStatus{ObservedGeneration: 1, ExpectedPods: 3, CurrentHealthy: 3, DesiredHealthy: 2, DisruptionsAllowed: 1}),
			budget("covers-nothing", 1, policyv1.PodDisruptionBudgetStatus{ObservedGeneration: 1}),
			budget("unseen", 2, policyv1.PodDisruptionBudgetStatus{ObservedGeneration: 1, ExpectedPods: 2, CurrentHealthy: 2, DesiredHealthy: 2}),
		},
	})
}

func TestTheConfigurationPageSaysWhatIsUsedUpStuckOrBlocking(t *testing.T) {
	got := pageFrom(t, ConfigurationGroup, configurationKinds, configuration(), anyone)
	want := map[string]string{
		"ResourceQuota billing/memory":       "requests.memory · 64 of 64 GiB",
		"ResourceQuota billing/two":          "pods · 80 of 80, and 1 more",
		"ResourceQuota billing/units":        "requests.cpu · 1 of 1",
		"HorizontalPodAutoscaler shop/blind": "FailedGetResourceMetric",
		"HorizontalPodAutoscaler shop/full":  "6 of 6 replicas · CPU 94 of 70 %",
		"PodDisruptionBudget shop/tight":     "2 healthy, 2 required",
	}
	if rows := details(got); !reflect.DeepEqual(rows, want) {
		t.Errorf("rows: %v; want %v", rows, want)
	}
	for slug, want := range map[string][]WrongCount{
		"resourcequotas":           {{3, "full", ClassBad}},
		"horizontalpodautoscalers": {{1, "not scaling", ClassBad}, {1, "at maximum", ClassWarn}},
		"poddisruptionbudgets":     {{1, "allow none", ClassWarn}},
	} {
		if tile := tileOf(t, got, slug); !reflect.DeepEqual(tile.Wrong, want) {
			t.Errorf("%s: %+v; want %+v", slug, tile.Wrong, want)
		}
	}
	for slug, want := range map[string]int{"configmaps": 2, "secrets": 1, "priorityclasses": 1, "resourcequotas": 6, "horizontalpodautoscalers": 5, "poddisruptionbudgets": 4} {
		if tile := tileOf(t, got, slug); tile.Err != nil || tile.Total != want {
			t.Errorf("%s: %+v; want %d", slug, tile, want)
		}
	}
	if got.Partial {
		t.Error("everything was read, and the page says it may hold more")
	}
}

func TestNoContentOfASecretOrAConfigMapIsAskedFor(t *testing.T) {
	for _, chosen := range [][]string{nil, {"shop"}, {"billing", "shop"}} {
		held := configuration()
		pageFrom(t, ConfigurationGroup, configurationKinds, held, anyone, chosen...)
		for _, kind := range []string{"secrets", "configmaps"} {
			if !held.asked[kind] || held.whole[kind] {
				t.Errorf("in %v, %s: asked %v, whole %v; want its metadata only", chosen, kind, held.asked[kind], held.whole[kind])
			}
		}
	}
}

func role(namespace, name string) *rbacv1.Role { return &rbacv1.Role{ObjectMeta: in(namespace, name)} }

func bound(namespace, name, kind, to string, accounts ...string) *rbacv1.RoleBinding {
	out := &rbacv1.RoleBinding{ObjectMeta: in(namespace, name), RoleRef: rbacv1.RoleRef{APIGroup: rbacGroup, Kind: kind, Name: to}}
	for _, account := range accounts {
		where, who, _ := strings.Cut(account, "/")
		out.Subjects = append(out.Subjects, rbacv1.Subject{Kind: "ServiceAccount", Namespace: where, Name: who})
	}
	return out
}

// boundEverywhere is bound, for the whole cluster.
func boundEverywhere(name, to string, accounts ...string) *rbacv1.ClusterRoleBinding {
	b := bound("", name, "ClusterRole", to, accounts...)
	return &rbacv1.ClusterRoleBinding{ObjectMeta: b.ObjectMeta, RoleRef: b.RoleRef, Subjects: b.Subjects}
}

func accessControl() *apiLists {
	people := bound("shop", "people", "Role", "reader")
	people.Subjects = []rbacv1.Subject{{Kind: "User", Name: "alice"}, {Kind: "Group", Name: "readers"}}
	builtIn := boundEverywhere("system:controller:ttl", "view", "kube-system/ttl-controller")
	builtIn.Labels = map[string]string{bootstrapped: rbacDefaults}
	return holding(map[string][]metav1.Object{
		"serviceaccounts": {&corev1.ServiceAccount{ObjectMeta: in("shop", "web")}, &corev1.ServiceAccount{ObjectMeta: in("billing", "pay")}},
		"clusterroles":    {&rbacv1.ClusterRole{ObjectMeta: in("", "view")}, &rbacv1.ClusterRole{ObjectMeta: in("", clusterAdmin)}},
		"roles":           {role("shop", "reader"), role("billing", "writer")},
		"rolebindings": {
			people,
			bound("shop", "fine", "Role", "reader", "shop/web", "billing/pay"),
			bound("shop", "cluster-role", "ClusterRole", "view", "shop/web"),
			bound("shop", "elsewhere", "Role", "writer", "shop/web"),
			bound("shop", "unmanned", "Role", "reader", "shop/web", "shop/gone"),
			bound("shop", "abroad", "Role", "reader", "billing/gone"),
		},
		"clusterrolebindings": {
			boundEverywhere("admins", clusterAdmin, "shop/web"),
			boundEverywhere("legacy", "metrics-v1", "shop/web"),
			builtIn,
		},
	})
}

var danglingBindings = map[string]string{
	"RoleBinding shop/elsewhere": "Role writer not found",
	"RoleBinding shop/unmanned":  "ServiceAccount gone not found",
	"RoleBinding shop/abroad":    "ServiceAccount billing/gone not found",
	"ClusterRoleBinding /legacy": "ClusterRole metrics-v1 not found",
}

func TestTheAccessControlPageSaysWhichBindingsLeadNowhere(t *testing.T) {
	held := accessControl()
	got := pageFrom(t, AccessControlGroup, accessControlKinds, held, anyone)
	if rows := details(got); !reflect.DeepEqual(rows, danglingBindings) {
		t.Errorf("rows: %v; want %v", rows, danglingBindings)
	}
	if tile := tileOf(t, got, "rolebindings"); tile.Total != 6 ||
		!reflect.DeepEqual(tile.Wrong, []WrongCount{{2, "no account", ClassWarn}, {1, "no role", ClassWarn}}) {
		t.Errorf("rolebindings: %+v", tile)
	}
	if tile := tileOf(t, got, "clusterrolebindings"); tile.Total != 3 || tile.Note != "1 to cluster-admin" {
		t.Errorf("clusterrolebindings: %+v", tile)
	}
	for slug, want := range map[string]int{"serviceaccounts": 2, "clusterroles": 2, "roles": 2} {
		if tile := tileOf(t, got, slug); tile.Err != nil || tile.Total != want || held.whole[slug] {
			t.Errorf("%s: %+v, asked whole %v; want %d from the metadata", slug, tile, held.whole[slug], want)
		}
	}
	// Two namespaces chosen show what is in them, the cluster's bindings with them.
	if two := pageFrom(t, AccessControlGroup, accessControlKinds, accessControl(), anyone, "billing", "shop"); !reflect.DeepEqual(details(two), danglingBindings) {
		t.Errorf("in both namespaces: %v; want %v", details(two), danglingBindings)
	}
	// One: an account of another was not looked for there.
	one := map[string]string{}
	for row, why := range danglingBindings {
		if row != "RoleBinding shop/abroad" {
			one[row] = why
		}
	}
	if shop := pageFrom(t, AccessControlGroup, accessControlKinds, accessControl(), anyone, "shop"); !reflect.DeepEqual(details(shop), one) {
		t.Errorf("in shop: %v; want %v", details(shop), one)
	}
}

// What could not be read is not what does not exist.
func TestAnUnreadRoleOrAccountIsNotAMissingOne(t *testing.T) {
	for _, tc := range []struct {
		refused string
		gone    []string
		note    string
	}{
		{"roles", []string{"RoleBinding shop/elsewhere"}, "roles not read"},
		{"clusterroles", []string{"ClusterRoleBinding /legacy"}, "roles not read"},
		{"serviceaccounts", []string{"RoleBinding shop/unmanned", "RoleBinding shop/abroad"}, "accounts not read"},
	} {
		want := map[string]string{}
		for row, why := range danglingBindings {
			want[row] = why
		}
		for _, row := range tc.gone {
			delete(want, row)
		}
		got := pageFrom(t, AccessControlGroup, accessControlKinds, accessControl(), func(resource, _ string) bool { return resource != tc.refused })
		if rows := details(got); !reflect.DeepEqual(rows, want) {
			t.Errorf("%s refused: %v; want %v", tc.refused, rows, want)
		}
		if !refusedTile(t, got, tc.refused) || !got.Partial {
			t.Errorf("%s refused: its tile is %+v, partial %v", tc.refused, tileOf(t, got, tc.refused), got.Partial)
		}
		if tile := tileOf(t, got, "rolebindings"); tile.Unread != tc.note {
			t.Errorf("%s refused: the tile says %q; want %q", tc.refused, tile.Unread, tc.note)
		}
		// A ClusterRoleBinding names no Role of a namespace.
		everywhere := tc.note
		if tc.refused == "roles" {
			everywhere = ""
		}
		if tile := tileOf(t, got, "clusterrolebindings"); tile.Unread != everywhere {
			t.Errorf("%s refused: the ClusterRoleBindings say %q; want %q", tc.refused, tile.Unread, everywhere)
		} else if tile.Note != "1 to cluster-admin" {
			t.Errorf("%s refused: the note is %q; who has cluster-admin is known all the same", tc.refused, tile.Note)
		}
	}
	// Accounts seen in one namespace say nothing of the others.
	got := pageFrom(t, AccessControlGroup, accessControlKinds, accessControl(), func(resource, namespace string) bool {
		return resource != "serviceaccounts" || namespace == "shop"
	})
	if _, accused := details(got)["RoleBinding shop/abroad"]; accused {
		t.Errorf("an account of a namespace nobody read is said missing: %v", details(got))
	}
	if _, found := details(got)["RoleBinding shop/unmanned"]; !found {
		t.Errorf("the account missing where the person may look is not said: %v", details(got))
	}
}

func TestAKindTheseTwoPagesMayNotListIsRefusedAndNeverZero(t *testing.T) {
	for _, tc := range []struct {
		page  groupPage
		kinds []GroupKind
		held  func() *apiLists
	}{{ConfigurationGroup, configurationKinds, configuration}, {AccessControlGroup, accessControlKinds, accessControl}} {
		for _, chosen := range [][]string{nil, {"shop"}, {"billing", "shop"}} {
			held := tc.held()
			got := pageFrom(t, tc.page, tc.kinds, held, func(string, string) bool { return false }, chosen...)
			for _, tile := range got.Tiles {
				if !refusedTile(t, got, tile.Slug) {
					t.Errorf("in %v, %s: total %d, error %v; want the refusal", chosen, tile.Slug, tile.Total, tile.Err)
				}
			}
			if !got.Partial || len(got.Trouble) != 0 {
				t.Errorf("in %v: partial %v, rows %v", chosen, got.Partial, details(got))
			}
		}
	}
}

func TestAChosenNodesTileSaysWhichNodesAreNotWell(t *testing.T) {
	node := func(name string, conditions ...corev1.NodeCondition) *corev1.Node {
		return &corev1.Node{ObjectMeta: metav1.ObjectMeta{Name: name}, Status: corev1.NodeStatus{Conditions: conditions}}
	}
	ready := corev1.NodeCondition{Type: corev1.NodeReady, Status: corev1.ConditionTrue}
	kinds := []GroupKind{{Slug: "nodes", Question: resources.ClusterScoped("", "v1", "nodes")}}
	page := pageFrom(t, ClusterKinds, kinds, holding(map[string][]metav1.Object{"nodes": {
		node("node-1", ready),
		node("node-2", corev1.NodeCondition{Type: corev1.NodeReady, Status: corev1.ConditionFalse}),
		node("node-3", ready, corev1.NodeCondition{Type: corev1.NodeMemoryPressure, Status: corev1.ConditionTrue}),
	}}), anyone)
	want := []WrongCount{{Count: 1, Word: "NotReady", Class: ClassBad}, {Count: 1, Word: "MemoryPressure", Class: ClassWarn}}
	if tile := page.Tiles[0]; tile.Total != 3 || !slices.Equal(tile.Wrong, want) {
		t.Errorf("%+v; want 3 nodes and %+v", tile, want)
	}
}

// Someone who may list in one namespace alone has the page of that namespace: it
// is asked for by its own path, and never through the whole cluster.
func TestOneNamespaceChosenIsReadByItsOwnPath(t *testing.T) {
	for _, tc := range []struct {
		page   groupPage
		kinds  []GroupKind
		held   *apiLists
		totals map[string]int
	}{
		{ConfigurationGroup, configurationKinds, configuration(), map[string]int{"configmaps": 1, "secrets": 1, "resourcequotas": 0, "horizontalpodautoscalers": 5, "poddisruptionbudgets": 4}},
		{AccessControlGroup, accessControlKinds, accessControl(), map[string]int{"serviceaccounts": 1, "roles": 1, "rolebindings": 6}},
	} {
		got := pageFrom(t, tc.page, tc.kinds, tc.held, func(_, namespace string) bool { return namespace == "shop" }, "shop")
		for slug, want := range tc.totals {
			if tile := tileOf(t, got, slug); tile.Err != nil || tile.Total != want {
				t.Errorf("%s: %+v; want %d", slug, tile, want)
			}
		}
		if len(tc.held.paths) == 0 {
			t.Error("nothing was asked")
		}
		for _, path := range tc.held.paths {
			if !strings.Contains(path, "/namespaces/shop/") {
				t.Errorf("%s was asked for; only shop was chosen, and only shop may be listed", path)
			}
		}
	}
}

func TestTwoNamespacesChosenLeaveOutTheThird(t *testing.T) {
	config, roles := configuration(), accessControl()
	stray := quota("stray", list("pods", "1"), list("pods", "1"))
	stray.Namespace = "media"
	config.held["resourcequotas"] = append(config.held["resourcequotas"], stray)
	roles.held["roles"] = append(roles.held["roles"], role("media", "stray"))
	roles.held["rolebindings"] = append(roles.held["rolebindings"], bound("media", "stray", "Role", "nowhere"))
	for _, tc := range []struct {
		page   groupPage
		kinds  []GroupKind
		held   *apiLists
		totals map[string]int
	}{
		{ConfigurationGroup, configurationKinds, config, map[string]int{"resourcequotas": 6}},
		{AccessControlGroup, accessControlKinds, roles, map[string]int{"roles": 2, "rolebindings": 6}},
	} {
		got := pageFrom(t, tc.page, tc.kinds, tc.held, anyone, "billing", "shop")
		for slug, want := range tc.totals {
			if tile := tileOf(t, got, slug); tile.Err != nil || tile.Total != want {
				t.Errorf("%s: %+v; want %d, without the one in media", slug, tile, want)
			}
		}
		for _, row := range got.Trouble {
			if row.Namespace == "media" {
				t.Errorf("%s %s is listed, and media was not chosen", row.Kind, row.Name)
			}
		}
	}
}

// The worst first, then the oldest; and each row since the cluster's own record.
func TestTheConfigurationRowsAreDatedAndTheWorstComesFirst(t *testing.T) {
	ago := func(hours int) metav1.Time {
		return metav1.NewTime(time.Now().Add(-time.Duration(hours) * time.Hour).Truncate(time.Second))
	}
	stuck, full, tight := ago(2), ago(5), ago(3)
	blind := scaler("blind", autoscalingv2.ScalingActive, corev1.ConditionFalse, "FailedGetResourceMetric")
	blind.Status.Conditions[0].LastTransitionTime = stuck
	limited := scaler("full", autoscalingv2.ScalingLimited, corev1.ConditionTrue, "TooManyReplicas")
	limited.Status.Conditions[0].LastTransitionTime = full
	held := budget("tight", 1, policyv1.PodDisruptionBudgetStatus{ObservedGeneration: 1, ExpectedPods: 2, CurrentHealthy: 2, DesiredHealthy: 2,
		Conditions: []metav1.Condition{{Type: policyv1.DisruptionAllowedCondition, Status: metav1.ConditionFalse, LastTransitionTime: tight}}})
	got := pageFrom(t, ConfigurationGroup, configurationKinds, holding(map[string][]metav1.Object{
		"resourcequotas":           {quota("memory", list("pods", "1"), list("pods", "1"))},
		"horizontalpodautoscalers": {limited, blind},
		"poddisruptionbudgets":     {held},
	}), anyone)
	want := []struct {
		name  string
		since time.Time
		age   string
	}{{"blind", stuck.Time, "2h"}, {"memory", time.Time{}, ""}, {"full", full.Time, "5h"}, {"tight", tight.Time, "3h"}}
	if len(got.Trouble) != len(want) {
		t.Fatalf("rows: %v; want %d", details(got), len(want))
	}
	for i, row := range got.Trouble {
		if row.Name != want[i].name || !row.Since.Equal(want[i].since) || row.Age != want[i].age {
			t.Errorf("row %d is %s since %v (%q); want %s since %v (%q)", i, row.Name, row.Since, row.Age, want[i].name, want[i].since, want[i].age)
		}
	}
}
