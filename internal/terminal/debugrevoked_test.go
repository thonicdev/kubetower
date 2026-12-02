package terminal

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/remotecommand"

	"github.com/thonicdev/kubetower/internal/access"
	"github.com/thonicdev/kubetower/internal/access/accesstest"
	"github.com/thonicdev/kubetower/internal/audit"
)

// A person who loses `pods/exec` mid-session has their debug session ended by
// the re-check, and their own stop of its container refused. The runtime keeps
// the dropped exec's shell, so the console ends it as itself: the container
// does not outlive the session, and the record says the console stopped it on
// the person's behalf, after the person's stop was refused.
func TestADebugContainerEndsWhenItsPersonLosesExec(t *testing.T) {
	clock := &testClock{now: time.Unix(1_800_000_000, 0)}
	var revoked atomic.Bool
	reviews := &accesstest.Reviews{Answer: func(q accesstest.Question) (bool, error) {
		// The RoleBinding that goes is the person's; the console's own rights stay.
		return q.Self || !revoked.Load(), nil
	}}
	sink := &streamSink{}
	gate := access.New(access.Options{Reviews: reviews.For, InCluster: true, Now: clock.Now, Audit: audit.New(sink)})

	rt := newLocalRuntime(t)
	rig := newDebugRig(t, &debugAPI{onAdd: rt.add, stateOf: rt.state}, gate, false)
	rig.term.debugDir = t.TempDir()
	rig.term.debugGrace = 30
	rig.term.recheckEvery = 10 * time.Millisecond
	rig.term.openExec = func(_ *rest.Config, target *url.URL) (remotecommand.Executor, error) {
		return rt.executor(target), nil
	}
	openShell(t, rig)
	if rt.running() != 1 {
		t.Fatalf("%d containers running during the session, want 1", rt.running())
	}

	revoked.Store(true)
	clock.advance(access.TTL)
	rt.allEnded(t, stopWindow)

	if !rig.log.has("refused to the person, made as the console") || !rig.log.has("debug container", "stopped") {
		t.Errorf("the stop as the console was not logged: %v", rig.log.lines)
	}
	var personRefused, consoleApplied bool
	for _, r := range sink.records(t) {
		if r.Subresource != "exec" || r.Outcome == "" {
			continue
		}
		switch {
		case r.Who == erin.Name && r.Outcome == audit.Refused:
			personRefused = true
		case r.Via == audit.Console && r.OnBehalfOf == erin.Name && r.Outcome == audit.Applied:
			consoleApplied = true
		}
	}
	if !personRefused || !consoleApplied {
		var lines []string
		for _, r := range sink.records(t) {
			lines = append(lines, r.Who+"|"+r.Via+"|"+r.OnBehalfOf+"|"+r.Subresource+"|"+string(r.Outcome))
		}
		t.Errorf("want the person's stop refused and the console's applied on their behalf; records:\n%s", strings.Join(lines, "\n"))
	}
}

// failingStop is an exec that fails once sent: the person's stop reached the
// API server and did not work, which is not a refusal.
type failingStop struct{ remotecommand.Executor }

func (failingStop) StreamWithContext(context.Context, remotecommand.StreamOptions) error {
	return errors.New("container not found")
}

// Only a refusal is made again as the console. A stop that was allowed and
// failed - a timeout, an exec that did not work - is the person's failure,
// recorded as such, and the console does not try it with its own rights.
func TestAStopThatFailsIsNotMadeAgainAsTheConsole(t *testing.T) {
	sink := &streamSink{}
	gate := access.New(access.Options{Reviews: (&accesstest.Reviews{}).For, InCluster: true, Audit: audit.New(sink)})
	rt := newLocalRuntime(t)
	rig := newDebugRig(t, &debugAPI{onAdd: rt.add, stateOf: rt.state}, gate, false)
	rig.term.debugDir = t.TempDir()
	rig.term.debugGrace = 30
	rig.term.openExec = func(_ *rest.Config, target *url.URL) (remotecommand.Executor, error) {
		ex := rt.executor(target)
		if strings.Contains(strings.Join(target.Query()["command"], " "), "kill -KILL") {
			return failingStop{ex}, nil
		}
		return ex, nil
	}
	closeIt := openShell(t, rig)
	closeIt("drop")
	waitFor(t, func() bool { return rig.log.has("CANNOT STOP") }, "the failed stop was not logged")

	if rig.log.has("made as the console") {
		t.Errorf("a failed stop was made again as the console: %v", rig.log.lines)
	}
	for _, r := range sink.records(t) {
		if r.Via == audit.Console {
			t.Errorf("a record of the console acting: %+v", r)
		}
	}
}

// A debug session is counted for Close from the moment it is served, not
// only while its stop runs: a stop that has not begun when Close's first wait
// runs out is still waited for.
func TestADebugSessionIsCountedWhileItIsOpen(t *testing.T) {
	rig, rt := newLifeRig(t)
	closeIt := openShell(t, rig)
	inFlight := func() int {
		rig.term.debugging.mu.Lock()
		defer rig.term.debugging.mu.Unlock()
		return rig.term.debugging.n
	}
	if n := inFlight(); n != 1 {
		t.Fatalf("%d debug sessions counted while one is open, want 1", n)
	}
	closeIt("drop")
	rt.allEnded(t, stopWindow)
	waitFor(t, func() bool { return inFlight() == 0 }, "the closed debug session is still counted")
}
