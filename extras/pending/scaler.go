package pending

import (
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/thonicdev/kubetower/extension"
)

// What an autoscaler decided for a waiting pod, read from the events it writes
// on that pod, and nothing else: cluster-autoscaler's `TriggeredScaleUp` and
// `NotTriggerScaleUp`, Karpenter's `Nominated` and `FailedScheduling`. The
// sources of the texts are named in scaler_test.go. Nothing here writes, and
// no NodePool or node group is shown beyond its name.

// The states of Scaler.
const (
	// ScalerComing: a node was asked for, for this pod.
	ScalerComing = "coming"
	// ScalerChosen: Karpenter means the pod for a node that already exists.
	ScalerChosen = "chosen"
	// ScalerNo: the autoscaler refused, and Reasons says why.
	ScalerNo = "no"
	// ScalerSilent: an autoscaler runs and has said nothing of this pod.
	ScalerSilent = "silent"
	// ScalerAbsent: no autoscaler was seen, which is not that there is none: a
	// status may have another name, and a managed cluster may run its
	// autoscaler out of sight.
	ScalerAbsent = "absent"
	// ScalerUnread: what was said, or which one runs, could not be read.
	ScalerUnread = "unread"
)

const (
	clusterAutoscaler = "cluster-autoscaler"
	karpenter         = "Karpenter"
)

// Scaler is what the autoscaler said last of this pod.
type Scaler struct {
	State string `json:"state"`
	// By is the autoscaler, absent where none was seen.
	By string `json:"by,omitempty"`
	// At is when it said so last.
	At *time.Time `json:"at,omitempty"`
	// Targets is the node groups that grow, or the node claim or node.
	Targets []ScalerTarget `json:"targets,omitempty"`
	Reasons []ScalerReason `json:"reasons,omitempty"`
}

// ScalerTarget is one node group with its sizes, or one node by its name.
type ScalerTarget struct {
	Name string `json:"name"`
	From *int   `json:"from,omitempty"`
	To   *int   `json:"to,omitempty"`
	Max  *int   `json:"max,omitempty"`
}

// ScalerReason is one reason: of a NodePool by its name (Karpenter), or of a
// number of node groups (cluster-autoscaler, which does not name them).
type ScalerReason struct {
	Pool   string `json:"pool,omitempty"`
	Groups int    `json:"groups,omitempty"`
	Text   string `json:"text"`
}

const (
	// combinedPrefix is what the event recorder puts before the message of an
	// object that had many different ones: the last of them follows.
	combinedPrefix     = "(combined from similar events): "
	triggeredPrefix    = "pod triggered scale-up: "
	notTriggeredPrefix = "pod didn't trigger scale-up:"
	nominatedPrefix    = "Pod should schedule on: "
	failedPrefix       = "Failed to schedule pod, "
)

// scalerOf is the last thing an autoscaler said of the pod: a refusal is
// repeated while the pod waits, and a node asked for ends it.
func scalerOf(events []Event) (Scaler, bool) {
	var last Scaler
	found := false
	for i := range events {
		d, ok := decisionOf(events[i].Reason, events[i].whole)
		if !ok || (found && !events[i].Last.After(*last.At)) {
			continue
		}
		at := events[i].Last
		d.At = &at
		last, found = d, true
	}
	return last, found
}

// scaler is the pod's own answer, or which autoscaler runs where none spoke.
func (p Pending) scaler(r *http.Request, h extension.Host, cluster string, v *PodView) (*Scaler, error) {
	if v.EventsCapped { // the last word may be among those left out
		return &Scaler{State: ScalerUnread}, nil
	}
	if s, ok := scalerOf(v.Events); ok {
		return &s, nil
	}
	if v.EventsRead.State != "read" {
		return &Scaler{State: ScalerUnread}, nil
	}
	if c := v.Row.Categories; len(c) == 1 && c[0] == CatVolumes {
		return nil, nil // it waits for its volume, and no autoscaler spoke of a node
	}
	s, err := presence(r, h, cluster, v.Read)
	if err != nil {
		return nil, err
	}
	return &s, nil
}

