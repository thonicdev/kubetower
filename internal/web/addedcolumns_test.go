package web

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/thonicdev/kubetower/internal/api"
	"github.com/thonicdev/kubetower/internal/cluster/clustertest"
)

// #232 end to end through the real list read: custom columns projected from a
// cluster's Deployments, an extension's column arranged with them, a Secret's
// values refused before anything is read, and the field tree - all over a fake
// API server that records every request, so "nothing is written" is read back
// rather than assumed.

// A fictional Secret's values, as they would travel: none may appear in any
// answer below.
const (
	lastApplied = "kubectl.kubernetes.io/last-applied-configuration"
	secretB64   = "ZmljdGlvbmFs"
	secretToken = "fictional-token-7f3a"
)

const (
	pullField  = "value:.spec.template.spec.containers[*].imagePullPolicy"
	envField   = "count:.spec.template.spec.containers[*].env"
	probeField = "present:.spec.template.spec.containers[*].readinessProbe"
)

// recordingCluster serves fictional Deployments and Secrets and remembers what
// was asked of it.
type recordingCluster struct {
	mu    sync.Mutex
	asked []string
}

func (c *recordingCluster) requests() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.asked...)
}

func fictionalDeployment(name string, env bool, probes ...bool) appsv1.Deployment {
	var containers []corev1.Container
	for i, probed := range probes {
		container := corev1.Container{
			Name:            []string{"app", "envoy"}[i],
			Image:           "registry.example/" + name + ":1.4",
			ImagePullPolicy: []corev1.PullPolicy{corev1.PullIfNotPresent, corev1.PullAlways}[i],
		}
		if env && i == 0 {
			container.Env = []corev1.EnvVar{{Name: "MODE", Value: "fictional"}, {Name: "LEVEL", Value: "info"}}
		}
		if probed {
			container.ReadinessProbe = &corev1.Probe{ProbeHandler: corev1.ProbeHandler{
				HTTPGet: &corev1.HTTPGetAction{Path: "/ready"}}}
		}
		containers = append(containers, container)
	}
	return appsv1.Deployment{
		TypeMeta: metav1.TypeMeta{Kind: "Deployment", APIVersion: "apps/v1"},
		ObjectMeta: metav1.ObjectMeta{
			Name: name, Namespace: "shop",
			Annotations:   map[string]string{lastApplied: `{"kind":"Deployment","note":"last-applied-marker"}`},
			ManagedFields: []metav1.ManagedFieldsEntry{{Manager: "kubectl-client-side-apply", Operation: "Update"}},
		},
		Spec: appsv1.DeploymentSpec{Template: corev1.PodTemplateSpec{
			Spec: corev1.PodSpec{Containers: containers}}},
	}
}

func (c *recordingCluster) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	c.mu.Lock()
	c.asked = append(c.asked, r.Method+" "+r.URL.Path)
	c.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	switch {
	case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/deployments"):
		_ = json.NewEncoder(w).Encode(appsv1.DeploymentList{
			TypeMeta: metav1.TypeMeta{Kind: "DeploymentList", APIVersion: "apps/v1"},
			Items: []appsv1.Deployment{
				fictionalDeployment("cart", false, true, false),
				fictionalDeployment("ledger", true, true),
				fictionalDeployment("storefront", true, false),
			},
		})
	case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/secrets"):
		_ = json.NewEncoder(w).Encode(corev1.SecretList{
			TypeMeta: metav1.TypeMeta{Kind: "SecretList", APIVersion: "v1"},
			Items: []corev1.Secret{{
				ObjectMeta: metav1.ObjectMeta{
					Name: "creds", Namespace: "shop",
					// What `kubectl apply` leaves: the whole object again, its data
					// included, and an annotation holding a credential.
					Annotations: map[string]string{
						lastApplied:         `{"apiVersion":"v1","data":{"password":"` + secretB64 + `"},"kind":"Secret"}`,
						"example.com/token": secretToken,
					},
					ManagedFields: []metav1.ManagedFieldsEntry{{Manager: "kubectl-client-side-apply", Operation: "Update"}},
				},
				Type: corev1.SecretTypeOpaque,
				Data: map[string][]byte{"password": []byte("fictional")},
			}},
		})
	default:
		http.NotFound(w, r)
	}
}

