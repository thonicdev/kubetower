package launch

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/thonicdev/kubetower/internal/access"
	"github.com/thonicdev/kubetower/internal/access/accesstest"
	"github.com/thonicdev/kubetower/internal/api"
	"github.com/thonicdev/kubetower/internal/audit"
	"github.com/thonicdev/kubetower/internal/identity"
	"github.com/thonicdev/kubetower/internal/mcp/mcpgate"
)

// The desktop console and `kubetower mcp` both act; the audit view lists each
// act under its person, tool and cluster, the MCP calls marked as such, newest
// first by the time each began - not by where its records sit in the file: the
// window's records reach it through a queue, behind the MCP records written
// at once - read back from the audit file's two generations.
func TestTheAuditViewListsTheDesktopsActsAndTheMCPCalls(t *testing.T) {
	dir := startedIn(t)
	path := filepath.Join(dir, auditFileName)

	// A delete from the console's window.
	window := identity.With(context.Background(), identity.Who{Name: "operator", Method: identity.Launch, Window: true})
	records, closeRecords := auditLog(false, nil)
	t.Cleanup(closeRecords)
	gate := access.New(access.Options{Reviews: (&accesstest.Reviews{}).For, Audit: records})
	if _, err := gate.Perform(window, "kind-dev", access.Attributes{Verb: "delete", Version: "v1", Resource: "pods",
		Namespace: "shop", Name: "api-1"}, func(context.Context) error { return nil }); err != nil {
		t.Fatal(err)
	}

	// Two calls of `kubetower mcp`, through the gate the process puts in front
	// of its API.
	mcp := mcpgate.New(func() bool { return true }, mcpAuditLog(false), nil)
	served := mcp.Wrap(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))
	for _, call := range []struct{ tool, target string }{
		{"list_resources", "/api/c/prod/r/pods?namespace=payments"},
		{"get_logs", "/api/c/staging/logs?namespace=web&name=front-1&follow=false&tailLines=50"},
	} {
		req := httptest.NewRequest(http.MethodGet, call.target, nil)
		req.Header.Set(mcpgate.ToolHeader, call.tool)
		req = req.WithContext(identity.With(req.Context(), identity.Who{Name: "operator", Method: identity.Launch, MCP: true}))
		served.ServeHTTP(httptest.NewRecorder(), req)
	}

	// The desktop's own records reach the file from the sink's goroutine.
	deadline := time.Now().Add(5 * time.Second)
	for {
		raw, _ := os.ReadFile(path)
		if strings.Contains(string(raw), `"outcome":"applied"`) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the window's act never reached the audit file:\n%s", raw)
		}
		time.Sleep(10 * time.Millisecond)
	}

	// The first two records land in the generation set aside.
	forgetAuditFile()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := splitAfterFirstRecords(raw, 2)
	if err := os.WriteFile(path+".1", lines[0], 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, lines[1], 0o600); err != nil {
		t.Fatal(err)
	}

	trail := auditTrail{dir: func() string { return dir }, opened: func() error { return nil }}.AuditTrail(context.Background())
	if trail.State != api.AuditKept || trail.Truncated {
		t.Fatalf("the trail is %s (%s), truncated %v; want kept", trail.State, trail.Reason, trail.Truncated)
	}
	type row struct{ source, act, who, tool, cluster, recorded, outcome string }
	want := []row{
		{api.AuditFromMCP, "mcp", "operator", "get_logs", "staging", api.AuditOnce, ""},
		{api.AuditFromMCP, "mcp", "operator", "list_resources", "prod", api.AuditOnce, ""},
		{api.AuditFromConsole, "write", "operator", "", "kind-dev", api.AuditBoth, "applied"},
	}
	if len(trail.Acts) != len(want) {
		t.Fatalf("%d acts, want %d: %+v", len(trail.Acts), len(want), trail.Acts)
	}
	for i, w := range want {
		a := trail.Acts[i]
		got := row{a.Source, a.Act, a.Who, a.Tool, a.Cluster, a.Recorded, a.Outcome}
		if got != w {
			t.Errorf("act %d is %+v, want %+v", i, got, w)
		}
	}
	if a := trail.Acts[2]; a.Verb != "delete" || a.Namespace != "shop" || a.Name != "api-1" || a.Via != identity.Launch || a.Decision != "allowed" {
		t.Errorf("the console's act lost its object or decision: %+v", a)
	}
}

