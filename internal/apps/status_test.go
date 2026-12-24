package apps

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/utils/ptr"

	"github.com/thonicdev/kubetower/internal/access/accesstest"
)

var t0 = time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

// now is the time the fixtures' pods are aged against: an hour after t0.
var now = t0.Add(time.Hour)

// scaled is a Deployment wanting want pods with ready of them ready.
func scaled(ns, name string, labels map[string]string, want, ready int32) *appsv1.Deployment {
	d := deploy(ns, name, labels, nil, kv("app="+name), corev1.PodSpec{})
	d.Spec.Replicas = ptr.To(want)
	d.Status.ReadyReplicas = ready
	// Its rollout done: every pod it wants is of its latest template.
	d.Status.Replicas, d.Status.UpdatedReplicas = want, want
	d.CreationTimestamp = metav1.NewTime(t0)
	return d
}

func scaledSts(ns, name string, labels map[string]string, want, ready int32) *appsv1.StatefulSet {
	s := sts(ns, name, labels, kv("app="+name))
	s.Spec.Replicas = ptr.To(want)
	s.Status.ReadyReplicas = ready
	s.Status.Replicas, s.Status.UpdatedReplicas = want, want
	s.CreationTimestamp = metav1.NewTime(t0)
	return s
}

func readyPod(p *corev1.Pod, ready bool) *corev1.Pod {
	state := corev1.ConditionFalse
	if ready {
		state = corev1.ConditionTrue
	}
	p.Status.Phase = corev1.PodRunning
	p.Status.Conditions = []corev1.PodCondition{{Type: corev1.PodReady, Status: state}}
	if p.CreationTimestamp.IsZero() {
		// Made at t0, an hour before now: a pod not ready has been so for
		// longer than a start takes, as the API server dates every pod.
		p.CreationTimestamp = metav1.NewTime(t0)
	}
	return p
}

func statusByName(t *testing.T, apps []App) map[string]Status {
	t.Helper()
	out := map[string]Status{}
	for _, a := range apps {
		out[a.Name] = a.Status
	}
	return out
}

func TestEveryWorkloadReadyIsHealthy(t *testing.T) {
	shop := kv(LabelPartOf + "=shop")
	ds := &appsv1.DaemonSet{ObjectMeta: om("shop", "agent", shop, nil),
		Spec:   appsv1.DaemonSetSpec{Template: podTemplate(kv("app=agent"), corev1.PodSpec{})},
		Status: appsv1.DaemonSetStatus{DesiredNumberScheduled: 3, NumberReady: 3, UpdatedNumberScheduled: 3}}
	got := statusByName(t, grouped(t, scaled("shop", "web", shop, 2, 2), scaledSts("shop", "db", shop, 1, 1), ds,
		cron("shop", "nightly", shop, corev1.PodSpec{})))["shop"]
	if got.Health != Healthy || got.Workloads != 4 || got.Ready != 6 || got.Desired != 6 || len(got.Unread) != 0 {
		t.Errorf("status = %+v, want healthy, 4 workloads, 6/6, nothing unread", got)
	}
}

func TestAWorkloadShortOfReadyPodsIsDegraded(t *testing.T) {
	shop := kv(LabelPartOf + "=shop")
	got := statusByName(t, grouped(t, scaled("shop", "web", shop, 3, 2), scaledSts("shop", "db", shop, 1, 1)))["shop"]
	if got.Health != Degraded || got.Ready != 3 || got.Desired != 4 {
		t.Errorf("status = %+v, want degraded 3/4", got)
	}
}

// A bare pod not ready is degraded; one that finished wants nothing.
func TestABarePodNotReadyIsDegraded(t *testing.T) {
	notReady := readyPod(&corev1.Pod{ObjectMeta: om("tools", "debug", nil, nil)}, false)
	done := &corev1.Pod{ObjectMeta: om("batch", "once", nil, nil), Status: corev1.PodStatus{Phase: corev1.PodSucceeded}}
	got := statusByName(t, grouped(t, notReady, done))
	if s := got["tools"]; s.Health != Degraded || s.Ready != 0 || s.Desired != 1 {
		t.Errorf("tools = %+v, want degraded 0/1", s)
	}
	if s := got["batch"]; s.Health != Healthy || s.Desired != 0 {
		t.Errorf("batch = %+v, want healthy 0/0", s)
	}
}

func TestEveryDeploymentAndStatefulSetAtZeroIsStopped(t *testing.T) {
	game := kv(LabelPartOf + "=valheim")
	ds := &appsv1.DaemonSet{ObjectMeta: om("games", "exporter", game, nil),
		Spec:   appsv1.DaemonSetSpec{Template: podTemplate(kv("app=exporter"), corev1.PodSpec{})},
		Status: appsv1.DaemonSetStatus{DesiredNumberScheduled: 1, NumberReady: 1}}
	got := statusByName(t, grouped(t, scaled("games", "server", game, 0, 0), scaledSts("games", "world", game, 0, 0), ds))
	if s := got["valheim"]; s.Health != Stopped {
		t.Errorf("valheim = %+v, want stopped: a DaemonSet is left running", s)
	}
	half := kv(LabelPartOf + "=half")
	got = statusByName(t, grouped(t, scaled("games", "a", half, 0, 0), scaled("games", "b", half, 1, 1)))
	if s := got["half"]; s.Health != Healthy {
		t.Errorf("half = %+v, want healthy: one Deployment still runs", s)
	}
	only := &appsv1.DaemonSet{ObjectMeta: om("node", "agent", nil, nil),
		Spec: appsv1.DaemonSetSpec{Template: podTemplate(nil, corev1.PodSpec{})}}
	got = statusByName(t, grouped(t, only))
	if s := got["node"]; s.Health == Stopped {
		t.Errorf("node = %+v: an application with nothing to scale is never stopped", s)
	}
}

// A kind the health is read from that was not read leaves the health
// unknown, never healthy; one that was degraded stays degraded.
func TestAnUnreadKindLeavesTheHealthUnknown(t *testing.T) {
	shop := kv(LabelPartOf + "=shop")
	objects := objectsOf(t, scaled("shop", "web", shop, 1, 1), scaled("bad", "api", nil, 2, 0))
	got := statusByName(t, group(objects, map[string]bool{KindPod: true, KindIngress: true}, now, nil))
	s := got["shop"]
	if s.Health != Unknown || len(s.Unread) != 1 || s.Unread[0].Kind != KindPod || !s.EntryUnread {
		t.Errorf("shop = %+v, want unknown, Pods unread, the entry point unread", s)
	}
	if s := got["bad"]; s.Health != Degraded || len(s.Unread) != 1 {
		t.Errorf("bad = %+v, want degraded with the Pods unread beside it", s)
	}
	// A stopped application is not stopped where its Deployments went unread.
	objects = objectsOf(t, scaledSts("games", "world", kv(LabelPartOf+"=valheim"), 0, 0))
	got = statusByName(t, group(objects, map[string]bool{KindDeployment: true}, now, nil))
	if s := got["valheim"]; s.Health != Unknown {
		t.Errorf("valheim = %+v, want unknown: a Deployment of it may run", s)
	}
}

// The pods of a Deployment the person may not list stand for it: how many
// are ready is seen, how many it wants is not.
func TestPodsStandingForAnUnreadDeploymentAreUnknown(t *testing.T) {
	pod := readyPod(controlled("shop", "web-5d8b-a", "ReplicaSet", "web-5d8b", kv("pod-template-hash=5d8b"), corev1.PodSpec{}), true)
	got := statusByName(t, group(objectsOf(t, pod), map[string]bool{KindDeployment: true}, now, nil))["shop"]
	if got.Health != Unknown || got.Workloads != 1 || len(got.Pods) != 1 {
		t.Errorf("status = %+v, want unknown, one workload, its pod", got)
	}
	var named bool
	for _, p := range got.Unread {
		named = named || (p.Kind == KindDeployment && p.Name == "web")
	}
	if !named {
		t.Errorf("unread = %+v, want Deployment web named", got.Unread)
	}
}

// An operator's pods stand for their controller, which wants the pods that
// have not finished.
func TestPodsOfAnOperatorCountAsTheirController(t *testing.T) {
	got := statusByName(t, grouped(t,
		readyPod(controlled("db", "pg-1", "Cluster", "pg", nil, corev1.PodSpec{}), true),
		readyPod(controlled("db", "pg-2", "Cluster", "pg", nil, corev1.PodSpec{}), false),
	))["db"]
	if got.Health != Degraded || got.Workloads != 1 || got.Ready != 1 || got.Desired != 2 {
		t.Errorf("status = %+v, want degraded, one workload, 1/2", got)
	}
}

func TestThePodsOfAWorkloadAreItsOwn(t *testing.T) {
	shop := kv(LabelPartOf + "=shop")
	got := statusByName(t, grouped(t,
		scaled("shop", "web", shop, 2, 2),
		controlled("shop", "web-5d8b-a", "ReplicaSet", "web-5d8b", kv("pod-template-hash=5d8b"), corev1.PodSpec{}),
		controlled("shop", "web-5d8b-b", "ReplicaSet", "web-5d8b", kv("pod-template-hash=5d8b"), corev1.PodSpec{}),
		cron("shop", "nightly", shop, corev1.PodSpec{}),
		controlled("shop", "nightly-29000000-a", "Job", "nightly-29000000", nil, corev1.PodSpec{}),
		controlled("other", "x-1", "ReplicaSet", "x-1a", kv("pod-template-hash=1a"), corev1.PodSpec{}),
	))["shop"]
	want := "shop/nightly-29000000-a shop/web-5d8b-a shop/web-5d8b-b"
	if strings.Join(got.Pods, " ") != want {
		t.Errorf("pods = %v, want %s", got.Pods, want)
	}
}

// An Ingress host comes before a LoadBalancer's address; https where its TLS
// names the host.
func TestTheEntryPointIsAnIngressHostBeforeALoadBalancer(t *testing.T) {
	game := kv(LabelPartOf + "=minigames")
	lb := svc("games", "mg", game, kv("app=server"))
	lb.Spec.Type = corev1.ServiceTypeLoadBalancer
	lb.Spec.Ports = []corev1.ServicePort{{Port: 25565}}
	lb.Status.LoadBalancer.Ingress = []corev1.LoadBalancerIngress{{IP: "10.0.40.11"}}
	got := statusByName(t, grouped(t, scaled("games", "server", game, 1, 1), lb))["minigames"]
	if got.Entry == nil || got.Entry.Text != "10.0.40.11:25565" || got.Entry.Href != "" || got.Entry.Kind != KindService {
		t.Errorf("entry = %+v, want the LoadBalancer's address and port, no link", got.Entry)
	}

	in := ingress("games", "map", "mg", "")
	in.Labels = game
	in.Spec.Rules[0].Host = "map.home.lan"
	in.Spec.TLS = []networkingv1.IngressTLS{{Hosts: []string{"map.home.lan"}, SecretName: "tls"}}
	got = statusByName(t, grouped(t, scaled("games", "server", game, 1, 1), lb, in))["minigames"]
	if got.Entry == nil || got.Entry.Text != "map.home.lan" || got.Entry.Href != "https://map.home.lan" {
		t.Errorf("entry = %+v, want the Ingress host over https", got.Entry)
	}

	wild := ingress("games", "wild", "mg", "")
	wild.Labels = game
	wild.Spec.Rules[0].Host = "*.home.lan"
	got = statusByName(t, grouped(t, scaled("games", "server", game, 1, 1), wild))["minigames"]
	if got.Entry == nil || got.Entry.Href != "" {
		t.Errorf("entry = %+v, want a wildcard host shown and opening nothing", got.Entry)
	}
}