func recordedServer(t *testing.T) (*Server, *recordingCluster) {
	t.Helper()
	t.Setenv("KT_IN_CONTAINER", "0")
	fake := &recordingCluster{}
	served := clustertest.Serve(t, "prod", fake)
	return serverOver(t, served.Kubeconfig), fake
}

func columnByKey(t *testing.T, page api.ListPage, key string) api.Column {
	t.Helper()
	for _, column := range page.Columns {
		if column.Key == key {
			return column
		}
	}
	t.Fatalf("no column %q in %v", key, pageKeys(page))
	return api.Column{}
}

func pageKeys(page api.ListPage) []string {
	var out []string
	for _, column := range page.Columns {
		out = append(out, column.Key)
	}
	return out
}

func cellOfRow(t *testing.T, page api.ListPage, name, key string) api.Cell {
	t.Helper()
	for _, row := range page.Rows {
		if row.Name == name {
			return row.Cells[key]
		}
	}
	t.Fatalf("no row %q", name)
	return api.Cell{}
}

// onlyReads fails on any request that is not a GET: nothing here may write.
// An access review is the one POST allowed: it is a question the API server
// answers and keeps nowhere, asked before the console offers a verb.
func onlyReads(t *testing.T, fake *recordingCluster) {
	t.Helper()
	asked := fake.requests()
	if len(asked) == 0 {
		t.Fatal("the cluster was asked nothing")
	}
	for _, request := range asked {
		if request == "POST /apis/authorization.k8s.io/v1/selfsubjectaccessreviews" {
			continue
		}
		if !strings.HasPrefix(request, "GET ") {
			t.Errorf("%s: a custom column's read wrote to the cluster", request)
		}
	}
}

func TestAListReadProjectsCustomColumnsBeforeAge(t *testing.T) {
	server, fake := recordedServer(t)
	page, fail := apiReads{server}.ListResources(context.Background(), api.ListQuery{
		Cluster: "prod", Kind: "deployments", Fields: []string{pullField, envField, probeField},
	})
	if fail != nil {
		t.Fatalf("the list failed: %+v", fail.Reason)
	}
	onlyReads(t, fake)

	pull := columnByKey(t, page, "f:"+pullField)
	if pull.Label != "imagePullPolicy" || pull.Field == nil || pull.Field.Render != "value" || !pull.Visible {
		t.Errorf("the pull policy column = %+v, want its field's name, its field, shown", pull)
	}
	if env := columnByKey(t, page, "f:"+envField); env.Align != "end" {
		t.Errorf("a count is aligned %q, want end", env.Align)
	}
	age := -1
	for _, column := range page.Columns {
		if column.Label == "Age" {
			age = column.Order
		}
	}
	for _, field := range []string{pullField, envField, probeField} {
		if got := columnByKey(t, page, "f:"+field).Order; got >= age {
			t.Errorf("%s is drawn at %d, after Age at %d; a new column goes before Age", field, got, age)
		}
	}

	for _, want := range []struct{ row, field, text, tone string }{
		{"ledger", pullField, "IfNotPresent", ""},
		{"ledger", envField, "2", ""},
		{"ledger", probeField, "✓", "ok"},
		{"cart", envField, "—", ""},
		{"cart", probeField, "1/2", "warn"},
		{"storefront", probeField, "—", ""},
	} {
		got := cellOfRow(t, page, want.row, "f:"+want.field)
		if got.Text != want.text || got.Tone != want.tone {
			t.Errorf("%s / %s = %q (%s), want %q (%s)", want.row, want.field, got.Text, got.Tone, want.text, want.tone)
		}
	}
	if hint := cellOfRow(t, page, "cart", "f:"+probeField).Hint; hint != "app: ✓\nenvoy: —" {
		t.Errorf("a partial presence says %q on hover, want each container", hint)
	}
}

