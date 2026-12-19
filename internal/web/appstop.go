package web

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/thonicdev/kubetower/extension"
	"github.com/thonicdev/kubetower/internal/access"
	"github.com/thonicdev/kubetower/internal/actions"
	"github.com/thonicdev/kubetower/internal/api"
	"github.com/thonicdev/kubetower/internal/apps"
	"github.com/thonicdev/kubetower/internal/audit"
	"github.com/thonicdev/kubetower/internal/cluster"
	"github.com/thonicdev/kubetower/internal/customresources"
	"github.com/thonicdev/kubetower/internal/edit"
)

// An application's Stop and Start (internal/apps' stop.go decides each
// object; this file reads, guards, and writes).
//
// **Refused before anything is written**, with the reason, by the same
// checks on the page's buttons, on the plan and again at the act:
//
//  1. the cluster is marked read-only (KT_READONLY_CLUSTERS);
//  2. a write it would make is one the person may not make, or the console's
//     ServiceAccount may not (the chart's `rbac.write`): every object's
//     `patch`, reviewed for both before the first is sent, so a Stop is never
//     half done for want of a right;
//  3. a delivery tool would undo it (apps' gitops.go).
//
// The page draws the button disabled with that reason; the plan and the act
// refuse with it. The page is never the guard.
//
// **Written one object at a time through the console's verbs** - a Scale, a
// Suspend or a Resume carrying the kept value (internal/actions' kept.go) -
// so the read-only guardrail, the review and the per-request audit record
// are the ones every act has. The act as a whole is one more record, act
// `app`, whose id every write it makes carries as its `operation`.
//
// **One at a time per application in this process** (appLocks): a second
// Stop or Start of one application while the first runs is refused. Across
// replicas, each write is pinned to what its plan read and to the
// resourceVersion it was built on, so the second of two racing writes is
// refused as a conflict rather than keeping the first one's zero.

// appLocks holds the applications a Stop or a Start is running on.
type appLocks struct {
	mu   sync.Mutex
	held map[string]bool
}

func (l *appLocks) take(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.held[key] {
		return false
	}
	if l.held == nil {
		l.held = map[string]bool{}
	}
	l.held[key] = true
	return true
}

func (l *appLocks) release(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.held, key)
}

// appLock is the lock of one application on one resolved cluster.
func appLock(cluster string, key api.AppKey) string {
	return cluster + "\x00" + key.Origin + "\x00" + key.Namespace + "\x00" + key.Name
}

// appAnnotation is the kept value's annotation.
const appAnnotation = apps.StoppedAnnotation

// switchOf is a request's verb.
func switchOf(verb string) (apps.Switch, bool) {
	switch apps.Switch(verb) {
	case apps.Stop, apps.Start:
		return apps.Switch(verb), true
	}
	return "", false
}

// stepVerb is the console verb a step writes through, and the one its
// object is inspected and reviewed as (both are `patch`).
func stepVerb(kind string, suspend bool) actions.Verb {
	if kind != apps.KindCronJob {
		return actions.Scale
	}
	if suspend {
		return actions.Suspend
	}
	return actions.Resume
}

// appTarget is a step's object as the write door addresses it.
func appTarget(cluster, kind, namespace, name string) edit.Target {
	return edit.Target{Cluster: cluster, Kind: appResources[kind], Namespace: namespace, Name: name}
}