// decisionOf reads one event. Karpenter's FailedScheduling has the reason of
// the scheduler's own, so its text decides and not the reason alone.
func decisionOf(reason, message string) (Scaler, bool) {
	message = strings.TrimPrefix(message, combinedPrefix)
	switch {
	case reason == "TriggeredScaleUp" && strings.HasPrefix(message, triggeredPrefix):
		return Scaler{State: ScalerComing, By: clusterAutoscaler, Targets: groupsOf(message[len(triggeredPrefix):])}, true
	case reason == "NotTriggerScaleUp" && strings.HasPrefix(message, notTriggeredPrefix):
		return Scaler{State: ScalerNo, By: clusterAutoscaler, Reasons: countedReasons(strings.TrimSpace(message[len(notTriggeredPrefix):]))}, true
	case reason == "Nominated" && strings.HasPrefix(message, nominatedPrefix):
		return nominated(message[len(nominatedPrefix):]), true
	case reason == "FailedScheduling" && strings.HasPrefix(message, failedPrefix):
		return Scaler{State: ScalerNo, By: karpenter, Reasons: poolReasons(message[len(failedPrefix):])}, true
	}
	return Scaler{}, false
}

var groupText = regexp.MustCompile(`\{(\S+) (\d+)->(\d+) \(max: (\d+)\)\}`)

func groupsOf(s string) []ScalerTarget {
	var out []ScalerTarget
	for _, m := range groupText.FindAllStringSubmatch(s, -1) {
		out = append(out, ScalerTarget{Name: m[1], From: number(m[2]), To: number(m[3]), Max: number(m[4])})
	}
	return out
}

func number(s string) *int {
	n, err := strconv.Atoi(s)
	if err != nil {
		return nil
	}
	return &n
}

// countedStart is where a reason of cluster-autoscaler starts: a reason may
// hold a comma itself, so only one that a count follows ends the last.
var countedStart = regexp.MustCompile(`(?:^|, )(\d+) `)

func countedReasons(s string) []ScalerReason {
	if s == "" {
		return nil
	}
	starts := countedStart.FindAllStringSubmatchIndex(s, -1)
	if len(starts) == 0 || starts[0][0] != 0 {
		return []ScalerReason{{Text: s}}
	}
	var out []ScalerReason
	for i, at := range starts {
		end := len(s)
		if i+1 < len(starts) {
			end = starts[i+1][0]
		}
		n, err := strconv.Atoi(s[at[2]:at[3]])
		if err != nil {
			return []ScalerReason{{Text: s}}
		}
		out = append(out, ScalerReason{Groups: n, Text: s[at[1]:end]})
	}
	return out
}

func nominated(s string) Scaler {
	d := Scaler{State: ScalerComing, By: karpenter}
	for _, part := range strings.Split(s, ", ") {
		kind, name, ok := strings.Cut(part, "/")
		if !ok || name == "" {
			continue
		}
		if kind == "node" {
			// The node is there: it is the name a person can look for.
			return Scaler{State: ScalerChosen, By: karpenter, Targets: []ScalerTarget{{Name: name}}}
		}
		d.Targets = append(d.Targets, ScalerTarget{Name: name})
	}
	return d
}

// Karpenter joins the reasons of its NodePools with "; ", and so the reasons
// of one of them: only the texts it is known to write tell the two apart.
var (
	// poolAfter is how it names the NodePool since it wraps its errors with
	// their values: after the reason.
	poolAfter = regexp.MustCompile(`^(.*) \((?:[^()]*, )?NodePool=([^,()\s]+)[^()]*\)$`)
	// poolBefore is the older texts, where the NodePool comes first.
	poolBefore = []*regexp.Regexp{
		regexp.MustCompile(`^(?P<text>all available instance types exceed limits for nodepool):? "(?P<pool>[^"]+)"$`),
		regexp.MustCompile(`^incompatible with nodepool "(?P<pool>[^"]+)", daemonset overhead=\{[^{}]*\}, (?P<text>.+)$`),
		regexp.MustCompile(`^compatible with nodepool "(?P<pool>[^"]+)" but (?P<text>failed to add pod while adhering to reservation fallback policy, .+)$`),
		regexp.MustCompile(`^pod didn’t schedule because NodePool "(?P<pool>[^"]+)" (?P<text>couldn’t meet minValues requirements, .+)$`),
	}
	// sameReason is how a reason that lists several things goes on: another
	// taint, another requirement.
	sameReason = regexp.MustCompile(`^(?:did not tolerate |key |label ")`)
)

func namedBefore(s string) (ScalerReason, bool) {
	for _, re := range poolBefore {
		if m := re.FindStringSubmatch(s); m != nil {
			return ScalerReason{Pool: m[re.SubexpIndex("pool")], Text: m[re.SubexpIndex("text")]}, true
		}
	}
	return ScalerReason{}, false
}