func TestAFieldUnderASecretsDataIsRefusedBeforeAnyRead(t *testing.T) {
	server, fake := recordedServer(t)
	for _, field := range []string{"value:.data.password", "count:.stringData", "value:..password", "present:.data"} {
		_, fail := apiReads{server}.ListResources(context.Background(), api.ListQuery{
			Cluster: "prod", Kind: "secret", Fields: []string{field},
		})
		if !fail.Invalid() {
			t.Errorf("%s on Secrets answered %+v, want a bad request", field, fail)
		}
	}
	if asked := fake.requests(); len(asked) != 0 {
		t.Errorf("a refused field still read the cluster: %v", asked)
	}
	page, fail := apiReads{server}.ListResources(context.Background(), api.ListQuery{
		Cluster: "prod", Kind: "secrets", Fields: []string{"value:.type"},
	})
	if fail != nil {
		t.Fatalf("a Secret's type was refused: %+v", fail.Reason)
	}
	if got := cellOfRow(t, page, "creds", "f:value:.type").Text; got != "Opaque" {
		t.Errorf("a Secret's type reads %q", got)
	}
	if _, fail := (apiReads{server}).ListResources(context.Background(), api.ListQuery{
		Cluster: "prod", Kind: "deployments", Fields: []string{"value:spec"},
	}); !fail.Invalid() {
		t.Errorf("a field that does not parse answered %+v", fail)
	}
}

func TestAnExtensionsColumnIsArrangedWithTheOthers(t *testing.T) {
	server, _ := recordedServer(t)
	reads, prefs := apiReads{server}, apiPrefs{server}
	const warnings = "x.events.warnings"
	ask := api.ListQuery{Cluster: "prod", Kind: "deployments", Extras: []string{warnings, "not-an-extra"}}

	page, fail := reads.ListResources(context.Background(), ask)
	if fail != nil {
		t.Fatalf("the list failed: %+v", fail.Reason)
	}
	column := columnByKey(t, page, warnings)
	if !column.Visible || column.Field != nil {
		t.Errorf("the extension's column = %+v", column)
	}
	if len(page.Columns) != len(declaredColumns("deployments"))+1 {
		t.Errorf("columns %v: a key that is not an extension's became a column", pageKeys(page))
	}
	for _, row := range page.Rows {
		if _, ok := row.Cells[warnings]; ok {
			t.Error("the server drew a cell of an extension's column; the browser draws those")
		}
	}

	ready := columnByKey(t, page, "ready-2")
	if err := prefs.SetColumnPlace("deployments", warnings, ready.Key, true); err != nil {
		t.Fatalf("placing %s after Ready: %v", warnings, err)
	}
	if err := prefs.SetColumnLabel("deployments", warnings, "Warnings"); err != nil {
		t.Fatalf("renaming %s: %v", warnings, err)
	}
	page, _ = reads.ListResources(context.Background(), ask)
	if got := columnByKey(t, page, warnings); got.Order != ready.Order+1 || got.Label != "Warnings" {
		t.Errorf("after the drag and the rename %s = order %d label %q, want %d and Warnings", warnings, got.Order, got.Label, ready.Order+1)
	}
	if err := prefs.SetColumnVisible("deployments", warnings, false); err != nil {
		t.Fatalf("hiding %s: %v", warnings, err)
	}
	page, _ = reads.ListResources(context.Background(), ask)
	if columnByKey(t, page, warnings).Visible {
		t.Error("hidden in the Columns menu, still drawn")
	}
}

