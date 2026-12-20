package apps

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"

	"github.com/thonicdev/kubetower/internal/access"
	"github.com/thonicdev/kubetower/internal/cluster"
	"github.com/thonicdev/kubetower/internal/resources"
	"github.com/thonicdev/kubetower/textutil"
)

// Whether a delivery tool would undo a Stop or a Start.
//
// An object Argo CD heals, or Flux reconciles, is put back to what its
// source says within minutes: a Stop that looks done and is quietly undone
// is worse than a refusal. So Stop and Start are refused, before anything is
// written, when an object they would write is
//
//   - Argo CD's, through an Application with `selfHeal`, unless that
//     Application ignores the field (`ignoreDifferences` naming
//     /spec/replicas, or /spec/suspend on a CronJob);
//   - Flux's, through a Kustomization or a HelmRelease that is not
//     suspended.
//
// An object is the tool's by the marks the tool writes on it: Argo CD's
// tracking annotation or its instance label, Flux's name and namespace
// labels. Argo CD's label tracking writes `app.kubernetes.io/instance`, the
// label Helm writes too: that one counts only once the Application it names
// lists the object in its status.resources, and never beside Helm's own
// release annotation. A mark naming an object the cluster does not serve or does not
// have is stale and refuses nothing. **A mark whose object cannot be read
// refuses**: whether it heals is then not known, and the safe answer is no.

// The marks.
const (
	LabelFluxKustomization   = "kustomize.toolkit.fluxcd.io/name"
	LabelFluxKustomizationNS = "kustomize.toolkit.fluxcd.io/namespace"
	LabelFluxHelmRelease     = "helm.toolkit.fluxcd.io/name"
	LabelFluxHelmReleaseNS   = "helm.toolkit.fluxcd.io/namespace"
)

// markKeys are the labels and annotations Marks keeps.
var markKeys = []string{LabelArgo, AnnotationTracking, LabelInstance, AnnotationRelease,
	LabelFluxKustomization, LabelFluxKustomizationNS, LabelFluxHelmRelease, LabelFluxHelmReleaseNS}

// MarksOf keeps, out of an object's labels and annotations, those naming a
// delivery tool.
func MarksOf(labels, annotations map[string]string) map[string]string {
	var out map[string]string
	for _, m := range []map[string]string{labels, annotations} {
		for _, k := range markKeys {
			if v := strings.TrimSpace(m[k]); v != "" {
				if out == nil {
					out = map[string]string{}
				}
				out[k] = v
			}
		}
	}
	return out
}

// The tools' kinds, newest version first.
var (
	ArgoApplications   = []schema.GroupVersionResource{{Group: "argoproj.io", Version: "v1alpha1", Resource: "applications"}}
	FluxKustomizations = []schema.GroupVersionResource{
		{Group: "kustomize.toolkit.fluxcd.io", Version: "v1", Resource: "kustomizations"},
		{Group: "kustomize.toolkit.fluxcd.io", Version: "v1beta2", Resource: "kustomizations"},
	}
	FluxHelmReleases = []schema.GroupVersionResource{
		{Group: "helm.toolkit.fluxcd.io", Version: "v2", Resource: "helmreleases"},
		{Group: "helm.toolkit.fluxcd.io", Version: "v2beta2", Resource: "helmreleases"},
		{Group: "helm.toolkit.fluxcd.io", Version: "v2beta1", Resource: "helmreleases"},
	}
)

// Manager is one object of a delivery tool that marks objects Stop or Start
// would write, and those objects.
type Manager struct {
	// Kind is "Application", "Kustomization" or "HelmRelease".
	Kind string
	// Namespace is empty for an Argo CD Application named without one: it
	// is then in Argo CD's own namespace, which is not known here.
	Namespace string
	Name      string
	Objects   []Step
	// Listed is an Application named by `app.kubernetes.io/instance` alone:
	// it manages only the objects its status.resources lists.
	Listed bool
}