// poolReasons gives each reason to its NodePool. A text that is not known for
// sure is given whole, and to none.
func poolReasons(s string) []ScalerReason {
	unsure := []ScalerReason{{Text: s}}
	var out []ScalerReason
	var open []string // what comes before the NodePool that a newer text ends with
	older := false
	for _, part := range strings.Split(s, "; ") {
		if reason, ok := namedBefore(part); ok {
			if !older && len(out)+len(open) > 0 {
				return unsure
			}
			older = true
			out = append(out, reason)
			continue
		}
		if older || len(open) > 0 {
			if !sameReason.MatchString(part) {
				return unsure
			}
		}
		if older {
			out[len(out)-1].Text += "; " + part
			continue
		}
		if m := poolAfter.FindStringSubmatch(part); m != nil {
			out = append(out, ScalerReason{Pool: m[2], Text: strings.Join(append(open, m[1]), "; ")})
			open = nil
			continue
		}
		open = append(open, part)
	}
	for i := range out {
		out[i].Text = withoutRequest(out[i].Text)
	}
	if len(open) > 0 { // no NodePool named, or a message the cluster cut
		out = append(out, ScalerReason{Text: strings.Join(open, "; ")})
	}
	return out
}

var (
	// requestAfter and requestBefore are the pod's requirements and resources
	// around a reason, in the newer texts and in the older: they are on the
	// page already.
	requestAfter  = regexp.MustCompile(`, requirements=.*, resources=(?:min=\{[^{}]*\}, max=)?\{[^{}]*\}`)
	requestBefore = regexp.MustCompile(`^no instance type satisfied resources \{[^{}]*\} and requirements .* \((no instance type .+)\)$`)
)

func withoutRequest(s string) string {
	if m := requestBefore.FindStringSubmatch(s); m != nil {
		return m[1]
	}
	return requestAfter.ReplaceAllString(s, "")
}

var (
	configMapsGVR = schema.GroupVersionResource{Version: "v1", Resource: "configmaps"}
	nodePoolsGVR  = schema.GroupVersionResource{Group: "karpenter.sh", Version: "v1", Resource: "nodepools"}
	// nodePoolsBetaGVR is the same kind before Karpenter 1.0.
	nodePoolsBetaGVR = schema.GroupVersionResource{Group: "karpenter.sh", Version: "v1beta1", Resource: "nodepools"}
)

const (
	// statusMap is where cluster-autoscaler writes its status, by default.
	statusMap = "cluster-autoscaler-status"
	// statusUpdated is the annotation it dates that status with.
	statusUpdated       = "cluster-autoscaler.kubernetes.io/last-updated"
	statusUpdatedFormat = "2006-01-02 15:04:05.999999999 -0700 MST"
	// statusStale is past which the status is one an autoscaler left behind:
	// it is written again at every loop, ten seconds by default.
	statusStale = 15 * time.Minute
)

// presence is which autoscaler runs here, for a pod none spoke of. A read the
// person may not make is told apart from one that found none.
func presence(r *http.Request, h extension.Host, cluster string, now time.Time) (Scaler, error) {
	unread := false
	page, err := h.List(r, cluster, extension.ListQuery{GVR: configMapsGVR, FieldSelector: "metadata.name=" + statusMap, Limit: 5})
	switch {
	case err != nil && ends(err):
		return Scaler{}, err
	case err != nil:
		unread = true
	default:
		for i := range page.Items {
			at, err := time.Parse(statusUpdatedFormat, page.Items[i].GetAnnotations()[statusUpdated])
			switch {
			case err != nil: // a status, of nobody knows when
				unread = true
			case now.Sub(at) < statusStale:
				return Scaler{State: ScalerSilent, By: clusterAutoscaler}, nil
			}
		}
		unread = unread || !page.Complete
	}
	for _, gvr := range []schema.GroupVersionResource{nodePoolsGVR, nodePoolsBetaGVR} {
		pools, err := h.List(r, cluster, extension.ListQuery{GVR: gvr, Limit: 1})
		if apierrors.IsNotFound(err) || errors.Is(err, extension.ErrNotServed) {
			continue // not in this version
		}
		switch {
		case err != nil && ends(err):
			return Scaler{}, err
		case err != nil:
			unread = true
		case len(pools.Items) > 0:
			return Scaler{State: ScalerSilent, By: karpenter}, nil
		}
		break
	}
	if unread {
		return Scaler{State: ScalerUnread}, nil
	}
	return Scaler{State: ScalerAbsent}, nil
}