// findApp reads the application as its page does, with the person's own
// rights. Every kind Stop writes must have been read: a Stop over
// Deployments that leaves StatefulSets unread would stop half of it and say
// it was done.
func (s *Server) findApp(ctx context.Context, cluster string, key apps.Key, namespaces []string) (apps.App, error) {
	client, err := s.clusters.Client(cluster)
	if err != nil {
		return apps.App{}, fmt.Errorf("%w: %s", api.ErrClusterDisconnected, firstLine(err.Error()))
	}
	selection := []string{key.Namespace}
	for _, namespace := range namespaces {
		if namespace != "" && !slices.Contains(selection, namespace) {
			selection = append(selection, namespace)
		}
	}
	// Read now, never from the hold: a member added since the page's
	// reading is stopped too, and "Stopped N of N" counts it.
	d, err := apiReads{s}.readSelection(ctx, cluster, client, selection, true)
	if err != nil {
		return apps.App{}, fmt.Errorf("%w: %s", api.ErrInvalid, firstLine(err.Error()))
	}
	var unread []string
	for _, k := range d.Kinds {
		if apps.Field(k.Kind) != "" && k.State != apps.Read {
			unread = append(unread, k.Kind+" "+string(k.State))
		}
	}
	if len(unread) > 0 {
		return apps.App{}, fmt.Errorf("%w: %s not read, so what this would write is not known",
			api.ErrUnreviewable, joinWords(unread))
	}
	app, found := d.Find(key)
	if !found {
		return apps.App{}, fmt.Errorf("%w: no application %s (%s) in %s", api.ErrNotFound, key.Name, key.Origin,
			strings.Join(selection, ", "))
	}
	return app, nil
}

// liveSteps reads every Deployment, StatefulSet and CronJob of app again,
// through the write door's own preview (reviewed for the person, refused on
// a read-only cluster), and decides each. One gone since the list is left
// out: there is nothing to stop.
func (s *Server) liveSteps(ctx context.Context, cluster string, sw apps.Switch, app apps.App) ([]apps.Step, map[string]map[string]string, error) {
	var scalables []apps.Scalable
	var others []apps.Member
	marks := map[string]map[string]string{}
	for _, m := range app.Members {
		if m.Scalable == nil {
			others = append(others, m)
			continue
		}
		req := actions.Request{Target: appTarget(cluster, m.Kind, m.Namespace, m.Name), Verb: stepVerb(m.Kind, true)}
		_, object, err := s.act.Inspect(ctx, req)
		if apierrors.IsNotFound(err) {
			continue
		}
		if err != nil {
			return nil, nil, writeError(err)
		}
		sc, err := scalableOf(m, object)
		if err != nil {
			return nil, nil, fmt.Errorf("%w: %s %s: %s", api.ErrInvalid, m.Kind, m.Name, err.Error())
		}
		scalables = append(scalables, sc)
		marks[m.Kind+"/"+m.Namespace+"/"+m.Name] = sc.Marks
	}
	return apps.Plan(sw, scalables, others), marks, nil
}

// scalableOf is what Stop and Start read of a live object.
func scalableOf(m apps.Member, object *unstructured.Unstructured) (apps.Scalable, error) {
	value, err := actions.KeptValue(apps.Field(m.Kind), object)
	if err != nil {
		return apps.Scalable{}, err
	}
	sc := apps.Scalable{Kind: m.Kind, Namespace: m.Namespace, Name: m.Name, Value: value,
		Marks: apps.MarksOf(object.GetLabels(), object.GetAnnotations()), SharedWith: m.Scalable.SharedWith}
	sc.Kept, sc.Has = object.GetAnnotations()[appAnnotation]
	for _, owner := range object.GetOwnerReferences() {
		if owner.Controller != nil && *owner.Controller {
			sc.Owner = owner.Kind + " " + owner.Name
		}
	}
	return sc, nil
}

// listedSteps decides app from what its page read, for the buttons: no
// second read of every object for a page view. The plan reads them again.
func listedSteps(sw apps.Switch, app apps.App) ([]apps.Step, map[string]map[string]string) {
	var scalables []apps.Scalable
	var others []apps.Member
	marks := map[string]map[string]string{}
	for _, m := range app.Members {
		if m.Scalable == nil {
			others = append(others, m)
			continue
		}
		scalables = append(scalables, *m.Scalable)
		marks[m.Kind+"/"+m.Namespace+"/"+m.Name] = m.Scalable.Marks
	}
	return apps.Plan(sw, scalables, others), marks
}

// appRefusal is why Stop or Start may not go ahead, or nil: the first of the
// read-only guardrail, a write refused to the person or to the console, and
// a delivery tool that would undo it.
type appRefusal struct {
	// sentinel is the contract's error; decision and word what the act's
	// record says.
	sentinel error
	code     api.ReasonCode
	decision access.Decision
	word     string
	message  string
}

func (r *appRefusal) err() error { return fmt.Errorf("%w: %s", r.sentinel, r.message) }

