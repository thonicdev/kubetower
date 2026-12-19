package apps

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"

	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes/scheme"

	"github.com/thonicdev/kubetower/internal/access"
	"github.com/thonicdev/kubetower/internal/apiraw"
	"github.com/thonicdev/kubetower/internal/cluster"
	"github.com/thonicdev/kubetower/internal/resources"
	"github.com/thonicdev/kubetower/textutil"
)

// noteLength is the most of a failed read's sentence kept.
const noteLength = 300

// Options says what to read.
type Options struct {
	// Namespace narrows every list to one namespace; empty reads them all. An
	// application spanning namespaces is then only its part in that namespace.
	Namespace string
	// ClusterNamespaces is every namespace of the cluster, when the caller
	// holds them. A list the person may not make across every namespace is
	// narrowed to those they may list; when that leaves nothing, these tell a
	// person whose namespaces hold none of the kind from one who may list it
	// nowhere (access.Gate.ListableIn), the second a denial. Without them the
	// kind stays read and narrowed: never denied on a guess, never whole.
	ClusterNamespaces []string
	// Detail also reads the kinds the page of one application shows and the
	// list does not (DetailKinds): NetworkPolicies, HTTPRoutes, Certificates
	// and database clusters.
	Detail bool
	// Only, read across every namespace (Namespace empty), keeps the objects
	// of these namespaces alone before anything is grouped: one read for
	// several namespaces, grouped as if each had been read on its own.
	Only []string
}

