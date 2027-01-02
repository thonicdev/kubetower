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

	"github.com/thonicdev/kubetower/internal/access"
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
		{"a scope with no quota", forbidden("insufficient quota to consume: requests.nvidia.com/gpu"), RefusedByQuota},
		// The API server answers this one as a bare 500.
		{"a scope no quota covers", status(500, "", "insufficient quota to match these scopes: [{PriorityClass In [high]}]"), RefusedByQuota},
		{"a negative usage", forbidden("quota usage is negative for resource(s): cpu"), RefusedByQuota},
		{"a quota not counted yet", forbidden("status unknown for quota: team, resources: pods"), RefusedByQuota},
		{"Pod Security", forbidden(`violates PodSecurity "restricted:latest": allowPrivilegeEscalation != false`), RefusedByPodSecurity},
		{"a LimitRange", forbidden("minimum memory usage per Container is 64Mi, but request is 16Mi"), RefusedByPolicy},
		{"two of a LimitRange", forbidden("[maximum cpu usage per Container is 1, but limit is 2, maximum memory usage per Container is 1Gi, but limit is 2Gi]"), RefusedByPolicy},
		{"a ValidatingAdmissionPolicy", forbidden("ValidatingAdmissionPolicy 'replicas.example.com' with binding 'all' denied request: exceeded quota: of replicas"), RefusedByPolicy},
		{"a ValidatingAdmissionPolicy's 422", status(422, metav1.StatusReasonInvalid, `deployments.apps "web" is forbidden: ValidatingAdmissionPolicy 'a' with binding 'b' denied request: no team`), RefusedByPolicy},
		{"a policy with no binding", forbidden("ValidatingAdmissionPolicy 'a' denied request: failed to configure policy: no such kind"), RefusedByPolicy},
		{"a mutating policy", status(403, metav1.StatusReasonForbidden, "policy 'a' with binding 'b' denied request: no team"), RefusedByPolicy},
		{"a webhook quoted in words nobody knows", forbidden(`not today: admission webhook "a" denied the request`), RefusedByAPI},
		{"a webhook quoted at the start of a longer answer", status(403, metav1.StatusReasonForbidden, `the proxy says: admission webhook "a" denied the request`), RefusedByAPI},
		{"a webhook's 403", status(403, metav1.StatusReasonForbidden, `admission webhook "policy.example.com" denied the request: violates PodSecurity`), RefusedByPolicy},
		{"a webhook's 400", status(400, metav1.StatusReasonBadRequest, `admission webhook "policy.example.com" denied the request: no team label`), RefusedByPolicy},
		{"a webhook's 409", status(409, metav1.StatusReasonConflict, `admission webhook "policy.example.com" denied the request without explanation`), RefusedByPolicy},
		{"a missing right", forbidden(`User "jane" cannot patch resource "pods" in API group "" in the namespace "shop"`), RefusedByRight},
		{"a missing right, on a path", status(403, metav1.StatusReasonForbidden, `forbidden: User "jane" cannot get path "/metrics"`), RefusedByRight},
		{"a role that gives more than one holds", apierrors.NewForbidden(schema.GroupResource{Group: "rbac.authorization.k8s.io", Resource: "roles"}, "admin",
			errors.New(`user "jane" (groups=["system:authenticated"]) is attempting to grant RBAC permissions not currently held:`+"\n"+`{APIGroups:[""], Resources:["pods"], Verbs:["get"]}`)), RefusedByRight},
		{"the console's own review saying no", &access.Refused{Answer: access.Answer{Decision: access.Denied}}, RefusedByRight},
		{"a namespace being deleted", forbidden("unable to create new content in namespace shop because it is being terminated"), RefusedByAPI},
		{"a volume claim that cannot grow", forbidden("only dynamically provisioned pvc can be resized and the storageclass that provisions the pvc must support resize"), RefusedByAPI},
		{"no such PriorityClass", forbidden("no PriorityClass with name high was found"), RefusedByAPI},
		{"external IPs", forbidden("Use of external IPs is denied by admission control"), RefusedByAPI},
		{"an object already gone", apierrors.NewNotFound(pods, "web-0"), RefusedByAPI},
		{"an object changed meanwhile", apierrors.NewConflict(pods, "web-0", errors.New("the object has been modified; please apply your changes to the latest version and try again")), RefusedByAPI},
		{"a right, and a user named to mislead", forbidden(`User "exceeded quota: x" cannot patch resource "pods"`), RefusedByRight},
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
	const kept = " The pod was not removed; Delete ignores the budget."
	budget := apierrors.NewTooManyRequests(said, 0)
	budget.ErrStatus.Details.Causes = []metav1.StatusCause{{Type: policyv1.DisruptionBudgetCause, Message: needs}}
	for _, tc := range []struct {
		name string
		err  error
		kind RefusalKind
		says string
	}{
		{"with its cause", budget, RefusedByBudget, said + " " + needs + kept},
		{"without it", apierrors.NewTooManyRequests(said, 0), RefusedByBudget, said + kept},
		{"two budgets", apierrors.NewInternalError(errors.New("This pod has more than one PodDisruptionBudget, which the eviction subresource does not support.")),
			RefusedByBudget, "Internal error occurred: This pod has more than one PodDisruptionBudget, which the eviction subresource does not support." + kept},
		{"a pod already gone", apierrors.NewNotFound(schema.GroupResource{Resource: "pods"}, "web-0"), RefusedByAPI, `the cluster refused the change: pods "web-0" not found`},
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

// A webhook answers with the status it likes, a 409 included: its refusal is
// read before the conflict of a save that lost a race.
func TestAWebhooksConflictIsNotALostRace(t *testing.T) {
	const said = `admission webhook "policy.example.com" denied the request: one release at a time`
	refusal, ok := AsRefusal(APIRefusal(status(409, metav1.StatusReasonConflict, said)))
	if !ok || refusal.Kind != RefusedByPolicy || refusal.Reason != said {
		t.Errorf("a webhook's 409 is %+v, want the policy's in its own words", refusal)
	}
	pods := schema.GroupResource{Resource: "pods"}
	if refusal, ok := AsRefusal(APIRefusal(apierrors.NewConflict(pods, "web-0", errors.New("modified")))); !ok || refusal.Kind != RefusedConflict {
		t.Errorf("a lost race is %+v, want a conflict", refusal)
	}
}