func TestCustomColumnsAreKeptAndRenamedThroughThePreferences(t *testing.T) {
	server, _ := recordedServer(t)
	reads, prefs := apiReads{server}, apiPrefs{server}
	if err := prefs.AddColumnField("deployments", envField, "Env"); err != nil {
		t.Fatalf("AddColumnField: %v", err)
	}
	if err := prefs.AddColumnField("secrets", "value:.data.password", ""); err == nil {
		t.Error("a Secret's value was kept as a custom column")
	}
	if err := prefs.AddColumnField("deployments", "colour:.spec", ""); err == nil {
		t.Error("a field that does not parse was kept")
	}
	kept := prefs.Preferences().Columns.Kinds["deployments"]
	if len(kept.Fields) != 1 || kept.Fields[0].Render != "count" || !strings.HasSuffix(kept.Fields[0].Path, "[*].env") {
		t.Fatalf("the preferences carry %+v, want the one field to send on each read", kept.Fields)
	}

	image := ""
	page, _ := reads.ListResources(context.Background(), api.ListQuery{Cluster: "prod", Kind: "deployments", Fields: []string{envField}})
	for _, column := range page.Columns {
		if column.Label == "Image" {
			image = column.Key
		}
	}
	if err := prefs.SetColumnLabel("deployments", image, "Images"); err != nil {
		t.Fatalf("renaming a declared column: %v", err)
	}
	if err := prefs.SetColumnVisible("deployments", image, false); err != nil {
		t.Fatalf("hiding Image: %v", err)
	}
	page, _ = reads.ListResources(context.Background(), api.ListQuery{Cluster: "prod", Kind: "deployments", Fields: []string{envField}})
	got := columnByKey(t, page, image)
	if got.Label != "Images" || got.Original != "Image" || got.Visible {
		t.Errorf("Image = %+v, want renamed, its own heading offered back, hidden", got)
	}
	env := columnByKey(t, page, "f:"+envField)
	if env.Label != "Env" || env.Original != "env" {
		t.Errorf("the custom column = label %q original %q, want Env over env", env.Label, env.Original)
	}

	if err := prefs.SetColumnLabel("deployments", image, ""); err != nil {
		t.Fatal(err)
	}
	if err := prefs.RemoveColumnField("deployments", "f:"+envField); err != nil {
		t.Fatalf("RemoveColumnField: %v", err)
	}
	if got := prefs.Preferences().Columns.Kinds["deployments"].Fields; len(got) != 0 {
		t.Errorf("after removal the preferences still carry %+v", got)
	}
	page, _ = reads.ListResources(context.Background(), api.ListQuery{Cluster: "prod", Kind: "deployments"})
	if got := columnByKey(t, page, image); got.Label != "Image" || got.Original != "" {
		t.Errorf("Image back to its own heading = %+v", got)
	}
}

func TestTheFieldTreeIsTheUnionOfTheObjectsWithNoValue(t *testing.T) {
	server, fake := recordedServer(t)
	tree, fail := apiReads{server}.Fields(context.Background(), api.FieldsQuery{
		Cluster: "prod", Kind: "deployments", Preview: pullField,
	})
	if fail != nil {
		t.Fatalf("the tree failed: %+v", fail.Reason)
	}
	onlyReads(t, fake)
	if tree.Sampled != 3 || tree.Of != 3 {
		t.Errorf("sampled %d of %d, want 3 of 3", tree.Sampled, tree.Of)
	}
	found := map[string]api.FieldNode{}
	var walk func([]api.FieldNode)
	walk = func(nodes []api.FieldNode) {
		for _, node := range nodes {
			found[node.Path] = node
			walk(node.Children)
		}
	}
	walk(tree.Fields)
	if probe := found[".spec.template.spec.containers[*].readinessProbe"]; probe.Seen != 2 || probe.Type != "object" {
		t.Errorf("readinessProbe = %+v, want seen on 2 of 3", probe)
	}
	if env := found[".spec.template.spec.containers[*].env"]; env.Seen != 2 || env.Type != "array" {
		t.Errorf("env = %+v", env)
	}
	wire, _ := json.Marshal(tree.Fields)
	if strings.Contains(string(wire), "fictional") || strings.Contains(string(wire), "registry.example") {
		t.Errorf("the tree carries a value: %s", wire)
	}
	if len(tree.Preview) != 3 || tree.Preview[0].Text == "" {
		t.Errorf("preview = %+v, want the first three cells", tree.Preview)
	}

	secrets, fail := apiReads{server}.Fields(context.Background(), api.FieldsQuery{
		Cluster: "prod", Kind: "secrets", Preview: "value:.type",
	})
	if fail != nil {
		t.Fatalf("a Secret's tree failed: %+v", fail.Reason)
	}
	if len(secrets.Preview) != 0 {
		t.Errorf("a Secret's preview = %+v, want none", secrets.Preview)
	}
	for _, node := range secrets.Fields {
		if node.Name == "data" || node.Name == "stringData" {
			t.Errorf("a Secret's tree offers %s", node.Name)
		}
	}
}

// leaks says an answer carries a value of the fictional Secret: its data, in
// base64 or in clear, or its token annotation.
func leaks(t *testing.T, answer any) bool {
	t.Helper()
	wire, err := json.Marshal(answer)
	if err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{secretB64, "fictional\"", secretToken} {
		if strings.Contains(string(wire), value) {
			t.Logf("the answer carries %q: %s", value, wire)
			return true
		}
	}
	return false
}