// owned is metadata controlled by owner (kind/name), created at created.
func owned(ns, name, kind, owner string, created time.Time) metav1.ObjectMeta {
	m := om(ns, name, nil, nil)
	m.CreationTimestamp = metav1.NewTime(created)
	m.OwnerReferences = []metav1.OwnerReference{{Kind: kind, Name: owner, Controller: ptr.To(true)}}
	return m
}

// replicaSet is a Deployment's ReplicaSet of one revision.
func replicaSet(ns, deployment, hash string, revision int, created time.Time) *appsv1.ReplicaSet {
	m := owned(ns, deployment+"-"+hash, "Deployment", deployment, created)
	m.Annotations = map[string]string{revisionAnnotation: fmt.Sprint(revision)}
	return &appsv1.ReplicaSet{ObjectMeta: m}
}

func revision(ns, kind, owner string, n int64, created time.Time) *appsv1.ControllerRevision {
	return &appsv1.ControllerRevision{ObjectMeta: owned(ns, fmt.Sprintf("%s-%d", owner, n), kind, owner, created), Revision: n}
}

// The last deployment is the newest rollout: a Deployment's ReplicaSet of the
// highest revision (not the newest created: a rollback), a StatefulSet's
// ControllerRevision of the highest revision.
func TestTheLastDeploymentIsTheNewestRollout(t *testing.T) {
	shop := kv(LabelPartOf + "=shop")
	web := scaled("shop", "web", shop, 1, 1)
	db := scaledSts("shop", "db", shop, 1, 1)
	// The older one first: the newest wins whatever the order.
	got := statusByName(t, grouped(t,
		revision("shop", "StatefulSet", "db", 1, t0.Add(1*time.Hour)),
		revision("shop", "StatefulSet", "db", 2, t0.Add(24*time.Hour)),
		db,
		replicaSet("shop", "web", "a", 3, t0.Add(48*time.Hour)),
		replicaSet("shop", "web", "b", 2, t0.Add(72*time.Hour)),
		web,
	))["shop"]
	if !got.Deployed.Equal(t0.Add(48*time.Hour)) || got.DeployedBy != "Deployment/web" {
		t.Errorf("deployed = %v by %q, want the Deployment's ReplicaSet of revision 3", got.Deployed, got.DeployedBy)
	}
	got = statusByName(t, grouped(t, revision("shop", "StatefulSet", "db", 1, t0.Add(1*time.Hour)),
		revision("shop", "StatefulSet", "db", 2, t0.Add(24*time.Hour)), db))["shop"]
	if !got.Deployed.Equal(t0.Add(24*time.Hour)) || got.DeployedBy != "StatefulSet/db" {
		t.Errorf("deployed = %v by %q, want the StatefulSet's revision 2", got.Deployed, got.DeployedBy)
	}
}

// A rollback (kubectl rollout undo) reuses an old ReplicaSet: its revision
// goes up and its creation stays old. The app is dated when the controller
// brought it back to the template, as its Progressing condition says, and
// only when that condition names the ReplicaSet of the newest revision.
func TestARollbackIsDatedAtTheRollback(t *testing.T) {
	shop := kv(LabelPartOf + "=shop")
	progressed := func(rs string, reason string) *appsv1.Deployment {
		d := scaled("shop", "web", shop, 2, 2)
		d.Status.Conditions = []appsv1.DeploymentCondition{{Type: appsv1.DeploymentProgressing,
			Status: corev1.ConditionTrue, Reason: reason,
			Message:        fmt.Sprintf("ReplicaSet %q has successfully progressed.", rs),
			LastUpdateTime: metav1.NewTime(t0.Add(480 * time.Hour))}}
		return d
	}
	// web-a made at 12h, rolled back to (revision 3) at 480h; web-b, made
	// at 72h, is revision 2.
	reused := replicaSet("shop", "web", "a", 3, t0.Add(12*time.Hour))
	reused.Annotations[revisionHistoryAnnotation] = "1"
	newer := replicaSet("shop", "web", "b", 2, t0.Add(72*time.Hour))
	for name, c := range map[string]struct {
		d    *appsv1.Deployment
		want time.Duration
	}{
		"after the undo":            {progressed("web-a", "NewReplicaSetAvailable"), 480 * time.Hour},
		"during the undo":           {progressed("web-a", "ReplicaSetUpdated"), 480 * time.Hour},
		"naming another ReplicaSet": {progressed("web-b", "NewReplicaSetAvailable"), 12 * time.Hour},
		"a reason of no rollout":    {progressed("web-a", "ProgressDeadlineExceeded"), 12 * time.Hour},
		"found again":               {progressed("web-a", "FoundNewReplicaSet"), 480 * time.Hour},
		"created as new":            {progressed("web-a", "NewReplicaSetCreated"), 480 * time.Hour},
		"a condition not true": {func() *appsv1.Deployment {
			d := progressed("web-a", "NewReplicaSetAvailable")
			d.Status.Conditions[0].Status = corev1.ConditionFalse
			return d
		}(), 12 * time.Hour},
	} {
		got := statusByName(t, grouped(t, reused, newer, c.d))["shop"]
		if !got.Deployed.Equal(t0.Add(c.want)) {
			t.Errorf("%s: deployed = %v, want %v", name, got.Deployed, t0.Add(c.want))
		}
	}
}

// Where the Progressing condition cannot date a rollback, the date falls back
// to the creation of the ReplicaSet brought back; a pause then a resume moves
// the date of a rollback, complete or not, to the resume.
func TestARollbackTheConditionCannotDate(t *testing.T) {
	shop := kv(LabelPartOf + "=shop")
	reused := replicaSet("shop", "web", "a", 3, t0.Add(12*time.Hour))
	reused.Annotations[revisionHistoryAnnotation] = "1"
	newer := replicaSet("shop", "web", "b", 2, t0.Add(72*time.Hour))
	// The conditions as the Deployment controller writes them.
	with := func(replicas int32, paused bool, status corev1.ConditionStatus, reason, message string, h time.Duration) *appsv1.Deployment {
		d := scaled("shop", "web", shop, replicas, replicas)
		d.Spec.Paused = paused
		d.Status.Conditions = []appsv1.DeploymentCondition{{Type: appsv1.DeploymentProgressing,
			Status: status, Reason: reason, Message: message, LastUpdateTime: metav1.NewTime(t0.Add(h))}}
		return d
	}
	const creation = 12 * time.Hour
	for _, c := range []struct {
		name string
		d    *appsv1.Deployment
		want time.Duration
	}{
		{"past its progress deadline", with(2, false, corev1.ConditionFalse, "ProgressDeadlineExceeded",
			`ReplicaSet "web-a" has timed out progressing.`, 480*time.Hour), creation},
		{"made while stopped", with(0, false, corev1.ConditionTrue, "NewReplicaSetAvailable",
			`ReplicaSet "web-b" has successfully progressed.`, 73*time.Hour), creation},
		{"made while stopped, then started", with(2, false, corev1.ConditionTrue, "NewReplicaSetAvailable",
			`ReplicaSet "web-b" has successfully progressed.`, 73*time.Hour), creation},
		// One rollback, completed at 480h, paused at 900h, resumed at 950h.
		{"completed", with(2, false, corev1.ConditionTrue, "NewReplicaSetAvailable",
			`ReplicaSet "web-a" has successfully progressed.`, 480*time.Hour), 480 * time.Hour},
		{"completed, then paused", with(2, true, corev1.ConditionUnknown, "DeploymentPaused",
			"Deployment is paused", 900*time.Hour), creation},
		{"completed, paused, then resumed", with(2, false, corev1.ConditionTrue, "NewReplicaSetAvailable",
			`ReplicaSet "web-a" has successfully progressed.`, 950*time.Hour), 950 * time.Hour},
	} {
		got := statusByName(t, grouped(t, reused, newer, c.d))["shop"]
		if !got.Deployed.Equal(t0.Add(c.want)) {
			t.Errorf("%s: deployed = %v, want %v", c.name, got.Deployed, t0.Add(c.want))
		}
	}
}

// The Progressing condition moves without any rollout while a rollout is
// unfinished: a Stop (0 of 0 counts as complete), a resume, a scale. So it
// dates only a ReplicaSet a rollback reused; any other Deployment keeps its
// newest ReplicaSet's creation, whatever the condition says.
func TestTheConditionDatesOnlyAReusedReplicaSet(t *testing.T) {
	shop := kv(LabelPartOf + "=shop")
	rs := replicaSet("shop", "web", "a", 1, t0.Add(12*time.Hour))
	at := func(replicas int32, reason string, h time.Duration) *appsv1.Deployment {
		d := scaled("shop", "web", shop, replicas, replicas)
		d.Status.Conditions = []appsv1.DeploymentCondition{{Type: appsv1.DeploymentProgressing,
			Status: corev1.ConditionTrue, Reason: reason,
			Message:        fmt.Sprintf("ReplicaSet %q has successfully progressed.", "web-a"),
			LastUpdateTime: metav1.NewTime(t0.Add(h))}}
		return d
	}
	for name, d := range map[string]*appsv1.Deployment{
		"stopped past its deadline": at(0, "NewReplicaSetAvailable", 400*time.Hour),
		"started again after that":  at(2, "NewReplicaSetAvailable", 400*time.Hour),
		"resumed":                   at(2, "NewReplicaSetAvailable", 70*time.Hour),
		"scaled while failing":      at(3, "ReplicaSetUpdated", 350*time.Hour),
	} {
		got := statusByName(t, grouped(t, rs, d))["shop"]
		if !got.Deployed.Equal(t0.Add(12 * time.Hour)) {
			t.Errorf("%s: deployed = %v, want the ReplicaSet's %v", name, got.Deployed, t0.Add(12*time.Hour))
		}
	}
}

