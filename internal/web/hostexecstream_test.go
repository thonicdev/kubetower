package web

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/thonicdev/kubetower/extension"
	"github.com/thonicdev/kubetower/internal/access"
	"github.com/thonicdev/kubetower/internal/access/accesstest"
	"github.com/thonicdev/kubetower/internal/audit"
)

// ExecStream is Exec's door with the output streamed: the same review, the
// same record naming the argv, the same count, and a bound of its own.

func streamer(t *testing.T, s *Server) extension.ExecStreamer {
	t.Helper()
	st, ok := s.hostFor(execExt).(extension.ExecStreamer)
	if !ok {
		t.Fatal("the Host handed to an extension does not stream")
	}
	return st
}

func catQuery() extension.ExecQuery {
	return extension.ExecQuery{Namespace: "shop", Pod: "api-1", Container: "app",
		Command: []string{"cat", "/tmp/kubetower-heap.hprof"}}
}

func TestAStreamThePersonMayNotMakeIsRefusedUnsentAndRecordedWithItsCommand(t *testing.T) {
	sink := &revealSink{}
	s, fake := hostExecServer(t, func(accesstest.Question) (bool, error) { return false, nil }, sink)
	var out bytes.Buffer
	_, err := streamer(t, s).ExecStream(asGrace(), "prod", catQuery(), &out, 1<<20)
	if !errors.Is(err, extension.ErrDenied) {
		t.Fatalf("a denied stream answered %v, want ErrDenied", err)
	}
	if askedToExec(fake) || out.Len() != 0 {
		t.Errorf("a denied stream reached the cluster (%v) or wrote %d bytes", fake.asked(), out.Len())
	}
	got := sink.records(t)
	if len(got) != 2 || got[1].Outcome != audit.Refused {
		t.Fatalf("a denied stream wrote %+v, want a refused attempt and outcome", got)
	}
	for _, r := range got {
		if r.Act != audit.Exec || r.Subresource != "exec" || r.Name != "api-1" || r.Extension != execExt ||
			r.Command != `"cat" "/tmp/kubetower-heap.hprof"` || r.Decision != string(access.Denied) {
			t.Errorf("the %s record reads %+v", r.Phase, r)
		}
	}
}

// A stream allowed by the review reaches the cluster's exec, recorded.
func TestAStreamThePersonMayMakeReachesTheClustersExec(t *testing.T) {
	sink := &revealSink{}
	s, fake := hostExecServer(t, func(accesstest.Question) (bool, error) { return true, nil }, sink)
	_, _ = streamer(t, s).ExecStream(asGrace(), "prod", catQuery(), &bytes.Buffer{}, 1<<20)
	if !askedToExec(fake) {
		t.Errorf("an allowed stream never reached the cluster: %v", fake.asked())
	}
	if got := sink.records(t); len(got) == 0 || got[0].Phase != audit.Attempt || got[0].Command != `"cat" "/tmp/kubetower-heap.hprof"` {
		t.Errorf("an allowed stream wrote %+v", got)
	}
}

// A command that its caller's budget ends has timed out, streamed or not.
func TestACommandItsCallersBudgetEndsHasTimedOut(t *testing.T) {
	const budget = 200 * time.Millisecond
	for name, run := range map[string]func(*Server, *http.Request) error{
		"Exec": func(s *Server, r *http.Request) error {
			_, err := s.hostFor(execExt).Exec(r, "prod", catQuery())
			return err
		},
		"ExecStream": func(s *Server, r *http.Request) error {
			_, err := streamer(t, s).ExecStream(r, "prod", catQuery(), &bytes.Buffer{}, 1<<20)
			return err
		},
	} {
		// A server each: a review answered is remembered, and this one's answer
		// is what outlasts the budget.
		s, _ := hostExecServer(t, func(accesstest.Question) (bool, error) {
			time.Sleep(2 * budget)
			return true, nil
		}, &revealSink{})
		ctx, cancel := context.WithTimeout(grace(), budget)
		err := run(s, asGrace().WithContext(ctx))
		cancel()
		if !errors.Is(err, extension.ErrExecTimedOut) {
			t.Fatalf("%s answered %v, want ErrExecTimedOut", name, err)
		}
		// The command's own deadline did not end it, and is not named.
		if want := extension.ErrExecTimedOut.Error() + " (in container app of pod shop/api-1)"; err.Error() != want {
			t.Errorf("%s answered %q, want %q", name, err, want)
		}
	}
}

