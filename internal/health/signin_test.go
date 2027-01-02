package health

import (
	"errors"
	"testing"
	"time"

	"github.com/thonicdev/kubetower/internal/cluster"
)

// A program that gave no credentials is a sign-in, with why and no more:
// not the SSO session, whatever the program did wrong.
func TestAProgramThatGaveNothingIsASignIn(t *testing.T) {
	for _, why := range []string{"the profile's credential_process failed",
		"the AWS credentials have expired and could not be renewed"} {
		err := errors.New(`Get "https://x/version?timeout=10s": signing a token for "demo": an AWS sign-in is needed: ` + why)
		if state, detail, _ := classify(err); state != StateSignIn || detail != why {
			t.Errorf("classified as %s, %q; want %s, %q", state, detail, StateSignIn, why)
		}
		if got := Credential(err); got != StateSignIn {
			t.Errorf("a read: %q, want %q", got, StateSignIn)
		}
	}
}

// AWS that did not answer about a role is no missing grant: it has a
// state of its own, for the probe and for a read. A lapsed session keeps its own
// words.
func TestAWSThatDidNotAnswerIsNotAMissingGrant(t *testing.T) {
	const sending = "operation error STS: AssumeRole, https response error StatusCode: 0, RequestID: , request send failed, EOF"
	for message, want := range map[string]string{
		"AWS did not answer: " + sending:                                                           StateAWS,
		"AWS did not answer: refresh cached SSO token failed, EOF":                                 StateSSO,
		"operation error STS: AssumeRole, StatusCode: 403, api error AccessDenied: not authorized": StateIAM,
	} {
		if state, detail, _ := classify(errors.New(`signing a token for "demo": ` + message)); state != want {
			t.Errorf("%s: %s, %q; want %s", message, state, detail, want)
		}
		if got := Credential(errors.New(`signing a token for "demo": ` + message)); want != StateIAM && got != want {
			t.Errorf("a read, %s: %q, want %q", message, got, want)
		}
	}
}

// A program still running at the probe's deadline may be asking a person: the
// network is not blamed.
func TestARunningProgramIsNotASlowCluster(t *testing.T) {
	h := &Health{timeout: time.Second}
	running := true
	client := &cluster.Client{EKS: &cluster.EKSSigning{Profile: "ops", SigningIn: func() bool { return running }}}
	if got := h.timedOut(client); got.state != StateSignIn || !got.signingIn || got.detail != "AWS profile ops: credential_process is running" {
		t.Errorf("while it runs: %s, %q", got.state, got.detail)
	}
	running = false
	if got := h.timedOut(client); got.state != StateTimeout {
		t.Errorf("once it has ended: %s, want %s", got.state, StateTimeout)
	}
}

// A cluster that waits for a sign-in is looked at again at the short pace,
// however often it was: another cluster's Connect may have signed it in.
func TestAClusterToSignInIsNotBackedOff(t *testing.T) {
	now := time.Now()
	h := &Health{failedTTL: 5 * time.Second, now: func() time.Time { return now }, fails: map[string]int{"prod": 9}}
	since := now.Add(-6 * time.Second)
	if !h.backgroundDue("prod", Cluster{State: StateSignIn, CheckedAt: since}) {
		t.Error("a sign-in waits out the backoff")
	}
	if h.backgroundDue("prod", Cluster{State: StateTimeout, CheckedAt: since}) {
		t.Error("another failure does not")
	}
}