// splitAfterFirstRecords cuts raw after its n-th line that begins a JSON
// object.
func splitAfterFirstRecords(raw []byte, n int) [2][]byte {
	seen, start := 0, 0
	for i, b := range raw {
		if b != '\n' {
			continue
		}
		if raw[start] == '{' {
			seen++
		}
		start = i + 1
		if seen == n {
			return [2][]byte{raw[:start], raw[start:]}
		}
	}
	return [2][]byte{raw, nil}
}

// A console whose audit file is open and holds nothing yet has an empty
// trail, which is not an unreadable one; a file that cannot be read is said,
// with why.
func TestAnEmptyTrailIsNotAnUnreadableOne(t *testing.T) {
	open := func() error { return nil }
	empty := auditTrail{dir: t.TempDir, opened: open}.AuditTrail(context.Background())
	if empty.State != api.AuditKept || len(empty.Acts) != 0 {
		t.Errorf("no record at all answered %+v, want kept and empty", empty)
	}

	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, auditFileName+".1"), 0o700); err != nil {
		t.Fatal(err)
	}
	broken := auditTrail{dir: func() string { return dir }, opened: open}.AuditTrail(context.Background())
	if broken.State != api.AuditUnreadable || broken.Reason == "" || len(broken.Acts) != 0 {
		t.Errorf("a file that cannot be read answered %+v, want unreadable with a reason", broken)
	}
}

// Under the server profile the records left on stdout: the answer says so and
// lists nothing, whatever the state directory holds.
func TestTheServerProfileSaysItsRecordsWentToStdout(t *testing.T) {
	trail := auditTrail{inCluster: true, dir: func() string { t.Fatal("the server profile read a file"); return "" },
		opened: func() error { t.Fatal("the server profile asked after a file"); return nil }}.
		AuditTrail(context.Background())
	if trail.State != api.AuditStdout || len(trail.Acts) != 0 {
		t.Errorf("the server profile answered %+v, want stdout and no acts", trail)
	}
}

// An outcome whose attempt is no longer kept is answered as only that, not
// as an attempt and its outcome.
func TestAnOutcomeWithoutItsAttemptSaysSo(t *testing.T) {
	for _, tc := range []struct {
		entry audit.Entry
		want  string
	}{
		{audit.Entry{Record: audit.Record{Phase: audit.Outcome}, Joined: true}, api.AuditBoth},
		{audit.Entry{Record: audit.Record{Phase: audit.Outcome}}, api.AuditOutcome},
		{audit.Entry{Record: audit.Record{Phase: audit.Attempt}}, api.AuditAttempt},
		{audit.Entry{Record: audit.Record{Phase: audit.Once}}, api.AuditOnce},
	} {
		if got := auditAct(tc.entry).Recorded; got != tc.want {
			t.Errorf("%s (joined %v) is recorded %q, want %q", tc.entry.Phase, tc.entry.Joined, got, tc.want)
		}
	}
}