// A second template block could read `.data` past the Secret check. Each form
// is refused before the cluster is asked, and nothing of the Secret comes
// back.
func TestATemplateInjectionNeverReadsASecret(t *testing.T) {
	server, fake := recordedServer(t)
	for _, field := range []string{
		"value:.metadata.name}{.data.password",
		"value:{.metadata.name}{.data.password}",
		"value:.metadata.name}{$.data.password",
		"present:.type}{.data",
	} {
		page, fail := apiReads{server}.ListResources(context.Background(), api.ListQuery{
			Cluster: "prod", Kind: "secrets", Fields: []string{field},
		})
		if !fail.Invalid() {
			t.Errorf("%s answered %+v, want a bad request", field, fail)
		}
		if leaks(t, page) {
			t.Errorf("%s: the page carries a Secret's value", field)
		}
		if err := (apiPrefs{server}).AddColumnField("secrets", field, ""); err == nil {
			t.Errorf("%s was kept as a custom column", field)
		}
	}
	if asked := fake.requests(); len(asked) != 0 {
		t.Errorf("a refused field still read the cluster: %v", asked)
	}
}

// The review of #255: `.metadata` read off the raw object gave last-applied,
// the whole Secret again, and its annotations in clear. A custom column reads
// what the Details tab shows: no managedFields, no last-applied, a Secret's
// annotation values masked.
func TestASecretsMetadataIsReadAsTheDrawerShowsIt(t *testing.T) {
	server, _ := recordedServer(t)
	fields := []string{
		"value:.metadata",
		"value:.metadata.annotations",
		`value:.metadata.annotations['kubectl\.kubernetes\.io/last-applied-configuration']`,
		"value:.metadata.annotations.kubectl\\.kubernetes\\.io/last-applied-configuration",
		"value:.metadata.annotations['example\\.com/token']",
		"count:.metadata.annotations",
		"present:.metadata.managedFields",
	}
	page, fail := apiReads{server}.ListResources(context.Background(), api.ListQuery{
		Cluster: "prod", Kind: "secrets", Fields: fields,
	})
	if fail != nil {
		t.Fatalf("the list failed: %+v", fail.Reason)
	}
	if leaks(t, page) {
		t.Fatal("a custom column on a Secret's metadata carries one of its values")
	}
	row := func(field string) string { return cellOfRow(t, page, "creds", "f:"+field).Text }
	if got := row(fields[4]); got != "<masked>" {
		t.Errorf("a Secret's annotation reads %q, want it masked as the drawer masks it", got)
	}
	if got := row(fields[2]); got != "—" {
		t.Errorf("last-applied reads %q, want the dash: it never leaves the process", got)
	}
	if got := row(fields[5]); got != "1" {
		t.Errorf("the annotations count %q, want the token alone", got)
	}
	if got := row(fields[6]); got != "—" {
		t.Errorf("managedFields reads %q, want the dash", got)
	}
}

func TestTheFieldTreeHoldsNoLastAppliedNorManagedFields(t *testing.T) {
	server, _ := recordedServer(t)
	tree, fail := apiReads{server}.Fields(context.Background(), api.FieldsQuery{
		Cluster: "prod", Kind: "secrets", Preview: "value:.metadata.annotations",
	})
	if fail != nil {
		t.Fatalf("the tree failed: %+v", fail.Reason)
	}
	if leaks(t, tree) {
		t.Fatal("a Secret's tree carries one of its values")
	}
	if len(tree.Preview) != 0 {
		t.Errorf("a Secret's preview = %+v", tree.Preview)
	}
	wire, _ := json.Marshal(tree)
	for _, held := range []string{"managedFields", "last-applied"} {
		if strings.Contains(string(wire), held) {
			t.Errorf("the tree names %s", held)
		}
	}

	// On another kind the preview reads the same safe object, every kind.
	for _, preview := range []string{
		`value:.metadata.annotations['kubectl\.kubernetes\.io/last-applied-configuration']`,
		"present:.metadata.managedFields",
		"count:.metadata.annotations",
	} {
		deployments, fail := apiReads{server}.Fields(context.Background(), api.FieldsQuery{
			Cluster: "prod", Kind: "deployments", Preview: preview,
		})
		if fail != nil {
			t.Fatalf("the tree failed: %+v", fail.Reason)
		}
		if len(deployments.Preview) == 0 {
			t.Fatalf("%s: no preview", preview)
		}
		for _, cell := range deployments.Preview {
			if cell.Text != "—" {
				t.Errorf("%s previews %q on %s, want the dash", preview, cell.Text, cell.Name)
			}
		}
	}
}