// A scale is no deployment: Stop and Start scale, and the date stays where
// the last rollout put it. With no rollout read there is no date at all,
// never the workload's creation.
func TestAScaleDoesNotMoveTheLastDeployment(t *testing.T) {
	shop := kv(LabelPartOf + "=shop")
	before := scaled("shop", "web", shop, 2, 2)
	before.Status.Conditions = []appsv1.DeploymentCondition{{Type: appsv1.DeploymentProgressing,
		LastUpdateTime: metav1.NewTime(t0.Add(24 * time.Hour))}}
	after := scaled("shop", "web", shop, 0, 0)
	after.Status.Conditions = []appsv1.DeploymentCondition{{Type: appsv1.DeploymentProgressing,
		LastUpdateTime: metav1.NewTime(t0.Add(96 * time.Hour))}}
	rs := replicaSet("shop", "web", "a", 1, t0.Add(12*time.Hour))
	for _, d := range []*appsv1.Deployment{before, after} {
		got := statusByName(t, grouped(t, rs, d))["shop"]
		if !got.Deployed.Equal(t0.Add(12 * time.Hour)) {
			t.Errorf("replicas %d: deployed = %v, want the ReplicaSet's %v", *d.Spec.Replicas, got.Deployed, t0.Add(12*time.Hour))
		}
	}
	got := statusByName(t, grouped(t, before, scaledSts("shop", "db", shop, 1, 1)))["shop"]
	if !got.Deployed.IsZero() || got.DeployedBy != "" {
		t.Errorf("no rollout read: deployed = %v by %q, want none", got.Deployed, got.DeployedBy)
	}
	// The pods of a Deployment not read are made by a scale too.
	pod := readyPod(controlled("shop", "web-a-1", "ReplicaSet", "web-a", kv("pod-template-hash=a"), corev1.PodSpec{}), true)
	pod.CreationTimestamp = metav1.NewTime(t0.Add(200 * time.Hour))
	got = statusByName(t, group(objectsOf(t, pod), map[string]bool{KindDeployment: true}, now, nil))["shop"]
	if !got.Deployed.IsZero() {
		t.Errorf("standing Deployment: deployed = %v, want none (a pod's creation is a scale's)", got.Deployed)
	}
}

// job is a Job of completions, in its status.
func job(ns, name string, labels map[string]string, completions int32, status batchv1.JobStatus) *batchv1.Job {
	return &batchv1.Job{ObjectMeta: om(ns, name, labels, nil),
		Spec: batchv1.JobSpec{Completions: ptr.To(completions)}, Status: status}
}

func finished(p *corev1.Pod, phase corev1.PodPhase) *corev1.Pod {
	p.Status.Phase = phase
	return p
}

// A Job that succeeded after a retry is done, not degraded by the pod that
// failed first; a Job that failed, or has a failed pod and is not done yet,
// is degraded; without the Job, its pods decide.
func TestAJobIsJudgedByItsOwnStatus(t *testing.T) {
	batch := kv(LabelPartOf + "=batch")
	failedPod := finished(controlled("batch", "load-a", "Job", "load", batch, corev1.PodSpec{}), corev1.PodFailed)
	donePod := finished(controlled("batch", "load-b", "Job", "load", batch, corev1.PodSpec{}), corev1.PodSucceeded)
	complete := batchv1.JobStatus{Succeeded: 1, Failed: 1,
		Conditions: []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: corev1.ConditionTrue}}}
	got := statusByName(t, grouped(t, failedPod, donePod, job("batch", "load", batch, 1, complete)))["batch"]
	if got.Health != Healthy || got.Desired != 0 {
		t.Errorf("complete after a retry: %+v, want healthy, nothing wanted", got)
	}
	// Complete by its success policy, short of its completions.
	policy := batchv1.JobStatus{Succeeded: 1, Failed: 2,
		Conditions: []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: corev1.ConditionTrue}}}
	got = statusByName(t, grouped(t, failedPod, donePod, job("batch", "load", batch, 3, policy)))["batch"]
	if got.Health != Healthy {
		t.Errorf("complete short of completions: %+v, want healthy", got)
	}
	// Succeeded reaching the completions, no condition yet.
	counted := batchv1.JobStatus{Succeeded: 2, Failed: 3}
	got = statusByName(t, grouped(t, failedPod, donePod, job("batch", "load", batch, 2, counted)))["batch"]
	if got.Health != Healthy {
		t.Errorf("succeeded = completions: %+v, want healthy", got)
	}
	failed := batchv1.JobStatus{Failed: 6,
		Conditions: []batchv1.JobCondition{{Type: batchv1.JobFailed, Status: corev1.ConditionTrue}}}
	got = statusByName(t, grouped(t, failedPod, job("batch", "load", batch, 1, failed)))["batch"]
	if got.Health != Degraded {
		t.Errorf("failed: %+v, want degraded", got)
	}
	// A Job with a failed pod and no completion is failing, between two
	// attempts (restartPolicy Never, no active pod) and during one alike.
	running := readyPod(controlled("batch", "load-c", "Job", "load", batch, corev1.PodSpec{}), true)
	retrying := batchv1.JobStatus{Active: 1, Failed: 1, Ready: ptr.To(int32(1))}
	got = statusByName(t, grouped(t, failedPod, running, job("batch", "load", batch, 1, retrying)))["batch"]
	if got.Health != Degraded {
		t.Errorf("retrying after a failure: %+v, want degraded", got)
	}
	between := batchv1.JobStatus{Failed: 2}
	got = statusByName(t, grouped(t, failedPod, job("batch", "load", batch, 1, between)))["batch"]
	if got.Health != Degraded {
		t.Errorf("failed 2, active 0, no condition: %+v, want degraded", got)
	}
	// A pod failed earlier, and its active pods run and are ready: failing,
	// and counted as they are (90 of 100 done, 4 running).
	busy := batchv1.JobStatus{Active: 4, Ready: ptr.To(int32(4)), Succeeded: 90, Failed: 1}
	var four []runtime.Object
	for _, n := range []string{"load-d", "load-e", "load-f", "load-g"} {
		four = append(four, readyPod(controlled("batch", n, "Job", "load", batch, corev1.PodSpec{}), true))
	}
	got = statusByName(t, grouped(t, append(four, failedPod, job("batch", "load", batch, 100, busy))...))["batch"]
	if got.Health != Degraded || got.Ready != 4 || got.Desired != 4 {
		t.Errorf("90 of 100 done, 4 running after a failure: %+v, want degraded 4/4", got)
	}
	// Running with no failure is as its pods are.
	first := batchv1.JobStatus{Active: 1, Ready: ptr.To(int32(1))}
	got = statusByName(t, grouped(t, running, job("batch", "load", batch, 1, first)))["batch"]
	if got.Health != Healthy || got.Ready != 1 || got.Desired != 1 {
		t.Errorf("first attempt running: %+v, want healthy 1/1", got)
	}
	got = statusByName(t, grouped(t, failedPod, donePod))["batch"]
	if got.Health != Degraded {
		t.Errorf("Job not read: %+v, want its failed pod to count", got)
	}
}

// A Job between two attempts (a pod failed, none active) is degraded and
// counts the pods its next attempt wants, not 0/0: the completions missing, at
// most parallelism at once. One that wants no pod counts none.
func TestAJobBetweenTwoAttemptsCountsThePodsItWants(t *testing.T) {
	batch := kv(LabelPartOf + "=batch")
	failedPod := finished(controlled("batch", "load-a", "Job", "load", batch, corev1.PodSpec{}), corev1.PodFailed)
	one := ptr.To(int32(1))
	for _, c := range []struct {
		name    string
		spec    batchv1.JobSpec
		status  batchv1.JobStatus
		desired int
	}{
		{"one completion", batchv1.JobSpec{Completions: one}, batchv1.JobStatus{Failed: 1}, 1},
		{"past its backoff limit, not Failed yet", batchv1.JobSpec{BackoffLimit: ptr.To(int32(0)), Completions: one},
			batchv1.JobStatus{Failed: 1}, 1},
		{"Failed", batchv1.JobSpec{Completions: one}, batchv1.JobStatus{Failed: 1,
			Conditions: []batchv1.JobCondition{{Type: batchv1.JobFailed, Status: corev1.ConditionTrue}}}, 1},
		{"parallelism under the completions missing", batchv1.JobSpec{Parallelism: ptr.To(int32(3)), Completions: ptr.To(int32(10))},
			batchv1.JobStatus{Failed: 1, Succeeded: 4}, 3},
		{"parallelism over the completions missing", batchv1.JobSpec{Parallelism: ptr.To(int32(3)), Completions: ptr.To(int32(10))},
			batchv1.JobStatus{Failed: 1, Succeeded: 8}, 2},
		{"completions unset", batchv1.JobSpec{Parallelism: ptr.To(int32(2))}, batchv1.JobStatus{Failed: 1}, 2},
		{"completions and parallelism unset", batchv1.JobSpec{}, batchv1.JobStatus{Failed: 1}, 1},
		{"an index failed for good", batchv1.JobSpec{Parallelism: ptr.To(int32(3)), Completions: ptr.To(int32(3))},
			batchv1.JobStatus{Failed: 2, Succeeded: 1, FailedIndexes: ptr.To("0")}, 1},
		{"ranges of indexes failed for good", batchv1.JobSpec{Parallelism: ptr.To(int32(10)), Completions: ptr.To(int32(10))},
			batchv1.JobStatus{Failed: 6, Succeeded: 2, FailedIndexes: ptr.To("1,3-5")}, 4},
		{"parallelism under the indexes left", batchv1.JobSpec{Parallelism: ptr.To(int32(2)), Completions: ptr.To(int32(10))},
			batchv1.JobStatus{Failed: 6, Succeeded: 2, FailedIndexes: ptr.To("1,3-5")}, 2},
		{"no index failed for good", batchv1.JobSpec{Parallelism: ptr.To(int32(3)), Completions: ptr.To(int32(3))},
			batchv1.JobStatus{Failed: 1, Succeeded: 1, FailedIndexes: ptr.To("")}, 2},
		{"a part that does not read", batchv1.JobSpec{Parallelism: ptr.To(int32(10)), Completions: ptr.To(int32(10))},
			batchv1.JobStatus{Failed: 3, Succeeded: 0, FailedIndexes: ptr.To("1,x,7-,5-3")}, 9},
		{"no index left, not Failed yet", batchv1.JobSpec{Parallelism: ptr.To(int32(3)), Completions: ptr.To(int32(3))},
			batchv1.JobStatus{Failed: 2, Succeeded: 1, FailedIndexes: ptr.To("0,2")}, 0},
		{"more failed than completions", batchv1.JobSpec{Parallelism: ptr.To(int32(3)), Completions: ptr.To(int32(3))},
			batchv1.JobStatus{Failed: 9, Succeeded: 0, FailedIndexes: ptr.To("0-8")}, 0},
		{"suspended", batchv1.JobSpec{Suspend: ptr.To(true), Completions: one}, batchv1.JobStatus{Failed: 1}, 0},
		{"resumed", batchv1.JobSpec{Suspend: ptr.To(false), Completions: one}, batchv1.JobStatus{Failed: 1}, 1},
		{"parallelism 0", batchv1.JobSpec{Parallelism: ptr.To(int32(0)), Completions: one}, batchv1.JobStatus{Failed: 1}, 0},
	} {
		j := &batchv1.Job{ObjectMeta: om("batch", "load", batch, nil), Spec: c.spec, Status: c.status}
		app := grouped(t, failedPod, j)
		got := statusByName(t, app)["batch"]
		if got.Health != Degraded || got.Ready != 0 || got.Desired != c.desired {
			t.Errorf("%s: %s %d/%d, want degraded 0/%d", c.name, got.Health, got.Ready, got.Desired, c.desired)
		}
		// The page's member reads the same.
		var seen bool
		for _, m := range app[0].Members {
			if m.Kind != KindJob {
				continue
			}
			seen = true
			if m.Facts.Pods != CheckFailing || m.Facts.Ready != 0 || m.Facts.Desired != c.desired {
				t.Errorf("%s: the member reads %+v, want failing 0/%d", c.name, m.Facts, c.desired)
			}
		}
		if !seen {
			t.Errorf("%s: no Job among the members %+v", c.name, app[0].Members)
		}
	}

	// With no pod failed there is no attempt to count: a Job just made, or
	// between two pods of its completions, reads 0/0 and healthy.
	donePod := finished(controlled("batch", "load-b", "Job", "load", batch, corev1.PodSpec{}), corev1.PodSucceeded)
	for _, done := range []int32{0, 1} {
		got := statusByName(t, grouped(t, donePod, job("batch", "load", batch, 3, batchv1.JobStatus{Succeeded: done})))["batch"]
		if got.Health != Healthy || got.Ready != 0 || got.Desired != 0 {
			t.Errorf("%d of 3 done, none failed: %s %d/%d, want healthy 0/0", done, got.Health, got.Ready, got.Desired)
		}
	}

	// Beside a healthy Deployment: degraded, and the counts of both.
	got := statusByName(t, grouped(t, scaled("batch", "web", batch, 2, 2), failedPod,
		job("batch", "load", batch, 1, batchv1.JobStatus{Failed: 1})))["batch"]
	if got.Health != Degraded || got.Workloads != 2 || got.Ready != 2 || got.Desired != 3 {
		t.Errorf("beside a healthy Deployment: %+v, want degraded 2/3 over two workloads", got)
	}
}

