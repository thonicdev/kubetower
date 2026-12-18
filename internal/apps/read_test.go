package apps

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/fake"
	"k8s.io/client-go/kubernetes/scheme"
	typedcorev1 "k8s.io/client-go/kubernetes/typed/core/v1"
	"k8s.io/client-go/rest"
	restfake "k8s.io/client-go/rest/fake"
	k8stesting "k8s.io/client-go/testing"

	"github.com/thonicdev/kubetower/internal/access"
	"github.com/thonicdev/kubetower/internal/access/accesstest"
	"github.com/thonicdev/kubetower/internal/cluster"
	"github.com/thonicdev/kubetower/internal/resources"
)

// withREST is a fake clientset whose core client answers raw requests (the
// metadata-only list of Secrets) through rc: the fake's own has none.
type withREST struct {
	kubernetes.Interface
	rc rest.Interface
}

func (w withREST) CoreV1() typedcorev1.CoreV1Interface {
	return coreREST{CoreV1Interface: w.Interface.CoreV1(), rc: w.rc}
}

type coreREST struct {
	typedcorev1.CoreV1Interface
	rc rest.Interface
}

func (c coreREST) RESTClient() rest.Interface { return c.rc }

// secretsAPI answers a list of Secrets as their metadata, or with the
// Secrets themselves when sendData (an API server ignoring the Accept
// header), or fails with fail.
type secretsAPI struct {
	secrets  []*corev1.Secret
	sendData bool
	fail     error
	asked    []string
}

func (s *secretsAPI) client() rest.Interface {
	return &restfake.RESTClient{
		NegotiatedSerializer: scheme.Codecs.WithoutConversion(),
		GroupVersion:         corev1.SchemeGroupVersion,
		VersionedAPIPath:     "/api/v1",
		Client:               restfake.CreateHTTPClient(s.serve),
	}
}

func (s *secretsAPI) serve(r *http.Request) (*http.Response, error) {
	s.asked = append(s.asked, r.URL.Path+" "+r.Header.Get("Accept"))
	if s.fail != nil {
		return nil, s.fail
	}
	ns := ""
	if rest, ok := strings.CutPrefix(r.URL.Path, "/api/v1/namespaces/"); ok {
		ns, _, _ = strings.Cut(rest, "/")
	}
	var body any
	if s.sendData || !strings.Contains(r.Header.Get("Accept"), "as=PartialObjectMetadataList") {
		list := corev1.SecretList{TypeMeta: metav1.TypeMeta{Kind: "SecretList", APIVersion: "v1"}}
		for _, sec := range s.secrets {
			if ns == "" || sec.Namespace == ns {
				list.Items = append(list.Items, *sec)
			}
		}
		body = list
	} else {
		list := metav1.PartialObjectMetadataList{TypeMeta: metav1.TypeMeta{Kind: "PartialObjectMetadataList", APIVersion: "meta.k8s.io/v1"}}
		for _, sec := range s.secrets {
			if ns == "" || sec.Namespace == ns {
				list.Items = append(list.Items, metav1.PartialObjectMetadata{ObjectMeta: sec.ObjectMeta})
			}
		}
		body = list
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}},
		Body: io.NopCloser(bytes.NewReader(raw))}, nil
}

// clientOf is a cluster holding objects, its Secrets served by api.
func clientOf(api *secretsAPI, objects ...runtime.Object) (*cluster.Client, *fake.Clientset) {
	var rest []runtime.Object
	for _, o := range objects {
		if s, ok := o.(*corev1.Secret); ok {
			api.secrets = append(api.secrets, s)
			continue
		}
		rest = append(rest, o)
	}
	set := fake.NewClientset(rest...)
	return &cluster.Client{Context: "test", Clients: withREST{Interface: set, rc: api.client()}}, set
}

