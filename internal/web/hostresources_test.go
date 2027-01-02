package web

import (
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	k8stesting "k8s.io/client-go/testing"

	"github.com/thonicdev/kubetower/extension"
	"github.com/thonicdev/kubetower/internal/edit"
)

// The door is a mounted extension's, for the kinds it names.
func TestSetResourcesIsAnsweredOnlyToAMountedExtensionAndForItsKinds(t *testing.T) {
	r := httptest.NewRequest(http.MethodPost, "/", nil)
	change := extension.ResourceChange{Kind: "Deployment", Namespace: "shop", Name: "api"}
	if _, err := (host{}).SetResources(r, "a-cluster", change); err == nil {
		t.Error("a host with no extension answered")
	}
	want := map[string]string{"Deployment": "deployments", "StatefulSet": "statefulsets", "DaemonSet": "daemonsets",
		"ReplicaSet": "replicasets", "CronJob": "cronjobs"}
	if !maps.Equal(resourceKinds, want) {
		t.Errorf("the door takes %v", resourceKinds)
	}
	h := newActsHarness(t)
	// Everything is there but the extension.
	if _, err := (host{s: h.acts.s}).SetResources(r, "a-cluster", change); err == nil || !strings.Contains(err.Error(), "mounted extension") {
		t.Errorf("a host with no extension answered: %v", err)
	}
	for _, kind := range []string{"Secret", "Pod", "Job", "deployments", ""} {
		change.Kind = kind
		if _, err := (host{s: h.acts.s, ext: "kubeadjust"}).SetResources(r, "a-cluster", change); err == nil || len(h.dyn.Actions()) != 0 {
			t.Errorf("%q was taken: %v", kind, h.dyn.Actions())
		}
	}
}

// Every refusal an extension has to tell apart is one it can, in the console's
// own sentence and nothing added to it.
func TestAResourceRefusalIsClassifiableAndKeepsItsSentence(t *testing.T) {
	for kind, want := range map[edit.RefusalKind]error{
		edit.RefusedReadOnly:     extension.ErrReadOnly,
		edit.RefusedByAccess:     extension.ErrDenied,
		edit.RefusedNotInProfile: extension.ErrDenied,
		edit.RefusedUnreviewable: extension.ErrUnreviewable,
		edit.RefusedConflict:     extension.ErrChanged,
		edit.RefusedByAPI:        extension.ErrRefused,
		edit.RefusedByQuota:      extension.ErrRefused,
		edit.RefusedByPolicy:     extension.ErrRefused,
		edit.RefusedNoChange:     extension.ErrNoChange,
		edit.RefusedInput:        extension.ErrUnmade,
		edit.RefusedImmutable:    extension.ErrUnmade,
		edit.RefusedUnanswered:   extension.ErrUnanswered,
	} {
		err := resourceRefusal(edit.Refuse(kind, "the reason"))
		if !errors.Is(err, want) || err.Error() != "the reason" {
			t.Errorf("%v: got %v, want %v", kind, err, want)
		}
	}
	bad := edit.APIRefusal(apierrors.NewBadRequest("the webhook says no"))
	if got := resourceRefusal(bad); !errors.Is(got, extension.ErrRefused) || !strings.Contains(got.Error(), "the webhook says no") {
		t.Errorf("the cluster's 400 became %v", got)
	}
	// A denial that is not a marking is not said to be one.
	if errors.Is(resourceRefusal(edit.Refuse(edit.RefusedByAccess, "no")), extension.ErrReadOnly) {
		t.Error("a refusal of the person's rights reads as a read-only cluster")
	}
	plain := errors.New("no route to host")
	if got := resourceRefusal(plain); got != plain {
		t.Errorf("a failure became %v", got)
	}
	if resourceRefusal(nil) != nil {
		t.Error("no error became one")
	}
}

