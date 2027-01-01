package edit

import (
	"encoding/json"
	"errors"
	"net/http"
	"testing"

	policyv1 "k8s.io/api/policy/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

func status(code int32, reason metav1.StatusReason, message string) error {
	return &apierrors.StatusError{ErrStatus: metav1.Status{Status: metav1.StatusFailure, Code: code, Reason: reason, Message: message}}
}

// Each refusal is told by the sentence its own author writes, at the start of
// the answer: a policy's message is free text, and one that speaks of a quota,
// of Pod Security or of an admission webhook is a policy's all the same.
func TestTheClustersRefusalsAreToldApart(t *testing.T) {
	pods := schema.GroupResource{Resource: "pods"}
	forbidden := func(why string) error { return apierrors.NewForbidden(pods, "web-0", errors.New(why)) }
	for _, tc := range []struct {
		name string
		err  error
		want RefusalKind
	}{
		{"over the quota", forbidden("exceeded quota: team, requested: pods=1, used: pods=10, limited: pods=10"), RefusedByQuota},
		{"no request to count", forbidden("failed quota: team: must specify limits.memory for: app"), RefusedByQuota},
		{"a scope with no quota", forbidden("insufficient quota to match these scopes: [{PriorityClass In [high]}]"), RefusedByQuota},
		{"a quota not counted yet", forbidden("status unknown for quota: team, resources: pods"), RefusedByQuota},
		{"Pod Security", forbidden(`violates PodSecurity "restricted:latest": allowPrivilegeEscalation != false`), RefusedByPodSecurity},
		{"a LimitRange", forbidden("minimum memory usage per Container is 64Mi, but request is 16Mi"), RefusedByPolicy},
		{"two of a LimitRange", forbidden("[maximum cpu usage per Container is 1, but limit is 2, maximum memory usage per Container is 1Gi, but limit is 2Gi]"), RefusedByPolicy},
		{"a ValidatingAdmissionPolicy", forbidden("ValidatingAdmissionPolicy 'replicas.example.com' with binding 'all' denied request: exceeded quota: of replicas"), RefusedByPolicy},
		{"a webhook's 403", status(403, metav1.StatusReasonForbidden, `admission webhook "policy.example.com" denied the request: violates PodSecurity`), RefusedByPolicy},
		{"a webhook's 400", status(400, metav1.StatusReasonBadRequest, `admission webhook "policy.example.com" denied the request: no team label`), RefusedByPolicy},
		{"a webhook's 409", status(409, metav1.StatusReasonConflict, `admission webhook "policy.example.com" denied the request without explanation`), RefusedByPolicy},
		{"a missing right", forbidden(`User "jane" cannot patch resource "pods" in API group "" in the namespace "shop"`), RefusedByAPI},
		{"a right, and a user named to mislead", forbidden(`User "exceeded quota: x" cannot patch resource "pods"`), RefusedByAPI},
		{"words nobody here knows", forbidden("not today"), RefusedByAPI},
		{"a name holding the opening", apierrors.NewForbidden(pods, "a is forbidden: exceeded quota: b", errors.New("not today")), RefusedByAPI},
		{"a broken API server", apierrors.NewInternalError(errors.New("etcdserver: no leader")), RefusedByClusterError},
		{"an unavailable API server", apierrors.NewServiceUnavailable("apiserver is shutting down"), RefusedByClusterError},
		{"a webhook that does not answer", apierrors.NewInternalError(errors.New(`failed calling webhook "policy.example.com": connection refused`)), RefusedByClusterError},
		{"an overloaded API server", apierrors.NewTooManyRequestsError("please try again later"), RefusedByClusterError},
		{"not an answer", errors.New("exceeded quota: team"), RefusedByAPI},
	} {
		if got := ClusterKind(tc.err); got != tc.want {
			t.Errorf("%s is kind %v, want %v: %v", tc.name, got, tc.want, tc.err)
		}
	}
}

// An eviction's 429 is a disruption budget's, with its cause or without it,
// and its refusal says which budget. The 429 of an API server with too many
// requests in flight is about no pod.
func TestAnEvictionsRefusalIsTheBudgetsInItsOwnWords(t *testing.T) {
	const said = "Cannot evict pod as it would violate the pod's disruption budget."
	const needs = "The disruption budget web needs 2 healthy pods and has 2 currently"
	budget := apierrors.NewTooManyRequests(said, 0)
	budget.ErrStatus.Details.Causes = []metav1.StatusCause{{Type: policyv1.DisruptionBudgetCause, Message: needs}}
	for _, tc := range []struct {
		name string
		err  error
		kind RefusalKind
		says string
	}{
		{"with its cause", budget, RefusedByBudget, said + " " + needs},
		{"without it", apierrors.NewTooManyRequests(said, 0), RefusedByBudget, said},
		{"two budgets", apierrors.NewInternalError(errors.New("This pod has more than one PodDisruptionBudget, which the eviction subresource does not support.")),
			RefusedByBudget, "Internal error occurred: This pod has more than one PodDisruptionBudget, which the eviction subresource does not support."},
		{"overloaded", apierrors.NewTooManyRequestsError("please try again later"), RefusedByClusterError, "Too many requests: please try again later"},
		{"overloaded, by a proxy", apierrors.NewGenericServerResponse(http.StatusTooManyRequests, "post", schema.GroupResource{Resource: "pods"}, "web-0", "slow down", 1, true),
			RefusedByClusterError, "the server has received too many requests and has asked us to try again later (post pods web-0)"},
	} {
		refusal, ok := AsRefusal(EvictionRefusal(tc.err))
		if !ok || refusal.Kind != tc.kind || refusal.Reason != tc.says {
			t.Errorf("%s: %+v, want kind %v saying %q", tc.name, refusal, tc.kind, tc.says)
		}
	}
	// The cause is read off the wire's own JSON, not only off a Go value.
	raw, err := json.Marshal(budget.ErrStatus)
	if err != nil {
		t.Fatal(err)
	}
	var read metav1.Status
	if err := json.Unmarshal(raw, &read); err != nil {
		t.Fatal(err)
	}
	if kind := ClusterKind(&apierrors.StatusError{ErrStatus: read}); kind != RefusedByBudget {
		t.Errorf("a budget's answer read off the wire is kind %v", kind)
	}
}