// Discover names, on an application's unread kind, what became of its read.
func TestAnUnreadKindCarriesItsState(t *testing.T) {
	reviews := &accesstest.Reviews{Answer: func(q accesstest.Question) (bool, error) {
		return q.Attributes.Resource != "pods", nil
	}}
	client, _ := clientOf(&secretsAPI{}, fixtureCluster()...)
	got, err := Discover(context.Background(), reviews.Gate(), client,
		Options{ClusterNamespaces: []string{"default", "games", "tools"}})
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	for _, a := range got.Apps {
		if len(a.Status.Unread) != 1 || a.Status.Unread[0].State != Denied || a.Status.Health == Healthy {
			t.Errorf("%s = %+v, want the Pods denied, never healthy", a.Name, a.Status)
		}
	}
}

// Two namespaces' reads are one: a Helm release over both is one
// application, and a kind is read only where both read it.
func TestMergeJoinsAnApplicationReadInTwoNamespaces(t *testing.T) {
	release := kv(AnnotationRelease+"=shop", AnnotationReleaseNS+"=shop")
	web := scaled("shop", "web", nil, 2, 2)
	web.Annotations = release
	db := scaledSts("shop-db", "db", nil, 1, 0)
	db.Annotations = release
	a := Discovery{Namespace: "shop", Apps: group(objectsOf(t, web), nil, now, nil), Kinds: []KindRead{{Kind: KindPod, State: Read}}}
	b := Discovery{Namespace: "shop-db", Apps: group(objectsOf(t, db), nil, now, nil),
		Kinds: []KindRead{{Kind: KindPod, State: Denied}}}
	got := Merge([]Discovery{a, b})
	if len(got.Apps) != 1 {
		t.Fatalf("apps = %+v, want one", appKeys(got.Apps))
	}
	s := got.Apps[0].Status
	if s.Health != Degraded || s.Workloads != 2 || s.Ready != 2 || s.Desired != 3 ||
		strings.Join(got.Apps[0].Namespaces, ",") != "shop,shop-db" {
		t.Errorf("merged = %+v in %v, want degraded 2/3 over both namespaces", s, got.Apps[0].Namespaces)
	}
	if len(got.Kinds) != 1 || got.Kinds[0].State != Denied || got.Namespace != "shop,shop-db" {
		t.Errorf("kinds = %+v namespace %q, want the Pods denied, both namespaces", got.Kinds, got.Namespace)
	}
}

// An application rolling out in one of its two namespaces is progressing,
// whichever is read first.
func TestMergeIsProgressingWhereEitherNamespaceIs(t *testing.T) {
	release := kv(AnnotationRelease+"=shop", AnnotationReleaseNS+"=shop")
	web := scaled("shop", "web", nil, 2, 2)
	web.Annotations = release
	db := scaled("shop-db", "db", nil, 2, 1)
	db.Annotations = release
	db.Status.Conditions = []appsv1.DeploymentCondition{{
		Type: appsv1.DeploymentProgressing, Status: corev1.ConditionTrue, Reason: "ReplicaSetUpdated"}}
	healthy := Discovery{Namespace: "shop", Apps: grouped(t, web)}
	rolling := Discovery{Namespace: "shop-db", Apps: grouped(t, db)}
	if h, r := healthy.Apps[0].Status.Health, rolling.Apps[0].Status.Health; h != Healthy || r != Progressing {
		t.Fatalf("read apart: %s and %s, want healthy and progressing", h, r)
	}
	for _, order := range [][]Discovery{{healthy, rolling}, {rolling, healthy}} {
		got := Merge(order)
		if len(got.Apps) != 1 || got.Apps[0].Status.Health != Progressing {
			t.Errorf("%s first: %+v, want one application progressing", order[0].Namespace, got.Apps)
		}
	}
}

// https where a TLS entry covers the host: by name, by a wildcard one label
// deep, or naming no host. A path holding a regular expression is shown and
// the link opens the host's root.
func TestTheEntryLinkFollowsTheTLSAndLeavesARegexOut(t *testing.T) {
	game := kv(LabelPartOf + "=minigames")
	cases := []struct {
		host, path string
		tls        []networkingv1.IngressTLS
		want       string
	}{
		{"map.home.lan", "", []networkingv1.IngressTLS{{Hosts: []string{"*.home.lan"}}}, "https://map.home.lan"},
		{"a.map.home.lan", "", []networkingv1.IngressTLS{{Hosts: []string{"*.home.lan"}}}, "http://a.map.home.lan"},
		{"home.lan", "", []networkingv1.IngressTLS{{Hosts: []string{"*.home.lan"}}}, "http://home.lan"},
		{"map.home.lan", "", []networkingv1.IngressTLS{{SecretName: "tls"}}, "https://map.home.lan"},
		{"map.home.lan", "", []networkingv1.IngressTLS{{Hosts: []string{"other.lan"}}}, "http://map.home.lan"},
		{"map.home.lan", "/tiles", nil, "http://map.home.lan/tiles"},
		{"map.home.lan", "/api(/|$)(.*)", nil, "http://map.home.lan"},
		{"map.home.lan", "/v[0-9]+", nil, "http://map.home.lan"},
	}
	for _, c := range cases {
		in := ingress("games", "map", "mg", "")
		in.Labels = game
		in.Spec.Rules[0].Host = c.host
		if c.path != "" {
			in.Spec.Rules[0].HTTP.Paths[0].Path = c.path
		}
		in.Spec.TLS = c.tls
		got := statusByName(t, grouped(t, scaled("games", "server", game, 1, 1), in))["minigames"]
		if got.Entry == nil || got.Entry.Href != c.want || got.Entry.Text != c.host+c.path {
			t.Errorf("%s%s with TLS %+v: entry = %+v, want href %s", c.host, c.path, c.tls, got.Entry, c.want)
		}
	}
}

// A kind one namespace of the selection did not read is unread for every
// application, one seen only in the other namespace too: it may have members
// there of that kind. Each kind is named once.
func TestAKindUnreadInOneNamespaceIsUnreadForEveryApplication(t *testing.T) {
	release := kv(AnnotationRelease+"=shop", AnnotationReleaseNS+"=shop")
	web := scaled("shop", "web", nil, 2, 2)
	web.Annotations = release
	a := Discovery{Namespace: "shop", Apps: group(objectsOf(t, web), nil, now, nil),
		Kinds: []KindRead{{Kind: KindDeployment, State: Read}, {Kind: KindIngress, State: Read}}}
	b := Discovery{Namespace: "shop-db", Apps: nil,
		Kinds: []KindRead{{Kind: KindDeployment, State: Denied, Note: "deployments is forbidden in shop-db"},
			{Kind: KindIngress, State: Denied, Note: "ingresses is forbidden in shop-db"}}}
	got := Merge([]Discovery{a, b})
	if len(got.Apps) != 1 {
		t.Fatalf("apps = %+v, want one", appKeys(got.Apps))
	}
	s := got.Apps[0].Status
	if s.Health != Unknown || len(s.Unread) != 1 || s.Unread[0].Kind != KindDeployment || s.Unread[0].State != Denied ||
		!s.EntryUnread {
		t.Errorf("status = %+v, want unknown, the Deployments denied in shop-db named, the entry unread", s)
	}

	// Both namespaces' readings of one application, each with its own note:
	// the kind is named once.
	pods := map[string]bool{KindPod: true}
	db := scaledSts("shop-db", "db", nil, 1, 1)
	db.Annotations = release
	c := Discovery{Namespace: "shop", Apps: group(objectsOf(t, web), pods, now, nil),
		Kinds: []KindRead{{Kind: KindPod, State: Denied, Note: "pods is forbidden in shop"}}}
	d := Discovery{Namespace: "shop-db", Apps: group(objectsOf(t, db), pods, now, nil),
		Kinds: []KindRead{{Kind: KindPod, State: Denied, Note: "pods is forbidden in shop-db"}}}
	withKindStates(c.Apps, c.Kinds)
	withKindStates(d.Apps, d.Kinds)
	got = Merge([]Discovery{c, d})
	if parts := got.Apps[0].Status.Unread; len(parts) != 1 || parts[0].Kind != KindPod {
		t.Errorf("unread = %+v, want the Pods once", parts)
	}
}