// The door as an extension sees it, through to what the cluster is sent.
func TestSetResourcesReachesTheClusterAsItWasAsked(t *testing.T) {
	object := fakeDeployment("shop", "api", func(o map[string]any) {
		meta := o["metadata"].(map[string]any)
		meta["annotations"] = map[string]any{"meta.helm.sh/release-name": "shop-release"}
		meta["ownerReferences"] = []any{map[string]any{
			"apiVersion": "example.com/v1", "kind": "Shop", "name": "eu", "uid": "uid-eu", "controller": true}}
		o["spec"].(map[string]any)["template"] = map[string]any{"spec": map[string]any{"containers": []any{
			map[string]any{"name": "app", "resources": map[string]any{
				"requests": map[string]any{"memory": "2Gi"}, "limits": map[string]any{"memory": "4Gi"}}}}}}
	})
	h := newActsHarness(t, object)
	door := host{s: h.acts.s, ext: "kubeadjust"}
	r := httptest.NewRequest(http.MethodPost, "/", nil)
	change := extension.ResourceChange{Kind: "Deployment", Namespace: "shop", Name: "api", Container: "app",
		Resource: "memory", Request: "1Gi", Limit: "3Gi", Preview: true}
	sent := func() (dry, real []string) {
		for _, action := range h.dyn.Actions() {
			if patch, ok := action.(k8stesting.PatchActionImpl); ok {
				if len(patch.PatchOptions.DryRun) > 0 {
					dry = append(dry, string(patch.Patch))
				} else {
					real = append(real, string(patch.Patch))
				}
			}
		}
		return dry, real
	}

	seen, err := door.SetResources(r, "a-cluster", change)
	if err != nil {
		t.Fatal(err)
	}
	dry, real := sent()
	if len(dry) != 1 || len(real) != 0 {
		t.Fatalf("a preview sent %v and wrote %v", dry, real)
	}
	if !strings.Contains(dry[0], `"resources":{"limits":{"memory":"3Gi"},"requests":{"memory":"1Gi"}}`) {
		t.Errorf("the change sent is %s", dry[0])
	}
	want := extension.ResourceOutcome{Request: "2Gi", Limit: "4Gi", Restart: extension.RestartRolling, Pods: 3,
		ManagedBy: "Shop", ManagerName: "eu", Pin: extension.ResourcePin{UID: "uid-api", Value: "5"}}
	if seen != want {
		t.Errorf("the preview answers %+v, want %+v", seen, want)
	}

	// Without the preview's pin, or on another's, nothing is sent.
	change.Preview = false
	for _, pin := range []extension.ResourcePin{{}, {UID: "uid-api"}, {Value: "5"}, {UID: "uid-api", Value: "4"}, {UID: "uid-old", Value: "5"}} {
		change.Pin = pin
		if _, err := door.SetResources(r, "a-cluster", change); err == nil {
			t.Errorf("%+v was taken", pin)
		}
	}
	if _, real := sent(); len(real) != 0 {
		t.Fatalf("written without its pin: %v", real)
	}
}

// The write itself, on the pin of a preview. The fake cluster applies a dry
// run, so it is made on an object no preview was made on.
func TestSetResourcesWritesOnItsPin(t *testing.T) {
	h := newActsHarness(t, fakeDeployment("shop", "api", func(o map[string]any) {
		o["spec"].(map[string]any)["template"] = map[string]any{"spec": map[string]any{"containers": []any{map[string]any{"name": "app"}}}}
	}))
	_, err := (host{s: h.acts.s, ext: "kubeadjust"}).SetResources(httptest.NewRequest(http.MethodPost, "/", nil), "a-cluster",
		extension.ResourceChange{Kind: "Deployment", Namespace: "shop", Name: "api", Container: "app", Resource: "cpu", Request: "250m",
			Pin: extension.ResourcePin{UID: "uid-api", Value: "5"}})
	if err != nil {
		t.Fatal(err)
	}
	written := 0
	for _, action := range h.dyn.Actions() {
		if patch, ok := action.(k8stesting.PatchActionImpl); ok && len(patch.PatchOptions.DryRun) == 0 {
			written++
		}
	}
	if written != 1 {
		t.Errorf("%d writes", written)
	}
}