func (r *appRefusal) reason() *api.Reason {
	reason := api.Because(r.code, r.message).Retry(false)
	return &reason
}

// refuseApp checks steps before anything is written.
func (s *Server) refuseApp(ctx context.Context, cluster string, steps []apps.Step, marks map[string]map[string]string) *appRefusal {
	if writable, note := s.writable(cluster); !writable {
		return &appRefusal{sentinel: api.ErrReadOnly, code: api.CodeNotSupportedHere, decision: access.ReadOnly,
			word: string(access.ReadOnly), message: note}
	}
	for _, step := range apps.Acting(steps) {
		target := appTarget(cluster, step.Kind, step.Namespace, step.Name)
		where, err := editResolver{objects: s.objects}.Locate(ctx, cluster, target.Kind)
		if err != nil {
			return &appRefusal{sentinel: api.ErrUnreviewable, code: api.CodeAccessUnreviewable, decision: access.Unreviewable,
				word: string(access.Unreviewable), message: firstLine(err.Error())}
		}
		verb := stepVerb(step.Kind, step.Suspend)
		v := verdictsAt(ctx, s.gate, where, target, []actions.Verb{verb})[verb]
		switch {
		case v.decision == access.Allowed, v.through:
		case v.decision == access.Denied && v.console:
			return &appRefusal{sentinel: api.ErrRefused, code: api.CodeVerbDenied, decision: access.Denied,
				word: string(access.Denied), message: step.Kind + " " + step.Name + ": " + v.reason}
		case v.decision == access.Denied:
			message := "you may not patch " + target.Kind + " " + step.Name + " in " + step.Namespace
			if v.reason != "" {
				message += ": " + v.reason
			}
			return &appRefusal{sentinel: api.ErrRefused, code: api.CodeVerbDenied, decision: access.Denied,
				word: string(access.Denied), message: message}
		default:
			return &appRefusal{sentinel: api.ErrUnreviewable, code: api.CodeAccessUnreviewable, decision: access.Unreviewable,
				word: string(access.Unreviewable), message: unreviewableReason(v.reason).Message}
		}
	}
	managers := apps.Managers(steps, marks)
	scaled := len(apps.ScaledNamespaces(steps)) > 0
	if len(managers) == 0 && !scaled {
		return nil
	}
	client, err := s.clusters.Client(cluster)
	if err != nil {
		return &appRefusal{sentinel: api.ErrClusterDisconnected, code: api.CodeClusterUnreachable, decision: access.Allowed,
			word: "unreadable", message: firstLine(err.Error())}
	}
	var whys []string
	for _, m := range managers {
		why, err := apps.ReadManager(ctx, s.gate, client, m)
		if err != nil {
			why = err.Error()
		}
		if why != "" {
			whys = append(whys, why)
		}
	}
	if scaled && s.servesKeda(ctx, client) {
		why, err := apps.ReadScalers(ctx, s.gate, client, steps)
		if err != nil {
			why = err.Error()
		}
		if why != "" {
			whys = append(whys, why)
		}
	}
	if len(whys) == 0 {
		return nil
	}
	// A conflict, not a denial: nobody's rights are short, another
	// controller holds the field.
	return &appRefusal{sentinel: api.ErrConflict, code: api.CodeNotSupportedHere, decision: access.Allowed,
		word: "delivery", message: strings.Join(whys, "; ")}
}

// servesKeda says whether the cluster may hold KEDA ScaledObjects: false only
// when its catalog of kinds says it does not serve them, so a cluster without
// KEDA costs no read per namespace. A catalog that could not say is true: the
// read then answers, and a read that fails refuses.
func (s *Server) servesKeda(ctx context.Context, client *cluster.Client) bool {
	if s.custom == nil {
		return true
	}
	gr := schema.GroupResource{Group: apps.KedaScaledObjects.Group, Resource: apps.KedaScaledObjects.Resource}
	_, err := s.custom.Definition(ctx, client, gr.String())
	return !errors.Is(err, customresources.ErrUnknownKind) && !errors.Is(err, customresources.ErrNotServed)
}