// A workload short of pods while it rolls out is on its way, never a fault:
// a Deployment replacing its pods, its first rollout, a StatefulSet
// replacing one pod at a time. The application then reads progressing, and
// each of those members' pods too.
func TestAWorkloadMidRolloutIsProgressingNotDegraded(t *testing.T) {
	shop := kv(LabelPartOf + "=shop")
	// 4 wanted, 3 ready, 2 of the new template: maxUnavailable at work.
	web := scaled("shop", "web", shop, 4, 3)
	web.Status.UpdatedReplicas = 2
	// Created a moment ago: every pod new, not all ready yet.
	api := scaled("shop", "api", shop, 2, 0)
	api.Status.Conditions = []appsv1.DeploymentCondition{{Type: appsv1.DeploymentProgressing,
		Status: corev1.ConditionTrue, Reason: "NewReplicaSetCreated"}}
	// One pod at a time, the second of three, its revision made a minute ago.
	db := scaledSts("shop", "db", shop, 3, 2)
	db.Status.UpdatedReplicas = 1
	got := grouped(t, web, api, db, revision("shop", "StatefulSet", "db", 2, now.Add(-time.Minute)))
	if s := statusByName(t, got)["shop"]; s.Health != Progressing || s.Ready != 5 || s.Desired != 9 {
		t.Errorf("status = %+v, want progressing 5/9", s)
	}
	for _, m := range []struct{ kind, name string }{{KindDeployment, "web"}, {KindDeployment, "api"}, {KindStatefulSet, "db"}} {
		if f := memberOf(t, got, "shop", m.kind, m.name).Facts; f.Pods != CheckProgressing {
			t.Errorf("%s %s's pods = %q, want progressing", m.kind, m.name, f.Pods)
		}
	}
}

// The same StatefulSet with its new pod made and starting: progressing.
func TestAStatefulSetMidRolloutWithItsNewPodStartingIsProgressing(t *testing.T) {
	shop := kv(LabelPartOf + "=shop")
	db := scaledSts("shop", "db", shop, 3, 2)
	db.Status.UpdatedReplicas = 1
	starting := agedPod(controlled("shop", "db-1", "StatefulSet", "db", nil, corev1.PodSpec{}), 2*time.Minute)
	got := grouped(t, db, starting)
	if s := statusByName(t, got)["shop"]; s.Health != Progressing || s.Ready != 2 || s.Desired != 3 {
		t.Errorf("status = %+v, want progressing 2/3", s)
	}
	if f := memberOf(t, got, "shop", KindStatefulSet, "db").Facts; f.Pods != CheckProgressing {
		t.Errorf("db's pods = %q, want progressing", f.Pods)
	}
}

// A StatefulSet or a DaemonSet rolling out deletes a pod, waits for it to
// go, and only then makes its replacement. The pod on its way out, and the
// gap once it is gone, are the rollout on its way while it moves within
// startBound - of the time the old pod was due to go, or of the newest
// thing the controller did (a pod made, a revision) - and a fault after.
// An operator's pod, or a bare one, being deleted is on its way the same.
func TestAPodBetweenItsDeletionAndItsReplacementIsOnItsWay(t *testing.T) {
	shop := kv(LabelPartOf + "=shop")
	young, old := 2*time.Minute, startBound+time.Minute
	sts := func() *appsv1.StatefulSet {
		s := scaledSts("shop", "db", shop, 3, 2)
		s.Status.UpdatedReplicas = 1
		s.Status.CurrentRevision, s.Status.UpdateRevision = "db-1", "db-2"
		return s
	}
	ds := func() *appsv1.DaemonSet {
		return &appsv1.DaemonSet{ObjectMeta: om("shop", "agent", shop, nil),
			Spec:   appsv1.DaemonSetSpec{Template: podTemplate(kv("app=agent"), corev1.PodSpec{})},
			Status: appsv1.DaemonSetStatus{DesiredNumberScheduled: 3, NumberReady: 2, UpdatedNumberScheduled: 1}}
	}
	// ready is a pod of the controller, made age ago and ready.
	ready := func(name, kind, owner string, age time.Duration) *corev1.Pod {
		p := readyPod(controlled("shop", name, kind, owner, nil, corev1.PodSpec{}), true)
		p.CreationTimestamp = metav1.NewTime(now.Add(-age))
		return p
	}
	// leaving is a pod of the controller, not ready, whose deletion was due
	// age ago (a negative age: still in its grace period).
	leaving := func(name, kind, owner string, age time.Duration) *corev1.Pod {
		p := readyPod(controlled("shop", name, kind, owner, nil, corev1.PodSpec{}), false)
		p.DeletionTimestamp = ptr.To(metav1.NewTime(now.Add(-age)))
		return p
	}
	// in grace is a deletion due 30 seconds from now; overdue past the bound.
	inGrace, overdue := -30*time.Second, old
	cases := map[string]func(fresh bool) []runtime.Object{
		"StatefulSet, the old pod in its grace period": func(fresh bool) []runtime.Object {
			due := inGrace
			if !fresh {
				due = overdue
			}
			return []runtime.Object{sts(), ready("db-0", "StatefulSet", "db", 3*time.Hour), leaving("db-1", "StatefulSet", "db", due)}
		},
		"StatefulSet, the old pod gone and its replacement not made": func(fresh bool) []runtime.Object {
			last := young
			if !fresh {
				last = old
			}
			return []runtime.Object{sts(), ready("db-0", "StatefulSet", "db", 3*time.Hour), ready("db-2", "StatefulSet", "db", last)}
		},
		"StatefulSet, the gap dated by its new revision": func(fresh bool) []runtime.Object {
			last := young
			if !fresh {
				last = old
			}
			return []runtime.Object{sts(), revision("shop", "StatefulSet", "db", 2, now.Add(-last))}
		},
		"DaemonSet, the old pod in its grace period": func(fresh bool) []runtime.Object {
			due := inGrace
			if !fresh {
				due = overdue
			}
			return []runtime.Object{ds(), ready("agent-a", "DaemonSet", "agent", 3*time.Hour), leaving("agent-b", "DaemonSet", "agent", due)}
		},
		"DaemonSet, the old pod gone and its replacement not made": func(fresh bool) []runtime.Object {
			last := young
			if !fresh {
				last = old
			}
			return []runtime.Object{ds(), ready("agent-a", "DaemonSet", "agent", 3*time.Hour), ready("agent-c", "DaemonSet", "agent", last)}
		},
		"an operator's pod being deleted": func(fresh bool) []runtime.Object {
			due := inGrace
			if !fresh {
				due = overdue
			}
			return []runtime.Object{ready("pg-1", "Cluster", "pg", 3*time.Hour), leaving("pg-2", "Cluster", "pg", due)}
		},
		"a bare pod being deleted": func(fresh bool) []runtime.Object {
			p := readyPod(&corev1.Pod{ObjectMeta: om("shop", "debug", shop, nil)}, false)
			due := inGrace
			if !fresh {
				due = overdue
			}
			p.DeletionTimestamp = ptr.To(metav1.NewTime(now.Add(-due)))
			return []runtime.Object{p}
		},
	}
	for name, objects := range cases {
		for fresh, want := range map[bool]Health{true: Progressing, false: Degraded} {
			if s := statusByName(t, grouped(t, objects(fresh)...))["shop"]; s.Health != want {
				t.Errorf("%s, within the bound %v: %+v, want %s", name, fresh, s, want)
			}
		}
	}
	// The page reads the StatefulSet's pods as the card reads the application.
	for fresh, want := range map[bool]CheckState{true: CheckProgressing, false: CheckFailing} {
		got := grouped(t, cases["StatefulSet, the old pod in its grace period"](fresh)...)
		if f := memberOf(t, got, "shop", KindStatefulSet, "db").Facts; f.Pods != want {
			t.Errorf("db's pods, within the bound %v: %q, want %q", fresh, f.Pods, want)
		}
	}
	// A pod on its way out that crashes meanwhile is no fault of its
	// workload's: its replacement is judged when it comes.
	crashing := leaving("db-1", "StatefulSet", "db", inGrace)
	crashing.Status.ContainerStatuses = []corev1.ContainerStatus{{State: corev1.ContainerState{
		Waiting: &corev1.ContainerStateWaiting{Reason: "CrashLoopBackOff"}}}}
	if s := statusByName(t, grouped(t, sts(), crashing))["shop"]; s.Health != Progressing {
		t.Errorf("a crashing pod being deleted: %+v, want progressing", s)
	}
	// Out of a rollout, a gap with no pod on its way is a fault at once.
	steady := scaledSts("shop", "db", shop, 3, 2)
	if s := statusByName(t, grouped(t, steady, ready("db-0", "StatefulSet", "db", young)))["shop"]; s.Health != Degraded {
		t.Errorf("not rolling, one missing: %+v, want degraded", s)
	}
}

// A pod with no creation time has no known age: young, so on its way.
func TestAPodOfUnknownAgeIsYoung(t *testing.T) {
	shop := kv(LabelPartOf + "=shop")
	undated := &corev1.Pod{ObjectMeta: om("shop", "debug", shop, nil), Status: corev1.PodStatus{Phase: corev1.PodRunning}}
	if s := statusByName(t, grouped(t, undated))["shop"]; s.Health != Progressing {
		t.Errorf("a pod not ready of unknown age: %+v, want progressing", s)
	}
	// A pod dated ahead of now, by a clock skewed against the cluster's.
	ahead := agedPod(&corev1.Pod{ObjectMeta: om("shop", "debug", shop, nil)}, -time.Hour)
	if s := statusByName(t, grouped(t, ahead))["shop"]; s.Health != Progressing {
		t.Errorf("a pod not ready dated ahead of now: %+v, want progressing", s)
	}
}

// A Job that was read and still runs keeps what its pods say: a pod on its
// way is progressing while it is young, a fault past the bound, and a crash
// is a fault at once.
func TestARunningJobKeepsWhatItsPodsSay(t *testing.T) {
	batch := kv(LabelPartOf + "=batch")
	running := batchv1.JobStatus{Active: 1, Ready: ptr.To(int32(0))}
	for age, want := range map[time.Duration]Health{2 * time.Minute: Progressing, startBound + time.Minute: Degraded} {
		pending := agedPod(controlled("batch", "load-a", "Job", "load", batch, corev1.PodSpec{}), age)
		pending.Status.Phase = corev1.PodPending
		if s := statusByName(t, grouped(t, pending, job("batch", "load", batch, 1, running)))["batch"]; s.Health != want {
			t.Errorf("a read Job's pod %s old: %+v, want %s", age, s, want)
		}
	}
	crash := agedPod(controlled("batch", "load-a", "Job", "load", batch, corev1.PodSpec{}), time.Minute)
	crash.Status.ContainerStatuses = []corev1.ContainerStatus{{State: corev1.ContainerState{
		Waiting: &corev1.ContainerStateWaiting{Reason: "CrashLoopBackOff"}}}}
	if s := statusByName(t, grouped(t, crash, job("batch", "load", batch, 1, running)))["batch"]; s.Health != Degraded {
		t.Errorf("a read Job's pod crashing: %+v, want degraded", s)
	}
}

