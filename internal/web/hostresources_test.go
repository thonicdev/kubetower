package web

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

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
	for kind := range resourceKinds {
		if kind == "Job" || kind == "Pod" {
			t.Errorf("%s has no template that can be changed in place", kind)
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
		edit.RefusedNoChange:     extension.ErrRefused,
		edit.RefusedUnanswered:   extension.ErrUnanswered,
	} {
		err := resourceRefusal(edit.Refuse(kind, "the reason"))
		if !errors.Is(err, want) || err.Error() != "the reason" {
			t.Errorf("%v: got %v, want %v", kind, err, want)
		}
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