// appActions are the page's Stop and Start: each where it has something to
// do, disabled with the first refusal's reason. Decided off the page's own
// read; the plan reads every object again.
func (s *Server) appActions(ctx context.Context, cluster string, app apps.App, kinds []apps.KindRead) []api.DetailAction {
	if s.act == nil {
		return nil
	}
	var unread []string
	for _, k := range kinds {
		if apps.Field(k.Kind) != "" && k.State != apps.Read {
			unread = append(unread, k.Kind+" "+string(k.State))
		}
	}
	var out []api.DetailAction
	for _, sw := range []apps.Switch{apps.Start, apps.Stop} {
		steps, marks := listedSteps(sw, app)
		if !apps.Offered(sw, steps) {
			continue
		}
		destructive := sw == apps.Stop
		irreversible := false
		action := api.DetailAction{Verb: string(sw), Label: switchLabel(sw), Permitted: true,
			Destructive: &destructive, Irreversible: &irreversible}
		if len(unread) > 0 {
			reason := api.Because(api.CodeAccessUnreviewable, joinWords(unread)+" not read").Retry(true)
			action.Permitted, action.Reason = false, &reason
		} else if refused := s.refuseApp(ctx, cluster, steps, marks); refused != nil {
			action.Permitted, action.Reason = false, refused.reason()
		}
		out = append(out, action)
	}
	return out
}

// heldAppActions is appActions held as the reads are (appsCache): a page
// polled every 10 s reviews its Stop and Start once per hold, not at every
// poll. Held under the stamp of the reading they were decided on, so a
// reading read again is decided again; a reading nothing holds (stamp 0) is
// decided at every request. The act reviews again whatever is held.
func (s *Server) heldAppActions(ctx context.Context, cluster string, app apps.App, kinds []apps.KindRead, selection []string, stamp uint64) []api.DetailAction {
	var held *extension.ReadCache[[]api.DetailAction]
	if s.appsHeld != nil && stamp != 0 {
		held = s.appsHeld.actions
	}
	scope := strconv.FormatUint(stamp, 10) + "|" + string(app.Key.Origin) + "/" + app.Key.Namespace + "/" + app.Key.Name +
		"|" + strings.Join(selection, ",")
	actions, _ := heldApps(ctx, s, held, cluster, scope, func() ([]api.DetailAction, error) {
		return s.appActions(ctx, cluster, app, kinds), nil
	})
	return actions
}

func switchLabel(sw apps.Switch) string {
	if sw == apps.Stop {
		return "Stop"
	}
	return "Start"
}

// planApp reads and decides an application's Stop or Start, refused as the
// page's button is: the plan's facts, and the steps the act writes.
func (s *Server) planApp(ctx context.Context, cluster string, req api.AppActRequest) (apps.App, []apps.Step, api.PlanFacts, *appRefusal, error) {
	if s.act == nil {
		return apps.App{}, nil, api.PlanFacts{}, nil, fmt.Errorf("%w: this build has no write path", api.ErrNotInProfile)
	}
	sw, ok := switchOf(req.Verb)
	if !ok {
		return apps.App{}, nil, api.PlanFacts{}, nil, fmt.Errorf("%w: verb is stop or start", api.ErrInvalid)
	}
	if writable, note := s.writable(cluster); !writable {
		refused := &appRefusal{sentinel: api.ErrReadOnly, decision: access.ReadOnly, word: string(access.ReadOnly), message: note}
		return apps.App{}, nil, api.PlanFacts{}, refused, refused.err()
	}
	key := apps.Key{Origin: apps.Origin(req.Key.Origin), Namespace: req.Key.Namespace, Name: req.Key.Name}
	app, err := s.findApp(ctx, cluster, key, req.Namespaces)
	if err != nil {
		return apps.App{}, nil, api.PlanFacts{}, nil, err
	}
	steps, marks, err := s.liveSteps(ctx, cluster, sw, app)
	if err != nil {
		return apps.App{}, nil, api.PlanFacts{}, nil, err
	}
	if !apps.Offered(sw, steps) {
		return apps.App{}, nil, api.PlanFacts{}, nil, fmt.Errorf("%w: %s has nothing to %s", api.ErrInvalid, key.Name, sw)
	}
	if refused := s.refuseApp(ctx, cluster, steps, marks); refused != nil {
		return apps.App{}, nil, api.PlanFacts{}, refused, refused.err()
	}
	return app, steps, appFacts(sw, steps), nil, nil
}