// What a rollout does not excuse: pods short once it is done, a rollout
// past its deadline, a pod crashing while it rolls out.
func TestARealFaultIsDegradedWhateverTheRollout(t *testing.T) {
	shop := kv(LabelPartOf + "=shop")
	short := scaled("shop", "web", shop, 2, 1)
	stuck := scaled("shop", "web", shop, 2, 2)
	stuck.Status.UpdatedReplicas = 1
	stuck.Status.Conditions = []appsv1.DeploymentCondition{{Type: appsv1.DeploymentProgressing,
		Status: corev1.ConditionFalse, Reason: "ProgressDeadlineExceeded"}}
	crashing := scaled("shop", "web", shop, 2, 1)
	crashing.Status.UpdatedReplicas = 1
	pod := controlled("shop", "web-5d8b-a", "ReplicaSet", "web-5d8b", kv("pod-template-hash=5d8b", "app=web"), corev1.PodSpec{})
	pod.Status.ContainerStatuses = []corev1.ContainerStatus{{Name: "web",
		State: corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: "CrashLoopBackOff"}}}}
	for name, objects := range map[string][]runtime.Object{
		"short once rolled out": {short},
		"past its deadline":     {stuck},
		"crashing mid-rollout":  {crashing, pod},
	} {
		got := grouped(t, objects...)
		if s := statusByName(t, got)["shop"]; s.Health != Degraded {
			t.Errorf("%s: status = %+v, want degraded", name, s)
		}
	}
	got := grouped(t, crashing, pod)
	if f := memberOf(t, got, "shop", KindDeployment, "web").Facts; f.Pods != CheckFailing {
		t.Errorf("crashing web's pods = %q, want failing", f.Pods)
	}
}

// agedPod is p created age before now, running and not ready.
func agedPod(p *corev1.Pod, age time.Duration) *corev1.Pod {
	p.CreationTimestamp = metav1.NewTime(now.Add(-age))
	p.Status.Phase = corev1.PodRunning
	return p
}

// A pod that finished and that a controller owns wants nothing: a
// Deployment at 3/3 beside one evicted pod is healthy, and so are its pods.
// A Failed pod no controller owns is still its own workload, failed.
func TestAFinishedPodOfAControllerCountsForNothing(t *testing.T) {
	shop := kv(LabelPartOf + "=shop")
	web := scaled("shop", "web", shop, 3, 3)
	evicted := finished(controlled("shop", "web-5d8b-x", "ReplicaSet", "web-5d8b", kv("pod-template-hash=5d8b", "app=web"),
		corev1.PodSpec{}), corev1.PodFailed)
	evicted.Status.Reason = "Evicted"
	got := grouped(t, web, evicted)
	if s := statusByName(t, got)["shop"]; s.Health != Healthy || s.Ready != 3 || s.Desired != 3 {
		t.Errorf("3/3 beside an evicted pod = %+v, want healthy 3/3", s)
	}
	if f := memberOf(t, got, "shop", KindDeployment, "web").Facts; f.Pods != CheckOK {
		t.Errorf("web's pods = %q, want ok", f.Pods)
	}
	// An operator's pods stand for it: one evicted beside its ready one is
	// not one of those it wants.
	pg := statusByName(t, grouped(t,
		readyPod(controlled("shop", "pg-1", "Cluster", "pg", shop, corev1.PodSpec{}), true),
		finished(controlled("shop", "pg-2", "Cluster", "pg", shop, corev1.PodSpec{}), corev1.PodFailed),
	))["shop"]
	if pg.Health != Healthy || pg.Ready != 1 || pg.Desired != 1 {
		t.Errorf("an operator's ready pod beside an evicted one = %+v, want healthy 1/1", pg)
	}
	bare := finished(&corev1.Pod{ObjectMeta: om("shop", "once", shop, nil)}, corev1.PodFailed)
	if s := statusByName(t, grouped(t, bare))["shop"]; s.Health != Degraded {
		t.Errorf("a bare failed pod = %+v, want degraded", s)
	}
}

// Pods short, by one rule bounded by startBound: missing pods on their way -
// not ready, none crashing, every one younger than the bound - are
// progressing; older, the shortfall is a fault. A StatefulSet's and a
// DaemonSet's rollout, a scale-up with no rollout at all, and an operator's
// pods alike.
func TestPodsShortAreProgressingUntilTheBound(t *testing.T) {
	shop := kv(LabelPartOf + "=shop")
	young, old := 2*time.Minute, startBound+time.Minute
	cases := map[string]func(age time.Duration) []runtime.Object{
		"StatefulSet rolling, its updated pod not ready": func(age time.Duration) []runtime.Object {
			s := scaledSts("shop", "db", shop, 3, 2)
			s.Status.UpdatedReplicas = 1
			return []runtime.Object{s, agedPod(controlled("shop", "db-2", "StatefulSet", "db", nil, corev1.PodSpec{}), age)}
		},
		"DaemonSet rolling, an updated pod not ready": func(age time.Duration) []runtime.Object {
			d := &appsv1.DaemonSet{ObjectMeta: om("shop", "agent", shop, nil),
				Spec:   appsv1.DaemonSetSpec{Template: podTemplate(kv("app=agent"), corev1.PodSpec{})},
				Status: appsv1.DaemonSetStatus{DesiredNumberScheduled: 3, NumberReady: 2, UpdatedNumberScheduled: 2}}
			return []runtime.Object{d, agedPod(controlled("shop", "agent-x", "DaemonSet", "agent", nil, corev1.PodSpec{}), age)}
		},
		"a Deployment scaled up 3 to 5, no rollout": func(age time.Duration) []runtime.Object {
			d := scaled("shop", "web", shop, 5, 3)
			d.Status.Conditions = []appsv1.DeploymentCondition{{Type: appsv1.DeploymentProgressing,
				Status: corev1.ConditionTrue, Reason: "NewReplicaSetAvailable"}}
			hash := kv("pod-template-hash=5d8b", "app=web")
			return []runtime.Object{d,
				agedPod(controlled("shop", "web-5d8b-d", "ReplicaSet", "web-5d8b", hash, corev1.PodSpec{}), age),
				agedPod(controlled("shop", "web-5d8b-e", "ReplicaSet", "web-5d8b", hash, corev1.PodSpec{}), age)}
		},
		"an operator's pod starting": func(age time.Duration) []runtime.Object {
			return []runtime.Object{
				readyPod(controlled("shop", "pg-1", "Cluster", "pg", shop, corev1.PodSpec{}), true),
				agedPod(controlled("shop", "pg-2", "Cluster", "pg", shop, corev1.PodSpec{}), age)}
		},
	}
	for name, objects := range cases {
		for age, want := range map[time.Duration]Health{young: Progressing, old: Degraded} {
			if s := statusByName(t, grouped(t, objects(age)...))["shop"]; s.Health != want {
				t.Errorf("%s, pods %s old: %+v, want %s", name, age, s, want)
			}
		}
	}
	// Fewer pods on their way than are missing: the rest is a fault now.
	d := scaled("shop", "web", shop, 5, 3)
	one := agedPod(controlled("shop", "web-5d8b-d", "ReplicaSet", "web-5d8b", kv("pod-template-hash=5d8b", "app=web"),
		corev1.PodSpec{}), young)
	if s := statusByName(t, grouped(t, d, one))["shop"]; s.Health != Degraded {
		t.Errorf("2 missing, 1 starting: %+v, want degraded", s)
	}
	// One missing and one starting, but beside it a pod not ready for longer
	// than the bound: that one is no start.
	d = scaled("shop", "web", shop, 4, 3)
	stuck := agedPod(controlled("shop", "web-5d8b-s", "ReplicaSet", "web-5d8b", kv("pod-template-hash=5d8b", "app=web"),
		corev1.PodSpec{}), old)
	if s := statusByName(t, grouped(t, d, one, stuck))["shop"]; s.Health != Degraded {
		t.Errorf("1 missing, 1 starting beside one stuck: %+v, want degraded", s)
	}
}

// A controller that has not yet seen its new spec has not acted: with no
// write of the spec dated (TestASpecNotObservedPastTheBoundIsDegraded has
// one), there is no time to bound it by, and it reads progressing.
func TestASpecNotYetObservedIsProgressing(t *testing.T) {
	set := scaledSts("shop", "db", kv(LabelPartOf+"=shop"), 3, 0)
	set.Generation, set.Status.ObservedGeneration = 2, 1
	if s := statusByName(t, grouped(t, set))["shop"]; s.Health != Progressing {
		t.Errorf("not yet observed: %+v, want progressing", s)
	}
	// With no bound: made days ago, a pod of it not ready for an hour, a
	// revision long past - still progressing while the spec is unobserved.
	set.CreationTimestamp = metav1.NewTime(now.Add(-72 * time.Hour))
	stuck := agedPod(controlled("shop", "db-0", "StatefulSet", "db", nil, corev1.PodSpec{}), time.Hour)
	if s := statusByName(t, grouped(t, set, stuck, revision("shop", "StatefulSet", "db", 1, now.Add(-72*time.Hour))))["shop"]; s.Health != Progressing {
		t.Errorf("not yet observed for long: %+v, want progressing", s)
	}
	set.Status.ObservedGeneration = 2
	if s := statusByName(t, grouped(t, set))["shop"]; s.Health != Degraded {
		t.Errorf("observed, 0/3 with no pod on its way: %+v, want degraded", s)
	}
}

