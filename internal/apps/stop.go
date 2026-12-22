package apps

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
)

// Stop and Start, decided object by object.
//
// Stop scales every Deployment and StatefulSet of an application to zero and
// suspends every CronJob, keeping what each held in StoppedAnnotation; Start
// puts back exactly what was kept and removes the annotation. The annotation
// is on the object itself, so it survives a restart of the console and reads
// the same on every profile.
//
// This file only decides: given what an object holds now, what Stop or Start
// would write to it, or why it is left alone. The write is internal/actions'
// scale and suspend verbs, one object at a time, through the console's one
// write door.
//
//   - **The kept value is never overwritten.** An object that already carries
//     one keeps it: a second Stop of a stopped object, or a Stop of one
//     somebody scaled up again since, must not replace the count Start will
//     restore with the zero it holds now.
//   - **An object already at zero, or already suspended, is kept too**, as
//     "0" or "true": Start then restores it to what it was, and an object at
//     zero with nothing kept is one Start refuses rather than guesses.
//   - **A kept value that cannot be read is refused**, at Stop and at Start:
//     neither guesses a count.
//   - **What Stop cannot scale is left running, each with its reason**: a
//     DaemonSet, a bare pod, a Job, a CloudNativePG cluster; a workload whose
//     own controller would scale it back; a workload another application
//     shares.

// StoppedAnnotation is where Stop keeps what an object held: a Deployment's
// or a StatefulSet's spec.replicas ("3"), a CronJob's spec.suspend ("false").
const StoppedAnnotation = "kubetower.dev/stopped-replicas"

// Switch is Stop or Start.
type Switch string

const (
	Stop  Switch = "stop"
	Start Switch = "start"
)

// The fields Stop and Start write.
const (
	FieldReplicas = "spec.replicas"
	FieldSuspend  = "spec.suspend"
)

// Scalable is what Stop and Start read of one Deployment, StatefulSet or
// CronJob.
type Scalable struct {
	Kind      string
	Namespace string
	Name      string
	// Value is the field Stop writes, as it is in effect: spec.replicas
	// ("1" where unset, as the API server defaults it), or spec.suspend
	// ("false" where unset).
	Value string
	// Kept is StoppedAnnotation's value; Has says it is there at all.
	Kept string
	Has  bool
	// Owner is the controller that owns it, "<Kind> <name>", empty for none.
	Owner string
	// Marks are the labels and annotations that name a delivery tool
	// managing it (gitops.go).
	Marks map[string]string
	// SharedWith is the other applications it is part of.
	SharedWith []Key
}

// Field is the field Stop and Start write on a kind, empty for a kind they
// do not write.
func Field(kind string) string {
	switch kind {
	case KindDeployment, KindStatefulSet:
		return FieldReplicas
	case KindCronJob:
		return FieldSuspend
	}
	return ""
}

// Step is what Stop or Start does to one object, or why it does nothing.
type Step struct {
	Kind      string
	Namespace string
	Name      string
	// Field is what is written (FieldReplicas, FieldSuspend); empty on a
	// workload Stop does not scale.
	Field string
	// Before and After are the field as the confirmation shows it: "3" and
	// "0", "active" and "suspended". On a step left alone, Before is what it
	// holds and After the word for why nothing changes.
	Before string
	After  string
	// Act says the object is written.
	Act bool
	// Replicas is the count written (Act, FieldReplicas); Suspend the value
	// written (Act, FieldSuspend).
	Replicas int64
	Suspend  bool
	// Value is the field as read, to be found again just before the write;
	// Kept and Has the annotation as read.
	Value string
	Kept  string
	Has   bool
	// Keep is the value the annotation is set to; empty leaves it as it is.
	// Drop removes it.
	Keep string
	Drop bool
	// Refused is an object neither Stop nor Start may decide for: its kept
	// value cannot be read, or nothing was kept. Why says which.
	Refused bool
	// Why is the reason an object is left alone or refused, for a tooltip.
	Why string
}

// Changes reports whether the step writes the field, not only the
// annotation.
func (s Step) Changes() bool { return s.Act && s.Before != s.After }

// The words a step left alone shows, in place of a value after the arrow.
const (
	WordLeftRunning = "left running"
	WordStopped     = "stopped"
	WordRunning     = "running"
	WordNotKept     = "nothing kept"
	WordUnreadable  = "kept value unreadable"
	WordActive      = "active"
	WordSuspended   = "suspended"
)

// Plan is what sw does to each object of an application: its scalables as
// read now, and its other members. Steps are in the members' order, the
// ones that are written first.
func Plan(sw Switch, scalables []Scalable, members []Member) []Step {
	var acting, left []Step
	for _, s := range scalables {
		step := plan(sw, s)
		if step.Act || step.Refused {
			acting = append(acting, step)
		} else {
			left = append(left, step)
		}
	}
	for _, m := range members {
		if why, ok := leftRunning(m); ok {
			left = append(left, Step{Kind: m.Kind, Namespace: m.Namespace, Name: m.Name,
				Before: memberNow(m), After: WordLeftRunning, Why: why})
		}
	}
	return append(acting, left...)
}