// Discover reads a cluster's applications as the person behind ctx may see
// them: every list goes through the access review (resources.Listed), refused
// where they may not list a kind and narrowed to the namespaces they may list
// where they may not list it everywhere.
//
// A kind that could not be read is reported in Kinds as what became of it,
// and its objects are missing from every application: the applications are
// still drawn from what was read. Only a read the request itself ended
// (cancelled), or a cluster that answered no list at all, is an error.
func Discover(ctx context.Context, gate *access.Gate, client *cluster.Client, o Options) (Discovery, error) {
	namespace := o.Namespace
	r := resources.ReaderFor(gate, client)
	d := Discovery{Cluster: client.Context, Namespace: namespace}
	var objects []*object
	opts := resources.Cached()
	c := client.Clients
	k := kindReader{ctx: ctx, gate: gate, cluster: client.Context, namespaces: o.ClusterNamespaces, d: &d, objects: &objects}

	steps := []func() error{
		func() error {
			return readKind(k, KindDeployment, fromDeployment, func(ctx context.Context) ([]appsv1.Deployment, access.Visible, error) {
				return resources.Listed(ctx, r, resources.InNamespace("apps", "v1", "deployments", namespace), opts,
					c.AppsV1().Deployments(namespace).List, func(l *appsv1.DeploymentList) []appsv1.Deployment { return l.Items })
			})
		},
		func() error {
			return readKind(k, KindStatefulSet, fromStatefulSet, func(ctx context.Context) ([]appsv1.StatefulSet, access.Visible, error) {
				return resources.Listed(ctx, r, resources.InNamespace("apps", "v1", "statefulsets", namespace), opts,
					c.AppsV1().StatefulSets(namespace).List, func(l *appsv1.StatefulSetList) []appsv1.StatefulSet { return l.Items })
			})
		},
		func() error {
			return readKind(k, KindDaemonSet, fromDaemonSet, func(ctx context.Context) ([]appsv1.DaemonSet, access.Visible, error) {
				return resources.Listed(ctx, r, resources.InNamespace("apps", "v1", "daemonsets", namespace), opts,
					c.AppsV1().DaemonSets(namespace).List, func(l *appsv1.DaemonSetList) []appsv1.DaemonSet { return l.Items })
			})
		},
		func() error {
			return readKind(k, KindCronJob, fromCronJob, func(ctx context.Context) ([]batchv1.CronJob, access.Visible, error) {
				return resources.Listed(ctx, r, resources.InNamespace("batch", "v1", "cronjobs", namespace), opts,
					c.BatchV1().CronJobs(namespace).List, func(l *batchv1.CronJobList) []batchv1.CronJob { return l.Items })
			})
		},
		func() error {
			return readKind(k, KindPod, fromPod, func(ctx context.Context) ([]corev1.Pod, access.Visible, error) {
				return resources.Listed(ctx, r, resources.InNamespace("", "v1", "pods", namespace), opts,
					c.CoreV1().Pods(namespace).List, func(l *corev1.PodList) []corev1.Pod { return l.Items })
			})
		},
		func() error {
			return readKind(k, KindService, fromService, func(ctx context.Context) ([]corev1.Service, access.Visible, error) {
				return resources.Listed(ctx, r, resources.InNamespace("", "v1", "services", namespace), opts,
					c.CoreV1().Services(namespace).List, func(l *corev1.ServiceList) []corev1.Service { return l.Items })
			})
		},
		func() error {
			return readKind(k, KindIngress, fromIngress, func(ctx context.Context) ([]networkingv1.Ingress, access.Visible, error) {
				return resources.Listed(ctx, r, resources.InNamespace("networking.k8s.io", "v1", "ingresses", namespace), opts,
					c.NetworkingV1().Ingresses(namespace).List, func(l *networkingv1.IngressList) []networkingv1.Ingress { return l.Items })
			})
		},
		func() error {
			return readKind(k, KindPVC, fromPVC, func(ctx context.Context) ([]corev1.PersistentVolumeClaim, access.Visible, error) {
				return resources.Listed(ctx, r, resources.InNamespace("", "v1", "persistentvolumeclaims", namespace), opts,
					c.CoreV1().PersistentVolumeClaims(namespace).List,
					func(l *corev1.PersistentVolumeClaimList) []corev1.PersistentVolumeClaim { return l.Items })
			})
		},
		func() error {
			return readKind(k, KindSecret, fromSecret, func(ctx context.Context) ([]metav1.PartialObjectMetadata, access.Visible, error) {
				return secretMetadata(ctx, gate, client, namespace)
			})
		},
		// Read for the card only (signals.go): when each workload was last
		// rolled out, and how each Job ended.
		func() error {
			return readKind(k, KindJob, fromJob, func(ctx context.Context) ([]batchv1.Job, access.Visible, error) {
				return resources.Listed(ctx, r, resources.InNamespace("batch", "v1", "jobs", namespace), opts,
					c.BatchV1().Jobs(namespace).List, jobItems)
			})
		},
		func() error {
			return readKind(k, KindReplicaSet, fromReplicaSet, func(ctx context.Context) ([]appsv1.ReplicaSet, access.Visible, error) {
				return resources.Listed(ctx, r, resources.InNamespace("apps", "v1", "replicasets", namespace), opts,
					c.AppsV1().ReplicaSets(namespace).List, replicaSetItems)
			})
		},
		func() error {
			return readKind(k, KindControllerRevision, fromControllerRevision,
				func(ctx context.Context) ([]appsv1.ControllerRevision, access.Visible, error) {
					return resources.Listed(ctx, r, resources.InNamespace("apps", "v1", "controllerrevisions", namespace), opts,
						c.AppsV1().ControllerRevisions(namespace).List, revisionItems)
				})
		},
	}
	if o.Detail {
		steps = append(steps,
			func() error {
				return readKind(k, KindNetworkPolicy, fromNetworkPolicy,
					func(ctx context.Context) ([]networkingv1.NetworkPolicy, access.Visible, error) {
						return resources.Listed(ctx, r, resources.InNamespace("networking.k8s.io", "v1", "networkpolicies", namespace), opts,
							c.NetworkingV1().NetworkPolicies(namespace).List,
							func(l *networkingv1.NetworkPolicyList) []networkingv1.NetworkPolicy { return l.Items })
					})
			},
			func() error { return readCustom(k, client, KindHTTPRoute, fromHTTPRoute, HTTPRouteVersions...) },
			func() error { return readCustom(k, client, KindCertificate, fromCertificate, CertificateResource) },
			func() error { return readCustom(k, client, KindDatabase, fromDatabase, DatabaseResource) },
		)
	}
	for _, step := range steps {
		if err := step(); err != nil {
			return Discovery{}, err
		}
	}
	if failed := allFailed(d.Kinds); failed != nil {
		return Discovery{}, failed
	}
	unread := map[string]bool{}
	for _, k := range d.Kinds {
		if k.State != Read {
			unread[k.Kind] = true
		}
	}
	if len(o.Only) > 0 {
		objects = slices.DeleteFunc(objects, func(obj *object) bool { return !slices.Contains(o.Only, obj.namespace) })
	}
	narrowed := map[string]bool{}
	for _, k := range d.Kinds {
		if k.State == Read && k.Narrowed {
			narrowed[k.Kind] = true
		}
	}
	// Aged against the API server's clock: the pods were dated by it.
	d.Apps = group(objects, unread, client.ServerNow(), narrowed)
	withKindStates(d.Apps, d.Kinds)
	return d, nil
}