// The cells of kind by situation no other test holds: each workload kind in
// its steady state, a scale-up, an evicted pod and a crash, and a Deployment
// rolling out with an old pod on its way out.
func TestEachKindInTheSituationsLeftOver(t *testing.T) {
	shop := kv(LabelPartOf + "=shop")
	young := 2 * time.Minute
	crash := func(p *corev1.Pod) *corev1.Pod {
		p.Status.ContainerStatuses = []corev1.ContainerStatus{{State: corev1.ContainerState{
			Waiting: &corev1.ContainerStateWaiting{Reason: "CrashLoopBackOff"}}}}
		return p
	}
	ds := func(desired, ready, updated int32) *appsv1.DaemonSet {
		return &appsv1.DaemonSet{ObjectMeta: om("shop", "agent", shop, nil),
			Spec: appsv1.DaemonSetSpec{Template: podTemplate(kv("app=agent"), corev1.PodSpec{})},
			Status: appsv1.DaemonSetStatus{DesiredNumberScheduled: desired, NumberReady: ready,
				UpdatedNumberScheduled: updated}}
	}
	stsPod := func(name string) *corev1.Pod {
		return controlled("shop", name, "StatefulSet", "db", nil, corev1.PodSpec{})
	}
	dsPod := func(name string) *corev1.Pod {
		return controlled("shop", name, "DaemonSet", "agent", nil, corev1.PodSpec{})
	}
	rolling := scaled("shop", "web", shop, 3, 2)
	rolling.Status.UpdatedReplicas = 2
	rolling.Status.Conditions = []appsv1.DeploymentCondition{{Type: appsv1.DeploymentProgressing,
		Status: corev1.ConditionTrue, Reason: "ReplicaSetUpdated"}}
	oldWeb := readyPod(controlled("shop", "web-4c7a-a", "ReplicaSet", "web-4c7a", kv("pod-template-hash=4c7a", "app=web"),
		corev1.PodSpec{}), false)
	oldWeb.DeletionTimestamp = ptr.To(metav1.NewTime(now.Add(20 * time.Second)))
	// A Deployment rolling out for longer than startBound, under a longer
	// progressDeadlineSeconds of its own: its condition still says on its
	// way, and it is.
	long := scaled("shop", "api", shop, 3, 2)
	long.Status.UpdatedReplicas = 2
	long.Status.Conditions = []appsv1.DeploymentCondition{{Type: appsv1.DeploymentProgressing,
		Status: corev1.ConditionTrue, Reason: "ReplicaSetUpdated"}}
	slow := agedPod(controlled("shop", "api-7f1e-a", "ReplicaSet", "api-7f1e", kv("pod-template-hash=7f1e", "app=api"),
		corev1.PodSpec{}), 30*time.Minute)
	cases := []struct {
		name    string
		objects []runtime.Object
		want    Health
	}{
		{"Deployment rolling out, an old pod in its grace period", []runtime.Object{rolling, oldWeb}, Progressing},
		{"Deployment rolling out past startBound within its own deadline", []runtime.Object{long, slow,
			replicaSet("shop", "api", "7f1e", 2, now.Add(-30*time.Minute))}, Progressing},
		{"StatefulSet steady", []runtime.Object{scaledSts("shop", "db", shop, 3, 3)}, Healthy},
		{"StatefulSet scaled up 3 to 5, its fourth pod starting and its fifth not made", []runtime.Object{
			func() *appsv1.StatefulSet {
				s := scaledSts("shop", "db", shop, 5, 3)
				s.Status.Replicas, s.Status.UpdatedReplicas = 4, 4
				return s
			}(), agedPod(stsPod("db-3"), young)}, Progressing},
		{"StatefulSet whose evicted pod is not replaced", []runtime.Object{
			scaledSts("shop", "db", shop, 3, 2), finished(stsPod("db-1"), corev1.PodFailed)}, Degraded},
		{"StatefulSet rolling out, a pod crashing", []runtime.Object{
			func() *appsv1.StatefulSet {
				s := scaledSts("shop", "db", shop, 3, 2)
				s.Status.UpdatedReplicas = 1
				return s
			}(), crash(agedPod(stsPod("db-2"), young))}, Degraded},
		{"DaemonSet steady", []runtime.Object{ds(3, 3, 3)}, Healthy},
		{"DaemonSet on a new node, its pod starting", []runtime.Object{ds(4, 3, 4), agedPod(dsPod("agent-d"), young)}, Progressing},
		{"DaemonSet at 3/3 beside an evicted pod", []runtime.Object{ds(3, 3, 3), finished(dsPod("agent-x"), corev1.PodFailed)}, Healthy},
		{"DaemonSet, a pod crashing", []runtime.Object{ds(3, 2, 3), crash(agedPod(dsPod("agent-c"), young))}, Degraded},
		{"an operator's pod crashing", []runtime.Object{
			readyPod(controlled("shop", "pg-1", "Cluster", "pg", shop, corev1.PodSpec{}), true),
			crash(agedPod(controlled("shop", "pg-2", "Cluster", "pg", shop, corev1.PodSpec{}), young))}, Degraded},
		{"a bare pod starting", []runtime.Object{agedPod(&corev1.Pod{ObjectMeta: om("shop", "debug", shop, nil)}, young)}, Progressing},
		{"a bare pod crashing", []runtime.Object{crash(agedPod(&corev1.Pod{ObjectMeta: om("shop", "debug", shop, nil)}, young))}, Degraded},
	}
	for _, c := range cases {
		if s := statusByName(t, grouped(t, c.objects...))["shop"]; s.Health != c.want {
			t.Errorf("%s: %+v, want %s", c.name, s, c.want)
		}
	}
}

// A StatefulSet mid-rollout whose gap nothing dates - its ControllerRevision
// read denied, no pod of it to date the gap - is unknown, not on its way:
// the denied read is the part it could not read.
func TestARolloutGapNothingDatesIsUnknown(t *testing.T) {
	shop := kv(LabelPartOf + "=shop")
	db := scaledSts("shop", "db", shop, 3, 2)
	db.Status.UpdatedReplicas = 1
	got := statusByName(t, group(objectsOf(t, db), map[string]bool{KindControllerRevision: true}, now, nil))["shop"]
	if got.Health != Unknown || !slices.Contains(got.Unread, Part{Kind: KindControllerRevision}) {
		t.Errorf("revisions denied, no pod: %+v, want unknown naming the ControllerRevision read", got)
	}
	// The revisions read, but narrowed away from shop: nothing dates the gap
	// either.
	got = statusByName(t, group(objectsOf(t, db), nil, now, map[string]bool{KindControllerRevision: true}))["shop"]
	if got.Health != Unknown || !slices.Contains(got.Unread, Part{Kind: KindControllerRevision}) {
		t.Errorf("revisions narrowed away, no pod: %+v, want unknown naming the ControllerRevision read", got)
	}
	// Dated by a revision made a minute ago: on its way.
	got = statusByName(t, group(objectsOf(t, db, revision("shop", "StatefulSet", "db", 2, now.Add(-time.Minute))), nil, now, nil))["shop"]
	if got.Health != Progressing {
		t.Errorf("revision a minute old: %+v, want progressing", got)
	}
}

// A spec the controller has not read is on its way within startBound of its
// last write, and degraded past it: the controller is down or wedged. A spec
// no managedFields date stays on its way.
func TestASpecNotObservedPastTheBoundIsDegraded(t *testing.T) {
	shop := kv(LabelPartOf + "=shop")
	written := func(ago time.Duration, subresource string) *appsv1.StatefulSet {
		set := scaledSts("shop", "db", shop, 3, 3)
		set.Generation, set.Status.ObservedGeneration = 2, 1
		set.ManagedFields = []metav1.ManagedFieldsEntry{
			{Manager: "kubectl", Operation: metav1.ManagedFieldsOperationApply, Subresource: subresource,
				Time:     ptr.To(metav1.NewTime(now.Add(-ago))),
				FieldsV1: metav1.NewFieldsV1(`{"f:spec":{"f:template":{}}}`)},
			// The controller's status, written a moment ago: not the spec.
			{Manager: "kube-controller-manager", Operation: metav1.ManagedFieldsOperationUpdate, Subresource: "status",
				Time:     ptr.To(metav1.NewTime(now.Add(-time.Second))),
				FieldsV1: metav1.NewFieldsV1(`{"f:status":{"f:spec":{}}}`)},
		}
		return set
	}
	for name, c := range map[string]struct {
		set  *appsv1.StatefulSet
		want Health
	}{
		"changed an hour ago":           {written(time.Hour, ""), Degraded},
		"scaled an hour ago":            {written(time.Hour, "scale"), Degraded},
		"changed a minute ago":          {written(time.Minute, ""), Progressing},
		"no write dated, an hour later": {scaledStsUnobserved(shop), Progressing},
		"stopped an hour ago": {func() *appsv1.StatefulSet {
			set := written(time.Hour, "scale")
			set.Spec.Replicas = ptr.To(int32(0))
			set.Status.Replicas, set.Status.ReadyReplicas = 0, 0
			return set
		}(), Stopped},
	} {
		apps := displayed(t, c.set)
		if got := statusByName(t, apps)["shop"]; got.Health != c.want {
			t.Errorf("%s: %+v, want %s", name, got, c.want)
		}
		// The page reads the rollout's own check: failing exactly where the
		// list says degraded.
		for _, a := range apps {
			for _, m := range a.Members {
				if m.Kind != KindStatefulSet || m.Facts.Check == nil {
					continue
				}
				if failing := m.Facts.Check.State == CheckFailing; failing != (c.want == Degraded) {
					t.Errorf("%s: the page's rollout reads %s, the list %s", name, m.Facts.Check.State, c.want)
				}
			}
		}
	}
}

// The spec's last write is that of the managers who own a field of it; one whose
// fields are absent or empty dates nothing.
func TestSpecWrittenReadsTheFieldsOfEachManager(t *testing.T) {
	at := func(ago time.Duration, fields *metav1.FieldsV1) metav1.ManagedFieldsEntry {
		return metav1.ManagedFieldsEntry{Time: ptr.To(metav1.NewTime(now.Add(-ago))), FieldsV1: fields}
	}
	spec := metav1.NewFieldsV1(`{"f:spec":{"f:replicas":{}}}`)
	none := []metav1.ManagedFieldsEntry{at(time.Second, nil), at(time.Second, &metav1.FieldsV1{}),
		at(time.Second, metav1.NewFieldsV1("")), at(time.Second, metav1.NewFieldsV1(`{"f:metadata":{}}`))}
	if got := specWritten(&metav1.ObjectMeta{ManagedFields: none}); !got.IsZero() {
		t.Errorf("no manager owns the spec, dated %v", got)
	}
	both := append([]metav1.ManagedFieldsEntry{at(time.Hour, spec), at(time.Minute, spec)}, none...)
	if got := specWritten(&metav1.ObjectMeta{ManagedFields: both}); !got.Equal(now.Add(-time.Minute)) {
		t.Errorf("dated %v, want a minute before %v", got, now)
	}
}

func scaledStsUnobserved(labels map[string]string) *appsv1.StatefulSet {
	set := scaledSts("shop", "db", labels, 3, 3)
	set.Generation, set.Status.ObservedGeneration = 2, 1
	return set
}