// plan is one scalable's step.
func plan(sw Switch, s Scalable) Step {
	field := Field(s.Kind)
	step := Step{Kind: s.Kind, Namespace: s.Namespace, Name: s.Name, Field: field,
		Value: s.Value, Kept: s.Kept, Has: s.Has, Before: shown(field, s.Value)}
	switch {
	case field == "":
		step.After, step.Why = WordLeftRunning, s.Kind+" is not scaled by Stop"
		return step
	case s.Owner != "":
		step.After, step.Why = WordLeftRunning, "owned by "+s.Owner+", which would scale it back"
		return step
	case len(s.SharedWith) > 0:
		step.After, step.Why = WordLeftRunning, "also part of "+keysWord(s.SharedWith)
		return step
	}
	if s.Has {
		if _, ok := parseKept(field, s.Kept); !ok {
			step.Refused, step.After = true, WordUnreadable
			// Removed from an object already off, Start would refuse it
			// still, for want of a value: there, only correcting it helps.
			repair := "correct or remove it"
			if s.Value == offValue(field) {
				repair = "correct it"
			}
			step.Why = fmt.Sprintf("annotation %s holds %q, which is not a value of %s: %s in the manifest editor",
				StoppedAnnotation, cut(s.Kept), field, repair)
			return step
		}
	}
	if sw == Stop {
		return stopStep(step, s)
	}
	return startStep(step, s)
}

// stopStep is Stop on a scalable whose kept value, if any, reads.
func stopStep(step Step, s Scalable) Step {
	off := offValue(step.Field)
	if s.Has && s.Value == off {
		step.After, step.Why = WordStopped, "already stopped, "+StoppedAnnotation+" keeps "+shown(step.Field, s.Kept)
		return step
	}
	step.Act = true
	step.After = shown(step.Field, off)
	if !s.Has {
		// Kept as it is now, zero and suspended included: Start then puts
		// back exactly this.
		step.Keep = s.Value
	}
	if step.Field == FieldSuspend {
		step.Suspend = true
	}
	return step
}

// startStep is Start on a scalable whose kept value, if any, reads.
func startStep(step Step, s Scalable) Step {
	if !s.Has {
		if s.Value == offValue(step.Field) {
			step.Refused, step.After = true, WordNotKept
			step.Why = "no " + StoppedAnnotation + ": what to start it at is not known"
			return step
		}
		step.After, step.Why = WordRunning, "not stopped: no "+StoppedAnnotation
		return step
	}
	kept, _ := parseKept(step.Field, s.Kept)
	step.Act, step.Drop = true, true
	step.After = shown(step.Field, s.Kept)
	if step.Field == FieldReplicas {
		step.Replicas = kept
	} else {
		step.Suspend = kept == 1
	}
	return step
}

// offValue is what Stop leaves a field at.
func offValue(field string) string {
	if field == FieldSuspend {
		return "true"
	}
	return "0"
}

// parseKept reads a kept value: a count spec.replicas can hold (zero to
// math.MaxInt32), or a boolean (1 for true). The scale's typo guard
// (actions.MaxReplicas) is for a typed count: a kept one is put back as it
// is, past it too, whatever set it (a manifest, another controller, 0.8.0).
func parseKept(field, kept string) (int64, bool) {
	if field == FieldSuspend {
		switch kept {
		case "true":
			return 1, true
		case "false":
			return 0, true
		}
		return 0, false
	}
	n, err := strconv.ParseInt(kept, 10, 64)
	if err != nil || n < 0 || n > math.MaxInt32 || strconv.FormatInt(n, 10) != kept {
		return 0, false
	}
	return n, true
}

// shown is a field's value as the confirmation shows it: a count as it is,
// spec.suspend as "active" or "suspended".
func shown(field, value string) string {
	if field != FieldSuspend {
		return value
	}
	switch value {
	case "true":
		return WordSuspended
	case "false":
		return WordActive
	}
	return value
}

// cut bounds a kept value quoted back, so a page is not one long annotation.
func cut(s string) string {
	if len(s) <= 32 {
		return s
	}
	return s[:32] + "…"
}

// keysWord names applications for a tooltip.
func keysWord(keys []Key) string {
	names := make([]string, 0, len(keys))
	for _, k := range keys {
		names = append(names, k.Name+" ("+string(k.Origin)+")")
	}
	sort.Strings(names)
	return strings.Join(names, ", ")
}

// leftRunning is a member Stop leaves running and why: every member that
// runs pods and is not a Deployment, a StatefulSet or a CronJob. What only
// serves them (a Service, a claim, a Secret) is not listed.
func leftRunning(m Member) (string, bool) {
	switch m.Kind {
	case KindDeployment, KindStatefulSet, KindCronJob:
		return "", false
	case KindDaemonSet:
		return "a DaemonSet has no replica count: it runs one pod per node", true
	case KindPod:
		return "a pod nothing owns: nothing would start it again", true
	case KindJob:
		return "a Job runs to its end", true
	case KindDatabase:
		return "a CloudNativePG cluster is not stopped by scaling", true
	case KindService, KindIngress, KindPVC, KindSecret, KindNetworkPolicy, KindHTTPRoute, KindCertificate:
		return "", false
	}
	if m.Facts.Counted {
		return "run by " + m.Kind + ", which Stop does not scale", true
	}
	return "", false
}

// memberNow is what a member left running holds, as the confirmation shows
// it beside "left running": its pods ready and wanted where they were counted.
func memberNow(m Member) string {
	if !m.Facts.Counted {
		return ""
	}
	return strconv.Itoa(m.Facts.Ready) + "/" + strconv.Itoa(m.Facts.Desired)
}

// Acting is the steps that write.
func Acting(steps []Step) []Step {
	var out []Step
	for _, s := range steps {
		if s.Act {
			out = append(out, s)
		}
	}
	return out
}

// Offered says whether sw has anything to do: Stop changes a field
// somewhere, Start writes anything at all (putting back a count, or only
// removing what was kept).
func Offered(sw Switch, steps []Step) bool {
	for _, s := range steps {
		if sw == Stop && s.Changes() {
			return true
		}
		if sw == Start && s.Act {
			return true
		}
	}
	return false
}