// appFacts is the plan: every object with its before and after, the ones
// left alone with the reason, and the pin - a digest of what each object
// holds - that the act re-derives and compares.
func appFacts(sw apps.Switch, steps []apps.Step) api.PlanFacts {
	acting := apps.Acting(steps)
	facts := api.PlanFacts{
		Verb:           string(sw),
		Targets:        make([]api.PlanTarget, 0, len(steps)),
		Count:          len(acting),
		Destructive:    sw == apps.Stop,
		Button:         switchLabel(sw) + " " + strconv.Itoa(len(acting)),
		Confirmation:   &api.Confirmation{Kind: "acknowledge"},
		Precondition:   stepsDigest(steps),
		PreconditionOn: "the replica counts, suspend values and kept values of its objects",
	}
	for _, step := range steps {
		facts.Targets = append(facts.Targets, api.PlanTarget{
			Kind: step.Kind, Namespace: step.Namespace, Name: step.Name,
			Before: step.Before, After: step.After, Note: step.Why,
			Left: !step.Act && !step.Refused, Refused: step.Refused,
		})
	}
	return facts
}

// stepsDigest is what every object held when the plan was made, as one
// value: a count, a suspend or a kept value moved since changes it.
func stepsDigest(steps []apps.Step) string {
	h := sha256.New()
	for _, s := range steps {
		fmt.Fprintf(h, "%q %q %q %q %t %q %t %t\n", s.Kind, s.Namespace, s.Name, s.Value, s.Has, s.Kept, s.Act, s.Refused)
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

func (a apiActs) PreviewApp(ctx context.Context, cluster string, req api.AppActRequest) (api.PlanFacts, error) {
	_, _, facts, _, err := a.s.planApp(ctx, cluster, req)
	return facts, err
}

// RunApp is the act. Under the application's lock it reads and decides
// again, compares with the agreed plan, writes the act's record, and writes
// each object in turn; a failure is that object's, and the others go on.
func (a apiActs) RunApp(ctx context.Context, cluster string, req api.AppActRequest) (api.ActOutcome, error) {
	s := a.s
	// Keyed on the resolved context: two names of one cluster are one lock.
	resolved := cluster
	if name, ok := s.clusters.Resolve(cluster); ok {
		resolved = name
	}
	lock := appLock(resolved, req.Key)
	if !s.appLocks.take(lock) {
		return api.ActOutcome{}, fmt.Errorf("%w: a stop or a start of %s is already running; read the page again once it is done",
			api.ErrConflict, req.Key.Name)
	}
	defer s.appLocks.release(lock)

	record := s.gate.Record(ctx, audit.App, resolved, access.Attributes{
		Verb: req.Verb, Group: "kubetower.dev", Resource: "applications", Namespace: req.Key.Namespace, Name: req.Key.Name,
	}, access.Allowed)

	_, steps, facts, refused, err := s.planApp(ctx, cluster, req)
	if refused == nil {
		refused = refusalOf(err)
	}
	if refused != nil {
		record.Decision, record.Change = string(refused.decision), "origin="+req.Key.Origin
		if pending, unrecorded := s.gate.Begin(ctx, record); unrecorded == nil {
			s.gate.End(ctx, pending, audit.Refused, refused.word)
		}
		return api.ActOutcome{}, err
	}
	if err != nil {
		return api.ActOutcome{}, err
	}
	if facts.Precondition != req.Precondition {
		return api.ActOutcome{}, fmt.Errorf("%w: %s changed since the plan was made; read the fresh plan and confirm it again",
			api.ErrConflict, req.Key.Name)
	}

	record.Change = "origin=" + req.Key.Origin + " objects=" + strconv.Itoa(facts.Count)
	pending, err := s.gate.Begin(ctx, record)
	if err != nil {
		return api.ActOutcome{}, fmt.Errorf("%w: %s", api.ErrUnrecorded, firstLine(err.Error()))
	}
	part := access.WithNote(ctx, access.Note{Operation: pending.ID()})

	out := api.ActOutcome{Results: []api.ActResult{}}
	// What was held for this cluster is what the act changes: the page reads
	// it again.
	defer s.forgetApps(resolved)
	for _, step := range steps {
		if !step.Act && !step.Refused {
			continue
		}
		result := s.runStep(part, cluster, step)
		if result.OK {
			out.Succeeded++
		} else {
			out.Failed++
		}
		out.Results = append(out.Results, result)
	}
	done := map[apps.Switch]string{apps.Stop: "Stopped", apps.Start: "Started"}[apps.Switch(req.Verb)]
	total := out.Succeeded + out.Failed
	switch {
	case out.Failed == 0:
		out.Summary = fmt.Sprintf("%s %d of %d.", done, out.Succeeded, total)
		s.gate.End(ctx, pending, audit.Applied, "")
	case out.Succeeded == 0:
		out.Summary = fmt.Sprintf("%s none of %d.", done, total)
		s.gate.End(ctx, pending, audit.Failed, "error")
	default:
		out.Summary = fmt.Sprintf("%s %d of %d: partial.", done, out.Succeeded, total)
		s.gate.End(ctx, pending, audit.Failed, "partial")
	}
	return out, nil
}

// refusalOf is a refusal the write door made while reading the objects
// again (the person may not patch one, the review could not be made), as the
// act's record says it; nil for any other error.
func refusalOf(err error) *appRefusal {
	for _, c := range []struct {
		sentinel error
		decision access.Decision
	}{
		{api.ErrReadOnly, access.ReadOnly}, {api.ErrRefused, access.Denied},
		{api.ErrNotInProfile, access.NotInProfile}, {api.ErrUnreviewable, access.Unreviewable},
	} {
		if errors.Is(err, c.sentinel) {
			return &appRefusal{sentinel: c.sentinel, decision: c.decision, word: string(c.decision), message: err.Error()}
		}
	}
	return nil
}

// runStep writes one object, or reports the one it may not decide for.
func (s *Server) runStep(ctx context.Context, cluster string, step apps.Step) api.ActResult {
	target := api.PlanTarget{Kind: step.Kind, Namespace: step.Namespace, Name: step.Name, Before: step.Before, After: step.After}
	if step.Refused {
		reason := api.Because(api.CodeVerbDenied, step.Why)
		return api.ActResult{Target: target, Reason: &reason}
	}
	verb := stepVerb(step.Kind, step.Suspend)
	req := actions.Request{
		Target:  appTarget(cluster, step.Kind, step.Namespace, step.Name),
		Verb:    verb,
		Confirm: actions.SingleConfirm(verb, appResources[step.Kind], step.Name),
		Kept: &actions.Kept{
			Annotation: appAnnotation, Field: step.Field, Value: step.Value,
			Was: step.Kept, Had: step.Has, Set: step.Keep, Drop: step.Drop,
		},
	}
	if verb == actions.Scale {
		replicas := step.Replicas
		req.Replicas = &replicas
	}
	result, err := s.act.Run(ctx, req)
	if err == nil {
		return api.ActResult{Target: target, OK: true, Message: result.Message}
	}
	reason := stepReason(err)
	return api.ActResult{Target: target, Message: reason.Message, Reason: &reason}
}

// stepReason is one object's failure as a code a client sorts on: gone,
// changed, never sent, sent and not answered, or refused.
func stepReason(err error) api.Reason {
	message := firstLine(err.Error())
	if refusal, ok := edit.AsRefusal(err); ok {
		message = refusal.Reason
		switch {
		case apierrors.IsNotFound(err):
			return api.Because(api.CodeNoSuchObject, message)
		case refusal.Kind == edit.RefusedConflict:
			return api.Because(api.CodeStaleReading, message).Retry(true)
		case refusal.Kind == edit.RefusedNotSent:
			return api.Because(api.CodeNotProbedYet, message).Retry(true)
		case refusal.Kind == edit.RefusedUnanswered:
			return api.Because(api.CodeTimeout, message).Retry(true)
		}
	}
	return api.Because(api.CodeVerbDenied, message)
}