func (m Manager) id() string {
	if m.Listed {
		return m.Kind + "/" + m.Namespace + "/" + m.Name + "/listed"
	}
	return m.Kind + "/" + m.Namespace + "/" + m.Name
}

// Word names it for a reason.
func (m Manager) Word() string {
	tool := "Flux"
	if m.Kind == "Application" {
		tool = "Argo CD"
	}
	if m.Namespace == "" {
		return tool + " " + m.Kind + " " + m.Name
	}
	return tool + " " + m.Kind + " " + m.Namespace + "/" + m.Name
}

// Managers is every delivery-tool object marking a step that writes, each
// once, in a stable order. marks is each step's marks, by "<Kind>/<ns>/<name>".
func Managers(steps []Step, marks map[string]map[string]string) []Manager {
	byID := map[string]*Manager{}
	var order []string
	add := func(m Manager, step Step) {
		if have, ok := byID[m.id()]; ok {
			have.Objects = append(have.Objects, step)
			return
		}
		m.Objects = []Step{step}
		byID[m.id()] = &m
		order = append(order, m.id())
	}
	for _, step := range steps {
		if !step.Act {
			continue
		}
		mk := marks[step.Kind+"/"+step.Namespace+"/"+step.Name]
		if app, ns, ok := argoMark(step, mk); ok {
			add(Manager{Kind: "Application", Namespace: ns, Name: app}, step)
		} else if raw := mk[LabelInstance]; raw != "" && mk[AnnotationRelease] == "" {
			// Helm sets the same label on what it installs, so an object
			// carrying Helm's release annotation is not read as tracked. An
			// app moved from helm install to Argo CD keeps that annotation and
			// is missed: the same trade as extras/argocd/tracked.go.
			ns, app := appRef(raw)
			add(Manager{Kind: "Application", Namespace: ns, Name: app, Listed: true}, step)
		}
		if name := mk[LabelFluxKustomization]; name != "" {
			add(Manager{Kind: "Kustomization", Namespace: fluxNamespace(mk[LabelFluxKustomizationNS], step), Name: name}, step)
		}
		if name := mk[LabelFluxHelmRelease]; name != "" {
			add(Manager{Kind: "HelmRelease", Namespace: fluxNamespace(mk[LabelFluxHelmReleaseNS], step), Name: name}, step)
		}
	}
	sort.Strings(order)
	out := make([]Manager, 0, len(order))
	for _, id := range order {
		out = append(out, *byID[id])
	}
	return out
}

func fluxNamespace(ns string, step Step) string {
	if ns == "" {
		return step.Namespace
	}
	return ns
}

// argoMark is the Application an object's marks name: the tracking
// annotation `<app>:<group>/<kind>:<namespace>/<name>`, when it names this
// object, or else the instance label. A tracking annotation copied from
// another object names that one: it is passed over, and the label - what
// label tracking reads - still decides. An application outside Argo CD's
// namespace is spelled `<namespace>_<name>`.
func argoMark(step Step, marks map[string]string) (app, namespace string, ok bool) {
	if raw := marks[AnnotationTracking]; raw != "" && tracksItself(step, raw) {
		parts := strings.SplitN(raw, ":", 3)
		namespace, app = appRef(parts[0])
		if app != "" {
			return app, namespace, true
		}
	}
	if raw := marks[LabelArgo]; raw != "" {
		namespace, app = appRef(raw)
		return app, namespace, app != ""
	}
	return "", "", false
}

// tracksItself says whether a tracking annotation names the object it is on.
// One that does not parse is taken as naming it: a mark read wrongly refuses
// rather than lets through.
func tracksItself(step Step, raw string) bool {
	parts := strings.SplitN(raw, ":", 3)
	if len(parts) != 3 {
		return true
	}
	_, kind, _ := strings.Cut(parts[1], "/")
	ns, name, found := strings.Cut(parts[2], "/")
	if !found {
		ns, name = "", parts[2]
	}
	return kind == step.Kind && name == step.Name && (ns == "" || ns == step.Namespace)
}