// Once a record of `kubetower mcp` could not be written, the audit view says
// the log is broken, with what broke it, and still lists what the file holds:
// not kept, while every read of `kubetower mcp` is refused until a restart.
func TestTheAuditViewSaysTheMCPLogIsBroken(t *testing.T) {
	dir := startedIn(t)
	path := filepath.Join(dir, auditFileName)
	records := mcpAuditLog(false)
	mcp := mcpgate.New(func() bool { return true }, records, nil)
	served := mcp.Wrap(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))
	read := func(tool string) int {
		req := httptest.NewRequest(http.MethodGet, "/api/c/prod/r/pods?namespace=web", nil)
		req.Header.Set(mcpgate.ToolHeader, tool)
		req = req.WithContext(identity.With(req.Context(), identity.Who{Name: "operator", Method: identity.Launch, MCP: true}))
		got := httptest.NewRecorder()
		served.ServeHTTP(got, req)
		return got.Code
	}
	view := auditTrail{dir: func() string { return dir }, opened: func() error { return nil }, mcp: records}

	if code := read("list_resources"); code != http.StatusOK {
		t.Fatalf("the first read was answered %d", code)
	}
	if trail := view.AuditTrail(context.Background()); trail.State != api.AuditKept || trail.Reason != "" || trail.MCPBroken != "" || len(trail.Acts) != 1 {
		t.Fatalf("before the loss the trail is %+v, want kept with 1 act and nothing broken", trail)
	}

	// The file lost, as a failed reopen leaves it: the next read is refused,
	// and the log the gate writes through is broken.
	kept, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	auditFiles.mu.Lock()
	file := auditFiles.file
	auditFiles.mu.Unlock()
	loseFile(t, file)
	if code := read("get_logs"); code != http.StatusServiceUnavailable {
		t.Fatalf("a read whose record was lost was answered %d, want 503", code)
	}
	// The file readable again: the view can list it, and must still say the
	// log is broken.
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, kept, 0o600); err != nil {
		t.Fatal(err)
	}

	trail := view.AuditTrail(context.Background())
	if trail.State != api.AuditKept || trail.MCPBroken == "" {
		t.Fatalf("with the MCP log broken and the file readable the trail is %s, broken %q; want kept and broken", trail.State, trail.MCPBroken)
	}
	if !strings.Contains(trail.MCPBroken, auditFileName) {
		t.Errorf("the broken log's cause %q does not name the audit file", trail.MCPBroken)
	}
	if len(trail.Acts) != 1 || trail.Acts[0].Tool != "list_resources" {
		t.Errorf("the broken trail lists %+v, want the one read the file holds", trail.Acts)
	}
	if code := read("list_resources"); code != http.StatusServiceUnavailable {
		t.Errorf("a read with the file back was answered %d, want 503 until a restart", code)
	}

	// The file unreadable as well: unreadable, with why, and still broken,
	// with what broke it - two answers, not one in place of the other.
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	both := view.AuditTrail(context.Background())
	if both.State != api.AuditUnreadable || both.Reason == "" || both.MCPBroken != trail.MCPBroken || len(both.Acts) != 0 {
		t.Errorf("broken and unreadable, the trail is %+v; want unreadable with the read's error, and broken with %q", both, trail.MCPBroken)
	}
}

// No generation is open while its records are decoded: an open audit.log.1
// stops a rotation from replacing it on Windows, and decoding 2 x 8 MiB takes
// longer than the rotation tries for.
func TestTheGenerationsAreClosedBeforeTheyAreDecoded(t *testing.T) {
	if _, err := os.Stat("/proc/self/fd"); err != nil {
		t.Skip("no /proc/self/fd to see what is open")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, auditFileName)
	for _, name := range []string{path + ".1", path} {
		file, err := os.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if err := audit.New(file).Once(audit.Record{Act: audit.MCP, Cluster: "prod", Decision: "allowed"}); err != nil {
			t.Fatal(err)
		}
		if err := file.Close(); err != nil {
			t.Fatal(err)
		}
	}
	var open []string
	decodeRecords = func(r io.Reader) ([]audit.Record, error) {
		fds, _ := os.ReadDir("/proc/self/fd")
		for _, fd := range fds {
			if to, err := os.Readlink(filepath.Join("/proc/self/fd", fd.Name())); err == nil && strings.HasPrefix(to, path) {
				open = append(open, to)
			}
		}
		return audit.Read(r)
	}
	t.Cleanup(func() { decodeRecords = audit.Read })

	records, _, err := readGenerations(path)
	if err != nil || len(records) != 2 {
		t.Fatalf("read %d records, %v; want 2", len(records), err)
	}
	if len(open) != 0 {
		t.Errorf("%q still open while records were decoded", open)
	}
}