// specWrittenAgo dates m's spec ago, by an apply; the controller's status was
// written a moment ago, and is not the spec.
func specWrittenAgo(m *metav1.ObjectMeta, ago time.Duration) {
	m.Generation = 2
	m.ManagedFields = []metav1.ManagedFieldsEntry{
		{Manager: "kubectl", Operation: metav1.ManagedFieldsOperationApply,
			Time:     ptr.To(metav1.NewTime(now.Add(-ago))),
			FieldsV1: metav1.NewFieldsV1(`{"f:spec":{"f:template":{}}}`)},
		{Manager: "kube-controller-manager", Operation: metav1.ManagedFieldsOperationUpdate, Subresource: "status",
			Time:     ptr.To(metav1.NewTime(now.Add(-time.Second))),
			FieldsV1: metav1.NewFieldsV1(`{"f:status":{}}`)},
	}
}

// A spec written a day ago and never read is degraded whatever the
// workload wants: a new DaemonSet, whose want is its status's and 0 until
// read, and a StatefulSet scaled to 0 whose pods still run, beside a healthy
// Deployment. Only an application stopped as a whole reads stopped, on its
// page too.
func TestAnUnobservedSpecWantingNoPodIsDegradedUnlessTheApplicationStopped(t *testing.T) {
	shop := kv(LabelPartOf + "=shop")
	ds := &appsv1.DaemonSet{ObjectMeta: om("shop", "agent", shop, nil),
		Spec: appsv1.DaemonSetSpec{Template: podTemplate(kv("app=agent"), corev1.PodSpec{})}}
	ds.CreationTimestamp = metav1.NewTime(now.Add(-24 * time.Hour))
	specWrittenAgo(&ds.ObjectMeta, 24*time.Hour)
	ds.Status.ObservedGeneration = 1

	scaledDown := scaledSts("shop", "db", shop, 0, 2)
	scaledDown.Status.Replicas = 2
	specWrittenAgo(&scaledDown.ObjectMeta, 24*time.Hour)
	scaledDown.Status.ObservedGeneration = 1

	stopped := scaledSts("shop", "db", shop, 0, 0)
	specWrittenAgo(&stopped.ObjectMeta, 24*time.Hour)
	stopped.Status.ObservedGeneration = 1

	for name, c := range map[string]struct {
		objects []runtime.Object
		want    Health
	}{
		"a new DaemonSet": {[]runtime.Object{ds}, Degraded},
		"scaled to 0, pods running, beside a healthy": {[]runtime.Object{scaledDown, scaled("shop", "web", shop, 2, 2)}, Degraded},
		"stopped as a whole":                          {[]runtime.Object{stopped}, Stopped},
	} {
		apps := displayed(t, c.objects...)
		if got := statusByName(t, apps)["shop"]; got.Health != c.want {
			t.Errorf("%s: %+v, want %s", name, got, c.want)
		}
		for _, a := range apps {
			for _, m := range a.Members {
				if (m.Kind == KindStatefulSet || m.Kind == KindDaemonSet) && m.Facts.Check != nil &&
					(m.Facts.Check.State == CheckFailing) != (c.want == Degraded) {
					t.Errorf("%s: the page's rollout reads %s, the list %s", name, m.Facts.Check.State, c.want)
				}
			}
			if got := pageHealthOf(a, nil); got != c.want {
				t.Errorf("%s: the page reads %s, the list %s", name, got, c.want)
			}
		}
	}
}

// pageHealthOf is the application page's header as the browser computes it
// (pageHealth and partState, web/ui/src/pages/apps/data.ts) from the parts
// the server sends (appHealthOf, internal/web): the pods part is the card's
// own health, whatever its items say; a rollout, certificate or database
// part is failing where an item fails, unreadable where a kind of it went
// unread in kinds, progressing where an item is on its way. Then any part
// failing, any stopped, any unreadable, any progressing, in that order.
func pageHealthOf(a App, kinds []KindRead) Health {
	unread := map[string]bool{}
	for _, k := range kinds {
		if k.State != Read {
			unread[k.Kind] = true
		}
	}
	part := func(items []Check, of ...string) string {
		has := func(state CheckState) bool {
			return slices.ContainsFunc(items, func(c Check) bool { return c.State == state })
		}
		switch {
		case has(CheckFailing):
			return "failing"
		case slices.ContainsFunc(of, func(k string) bool { return unread[k] }):
			return "unreadable"
		case has(CheckProgressing):
			return "progressing"
		}
		return "ok"
	}
	pods := map[Health]string{Healthy: "ok", Progressing: "progressing", Degraded: "failing",
		Stopped: "stopped", Unknown: "unreadable"}[a.Status.Health]
	states := []string{pods,
		part(a.Status.Rollouts, KindDeployment, KindStatefulSet, KindDaemonSet),
		part(a.Status.Certificates, KindCertificate),
		part(a.Status.Databases, KindDatabase, KindPod)}
	for _, c := range []struct {
		state string
		reads Health
	}{{"failing", Degraded}, {"stopped", Stopped}, {"unreadable", Unknown}, {"progressing", Progressing}} {
		if slices.Contains(states, c.state) {
			return c.reads
		}
	}
	return Healthy
}

// The browser's page reads the pods part by its health alone: a crashing
// pod of an application stopped as a whole, whose card reads stopped, does
// not turn the page degraded.
func TestThePageReadsThePodsPartByItsHealth(t *testing.T) {
	a := App{Status: Status{Health: Stopped}, Members: []Member{{Kind: KindStatefulSet,
		Facts: Facts{Counted: true, Pods: CheckFailing}}}}
	if got := pageHealthOf(a, nil); got != Stopped {
		t.Errorf("stopped, a pod crashing: the page reads %s, want stopped", got)
	}
	a.Status.Rollouts = []Check{{State: CheckProgressing}}
	if got := pageHealthOf(a, []KindRead{{Kind: KindStatefulSet, State: Denied}}); got != Stopped {
		t.Errorf("stopped, the rollouts unreadable: the page reads %s, want stopped", got)
	}
	a.Status.Health = Healthy
	if got := pageHealthOf(a, []KindRead{{Kind: KindStatefulSet, State: Denied}}); got != Unknown {
		t.Errorf("healthy, the rollouts unreadable: the page reads %s, want unknown", got)
	}
	a.Status.Rollouts[0].State = CheckFailing
	if got := pageHealthOf(a, nil); got != Degraded {
		t.Errorf("healthy, a rollout failing: the page reads %s, want degraded", got)
	}
}

// displayed is the applications the fixtures make, read in one namespace, as
// the list and the page receive them: through Merge.
func displayed(t *testing.T, in ...runtime.Object) []App {
	t.Helper()
	return Merge([]Discovery{{Apps: grouped(t, in...)}}).Apps
}

// An application stopped as a whole across two namespaces reads stopped on
// its page too, though one namespace alone holds only an unobserved
// DaemonSet and reads degraded there; one stopped in one namespace and
// healthy in the other is degraded, and its page still names the failing
// rollout.
func TestAnApplicationReadInTwoNamespacesIsSettledOnTheWhole(t *testing.T) {
	release := kv(AnnotationRelease+"=shop", AnnotationReleaseNS+"=shop")
	stopped := scaledSts("shop", "db", nil, 0, 0)
	stopped.Annotations = release
	specWrittenAgo(&stopped.ObjectMeta, 24*time.Hour)
	stopped.Status.ObservedGeneration = 1

	ds := &appsv1.DaemonSet{ObjectMeta: om("zone-z", "agent", nil, release),
		Spec: appsv1.DaemonSetSpec{Template: podTemplate(kv("app=agent"), corev1.PodSpec{})}}
	ds.CreationTimestamp = metav1.NewTime(now.Add(-24 * time.Hour))
	specWrittenAgo(&ds.ObjectMeta, 24*time.Hour)
	ds.Status.ObservedGeneration = 1

	healthy := scaled("zone-z", "web", nil, 2, 2)
	healthy.Annotations = release

	key := Key{Origin: Helm, Name: "shop", Namespace: "shop"}
	read := func(other runtime.Object) App {
		t.Helper()
		d := Merge([]Discovery{
			{Namespace: "shop", Apps: grouped(t, stopped)},
			{Namespace: "zone-z", Apps: grouped(t, other)},
		})
		app, ok := d.Find(key)
		if !ok || len(app.Namespaces) != 2 {
			t.Fatalf("no shop over both namespaces in %v", appKeys(d.Apps))
		}
		return app
	}
	failing := func(app App) []string {
		var out []string
		for _, c := range app.Status.Rollouts {
			if c.State == CheckFailing {
				out = append(out, "rollout "+c.Name)
			}
		}
		for _, m := range app.Members {
			if m.Facts.Check != nil && m.Facts.Check.State == CheckFailing {
				out = append(out, "check "+m.Name)
			}
		}
		return out
	}

	app := read(ds)
	if app.Status.Health != Stopped || pageHealthOf(app, nil) != Stopped {
		t.Errorf("stopped over both namespaces: the list reads %s, the page %s, want stopped",
			app.Status.Health, pageHealthOf(app, nil))
	}
	if got := failing(app); len(got) > 0 {
		t.Errorf("stopped over both namespaces, the page shows failing: %v", got)
	}

	app = read(healthy)
	if app.Status.Health != Degraded || pageHealthOf(app, nil) != Degraded {
		t.Errorf("stopped in one namespace, healthy in the other: the list reads %s, the page %s, want degraded",
			app.Status.Health, pageHealthOf(app, nil))
	}
	if got := failing(app); !slices.Equal(got, []string{"rollout db", "check db"}) {
		t.Errorf("stopped in one namespace, healthy in the other: the page shows failing %v, want the db rollout and check", got)
	}
}

// Every pod ready while a rollout still replaces them: on its way, not
// healthy, until every pod is of the new revision.
func TestEveryPodReadyMidRolloutIsProgressing(t *testing.T) {
	shop := kv(LabelPartOf + "=shop")
	db := scaledSts("shop", "db", shop, 3, 3)
	db.Status.UpdatedReplicas = 1
	if got := statusByName(t, grouped(t, db, revision("shop", "StatefulSet", "db", 2, now.Add(-time.Minute))))["shop"]; got.Health != Progressing {
		t.Errorf("3/3 ready, 1 updated: %+v, want progressing", got)
	}
}

// A kind read narrowed, yet unread for an application, is named narrowed on
// it, never read: the contract's part states have no read. A kind refused
// keeps its own state and note.
func TestANarrowedKindIsNamedNarrowedOnTheApplication(t *testing.T) {
	apps := []App{{Status: Status{Unread: []Part{{Kind: KindControllerRevision}, {Kind: KindPod}, {Kind: KindDeployment, Name: "api"}}}}}
	withKindStates(apps, []KindRead{
		{Kind: KindControllerRevision, State: Read, Narrowed: true},
		{Kind: KindPod, State: Denied, Note: "forbidden"},
	})
	got := apps[0].Status.Unread
	if got[0].State != NarrowedAway || got[1].State != Denied || got[1].Note != "forbidden" || got[2].State != "" {
		t.Errorf("parts %+v, want narrowed, denied (forbidden), and the workload with none", got)
	}
}