func fixtureCluster() []runtime.Object {
	return []runtime.Object{
		deploy("games", "valheim", kv(LabelInstance+"=valheim"), kv(AnnotationRelease+"=valheim"),
			kv("app=valheim"), usesSecret("valheim-admin")),
		svc("games", "valheim", nil, kv("app=valheim")),
		secret("games", "valheim-admin", nil, nil),
		deploy("tools", "adminer", nil, nil, kv("app=adminer"), corev1.PodSpec{}),
	}
}

func kindStates(d Discovery) map[string]KindRead {
	out := map[string]KindRead{}
	for _, k := range d.Kinds {
		out[k.Kind] = k
	}
	return out
}

func TestDiscoverReadsEveryKindAndGroupsThem(t *testing.T) {
	api := &secretsAPI{}
	client, _ := clientOf(api, fixtureCluster()...)
	got, err := Discover(context.Background(), accesstest.Allow(), client, Options{})
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	sameLines(t, "applications", layout(got.Apps), []string{
		"helm:valheim@games Deployment games/valheim claim",
		"helm:valheim@games Secret games/valheim-admin reference",
		"helm:valheim@games Service games/valheim selector",
		"namespace:tools@tools Deployment tools/adminer namespace",
	})
	if len(got.Kinds) != len(Kinds) {
		t.Fatalf("kinds read = %+v, want one per kind of %v", got.Kinds, Kinds)
	}
	for i, k := range got.Kinds {
		if k.Kind != Kinds[i] || k.State != Read || k.Narrowed {
			t.Errorf("kind %d = %+v, want %s read whole", i, k, Kinds[i])
		}
	}
	if len(got.Unreadable()) != 0 {
		t.Errorf("Unreadable = %+v, want none", got.Unreadable())
	}
	for _, a := range api.asked {
		if !strings.Contains(a, "as=PartialObjectMetadataList") {
			t.Errorf("Secrets were asked for with their data: %s", a)
		}
	}
}

// A kind the person may not list is reported as denied, and its objects are
// missing from the applications, which are still drawn. An empty kind is
// read: the two are different answers.
func TestAKindThePersonMayNotListIsDeniedNotEmpty(t *testing.T) {
	reviews := &accesstest.Reviews{Answer: func(q accesstest.Question) (bool, error) {
		return q.Attributes.Resource != "services", nil
	}}
	client, _ := clientOf(&secretsAPI{}, fixtureCluster()...)
	got, err := Discover(context.Background(), reviews.Gate(), client,
		Options{ClusterNamespaces: []string{"default", "games", "tools"}})
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	states := kindStates(got)
	if s := states[KindService]; s.State != Denied || !strings.Contains(s.Note, "any namespace") {
		t.Errorf("services = %+v, want denied with the cluster's sentence", s)
	}
	if s := states[KindIngress]; s.State != Read {
		t.Errorf("ingresses (none on the cluster) = %+v, want read: empty is not unreadable", s)
	}
	if u := got.Unreadable(); len(u) != 1 || u[0].Kind != KindService {
		t.Errorf("Unreadable = %+v, want the services alone", u)
	}
	sameLines(t, "applications without the services", layout(got.Apps), []string{
		"helm:valheim@games Deployment games/valheim claim",
		"helm:valheim@games Secret games/valheim-admin reference",
		"namespace:tools@tools Deployment tools/adminer namespace",
	})
}

// Without the cluster's namespaces, a list narrowed to nothing cannot be
// told from one whose namespaces hold none: it stays read and narrowed,
// never read whole, never denied on a guess.
func TestAListNarrowedToNothingWithoutTheNamespacesIsNarrowed(t *testing.T) {
	reviews := &accesstest.Reviews{Answer: func(q accesstest.Question) (bool, error) {
		return q.Attributes.Resource != "services", nil
	}}
	client, _ := clientOf(&secretsAPI{}, fixtureCluster()...)
	got, err := Discover(context.Background(), reviews.Gate(), client, Options{})
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	if s := kindStates(got)[KindService]; s.State != Read || !s.Narrowed {
		t.Errorf("services = %+v, want read and narrowed", s)
	}
}