// A generation past readCap is read from its end: the newest records, whole,
// and the answer says older ones were left out.
func TestAGenerationPastItsCapIsReadFromItsEnd(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, auditFileName)
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	log := audit.New(file)
	written := 0
	for info, _ := file.Stat(); info.Size() <= readCap+64<<10; info, _ = file.Stat() {
		if err := log.Once(audit.Record{Act: audit.MCP, Cluster: fmt.Sprintf("c%07d", written), Decision: "allowed"}); err != nil {
			t.Fatal(err)
		}
		written++
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}

	records, cut, err := readGenerations(path)
	if err != nil || !cut {
		t.Fatalf("a generation past its cap answered %d records, cut %v, %v; want its end, cut", len(records), cut, err)
	}
	if len(records) == 0 || len(records) >= written {
		t.Fatalf("read %d records of %d written, want the newest, not all", len(records), written)
	}
	if last := records[len(records)-1].Cluster; last != fmt.Sprintf("c%07d", written-1) {
		t.Errorf("the last record read is %q, want the newest written", last)
	}
	trail := auditTrail{dir: func() string { return dir }, opened: func() error { return nil }}.AuditTrail(context.Background())
	if trail.State != api.AuditKept || !trail.Truncated || len(trail.Acts) != api.AuditLimit {
		t.Errorf("the view answered %s, truncated %v, %d acts; want kept, truncated, the newest %d", trail.State, trail.Truncated, len(trail.Acts), api.AuditLimit)
	}
}

// The same cut with few, large records: the kept end holds fewer acts than the
// view lists, so only the cut can say that older ones were left out.
func TestACutGenerationOfFewActsIsSaidTruncated(t *testing.T) {
	dir := t.TempDir()
	file, err := os.Create(filepath.Join(dir, auditFileName))
	if err != nil {
		t.Fatal(err)
	}
	log := audit.New(file)
	long := strings.Repeat("x", 64<<10) // cut to the most a record keeps of each
	written := 0
	for info, _ := file.Stat(); info.Size() <= readCap+64<<10; info, _ = file.Stat() {
		if err := log.Once(audit.Record{Act: audit.MCP, Cluster: "prod", Decision: "allowed",
			Who: long, OnBehalfOf: long, Reason: long, Command: long, Image: long, Change: long}); err != nil {
			t.Fatal(err)
		}
		written++
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}

	trail := auditTrail{dir: func() string { return dir }, opened: func() error { return nil }}.AuditTrail(context.Background())
	if trail.State != api.AuditKept || len(trail.Acts) == 0 || len(trail.Acts) >= min(written, api.AuditLimit) {
		t.Fatalf("the view answered %s (%s) with %d acts of %d written, want some, fewer than written and than %d",
			trail.State, trail.Reason, len(trail.Acts), written, api.AuditLimit)
	}
	if !trail.Truncated {
		t.Errorf("a generation read from its end lists its %d acts of %d as all there are", len(trail.Acts), written)
	}
}

// One read of the audit file at a time: a second waits for the first, and
// gives up with its request.
func TestTheAuditFileIsReadOnceAtATime(t *testing.T) {
	dir := t.TempDir()
	view := auditTrail{dir: func() string { return dir }, opened: func() error { return nil }}
	auditReads <- struct{}{} // a read in progress
	released := false
	t.Cleanup(func() {
		if !released {
			<-auditReads
		}
	})
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if trail := view.AuditTrail(ctx); trail.State != api.AuditUnreadable || !strings.Contains(trail.Reason, "waited") {
		t.Errorf("a read behind another answered %s (%q), want unreadable once its request ended", trail.State, trail.Reason)
	}
	<-auditReads
	released = true
	if trail := view.AuditTrail(context.Background()); trail.State != api.AuditKept {
		t.Errorf("with no read in progress the view answered %s (%q), want kept", trail.State, trail.Reason)
	}
}