func appRef(s string) (string, string) {
	if ns, name, ok := strings.Cut(s, "_"); ok {
		return ns, name
	}
	return "", s
}

// Blocks is why m would undo sw on its objects, or "" when it would not.
// found is every object of m's kind the read found under that name: none is
// a stale mark.
func Blocks(m Manager, found []unstructured.Unstructured) string {
	var whys []string
	for i := range found {
		if why := blocks(m, &found[i]); why != "" {
			whys = append(whys, why)
		}
	}
	return strings.Join(whys, "; ")
}

func blocks(m Manager, obj *unstructured.Unstructured) string {
	named := m
	named.Namespace = obj.GetNamespace()
	if m.Kind != "Application" {
		if suspended, _, _ := unstructured.NestedBool(obj.Object, "spec", "suspend"); suspended {
			return ""
		}
		return named.Word() + " is not suspended: it would put " + objectsWord(m.Objects) + " back"
	}
	if m.Listed {
		named.Objects = listedBy(obj, m.Objects)
		if len(named.Objects) == 0 {
			return ""
		}
	}
	automated, ok, _ := unstructured.NestedMap(obj.Object, "spec", "syncPolicy", "automated")
	if !ok || automated == nil {
		return ""
	}
	if enabled, set := automated["enabled"].(bool); set && !enabled {
		return ""
	}
	if heal, _ := automated["selfHeal"].(bool); !heal {
		return ""
	}
	// Automated with selfHeal: Argo CD syncs again as soon as the count
	// differs from Git, so the Stop is refused unless every field it writes
	// is in ignoreDifferences and RespectIgnoreDifferences=true makes the
	// syncs leave it. Automated without selfHeal, returned above, is allowed:
	// only a later sync - the next commit's - would put the count back.
	var ignored []any
	if respectsIgnored(obj) {
		ignored, _, _ = unstructured.NestedSlice(obj.Object, "spec", "ignoreDifferences")
	}
	var healed []Step
	for _, step := range named.Objects {
		if !ignores(ignored, step) {
			healed = append(healed, step)
		}
	}
	if len(healed) == 0 {
		return ""
	}
	return named.Word() + " has selfHeal: it would put " + objectsWord(healed) + " back"
}

// listedBy is the steps an Application's status.resources lists: the
// objects it manages, whatever label they carry.
func listedBy(app *unstructured.Unstructured, steps []Step) []Step {
	listed, _, _ := unstructured.NestedSlice(app.Object, "status", "resources")
	var out []Step
	for _, step := range steps {
		group := "apps"
		if step.Kind == KindCronJob {
			group = "batch"
		}
		for _, r := range listed {
			entry, ok := r.(map[string]any)
			if !ok {
				continue
			}
			str := func(k string) string { s, _ := entry[k].(string); return s }
			if str("group") == group && str("kind") == step.Kind && str("name") == step.Name &&
				str("namespace") == step.Namespace {
				out = append(out, step)
				break
			}
		}
	}
	return out
}

// respectsIgnored says whether an Application's syncs leave the fields its
// ignoreDifferences names as they are. Matched as Argo CD matches it, the
// exact string: another case or spacing is an option Argo CD does not
// honour, so it counts as absent.
func respectsIgnored(obj *unstructured.Unstructured) bool {
	options, _, _ := unstructured.NestedStringSlice(obj.Object, "spec", "syncPolicy", "syncOptions")
	return slices.Contains(options, "RespectIgnoreDifferences=true")
}

