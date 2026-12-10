package terminal

import (
	"testing"
	"time"
)

// closingTerminal is a Terminal whose first wait at Close is short, holding
// one session that never ends (a stuck terminal) and one debug session.
func closingTerminal(t *testing.T) *Terminal {
	t.Helper()
	term := &Terminal{sessions: newSessionLimit(4), logf: t.Logf, closeWaitFor: 50 * time.Millisecond}
	term.live.Add(1) // the stuck terminal: never given back
	t.Cleanup(term.live.Done)
	return term
}

// closeTook runs Close and answers how long it took.
func closeTook(term *Terminal) time.Duration {
	start := time.Now()
	term.Close()
	return time.Since(start)
}

// A stuck terminal beside a debug session whose stop ends quickly does not hold
// shutdown for the stop's whole deadline: Close returns once the stop is done.
func TestCloseReturnsWhenTheDebugStopEndsBesideAStuckTerminal(t *testing.T) {
	term := closingTerminal(t)
	term.debugging.begin()
	time.AfterFunc(200*time.Millisecond, term.debugging.end)

	took := closeTook(term)
	if took < 200*time.Millisecond {
		t.Errorf("Close returned after %s, before the debug stop ended", took)
	}
	if took > 5*time.Second {
		t.Errorf("Close took %s: the stuck terminal held it past the stop", took)
	}
}

// A debug session whose stop has not begun when the first wait runs out is
// still waited for: its container would otherwise be left running.
func TestCloseWaitsForADebugStopThatStartsLate(t *testing.T) {
	term := closingTerminal(t)
	term.debugging.begin() // the session is closing; its stop starts later
	ended := make(chan time.Time, 1)
	time.AfterFunc(400*time.Millisecond, func() {
		ended <- time.Now()
		term.debugging.end()
	})

	start := time.Now()
	term.Close()
	returned := time.Now()
	at := <-ended
	if returned.Before(at) {
		t.Errorf("Close returned %s in, before the late stop ended at %s", returned.Sub(start), at.Sub(start))
	}
}

// With no debug session at all, the stuck terminal costs closeWait and no more.
func TestCloseWithNoDebugSessionWaitsOnlyItsFirstWait(t *testing.T) {
	term := closingTerminal(t)
	if took := closeTook(term); took > 2*time.Second {
		t.Errorf("Close took %s with no debug session to wait for", took)
	}
}