// A command its own deadline ends names it, under a caller's longer budget or
// none; and what a stream wrote before then is still counted.
func TestACommandItsOwnDeadlineEndsNamesItAndCountsWhatItWrote(t *testing.T) {
	const part = "the first bytes"
	const says = " (300ms, in container app of pod shop/api-1)"
	hangs := func(w http.ResponseWriter, r *http.Request) {
		upgrader := websocket.Upgrader{Subprotocols: []string{"v5.channel.k8s.io"}}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		// Channel 1 is the standard output; the command then never ends.
		if conn.WriteMessage(websocket.BinaryMessage, append([]byte{1}, part...)) != nil {
			return
		}
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	}
	q := catQuery()
	q.Timeout = 300 * time.Millisecond
	for name, budget := range map[string]time.Duration{"no budget": 0, "a longer budget": time.Minute} {
		s, fake := hostExecServer(t, func(accesstest.Question) (bool, error) { return true, nil }, &revealSink{})
		fake.answerExec(hangs)
		r := asGrace()
		if budget > 0 {
			ctx, cancel := context.WithTimeout(r.Context(), budget)
			defer cancel()
			r = r.WithContext(ctx)
		}
		if _, err := s.hostFor(execExt).Exec(r, "prod", q); !errors.Is(err, extension.ErrExecTimedOut) || !strings.HasSuffix(err.Error(), says) {
			t.Errorf("%s: Exec answered %v", name, err)
		}
		var out bytes.Buffer
		got, err := streamer(t, s).ExecStream(r, "prod", q, &out, 1<<20)
		if !errors.Is(err, extension.ErrExecTimedOut) || !strings.HasSuffix(err.Error(), says) {
			t.Errorf("%s: ExecStream answered %v", name, err)
		}
		if out.String() != part || got.Written != int64(len(part)) {
			t.Errorf("%s: wrote %q and counted %d bytes, want %d", name, out.String(), got.Written, len(part))
		}
	}
}

// What cannot be bounded is refused before anything is counted or asked.
func TestAStreamOutsideItsBoundsIsRefusedUnasked(t *testing.T) {
	for name, tc := range map[string]struct {
		q     extension.ExecQuery
		limit int64
		nilW  bool
	}{
		"no limit":   {catQuery(), 0, false},
		"past a GiB": {catQuery(), extension.MaxExecStreamBytes + 1, false},
		"a deadline too long": {func() extension.ExecQuery {
			q := catQuery()
			q.Timeout = extension.MaxExecStreamTimeout + time.Second
			return q
		}(), 1 << 20, false},
		"nowhere to write": {catQuery(), 1 << 20, true},
		"no container":     {func() extension.ExecQuery { q := catQuery(); q.Container = ""; return q }(), 1 << 20, false},
	} {
		t.Run(name, func(t *testing.T) {
			asked := false
			s, fake := hostExecServer(t, func(accesstest.Question) (bool, error) { asked = true; return true, nil }, &revealSink{})
			var w *bytes.Buffer
			if !tc.nilW {
				w = &bytes.Buffer{}
			}
			var err error
			if w == nil {
				_, err = streamer(t, s).ExecStream(asGrace(), "prod", tc.q, nil, tc.limit)
			} else {
				_, err = streamer(t, s).ExecStream(asGrace(), "prod", tc.q, w, tc.limit)
			}
			if err == nil || asked || askedToExec(fake) {
				t.Errorf("answered %v, reviewed %v, sent %v", err, asked, askedToExec(fake))
			}
		})
	}
}

// A deadline Exec would refuse is a stream's to ask for, up to its own.
func TestAStreamMayAskForALongerDeadlineThanExec(t *testing.T) {
	q := catQuery()
	q.Timeout = extension.MaxExecTimeout + time.Minute
	if _, err := execQueryProblems(q, extension.MaxExecTimeout); err == nil || !strings.Contains(err.Error(), "at most") {
		t.Errorf("Exec accepted %s: %v", q.Timeout, err)
	}
	if got, err := execQueryProblems(q, extension.MaxExecStreamTimeout); err != nil || got != q.Timeout {
		t.Errorf("a stream refused %s: %v", q.Timeout, err)
	}
}