// A list that failed for another reason is failed, with the cluster's first
// line, and the other kinds are still read.
func TestAKindWhoseReadFailedIsReportedFailed(t *testing.T) {
	client, set := clientOf(&secretsAPI{}, fixtureCluster()...)
	set.PrependReactor("list", "deployments", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, errors.New("etcdserver: request timed out\nsecond line")
	})
	got, err := Discover(context.Background(), accesstest.Allow(), client, Options{})
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	s := kindStates(got)[KindDeployment]
	if s.State != Failed || s.Note != "etcdserver: request timed out" {
		t.Errorf("deployments = %+v, want failed with the first line", s)
	}
	if kindStates(got)[KindService].State != Read {
		t.Error("one failed kind stopped the others being read")
	}
}

// An API server that ignores the metadata-only Accept header sends the
// Secrets themselves: refused, not decoded, and the Secrets read as failed.
func TestSecretsSentWithTheirDataAreRefused(t *testing.T) {
	client, _ := clientOf(&secretsAPI{sendData: true}, fixtureCluster()...)
	got, err := Discover(context.Background(), accesstest.Allow(), client, Options{})
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	if s := kindStates(got)[KindSecret]; s.State != Failed || !strings.Contains(s.Note, "SecretList") {
		t.Errorf("secrets = %+v, want failed naming what was sent", s)
	}
	for _, a := range got.Apps {
		for _, m := range a.Members {
			if m.Kind == KindSecret {
				t.Errorf("a Secret from a refused answer was grouped: %+v", m)
			}
		}
	}
}

// A person who may list deployments in one namespace only sees that
// namespace's, and the read says it was narrowed.
func TestANarrowedListIsMarkedNarrowed(t *testing.T) {
	reviews := &accesstest.Reviews{Answer: func(q accesstest.Question) (bool, error) {
		if q.Attributes.Resource == "deployments" {
			return q.Attributes.Namespace == "tools", nil
		}
		return true, nil
	}}
	client, _ := clientOf(&secretsAPI{}, fixtureCluster()...)
	got, err := Discover(context.Background(), reviews.Gate(), client, Options{})
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	if s := kindStates(got)[KindDeployment]; s.State != Read || !s.Narrowed {
		t.Errorf("deployments = %+v, want read and narrowed", s)
	}
	if !got.Access.Narrowed {
		t.Error("Access does not say a list was narrowed")
	}
	for _, line := range layout(got.Apps) {
		if strings.Contains(line, "Deployment games/") {
			t.Errorf("a deployment of a namespace the person may not list was grouped: %s", line)
		}
	}
}

// A cluster that answered no list is the request's failure, not a cluster
// without applications.
func TestAClusterThatAnsweredNothingIsAnError(t *testing.T) {
	client, set := clientOf(&secretsAPI{fail: errors.New("connection refused")})
	set.PrependReactor("list", "*", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, errors.New("connection refused")
	})
	if got, err := Discover(context.Background(), accesstest.Allow(), client, Options{}); err == nil {
		t.Fatalf("Discover answered %+v for a cluster that answered nothing", got)
	}
}