// jobItems, replicaSetItems and revisionItems are a page's objects cut to
// what the card reads of them (signals.go), as each page comes in: a Job's,
// a ReplicaSet's or a ControllerRevision's pod template never outlives the
// page it came in.
func jobItems(l *batchv1.JobList) []batchv1.Job {
	for i := range l.Items {
		j := &l.Items[i]
		j.Spec, j.ManagedFields = batchv1.JobSpec{Completions: j.Spec.Completions}, nil
	}
	return l.Items
}

func replicaSetItems(l *appsv1.ReplicaSetList) []appsv1.ReplicaSet {
	for i := range l.Items {
		rs := &l.Items[i]
		rs.Spec, rs.Status, rs.ManagedFields = appsv1.ReplicaSetSpec{}, appsv1.ReplicaSetStatus{}, nil
	}
	return l.Items
}

func revisionItems(l *appsv1.ControllerRevisionList) []appsv1.ControllerRevision {
	for i := range l.Items {
		cr := &l.Items[i]
		cr.Data, cr.ManagedFields = runtime.RawExtension{}, nil
	}
	return l.Items
}

// withKindStates names, on each application's unread kinds, what became of
// the kind's read.
func withKindStates(apps []App, kinds []KindRead) {
	byKind := map[string]KindRead{}
	for _, k := range kinds {
		byKind[k.Kind] = k
	}
	for i := range apps {
		for j, p := range apps[i].Status.Unread {
			if p.Name == "" {
				k := byKind[p.Kind]
				apps[i].Status.Unread[j].State, apps[i].Status.Unread[j].Note = k.State, k.Note
				// Read, yet unread for the application: narrowed away.
				if k.State == Read {
					apps[i].Status.Unread[j].State = NarrowedAway
				}
			}
		}
	}
}