// At most 16 custom columns are projected; a 17th refuses the read before the
// cluster is asked, rather than drawing a list without some of them.
func TestASeventeenthFieldIsRefused(t *testing.T) {
	server, fake := recordedServer(t)
	var fields []string
	for i := range 17 {
		fields = append(fields, "value:.metadata.labels.l"+strings.Repeat("x", i))
	}
	if _, fail := (apiReads{server}).ListResources(context.Background(), api.ListQuery{
		Cluster: "prod", Kind: "deployments", Fields: fields,
	}); !fail.Invalid() {
		t.Errorf("17 fields answered %+v, want a bad request", fail)
	}
	if asked := fake.requests(); len(asked) != 0 {
		t.Errorf("a refused read still asked the cluster: %v", asked)
	}
	if _, fail := (apiReads{server}).ListResources(context.Background(), api.ListQuery{
		Cluster: "prod", Kind: "deployments", Fields: fields[:16],
	}); fail != nil {
		t.Errorf("16 fields answered %+v, want the list", fail)
	}
}

// Last-applied and managedFields are withheld on every kind, not on Secrets
// alone: on a Deployment they are the whole object again, and a ConfigMap's or
// a custom resource's can hold what its owner did not mean to list.
func TestEveryKindsLastAppliedIsWithheldFromACustomColumn(t *testing.T) {
	server, _ := recordedServer(t)
	fields := []string{
		`value:.metadata.annotations['kubectl\.kubernetes\.io/last-applied-configuration']`,
		"present:.metadata.managedFields",
	}
	page, fail := apiReads{server}.ListResources(context.Background(), api.ListQuery{
		Cluster: "prod", Kind: "deployments", Fields: fields,
	})
	if fail != nil {
		t.Fatalf("the list failed: %+v", fail.Reason)
	}
	for _, field := range fields {
		if got := cellOfRow(t, page, "ledger", "f:"+field).Text; got != "—" {
			t.Errorf("%s reads %q on a Deployment, want the dash", field, got)
		}
	}
}

// A custom column's cell the read did not reach in time is a state of its own
// on the wire - unreadable, with a timeout reason - where a field the object
// lacks is the plain em dash: an answer cut short does not read as an empty one.
func TestAnUnreadCustomCellIsNotAnAbsentField(t *testing.T) {
	server, _ := recordedServer(t)
	read := func() api.ListPage {
		t.Helper()
		page, fail := apiReads{server}.ListResources(context.Background(), api.ListQuery{
			Cluster: "prod", Kind: "deployments", Fields: []string{envField},
		})
		if fail != nil {
			t.Fatalf("the list failed: %+v", fail.Reason)
		}
		return page
	}

	absent := cellOfRow(t, read(), "cart", "f:"+envField)
	if absent.Text != "—" || absent.State != "" || absent.Reason != nil {
		t.Fatalf("a field the object lacks = %+v, want the plain em dash", absent)
	}

	was := projectionBudget
	projectionBudget = time.Nanosecond
	t.Cleanup(func() { projectionBudget = was })
	page := read()
	unread := 0
	for _, row := range page.Rows {
		cell := row.Cells["f:"+envField]
		if cell.State == "" {
			continue
		}
		unread++
		if cell.State != api.StateUnreadable || cell.Reason == nil ||
			cell.Reason.Code != api.CodeTimeout || cell.Reason.Message != notReadInTime || cell.Text != "—" {
			t.Errorf("%s: an unread cell = %+v, want unreadable, timeout, %q", row.Name, cell, notReadInTime)
		}
	}
	if unread != len(page.Rows)-1 {
		t.Errorf("%d of %d rows unread past a 1ns budget, want every row after the first", unread, len(page.Rows))
	}
}
