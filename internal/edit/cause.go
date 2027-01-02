package edit

import (
	"errors"
	"net/http"
	"regexp"
	"strings"

	policyv1 "k8s.io/api/policy/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/thonicdev/kubetower/internal/access"
)

// Which part of the cluster said no.
//
// Kubernetes answers a quota, Pod Security and most admission policies with
// the 403 of a missing right, and nothing but the sentence tells them apart.
// Each sentence is matched where its author writes it, at the start of the
// answer, never anywhere in it: a policy's own message is free text and may
// speak of a quota.

var (
	// admissionSaid opens an answer of a webhook that denied the request,
	// whatever status the webhook chose (apiserver's webhook/errors).
	admissionSaid = regexp.MustCompile(`^admission webhook "[^"]*" denied the request`)
	// forbiddenSaid is what follows `pods "web-0" is forbidden: `, the opening
	// of apierrors.NewForbidden, whose name and resource may both be absent.
	forbiddenSaid = regexp.MustCompile(`^(?:\S+ (?:"[^"]*" )?is )?forbidden: `)
	// policySaid is a ValidatingAdmissionPolicy's, which names no binding where
	// the policy itself could not be used.
	policySaid = regexp.MustCompile(`^ValidatingAdmissionPolicy '[^']*' (?:with binding '[^']*' )?denied request: `)
	// mutatingSaid is a MutatingAdmissionPolicy's, with no "is forbidden" before
	// it.
	mutatingSaid = regexp.MustCompile(`^policy '[^']*' (?:with binding '[^']*' )?denied request: `)
	// rightSaid is the authorizer's, for a right the account does not have, and
	// RBAC's own, for a role that would give more than the account holds.
	rightSaid = regexp.MustCompile(`^User "(?:[^"\\]|\\.)*" cannot |^user "(?:[^"\\]|\\.)*" \(groups=.*\) is attempting to grant RBAC permissions not currently held`)
	// quotaSaid is the ResourceQuota plugin's: over the quota, a pod that sets
	// no request the quota counts, a scope it does not cover, a quota not
	// counted yet.
	quotaSaid = regexp.MustCompile(`^(?:exceeded quota: |failed quota: |insufficient quota to consume: |status unknown for quota: |quota usage is negative for )`)
	// scopeSaid is the same plugin's for a scope no quota covers, which it
	// answers as a bare 500.
	scopeSaid = regexp.MustCompile(`^(?:Internal error occurred: )?insufficient quota to match these scopes: `)
	// limitSaid is the LimitRanger plugin's, one sentence or several in a list.
	limitSaid = regexp.MustCompile(`^\[?(?:minimum|maximum) \S+ usage per |^\[?\S+ max limit to request ratio per `)
)

// ClusterKind is which refusal an answer of the API server is. RefusedByRight
// needs the authorizer's own sentence, or the console's own review saying no;
// RefusedByAPI is what this does not know.
func ClusterKind(err error) RefusalKind {
	if errors.Is(err, access.ErrDenied) {
		return RefusedByRight
	}
	var answer apierrors.APIStatus
	if !errors.As(err, &answer) {
		return RefusedByAPI
	}
	status := answer.Status()
	said := status.Message
	if admissionSaid.MatchString(said) || mutatingSaid.MatchString(said) {
		return RefusedByPolicy
	}
	if scopeSaid.MatchString(said) {
		return RefusedByQuota
	}
	if opening := forbiddenSaid.FindString(said); opening != "" {
		switch rest := said[len(opening):]; {
		case policySaid.MatchString(rest), limitSaid.MatchString(rest):
			return RefusedByPolicy
		case quotaSaid.MatchString(rest):
			return RefusedByQuota
		case strings.HasPrefix(rest, "violates PodSecurity "):
			return RefusedByPodSecurity
		case rightSaid.MatchString(rest):
			return RefusedByRight
		}
		return RefusedByAPI
	}
	if budgetSaid(status) {
		return RefusedByBudget
	}
	// Overloaded, or broken. A timeout is read before this (onTheWire).
	if status.Code >= http.StatusInternalServerError || status.Code == http.StatusTooManyRequests {
		return RefusedByClusterError
	}
	return RefusedByAPI
}

// budgetSaid reports whether an answer is a PodDisruptionBudget's.
func budgetSaid(status metav1.Status) bool {
	if status.Details == nil {
		return false
	}
	for _, cause := range status.Details.Causes {
		if cause.Type == policyv1.DisruptionBudgetCause {
			return true
		}
	}
	return false
}

// EvictionKind is ClusterKind for the answer to an eviction, whose 429 is a
// disruption budget's: the budget's cause is lost with a body cut short. So is
// the 500 of a pod two budgets select, which the API server will not evict.
func EvictionKind(err error) RefusalKind {
	if apierrors.IsTooManyRequests(err) && !overloaded(err) {
		return RefusedByBudget
	}
	var answer apierrors.APIStatus
	if errors.As(err, &answer) && strings.Contains(answer.Status().Message, "This pod has more than one PodDisruptionBudget") {
		return RefusedByBudget
	}
	return ClusterKind(err)
}

// overloaded reports the 429 of an API server with too many requests in
// flight, which is about no pod: its own sentence, or the one client-go writes
// for an answer that is not a Status.
func overloaded(err error) bool {
	var answer apierrors.APIStatus
	if !errors.As(err, &answer) || budgetSaid(answer.Status()) {
		return false
	}
	said := answer.Status().Message
	return strings.HasPrefix(said, "Too many requests") || strings.HasPrefix(said, "the server has received too many requests")
}

// clusterSentence is the cluster's own words, whole: its message, and what a
// disruption budget adds beside it (which budget, how many pods it needs).
func clusterSentence(err error) string {
	said := []string{strings.TrimSpace(err.Error())}
	var answer apierrors.APIStatus
	if errors.As(err, &answer) && budgetSaid(answer.Status()) {
		for _, cause := range answer.Status().Details.Causes {
			if cause.Type == policyv1.DisruptionBudgetCause && cause.Message != "" {
				said = append(said, strings.TrimSpace(cause.Message))
			}
		}
	}
	return strings.Join(said, " ")
}

// budgetKept is what the console adds to a disruption budget's refusal.
const budgetKept = "The pod was not removed; Delete ignores the budget."

// EvictionRefusal is an eviction the API server answered no to, as the
// console says it. A disruption budget's is said in its own words, and then what
// that means for the pod: it is still there, and Delete does not ask the budget.
func EvictionRefusal(err error) error {
	kind := EvictionKind(err)
	switch kind {
	case RefusedByAPI, RefusedByRight:
		return apiRefusal(err)
	case RefusedByBudget:
		return refuseFrom(err, kind, "%s %s", clusterSentence(err), budgetKept)
	}
	return refuseFrom(err, kind, "%s", clusterSentence(err))
}