func TestACancelledRequestIsAnError(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	client, _ := clientOf(&secretsAPI{}, fixtureCluster()...)
	if _, err := Discover(ctx, accesstest.Allow(), client, Options{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want the cancellation", err)
	}
}

// A refusal is told apart: denied, or a review that could not be made.
func TestARefusalIsToldApartFromAFailure(t *testing.T) {
	denied := &access.Refused{Answer: access.Answer{Decision: access.Denied}}
	unreviewable := &access.Refused{Answer: access.Answer{Decision: access.Unreviewable}}
	for _, c := range []struct {
		err  error
		want State
	}{{denied, Denied}, {unreviewable, Unreviewable}, {errors.New("boom"), Failed}} {
		if got := failedRead(KindPod, "", c.err); got.State != c.want {
			t.Errorf("failedRead(%v) = %s, want %s", c.err, got.State, c.want)
		}
	}
}

// A list too large to read at once across the cluster asks for a namespace,
// without claiming it was narrowed; within a chosen namespace there is no
// narrower read to offer, and it failed.
func TestAListTooLargeAsksForANamespaceOnlyAcrossTheCluster(t *testing.T) {
	if got := failedRead(KindPod, "", &resources.TooLarge{}); got.State != ChooseNamespace || got.Narrowed {
		t.Errorf("across the cluster: %+v, want choose-namespace, not narrowed", got)
	}
	if got := failedRead(KindPod, "shop", &resources.TooLarge{}); got.State != Failed {
		t.Errorf("in one namespace: %+v, want failed", got)
	}
}

// One namespace asked: every list is that namespace's.
func TestOneNamespaceReadsOnlyThatNamespace(t *testing.T) {
	api := &secretsAPI{}
	client, _ := clientOf(api, fixtureCluster()...)
	got, err := Discover(context.Background(), accesstest.Allow(), client, Options{Namespace: "tools"})
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	if keys := appKeys(got.Apps); len(keys) != 1 || keys[0] != "namespace:tools@tools" {
		t.Errorf("applications = %v, want tools' alone", keys)
	}
	for _, a := range api.asked {
		if !strings.HasPrefix(a, "/api/v1/namespaces/tools/secrets") {
			t.Errorf("Secrets asked outside the namespace: %s", a)
		}
	}
}

// A list narrowed to nothing, for a person who may list the kind in a
// namespace that holds none, stays read and narrowed: ListableIn answers no
// refusal, and nothing turns that into one.
func TestAListNarrowedToNothingWherePermittedElsewhereIsRead(t *testing.T) {
	reviews := &accesstest.Reviews{Answer: func(q accesstest.Question) (bool, error) {
		return q.Attributes.Resource != "services" || q.Attributes.Namespace == "empty", nil
	}}
	client, _ := clientOf(&secretsAPI{}, fixtureCluster()...)
	got, err := Discover(context.Background(), reviews.Gate(), client,
		Options{ClusterNamespaces: []string{"empty", "games", "tools"}})
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	if s := kindStates(got)[KindService]; s.State != Read || !s.Narrowed {
		t.Errorf("services = %+v, want read and narrowed", s)
	}
}

// Every kind too wide to narrow to the person's namespaces is not "no list
// could be read": each says to choose a namespace, and the call answers.
func TestEveryKindTooWideToNarrowAsksForANamespace(t *testing.T) {
	var objects []runtime.Object
	for i := 0; i <= access.NarrowedNamespaces; i++ {
		ns := fmt.Sprintf("ns-%03d", i)
		objects = append(objects,
			deploy(ns, "d", nil, nil, nil, corev1.PodSpec{}),
			sts(ns, "s", nil, nil),
			&appsv1.DaemonSet{ObjectMeta: om(ns, "ds", nil, nil)},
			cron(ns, "c", nil, corev1.PodSpec{}),
			&corev1.Pod{ObjectMeta: om(ns, "p", nil, nil)},
			svc(ns, "svc", nil, nil),
			ingress(ns, "in", "svc", ""),
			pvc(ns, "pvc", nil),
			secret(ns, "sec", nil, nil),
			&batchv1.Job{ObjectMeta: om(ns, "j", nil, nil)},
			&appsv1.ReplicaSet{ObjectMeta: om(ns, "rs", nil, nil)},
			&appsv1.ControllerRevision{ObjectMeta: om(ns, "cr", nil, nil)},
		)
	}
	reviews := &accesstest.Reviews{Answer: func(q accesstest.Question) (bool, error) {
		return q.Attributes.Namespace != "", nil
	}}
	client, _ := clientOf(&secretsAPI{}, objects...)
	got, err := Discover(context.Background(), reviews.Gate(), client, Options{})
	if err != nil {
		t.Fatalf("Discover: %v, want every kind asking for a namespace", err)
	}
	for _, k := range got.Kinds {
		if k.State != ChooseNamespace || !k.Narrowed || !strings.Contains(k.Note, "choose a namespace") {
			t.Errorf("%s = %+v, want choose-namespace", k.Kind, k)
		}
	}
}

// A pod whose StatefulSet could not be read is left out, not drawn as its
// own application apart from a workload nobody saw.
func TestAPodOfAnUnreadStatefulSetIsLeftOut(t *testing.T) {
	reviews := &accesstest.Reviews{Answer: func(q accesstest.Question) (bool, error) {
		return q.Attributes.Resource != "statefulsets", nil
	}}
	pod := &corev1.Pod{ObjectMeta: om("games", "world-0", kv("app=world"), nil)}
	pod.OwnerReferences = []metav1.OwnerReference{{APIVersion: "apps/v1", Kind: "StatefulSet", Name: "world",
		UID: "sts", Controller: &[]bool{true}[0]}}
	client, _ := clientOf(&secretsAPI{}, append(fixtureCluster(), pod)...)
	got, err := Discover(context.Background(), reviews.Gate(), client,
		Options{ClusterNamespaces: []string{"games", "tools"}})
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	for _, line := range layout(got.Apps) {
		if strings.Contains(line, "games/world") {
			t.Errorf("a pod of a StatefulSet nobody could read was grouped: %s", line)
		}
	}
}

// A person who may list the pods of a namespace but not its Deployments sees
// each Deployment once, derived from its ReplicaSets' names, never one
// member per rollout generation.
func TestPodsOfADeploymentThePersonMayNotListAreThatDeployment(t *testing.T) {
	reviews := &accesstest.Reviews{Answer: func(q accesstest.Question) (bool, error) {
		if q.Attributes.Resource == "deployments" {
			return q.Attributes.Namespace == "tools", nil
		}
		return true, nil
	}}
	var objects []runtime.Object
	for _, rs := range []string{"5d8b", "6e9c"} {
		pod := &corev1.Pod{ObjectMeta: om("games", "web-"+rs+"-a", kv(LabelInstance+"=web", "pod-template-hash="+rs), nil)}
		pod.OwnerReferences = []metav1.OwnerReference{{APIVersion: "apps/v1", Kind: "ReplicaSet", Name: "web-" + rs,
			UID: types.UID(rs), Controller: &[]bool{true}[0]}}
		objects = append(objects, pod)
	}
	client, _ := clientOf(&secretsAPI{}, append(fixtureCluster(), objects...)...)
	got, err := Discover(context.Background(), reviews.Gate(), client, Options{})
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	var web []string
	for _, line := range layout(got.Apps) {
		if strings.Contains(line, "games/web") {
			web = append(web, line)
		}
	}
	sameLines(t, "the Deployment behind the pods", web, []string{"instance:web@games Deployment games/web claim"})
}

// Pods are aged against the API server's clock, which dated them: a pod
// made 15 minutes ago on a server an hour ahead of this process, and still
// not ready, is past the start bound - read against this process's clock it
// would be 45 minutes in the future, and young.
func TestPodsAreAgedOnTheAPIServersClock(t *testing.T) {
	serverNow := time.Now().Add(time.Hour)
	set := scaledSts("shop", "db", kv(LabelPartOf+"=shop"), 1, 0)
	set.CreationTimestamp = metav1.NewTime(serverNow.Add(-24 * time.Hour))
	pod := readyPod(controlled("shop", "db-0", "StatefulSet", "db", kv("app=db"), corev1.PodSpec{}), false)
	pod.CreationTimestamp = metav1.NewTime(serverNow.Add(-15 * time.Minute))
	pod.Status.Phase = corev1.PodRunning
	client, _ := clientOf(&secretsAPI{}, set, pod)
	client.SetServerOffset(time.Hour)
	got, err := Discover(context.Background(), (&accesstest.Reviews{}).Gate(), client, Options{})
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	if s := statusByName(t, got.Apps)["shop"]; s.Health != Degraded {
		t.Errorf("a pod not ready for 15 minutes of the server's clock: %+v, want degraded", s)
	}
}
