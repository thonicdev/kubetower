package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/rest"

	"github.com/thonicdev/kubetower/internal/access/accesstest"
	"github.com/thonicdev/kubetower/internal/actions"
	"github.com/thonicdev/kubetower/internal/api"
	"github.com/thonicdev/kubetower/internal/edit"
)

// refusingCluster is an API server that reads every object and answers every
// write with one Status, behind the console's own routes.
func refusingCluster(t *testing.T, refusal metav1.Status) http.Handler {
	t.Helper()
	cluster := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method != http.MethodGet {
			w.WriteHeader(int(refusal.Code))
			_ = json.NewEncoder(w).Encode(refusal)
			return
		}
		parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
		name := parts[len(parts)-1]
		var object *unstructured.Unstructured
		switch {
		case strings.Contains(r.URL.Path, "/pods/"):
			object = fakePod("shop", name)
		case strings.Contains(r.URL.Path, "/deployments/") && name != "web":
			object = fakeDeployment("shop", name)
		default:
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(metav1.Status{TypeMeta: metav1.TypeMeta{Kind: "Status", APIVersion: "v1"},
				Status: metav1.StatusFailure, Reason: metav1.StatusReasonNotFound, Code: http.StatusNotFound, Message: "not found"})
			return
		}
		_ = json.NewEncoder(w).Encode(object)
	}))
	t.Cleanup(cluster.Close)
	dyn, err := dynamic.NewForConfig(&rest.Config{Host: cluster.URL})
	if err != nil {
		t.Fatal(err)
	}
	writer := edit.New(edit.Options{Resolve: fakeActsResolver{dyn: dyn}, Logf: func(string, ...any) {}, Access: accesstest.Allow()})
	s := &Server{writer: writer, act: actions.New(actions.Options{Writer: writer})}
	return api.New(api.Deps{Acts: apiActs{s}})
}

// A write the cluster refuses says who refused it - a quota, a policy, Pod
// Security, a disruption budget, a missing right, or a cluster that failed -
// in the code, with the cluster's own sentence: on a preview, on an act, on an
// eviction and on a row of a set. Read off real answers, over HTTP.
func TestARefusedWriteSaysWhoRefusedIt(t *testing.T) {
	const pod = `pods "api-1" is forbidden: `
	for _, tc := range []struct {
		name   string
		code   int32
		reason metav1.StatusReason
		says   string
		status int
		want   api.ProblemCode
		row    api.ReasonCode
		// evicting: only an eviction is answered this way.
		evicting bool
	}{
		{"quota", 403, metav1.StatusReasonForbidden, pod + "exceeded quota: team, requested: pods=1, used: pods=10, limited: pods=10",
			403, api.ProblemQuotaExceeded, api.CodeQuotaExceeded, false},
		{"webhook", 400, metav1.StatusReasonBadRequest, `admission webhook "policy.example.com" denied the request: the label team is missing`,
			403, api.ProblemAdmissionDenied, api.CodeAdmissionDenied, false},
		{"policy", 403, metav1.StatusReasonForbidden, pod + "ValidatingAdmissionPolicy 'labels.example.com' with binding 'all' denied request: no team",
			403, api.ProblemAdmissionDenied, api.CodeAdmissionDenied, false},
		{"Pod Security", 403, metav1.StatusReasonForbidden, pod + `violates PodSecurity "restricted:latest": runAsNonRoot != true`,
			403, api.ProblemPodSecurity, api.CodePodSecurity, false},
		{"disruption budget", 429, metav1.StatusReasonTooManyRequests, "Cannot evict pod as it would violate the pod's disruption budget.",
			403, api.ProblemDisruptionBudget, api.CodeDisruptionBudget, true},
		{"missing right", 403, metav1.StatusReasonForbidden, pod + `User "jane" cannot delete resource "pods" in API group "" in the namespace "shop"`,
			403, api.ProblemRBACDenied, api.CodeVerbDenied, false},
		{"cluster error", 500, metav1.StatusReasonInternalError, "Internal error occurred: etcdserver: no leader",
			502, api.ProblemClusterError, api.CodeClusterError, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			console := refusingCluster(t, metav1.Status{TypeMeta: metav1.TypeMeta{Kind: "Status", APIVersion: "v1"},
				Status: metav1.StatusFailure, Code: tc.code, Reason: tc.reason, Message: tc.says})
			post := func(path string, body any) *httptest.ResponseRecorder {
				t.Helper()
				raw, err := json.Marshal(body)
				if err != nil {
					t.Fatal(err)
				}
				request := httptest.NewRequest(http.MethodPost, "/api/c/prod/"+path, strings.NewReader(string(raw)))
				request.Header.Set("Content-Type", "application/json")
				request.Header.Set("X-KubeTower-Request", "1")
				rec := httptest.NewRecorder()
				console.ServeHTTP(rec, request)
				return rec
			}
			refused := func(what string, rec *httptest.ResponseRecorder) {
				t.Helper()
				var problem api.Problem
				if err := json.Unmarshal(rec.Body.Bytes(), &problem); err != nil {
					t.Fatalf("%s: %v in %s", what, err, rec.Body)
				}
				if rec.Code != tc.status || problem.Code != tc.want || !strings.Contains(problem.Detail, tc.says) {
					t.Errorf("%s answered %d %s %q, want %d %s saying %q", what, rec.Code, problem.Code, problem.Detail, tc.status, tc.want, tc.says)
				}
			}
			// planned is the token of a preview the cluster did not refuse.
			planned := func(path string, body any) string {
				t.Helper()
				rec := post(path, body)
				var plan api.ConfirmationPlan
				if err := json.Unmarshal(rec.Body.Bytes(), &plan); err != nil || plan.Token == "" {
					t.Fatalf("%s answered %d %s", path, rec.Code, rec.Body)
				}
				return plan.Token
			}
			target := func(name string) map[string]string {
				return map[string]string{"kind": "pods", "namespace": "shop", "name": name}
			}

			evict := planned("actions/preview", map[string]any{"verb": "evict", "target": target("api-1")})
			refused("an eviction", post("actions", map[string]any{"token": evict}))
			if tc.evicting {
				return
			}
			refused("a preview", post("create/preview", map[string]any{"document": createdDeployment}))
			del := planned("actions/preview", map[string]any{"verb": "delete", "target": target("api-1")})
			refused("a delete", post("actions", map[string]any{"token": del}))

			set := planned("bulk/preview", map[string]any{"verb": "delete", "kind": "pods", "targets": []any{target("api-1"), target("api-2")}})
			rec := post("bulk", map[string]any{"token": set, "confirmed": "2"})
			var outcome api.ActOutcome
			if err := json.Unmarshal(rec.Body.Bytes(), &outcome); err != nil || outcome.Failed != 2 || len(outcome.Results) != 2 {
				t.Fatalf("a set answered %d %s", rec.Code, rec.Body)
			}
			for _, row := range outcome.Results {
				if row.Reason == nil || row.Reason.Code != tc.row || !strings.Contains(row.Message, tc.says) {
					t.Errorf("row %s carries %+v %q, want %s saying %q", row.Target.Name, row.Reason, row.Message, tc.row, tc.says)
				}
			}
		})
	}
}
