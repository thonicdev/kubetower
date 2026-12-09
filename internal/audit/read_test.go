package audit_test

import (
	"bytes"
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"github.com/thonicdev/kubetower/internal/audit"
	"github.com/thonicdev/kubetower/internal/identity"
)

// Records written among a process log's other lines are read back, in the
// order written, and nothing else is taken for one.
func TestRecordsAreReadBackFromAmongOtherLines(t *testing.T) {
	var out bytes.Buffer
	log := audit.New(&out)
	out.WriteString("\n=== kubetower 0.6.1 ===\n[kubetower] logging to /home/x/.kubetower/kubetower.log\n")
	pending, err := log.Begin(deletion(alice()))
	if err != nil {
		t.Fatal(err)
	}
	out.WriteString(`write: cluster="prod" kind=pods namespace=shop name=api-1 decision=allowed outcome=applied who="alice@example.com" via=sso` + "\n")
	_ = pending.End(audit.Applied, "")
	read := audit.Record{Act: audit.MCP, Cluster: "prod", Verb: "list", Resource: "pods", Namespace: "shop",
		Tool: "list_resources", Decision: "allowed"}
	read.Attribute(identity.With(t.Context(), identity.Who{Name: "operator", Method: identity.Launch, MCP: true}))
	if err := log.Once(read); err != nil {
		t.Fatal(err)
	}
	// Lines that look like a record and are not one.
	out.WriteString(`{"time":"2026-12-09T10:00:00Z","id":"short","phase":"once","act":"mcp"}` + "\n")
	out.WriteString(`{"time":"yesterday","id":"0123456789abcdef0123456789abcdef","phase":"once","act":"mcp"}` + "\n")
	out.WriteString(`{"time":"2026-12-09T10:00:00Z","id":"0123456789abcdef0123456789abcdef","phase":"later","act":"mcp"}` + "\n")
	out.WriteString(`{"time":"2026-12-09T10:00:00Z","id":"0123456789abcdef0123456789abcdef","phase":"once","act":""}` + "\n")
	out.WriteString(`{"time":"2026-12-09T10:00:00Z","id":"0123456789abcdef0123456789abcdef","pha` + "\n")
	out.WriteString(` {"time":"2026-12-09T10:00:00Z","id":"0123456789abcdef0123456789abcdef","phase":"once","act":"mcp"}` + "\n")

	records, err := audit.Read(&out)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 3 {
		t.Fatalf("read %d records, want the 3 written: %+v", len(records), records)
	}
	for i, want := range []struct{ phase, act string }{
		{audit.Attempt, audit.Write}, {audit.Outcome, audit.Write}, {audit.Once, audit.MCP},
	} {
		if records[i].Phase != want.phase || records[i].Act != want.act {
			t.Errorf("record %d is %s %s, want %s %s", i, records[i].Phase, records[i].Act, want.phase, want.act)
		}
	}
	if got := records[2]; got.Tool != "list_resources" || got.Who != "operator" || !got.MCP || got.Cluster != "prod" {
		t.Errorf("the MCP record did not come back whole: %+v", got)
	}
}

// A line far longer than any record is passed over whole, and the record after
// it is still read; the last line needs no newline.
func TestALongLineIsPassedOver(t *testing.T) {
	var out bytes.Buffer
	log := audit.New(&out)
	out.WriteString(`{"time":"` + strings.Repeat("x", 300<<10) + "\n")
	if err := log.Once(audit.Record{Act: audit.MCP, Cluster: "prod", Decision: "allowed"}); err != nil {
		t.Fatal(err)
	}
	last := strings.TrimSuffix(out.String(), "\n")
	records, err := audit.Read(strings.NewReader(last))
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 1 || records[0].Cluster != "prod" {
		t.Fatalf("read %+v, want the one record after the long line", records)
	}
}

// A reader that fails is an error, not an empty trail.
func TestAFailingReaderIsAnError(t *testing.T) {
	broken := errors.New("input/output error")
	if _, err := audit.Read(iotest.ErrReader(broken)); !errors.Is(err, broken) {
		t.Fatalf("Read answered %v, want the reader's error", err)
	}
}

func record(id, phase, at string) audit.Record {
	return audit.Record{ID: id, Phase: phase, Time: at, Act: audit.Write, Cluster: "prod", Decision: "allowed"}
}

// at is a record's time, second s of one minute.
func at(s int) string {
	return time.Date(2026, 12, 9, 10, 0, s, 0, time.UTC).Format(time.RFC3339Nano)
}

// Each attempt is joined to its outcome; an attempt with no outcome stays one;
// an outcome whose attempt was not read stands for the act, and says so;
// newest first.
func TestJoinMakesOneActOfAnAttemptAndItsOutcome(t *testing.T) {
	ended := record("b", audit.Outcome, at(4))
	ended.Outcome, ended.Reason = audit.Failed, "Conflict"
	orphan := record("z", audit.Outcome, at(0))
	orphan.Outcome = audit.Applied
	acts := audit.Join([]audit.Record{
		orphan,
		record("a", audit.Attempt, at(1)),
		record("b", audit.Attempt, at(2)),
		record("c", audit.Once, at(3)),
		ended,
	})
	if len(acts) != 4 {
		t.Fatalf("%d acts, want 4: %+v", len(acts), acts)
	}
	want := []struct {
		id, phase, time, ended, outcome, reason string
		joined                                  bool
	}{
		{"c", audit.Once, at(3), "", "", "", false},
		{"b", audit.Outcome, at(2), at(4), audit.Failed, "Conflict", true},
		{"a", audit.Attempt, at(1), "", "", "", false},
		{"z", audit.Outcome, at(0), at(0), audit.Applied, "", false},
	}
	for i, w := range want {
		got := acts[i]
		if got.ID != w.id || got.Phase != w.phase || got.Time != w.time || got.Ended != w.ended ||
			got.Outcome != w.outcome || got.Reason != w.reason || got.Joined != w.joined {
			t.Errorf("act %d is %+v, want %+v", i, got, w)
		}
	}
}

// Acts are ordered by when they began, not by where their records were
// written: the desktop's own records are written through a queue, behind
// records of later acts written at once. Acts that began at the same instant
// stay newest written first; times in other zones and with fewer digits
// compare as instants, not as text.
func TestJoinOrdersActsByTheirTimeNotByTheirPlace(t *testing.T) {
	queued := record("q", audit.Attempt, at(1))
	queuedEnd := record("q", audit.Outcome, at(5))
	queuedEnd.Outcome = audit.Applied
	acts := audit.Join([]audit.Record{
		record("m1", audit.Once, at(2)),
		record("m2", audit.Once, "2026-12-09T11:00:03+01:00"),
		record("t1", audit.Once, at(4)),
		record("t2", audit.Once, at(4)),
		queued,
		queuedEnd,
		record("early", audit.Once, "2026-12-09T10:00:00.5Z"),
	})
	var got []string
	for _, act := range acts {
		got = append(got, act.ID)
	}
	if want := []string{"t2", "t1", "m2", "m1", "q", "early"}; !slices.Equal(got, want) {
		t.Fatalf("acts in order %v, want %v", got, want)
	}
}