// ignores says whether one of an Application's ignoreDifferences covers the
// field a step writes on its object.
func ignores(entries []any, step Step) bool {
	pointer := "/" + strings.ReplaceAll(step.Field, ".", "/")
	jq := "." + step.Field
	group := "apps"
	if step.Kind == KindCronJob {
		group = "batch"
	}
	for _, e := range entries {
		entry, ok := e.(map[string]any)
		if !ok {
			continue
		}
		str := func(k string) string { s, _ := entry[k].(string); return s }
		if str("group") != group || str("kind") != step.Kind {
			continue
		}
		if n := str("name"); n != "" && n != step.Name {
			continue
		}
		if n := str("namespace"); n != "" && n != step.Namespace {
			continue
		}
		for _, list := range []struct {
			key, want string
		}{{"jsonPointers", pointer}, {"jqPathExpressions", jq}} {
			values, _ := entry[list.key].([]any)
			for _, v := range values {
				if s, _ := v.(string); strings.TrimSpace(s) == list.want {
					return true
				}
			}
		}
	}
	return false
}

func objectsWord(steps []Step) string {
	names := make([]string, 0, len(steps))
	for _, s := range steps {
		names = append(names, s.Kind+" "+s.Name)
	}
	return strings.Join(names, ", ")
}

// ReadManager reads the objects named like m, for the person behind ctx
// (every list through the access review), and answers why m would undo the
// act, or "" when it would not. An error is a read that did not say: denied,
// not reviewable, narrowed to namespaces that do not hold it, or failed.
func ReadManager(ctx context.Context, gate *access.Gate, client *cluster.Client, m Manager) (string, error) {
	versions := FluxKustomizations
	switch m.Kind {
	case "Application":
		versions = ArgoApplications
	case "HelmRelease":
		versions = FluxHelmReleases
	}
	if client.Dynamic == nil {
		return "", errors.New("this cluster has no client for custom resources")
	}
	q := resources.InNamespace(versions[0].Group, versions[0].Version, versions[0].Resource, m.Namespace)
	items, visible, err := access.List(ctx, gate, client.Context, q.Attrs,
		func(item *unstructured.Unstructured) string { return item.GetNamespace() },
		func(ctx context.Context) ([]unstructured.Unstructured, error) {
			var unserved error
			for _, gvr := range versions {
				var api dynamic.ResourceInterface = client.Dynamic.Resource(gvr)
				if m.Namespace != "" {
					api = client.Dynamic.Resource(gvr).Namespace(m.Namespace)
				}
				list, err := api.List(ctx, metav1.ListOptions{FieldSelector: "metadata.name=" + m.Name})
				if apierrors.IsNotFound(err) {
					unserved = err
					continue
				}
				if err != nil {
					return nil, err
				}
				return list.Items, nil
			}
			return nil, unserved
		})
	if apierrors.IsNotFound(err) {
		// The tool is not installed: the mark is stale.
		return "", nil
	}
	// A candidate the instance label alone names (Listed) is a guess: most
	// kustomize- and operator-made objects carry that label with no Argo CD
	// behind them. ErrDenied comes back only when the label's namespace_name
	// form names a namespace the person may not list Applications in: they
	// are not refused the act for it. A person with no right on Applications
	// at all comes back as a read narrowed to nothing instead, which the
	// narrowed-read check below lets through for a Listed candidate.
	if err != nil && m.Listed && errors.Is(err, access.ErrDenied) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("%s could not be read: %s", m.Word(), textutil.FirstLineN(err.Error(), noteLength))
	}
	var named []unstructured.Unstructured
	for _, item := range items {
		if item.GetName() == m.Name && (m.Namespace == "" || item.GetNamespace() == m.Namespace) {
			named = append(named, item)
		}
	}
	// Narrowed, a read across namespaces may have missed the one that
	// matters - Argo CD's own, holding a same-named Application with selfHeal -
	// while finding another: it says nothing, and refuses.
	//
	// Not for a Listed candidate: only an Application found and listing the
	// object refuses it, so a narrowed read that found none says nothing
	// against the act, and one that found some is judged on those.
	if visible.Filtered() && (len(named) == 0 || m.Namespace == "") && !m.Listed {
		return "", fmt.Errorf("%s could not be read: you may list %s only in some namespaces", m.Word(), q.Attrs.Resource)
	}
	return Blocks(m, named), nil
}
