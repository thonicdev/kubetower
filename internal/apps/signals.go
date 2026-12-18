package apps

import (
	"strconv"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// This file reads what a card says beside its members and that no member
// says of itself: when a workload was last rolled out, and whether a Job
// finished. A ReplicaSet, a ControllerRevision and a Job are read for that
// alone, never grouped. One not read leaves the date out ("—") and a Job
// judged off its pods; neither leaves a health known that is not.

// The kinds read for the card only.
const (
	KindJob                = "Job"
	KindReplicaSet         = "ReplicaSet"
	KindControllerRevision = "ControllerRevision"
)

// signalKinds are the kinds read for the card only: not read, they cost the
// date, the Job's own verdict, or the health of a rollout gap only a
// revision dates (unknown); never a member, and never ask for a namespace.
var signalKinds = []string{KindJob, KindReplicaSet, KindControllerRevision}

// IsSignal is whether a kind is read for the card only.
func IsSignal(kind string) bool {
	for _, k := range signalKinds {
		if k == kind {
			return true
		}
	}
	return false
}

// revisionAnnotation is a ReplicaSet's place in its Deployment's rollouts.
const revisionAnnotation = "deployment.kubernetes.io/revision"

// signal is one ReplicaSet, ControllerRevision or Job as the card reads it.
type signal struct {
	// owner is the controller it belongs to, "<Kind>/<namespace>/<name>".
	owner    string
	revision int64
	created  time.Time
	// job is a Job's own verdict.
	job *batchv1.Job
}

func ownerID(namespace string, m *metav1.ObjectMeta) string {
	c := metav1.GetControllerOf(m)
	if c == nil {
		return ""
	}
	return c.Kind + "/" + namespace + "/" + c.Name
}

func fromReplicaSet(r *appsv1.ReplicaSet) *object {
	o := meta(KindReplicaSet, &r.ObjectMeta)
	n, err := strconv.ParseInt(r.Annotations[revisionAnnotation], 10, 64)
	if err != nil {
		n = -1
	}
	o.signal = &signal{owner: ownerID(r.Namespace, &r.ObjectMeta), revision: n, created: r.CreationTimestamp.Time}
	return o
}

func fromControllerRevision(c *appsv1.ControllerRevision) *object {
	o := meta(KindControllerRevision, &c.ObjectMeta)
	o.signal = &signal{owner: ownerID(c.Namespace, &c.ObjectMeta), revision: c.Revision, created: c.CreationTimestamp.Time}
	return o
}

func fromJob(j *batchv1.Job) *object {
	o := meta(KindJob, &j.ObjectMeta)
	o.signal = &signal{job: j}
	return o
}

// signals is every signal read, by what it is about.
type signals struct {
	// rollout is each controller's newest rollout, by "<Kind>/<ns>/<name>":
	// a Deployment's ReplicaSet of the highest revision, a StatefulSet's or a
	// DaemonSet's ControllerRevision of the highest revision.
	rollout map[string]signal
	jobs    map[string]*batchv1.Job
}

// signalsOf takes the signals out of objects.
func signalsOf(objects []*object) ([]*object, signals) {
	s := signals{rollout: map[string]signal{}, jobs: map[string]*batchv1.Job{}}
	out := objects[:0:0]
	for _, o := range objects {
		if o.signal == nil {
			out = append(out, o)
			continue
		}
		switch {
		case o.signal.job != nil:
			s.jobs[o.namespace+"/"+o.name] = o.signal.job
		case o.signal.owner != "" && o.signal.revision >= 0:
			if have, ok := s.rollout[o.signal.owner]; !ok || o.signal.revision > have.revision {
				s.rollout[o.signal.owner] = *o.signal
			}
		}
	}
	return out, s
}

// apply dates each workload by its newest rollout, and judges each Job that
// stands for its pods by the Job itself. A scale makes no ReplicaSet and no
// ControllerRevision, so stopping and starting moves no date.
func (s signals) apply(objects []*object) {
	for _, o := range objects {
		switch o.kind {
		case KindDeployment, KindStatefulSet, KindDaemonSet:
			if r, ok := s.rollout[o.kind+"/"+o.namespace+"/"+o.name]; ok {
				o.run.deployed = r.created
			}
		case KindJob:
			if j := s.jobs[o.namespace+"/"+o.name]; j != nil {
				o.run = jobRun(j, o.run)
			}
		}
	}
}

// jobRun is a Job by its own status: done once it is Complete (or has met
// its success criteria, or its completions), failed once it is Failed, and
// otherwise wanting its active pods ready. A pod that failed and was retried
// is not held against a Job that then succeeded. pods is the reading off its
// pods, kept for the pods, for the ready count a Job may not report, and,
// while it runs, for what its pods say: crashing, starting, leaving.
func jobRun(j *batchv1.Job, pods run) run {
	r := run{counted: true, pods: pods.pods}
	completions := int32(1)
	if j.Spec.Completions != nil {
		completions = *j.Spec.Completions
	}
	for _, c := range j.Status.Conditions {
		if c.Status != corev1.ConditionTrue {
			continue
		}
		switch c.Type {
		case batchv1.JobComplete, batchv1.JobSuccessCriteriaMet:
			return r
		case batchv1.JobFailed, batchv1.JobFailureTarget:
			r.desired = 1
			return r
		}
	}
	if j.Status.Succeeded >= completions {
		return r
	}
	r.desired = int(j.Status.Active)
	r.ready = pods.ready
	r.carry(pods)
	if j.Status.Ready != nil {
		r.ready = int(*j.Status.Ready)
	}
	if r.ready > r.desired {
		r.ready = r.desired
	}
	return r
}