// Merge is several reads of one cluster, one namespace each, as one: an
// application read in two of them (a Helm release whose objects sit in two
// namespaces) is one application, and a kind is read only where every
// namespace read it. An application stopped as a whole is settled on the
// final reading (settleStopped), never one namespace's: a single read too
// goes through Merge before it is shown.
func Merge(reads []Discovery) Discovery {
	if len(reads) == 1 {
		out := reads[0]
		for i := range out.Apps {
			settleStopped(&out.Apps[i])
		}
		return out
	}
	var out Discovery
	apps := map[Key]*App{}
	var order []Key
	kinds := map[string]*KindRead{}
	var kindOrder []string
	var namespaces []string
	for _, d := range reads {
		out.Cluster = d.Cluster
		namespaces = append(namespaces, d.Namespace)
		out.Access = out.Access.Merge(d.Access)
		for _, k := range d.Kinds {
			have := kinds[k.Kind]
			switch {
			case have == nil:
				c := k
				kinds[k.Kind] = &c
				kindOrder = append(kindOrder, k.Kind)
			case have.State == Read && k.State != Read:
				*have = k
			case have.State == Read:
				have.Narrowed = have.Narrowed || k.Narrowed
			}
		}
		for _, a := range d.Apps {
			have := apps[a.Key]
			if have == nil {
				c := a
				c.Members = append([]Member(nil), a.Members...)
				c.Namespaces = append([]string(nil), a.Namespaces...)
				apps[a.Key] = &c
				order = append(order, a.Key)
				continue
			}
			have.Members = append(have.Members, a.Members...)
			for _, ns := range a.Namespaces {
				if !slicesContain(have.Namespaces, ns) {
					have.Namespaces = append(have.Namespaces, ns)
				}
			}
			have.Status = merged(have.Status, a.Status)
		}
	}
	out.Namespace = strings.Join(namespaces, ",")
	for _, k := range kindOrder {
		out.Kinds = append(out.Kinds, *kinds[k])
	}
	sort.SliceStable(out.Kinds, func(i, j int) bool { return kindRank(out.Kinds[i].Kind) < kindRank(out.Kinds[j].Kind) })
	unread := map[string]bool{}
	for _, k := range out.Kinds {
		if k.State != Read {
			unread[k.Kind] = true
		}
	}
	out.Apps = make([]App, 0, len(order))
	for _, k := range order {
		a := apps[k]
		sort.Strings(a.Namespaces)
		sortMembers(a.Members)
		// A kind one namespace did not read is unread for every application:
		// one seen only elsewhere may have members there of that kind.
		a.Status = a.Status.unreadAnywhere(unread)
		settleStopped(a)
		out.Apps = append(out.Apps, *a)
	}
	sort.Slice(out.Apps, func(i, j int) bool { return less(out.Apps[i].Key, out.Apps[j].Key) })
	withKindStates(out.Apps, out.Kinds)
	return out
}

