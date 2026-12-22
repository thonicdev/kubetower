package apps

import (
	"strconv"
	"strings"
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

// revisionHistoryAnnotation is set by the Deployment controller on a
// ReplicaSet it reuses: the revisions it held before a rollback brought it
// back.
const revisionHistoryAnnotation = "deployment.kubernetes.io/revision-history"

// signal is one ReplicaSet, ControllerRevision or Job as the card reads it.
type signal struct {
	// owner is the controller it belongs to, "<Kind>/<namespace>/<name>".
	owner    string
	name     string
	revision int64
	created  time.Time
	// reused: a ReplicaSet a rollback brought back, which keeps its earlier
	// revisions (revisionHistoryAnnotation).
	reused bool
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
	o.signal = &signal{owner: ownerID(r.Namespace, &r.ObjectMeta), name: r.Name, revision: n, created: r.CreationTimestamp.Time,
		reused: r.Annotations[revisionHistoryAnnotation] != ""}
	return o
}

// rolled is a ReplicaSet a Deployment's controller brought to the template,
// and when it last said so.
type rolled struct {
	replicaSet string
	at         time.Time
}

// templateReasons are the Progressing reasons the Deployment controller
// writes as it brings a ReplicaSet to the template, each naming it in its
// message: a rollout's (rolloutReasons) and its completion. A scale leaves a
// complete rollout's condition alone and rewrites an unfinished one's; a
// pause then a resume rewrites both. So the condition dates only a ReplicaSet
// a rollback reused (signals.apply).
var templateReasons = map[string]bool{
	"NewReplicaSetCreated": true, "FoundNewReplicaSet": true,
	"ReplicaSetUpdated": true, "NewReplicaSetAvailable": true,
}

// rolledOf reads a Deployment's Progressing condition: the ReplicaSet its
// message names, and its last update.
func rolledOf(d *appsv1.Deployment) rolled {
	for _, c := range d.Status.Conditions {
		if c.Type != appsv1.DeploymentProgressing || c.Status != corev1.ConditionTrue || !templateReasons[c.Reason] {
			continue
		}
		if name := quoted(c.Message); name != "" {
			return rolled{replicaSet: name, at: c.LastUpdateTime.Time}
		}
	}
	return rolled{}
}

// quoted is the first double-quoted name in a message, as the Deployment
// controller quotes a ReplicaSet's (%q), or "".
func quoted(message string) string {
	start := strings.IndexByte(message, '"')
	if start < 0 {
		return ""
	}
	end := strings.IndexByte(message[start+1:], '"')
	if end <= 0 {
		return ""
	}
	return message[start+1 : start+1+end]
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
// ControllerRevision, so stopping and starting moves no date. The only
// exception is a Deployment rolled back to an old ReplicaSet: it is dated
// when the controller brought that ReplicaSet back (its Progressing
// condition), not when it was made, and its date moves with the condition:
//
//   - a Stop, a Start or a scale moves it while the rollback has not
//     finished, never once it has;
//   - a pause then a resume moves it to the resume, finished or not: the
//     controller writes the condition anew, and nothing else on the cluster
//     keeps the time of the rollback.
//
// Limit: where the condition does not date that ReplicaSet, the date falls
// back to the ReplicaSet's creation, which can be weeks before the rollback.
// For example:
//
//   - a rollback past its progress deadline, or a Deployment with none;
//   - a Deployment paused;
//   - a rollback that never has an old and a new pod at once: made while
//     stopped, or of one replica with Recreate or a maxSurge of 0. The
//     controller takes it as complete from the start, and its condition goes
//     on naming the ReplicaSet before it.
func (s signals) apply(objects []*object) {
	for _, o := range objects {
		switch o.kind {
		case KindDeployment, KindStatefulSet, KindDaemonSet:
			if r, ok := s.rollout[o.kind+"/"+o.namespace+"/"+o.name]; ok {
				o.run.deployed = r.created
				// A rollback to an old ReplicaSet: brought back to the
				// template after it was made. Only then: for any other, the
				// condition moves with no rollout.
				if r.reused && o.rolled.replicaSet == r.name && o.rolled.at.After(r.created) {
					o.run.deployed = o.rolled.at
				}
			}
		case KindJob:
			if j := s.jobs[o.namespace+"/"+o.name]; j != nil {
				o.run = jobRun(j, o.run)
			}
		}
	}
}

// jobRun is a Job by its own status: done once it is Complete (or has met
// its success criteria, or its completions), failed once it is Failed or any
// of its pods failed, and otherwise wanting its active pods ready. A failed
// Job still counts its active pods, or, between two attempts, the pods the
// next one wants (nextAttempt). A pod that failed and was retried is not held
// against a Job that then succeeded. pods is the reading off its pods, kept
// for the pods, for the ready count a Job may not report, and, while it runs,
// for what its pods say: crashing, starting, leaving.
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
	// A pod failed and the Job is not done: it is failing until it
	// completes, and its active pods are still counted as they are.
	r.failed = j.Status.Failed > 0
	r.desired = int(j.Status.Active)
	if r.failed && r.desired == 0 {
		r.desired = nextAttempt(j)
	}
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

// nextAttempt is how many pods a Job with none active wants, counted as the
// Job controller does: the completions missing, less the indexes that failed
// for good, at most parallelism at once, or parallelism where the Job names no
// completions. A suspended Job wants none. When each pod is due (its back-off)
// is not read.
func nextAttempt(j *batchv1.Job) int {
	if j.Spec.Suspend != nil && *j.Spec.Suspend {
		return 0
	}
	wanted := replicas(j.Spec.Parallelism)
	if j.Spec.Completions != nil {
		missing := int(*j.Spec.Completions-j.Status.Succeeded) - failedForGood(j)
		wanted = max(0, min(wanted, missing))
	}
	return wanted
}

// failedForGood is how many indexes of a Job with a backoffLimitPerIndex are
// past it, read off status.failedIndexes ("1,3-5"): no pod is made for them
// again. A part that does not read counts none, as in the Job controller.
func failedForGood(j *batchv1.Job) int {
	if j.Status.FailedIndexes == nil {
		return 0
	}
	n := 0
	for _, part := range strings.Split(*j.Status.FailedIndexes, ",") {
		first, last, ranged := strings.Cut(part, "-")
		if !ranged {
			last = first
		}
		from, err := strconv.ParseInt(first, 10, 32)
		if err != nil {
			continue
		}
		to, err := strconv.ParseInt(last, 10, 32)
		if err != nil || to < from {
			continue
		}
		n += int(to-from) + 1
	}
	return n
}