func slicesContain(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// kindReader is where readKind files what it read.
type kindReader struct {
	ctx        context.Context
	gate       *access.Gate
	cluster    string
	namespaces []string
	d          *Discovery
	objects    *[]*object
}

// readKind reads one kind into objects and records what became of the read.
// It answers an error only when the request itself ended.
func readKind[T any](k kindReader, kind string,
	convert func(*T) *object, read func(context.Context) ([]T, access.Visible, error)) error {
	items, visible, err := read(k.ctx)
	if err == nil && visible.Narrowed && len(items) == 0 && len(k.namespaces) > 0 {
		// Nothing kept: empty where the person may list it, or listable
		// nowhere, a denial (ListableIn answers that as a *Refused).
		_, _, err = k.gate.ListableIn(k.ctx, k.cluster, visible.Asked, k.namespaces)
		var refused *access.Refused
		if !errors.As(err, &refused) {
			err = nil
		}
	}
	if err != nil {
		if k.ctx.Err() != nil {
			return k.ctx.Err()
		}
		k.d.Kinds = append(k.d.Kinds, failedRead(kind, k.d.Namespace, err))
		return nil
	}
	k.d.Access = k.d.Access.Merge(visible)
	k.d.Kinds = append(k.d.Kinds, KindRead{Kind: kind, State: Read, Narrowed: visible.Filtered()})
	for i := range items {
		if o := convert(&items[i]); o != nil {
			*k.objects = append(*k.objects, o)
		}
	}
	return nil
}

// readCustom reads one custom kind through the dynamic client, behind the
// same review as every list, at the first of its versions the cluster
// serves (newest first). A cluster that serves none of them has none of it:
// the lists' 404 is an empty answer, the kind read. Any other failure of a
// version is the kind's, not read.
func readCustom(k kindReader, client *cluster.Client, kind string,
	convert func(*unstructured.Unstructured) *object, versions ...schema.GroupVersionResource) error {
	namespace := k.d.Namespace
	return readKind(k, kind, convert, func(ctx context.Context) ([]unstructured.Unstructured, access.Visible, error) {
		if client.Dynamic == nil {
			return nil, access.Visible{}, errors.New("this cluster has no client for custom resources")
		}
		// The review is of the group and resource, whatever the version.
		q := resources.InNamespace(versions[0].Group, versions[0].Version, versions[0].Resource, namespace)
		items, visible, err := access.List(ctx, k.gate, client.Context, q.Attrs,
			func(item *unstructured.Unstructured) string { return item.GetNamespace() },
			func(ctx context.Context) ([]unstructured.Unstructured, error) {
				var unserved error
				for _, resource := range versions {
					var api dynamic.ResourceInterface = client.Dynamic.Resource(resource)
					if namespace != "" {
						api = client.Dynamic.Resource(resource).Namespace(namespace)
					}
					items, err := resources.Paged(ctx, resources.Cached(), api.List,
						func(l *unstructured.UnstructuredList) []unstructured.Unstructured { return l.Items })
					if apierrors.IsNotFound(err) {
						unserved = err
						continue
					}
					return items, err
				}
				return nil, unserved
			})
		if apierrors.IsNotFound(err) {
			return nil, visible, nil
		}
		return items, visible, err
	})
}

// failedRead is a read that did not happen, told apart: the person refused,
// the review not made, the list too wide to narrow to the person's
// namespaces or too large to read at once across the cluster (a namespace
// must be chosen), or the read itself failed. namespace is the one the read
// asked, empty for every namespace: a list too large within a chosen
// namespace has no narrower read to offer, and is failed.
func failedRead(kind, namespace string, err error) KindRead {
	note := textutil.FirstLineN(err.Error(), noteLength)
	var notNarrowed *access.NotNarrowed
	var tooLarge *resources.TooLarge
	switch {
	case errors.As(err, &notNarrowed):
		return KindRead{Kind: kind, State: ChooseNamespace, Narrowed: true, Note: note}
	case errors.As(err, &tooLarge) && namespace == "":
		return KindRead{Kind: kind, State: ChooseNamespace, Note: note}
	case errors.Is(err, access.ErrDenied):
		return KindRead{Kind: kind, State: Denied, Note: note}
	case errors.Is(err, access.ErrUnreviewable):
		return KindRead{Kind: kind, State: Unreviewable, Note: note}
	}
	return KindRead{Kind: kind, State: Failed, Note: note, err: err}
}

// allFailed is the first error when no kind was read and none was refused:
// the cluster did not answer, which is the request's failure, not a cluster
// without applications.
func allFailed(kinds []KindRead) error {
	if len(kinds) == 0 {
		return nil
	}
	for _, k := range kinds {
		if k.State != Failed {
			return nil
		}
	}
	return fmt.Errorf("no list of this cluster could be read: %w", kinds[0].err)
}

// secretMetadata is the Secrets' metadata, reviewed as a list of Secrets:
// their names and labels are what the grouping needs, and their values are
// never asked for. An answer that is not metadata is refused, not decoded: the
// API server ignored the Accept header and sent the Secrets themselves.
func secretMetadata(ctx context.Context, gate *access.Gate, client *cluster.Client, namespace string) ([]metav1.PartialObjectMetadata, access.Visible, error) {
	q := resources.InNamespace("", "v1", "secrets", namespace)
	return access.List(ctx, gate, client.Context, q.Attrs,
		func(m *metav1.PartialObjectMetadata) string { return m.Namespace },
		func(ctx context.Context) ([]metav1.PartialObjectMetadata, error) {
			list := func(ctx context.Context, opts metav1.ListOptions) (*metav1.PartialObjectMetadataList, error) {
				page, err := resources.DecodeSecretMetadata(apiraw.Do(ctx, client.Clients.CoreV1().RESTClient().Get().
					Namespace(namespace).Resource("secrets").
					VersionedParams(&opts, scheme.ParameterCodec).SetHeader("Accept", resources.MetadataOnly)))
				if err != nil {
					return nil, err
				}
				for i := range page.Items {
					// Only the claim annotations are kept (keptAnnotations);
					// drop the rest here, before anything holds them.
					page.Items[i].Annotations = keptAnnotations(page.Items[i].Annotations)
					page.Items[i].ManagedFields = nil
				}
				return page, nil
			}
			return resources.Paged(ctx, resources.Cached(), list,
				func(l *metav1.PartialObjectMetadataList) []metav1.PartialObjectMetadata { return l.Items })
		})
}
