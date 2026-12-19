package launch

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/thonicdev/kubetower/internal/access"
	"github.com/thonicdev/kubetower/internal/access/accesstest"
	"github.com/thonicdev/kubetower/internal/audit"
	"github.com/thonicdev/kubetower/internal/health"
)

// The server profile writes its audit records to stdout and says so at start;
// the desktop writes them to its audit file, silently, and a record it cannot
// write there refuses nothing.
func TestBothProfilesKeepAnAuditLog(t *testing.T) {
	var said []string
	logf := func(format string, args ...any) { said = append(said, fmt.Sprintf(format, args...)) }

	desktop, closeDesktop := auditLog(false, logf)
	t.Cleanup(closeDesktop)
	if desktop == nil || len(said) != 0 {
		t.Fatalf("the desktop keeps no audit log, or talks about one: %v", said)
	}
	if server, _ := auditLog(true, logf); server == nil {
		t.Fatal("the server profile keeps no audit log, so its gate refuses every act")
	}
	if len(said) != 1 || !strings.Contains(said[0], "stdout") || !strings.Contains(said[0], "refused") {
		t.Errorf("the server profile did not say where its records go: %v", said)
	}
}

// The desktop's record goes to its audit file, and a file that fails every
// write refuses no act and does not break.
func TestTheDesktopRecordsToItsAuditFileAndNeverRefuses(t *testing.T) {
	dir := startedIn(t)
	records, closeRecords := auditLog(false, nil)
	t.Cleanup(closeRecords)
	gate := access.New(access.Options{Reviews: (&accesstest.Reviews{}).For, Audit: records})
	deletePod := access.Attributes{Verb: "delete", Version: "v1", Resource: "pods", Namespace: "shop", Name: "api-1"}
	if _, err := gate.Perform(context.Background(), "prod", deletePod, func(context.Context) error { return nil }); err != nil {
		t.Fatalf("the desktop refused an act: %v", err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		raw, _ := os.ReadFile(filepath.Join(dir, auditFileName))
		if strings.Contains(string(raw), `"phase":"attempt","act":"write","cluster":"prod"`) &&
			strings.Contains(string(raw), `"outcome":"applied"`) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the audit file holds %q, want the attempt and its outcome", raw)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if raw, _ := os.ReadFile(filepath.Join(dir, logFileName)); strings.Contains(string(raw), `"phase":`) {
		t.Errorf("a record reached the process log:\n%s", raw)
	}

	auditFiles.mu.Lock()
	auditFiles.file, auditFiles.err = nil, errors.New("audit.log could not be opened: disk full")
	auditFiles.mu.Unlock()
	for range 2 {
		if _, err := gate.Perform(context.Background(), "prod", deletePod, func(context.Context) error { return nil }); err != nil {
			t.Fatalf("a desktop act was refused because its record could not be written: %v", err)
		}
	}
	if err := gate.AuditBroken(); err != nil {
		t.Errorf("the desktop's audit log broke on a failed write: %v", err)
	}
}

// A log that stops taking lines holds no act and breaks nothing: the records
// past the queue are dropped and counted, and once the log takes lines again
// the count is said and the records that waited follow, in order.
func TestAStalledLogHoldsNoDesktopAct(t *testing.T) {
	stalled := &stalledLog{release: make(chan struct{}), held: make(chan struct{})}
	sink := newDesktopSink(stalled, 4)
	t.Cleanup(sink.Close)
	// Before sink.Close, which would wait for a write still blocked on the log:
	// a test that fails early then ends with its own message.
	release := sync.OnceFunc(func() { close(stalled.release) })
	t.Cleanup(release)
	gate := access.New(access.Options{Reviews: (&accesstest.Reviews{}).For, Audit: audit.New(sink)})
	deletePod := access.Attributes{Verb: "delete", Version: "v1", Resource: "pods", Namespace: "shop", Name: "api-1"}

	// The first act's two records: the log takes the first, and the writer
	// holds the second, blocked on the log. Only then come the others, so the
	// count below does not depend on when the writer goroutine first runs.
	if _, err := gate.Perform(context.Background(), "prod", deletePod, func(context.Context) error { return nil }); err != nil {
		t.Fatalf("a desktop act was refused: %v", err)
	}
	select {
	case <-stalled.held:
	case <-time.After(5 * time.Second):
		t.Fatal("the desktop's writer never reached the stalled log")
	}

	done := make(chan error, 1)
	go func() {
		for range 19 {
			if _, err := gate.Perform(context.Background(), "prod", deletePod, func(context.Context) error { return nil }); err != nil {
				done <- err
				return
			}
		}
		done <- nil
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("a desktop act was refused behind a stalled log: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("twenty desktop acts waited on a stalled log")
	}
	if err := gate.AuditBroken(); err != nil {
		t.Errorf("a stalled log broke the desktop's audit log: %v", err)
	}

	release()
	stalled.out.waitFor(t, "records were dropped while the file did not take them")
	// Every record is either in the log or counted as dropped: the two the
	// writer had taken and the queue's four were kept, and no other.
	var dropped, records int
	deadline := time.Now().Add(5 * time.Second)
	for {
		dropped, records = 0, 0
		for _, line := range strings.Split(strings.TrimSpace(stalled.out.String()), "\n") {
			var n int
			if _, err := fmt.Sscanf(line, "audit: %d records were dropped", &n); err == nil {
				dropped += n
			} else if strings.HasPrefix(line, `{"time":`) {
				records++
			}
		}
		if dropped+records == 40 || time.Now().After(deadline) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if dropped+records != 40 || records != 2+4 {
		t.Fatalf("of 40 records the log holds %d and counts %d dropped; want all 40 accounted for, 6 kept:\n%s",
			records, dropped, stalled.out.String())
	}
}

// Close writes out what is queued, ends the writer, and drops what comes
// after: a returned Run leaves no goroutine behind.
func TestClosingTheDesktopSinkWritesOutTheQueueAndEndsItsWriter(t *testing.T) {
	out := &lockedLog{}
	sink := newDesktopSink(out, 8)
	for i := range 3 {
		_, _ = fmt.Fprintf(sink, "record %d\n", i)
	}
	sink.Close()
	if got := out.String(); got != "record 0\nrecord 1\nrecord 2\n" {
		t.Fatalf("Close left %q in the log, want the three queued records", got)
	}
	select {
	case <-sink.done:
	default:
		t.Fatal("the writer is still running after Close")
	}
	if n, err := sink.Write([]byte("late\n")); n != 5 || err != nil {
		t.Errorf("a write after Close answered %d, %v", n, err)
	}
	sink.Close()
	if strings.Contains(out.String(), "late") {
		t.Error("a record taken after Close reached the log")
	}
}

// Records dropped and then no further record: the count is said as soon as
// the queue has been written out, and on Close, not left for a record that
// may never come. A drop needs a full queue, so it is followed by a record
// except in one race - counted while the writer had just taken the last
// queued record - which the writer below stands in for.
func TestDroppedRecordsAreSaidWithoutAFurtherRecord(t *testing.T) {
	var sink *desktopSink
	out := &lockedLog{}
	racing := writerFunc(func(p []byte) (int, error) {
		if bytes.HasPrefix(p, []byte("record")) {
			sink.dropped.Add(2) // dropped while this, the last record, was written
		}
		return out.Write(p)
	})
	sink = newDesktopSink(racing, 4)
	t.Cleanup(sink.Close)
	_, _ = fmt.Fprintf(sink, "record 0\n")
	out.waitFor(t, "record 0\naudit: 2 records were dropped")

	// Counted with nothing queued at all: Close says it.
	closing := &lockedLog{}
	quiet := newDesktopSink(closing, 4)
	quiet.dropped.Add(3)
	quiet.Close()
	if got := closing.String(); got != "audit: 3 records were dropped while the file did not take them\n" {
		t.Errorf("Close left %q, want the count of records dropped", got)
	}
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

// lockedLog is a log a test reads while another goroutine writes it.
type lockedLog struct {
	mu  sync.Mutex
	buf strings.Builder
}

func (l *lockedLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(p)
}

func (l *lockedLog) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.String()
}

// waitFor waits until the log holds every one of want, for at most 5s.
func (l *lockedLog) waitFor(t *testing.T, want ...string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		all := true
		for _, w := range want {
			all = all && strings.Contains(l.String(), w)
		}
		if all {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("the log never held %q:\n%s", want, l.String())
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// stalledLog takes its first line and then blocks every write until release
// is closed.
type stalledLog struct {
	release chan struct{}
	held    chan struct{} // closed when a write first waits; nil to not say
	out     lockedLog
	first   sync.Once
	waiting sync.Once
}

func (s *stalledLog) Write(p []byte) (int, error) {
	waited := true
	s.first.Do(func() { waited = false })
	if waited {
		if s.held != nil {
			s.waiting.Do(func() { close(s.held) })
		}
		<-s.release
	}
	return s.out.Write(p)
}

// The wiring, not only the log: the process's gate is handed one on both
// profiles - without it, the server profile's gate refuses every act.
func TestTheProcessGateWritesTheLogOnBothProfiles(t *testing.T) {
	quiet := func(string, ...any) {}
	server, closeServer := processGate(nil, true, quiet)
	desktop, closeDesktop := processGate(nil, false, quiet)
	t.Cleanup(closeServer)
	t.Cleanup(closeDesktop)
	if !server.Audited() {
		t.Error("the server profile's gate keeps no audit log")
	}
	if !desktop.Audited() {
		t.Error("the desktop's gate keeps no audit log, so the audit view lists none of its acts")
	}
}

// clustersFine is a health probe that has reached every cluster.
type clustersFine struct{}

func (clustersFine) Readiness(context.Context) health.Readiness {
	return health.Readiness{OK: true, Reason: "1 of 1 contexts reachable"}
}

type brokenSink struct{}

func (brokenSink) Write([]byte) (int, error) { return 0, errors.New("write /dev/stdout: broken pipe") }

// A replica whose audit log broke is
// not ready - on both probe paths - and one whose log writes stays ready.
// Liveness is not this probe and is not touched.
func TestABrokenAuditLogMakesTheReplicaNotReady(t *testing.T) {
	for _, tc := range []struct {
		name  string
		sink  io.Writer
		ready bool
	}{
		{"a sink that writes", io.Discard, true},
		{"a sink that fails", brokenSink{}, false},
	} {
		gate := access.New(access.Options{Reviews: (&accesstest.Reviews{}).For, InCluster: true, Audit: audit.New(tc.sink)})
		_, _ = gate.Perform(context.Background(), "prod",
			access.Attributes{Verb: "delete", Version: "v1", Resource: "pods", Namespace: "shop", Name: "api-1"},
			func(context.Context) error { return nil })

		probe := newReadiness(clustersFine{}, gate, false)
		ok, reason := probe.Ready(context.Background())
		if ok != tc.ready {
			t.Errorf("%s: ready=%t (%s), want %t", tc.name, ok, reason, tc.ready)
		}
		if !tc.ready && !strings.Contains(reason, "audit log stopped writing") {
			t.Errorf("%s: the reason does not say why: %q", tc.name, reason)
		}

		rec := httptest.NewRecorder()
		healthz(probe)(rec, httptest.NewRequest(http.MethodGet, "/kt-healthz", nil))
		if (rec.Code == http.StatusOK) != tc.ready {
			t.Errorf("%s: /kt-healthz answered %d %q", tc.name, rec.Code, rec.Body.String())
		}
	}
}

// clustersDown is a health probe whose one context did not answer.
type clustersDown struct{}

func (clustersDown) Readiness(context.Context) health.Readiness {
	return health.Readiness{Reason: "none of the 1 contexts probed answered", Total: 1, Probed: 1}
}

// switchable is a health probe a test turns off and on.
type switchable struct{ up *bool }

func (p switchable) Readiness(context.Context) health.Readiness {
	if *p.up {
		return health.Readiness{OK: true, Reason: "1 of 1 contexts answered"}
	}
	return health.Readiness{Reason: "none of the 1 contexts probed answered", Total: 1, Probed: 1}
}

// TestTheServerProfileStaysReadyThroughAnAPIServerBlip. Under --incluster the
// one context is the API server every replica shares, so counting it at once
// would empty the Service on every replica together. There a failure is
// tolerated for apiServerGrace and then answered 503 (it may be this replica's
// own), and ready again once the API server answers; the desktop is unready at
// once; and a broken audit log is 503 at once under the server profile.
func TestTheServerProfileStaysReadyThroughAnAPIServerBlip(t *testing.T) {
	writes := access.New(access.Options{Reviews: (&accesstest.Reviews{}).For, InCluster: true, Audit: audit.New(io.Discard)})
	up := false
	clock := time.Now()
	probe := newReadiness(switchable{&up}, writes, true)
	probe.now = func() time.Time { return clock }

	if ok, reason := probe.Ready(context.Background()); !ok || !strings.Contains(reason, "none of the 1 contexts probed answered") {
		t.Errorf("server profile, API server just down: ready=%t %q, want ready with the reason kept", ok, reason)
	}
	clock = clock.Add(apiServerGrace - time.Second)
	if ok, _ := probe.Ready(context.Background()); !ok {
		t.Error("server profile, inside the grace: not ready")
	}
	clock = clock.Add(2 * time.Second)
	if ok, reason := probe.Ready(context.Background()); ok || !strings.Contains(reason, "longer than") {
		t.Errorf("server profile, past the grace: ready=%t %q, want not ready", ok, reason)
	}
	up = true
	if ok, _ := probe.Ready(context.Background()); !ok {
		t.Error("server profile, the API server answers again: not ready")
	}
	up = false
	if ok, _ := probe.Ready(context.Background()); !ok {
		t.Error("server profile, a new failure after recovery: not given a fresh grace")
	}

	if ok, _ := newReadiness(switchable{new(bool)}, writes, false).Ready(context.Background()); ok {
		t.Error("desktop, no context answered: ready, want not ready")
	}

	broken := access.New(access.Options{Reviews: (&accesstest.Reviews{}).For, InCluster: true, Audit: audit.New(brokenSink{})})
	_, _ = broken.Perform(context.Background(), "prod",
		access.Attributes{Verb: "delete", Version: "v1", Resource: "pods", Namespace: "shop", Name: "api-1"},
		func(context.Context) error { return nil })
	brokenProbe := newReadiness(switchable{new(bool)}, broken, true)
	if ok, reason := brokenProbe.Ready(context.Background()); ok || !strings.Contains(reason, "audit log stopped writing") {
		t.Errorf("server profile, audit log broken: ready=%t %q, want not ready at once", ok, reason)
	}
	rec := httptest.NewRecorder()
	healthz(brokenProbe)(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("server profile, audit log broken: the probe answered %d", rec.Code)
	}
}

// A record the file refuses is lost, never a refusal: it is counted, and the
// count is said once the file takes a line again.
func TestRecordsTheFileRefusesAreCountedAndSaid(t *testing.T) {
	out := &lockedLog{}
	var refusing atomic.Bool
	refusing.Store(true)
	w := writerFunc(func(p []byte) (int, error) {
		if refusing.Load() {
			return 0, errors.New("no space left on device")
		}
		return out.Write(p)
	})
	sink := newDesktopSink(w, 8)
	t.Cleanup(sink.Close)
	_, _ = fmt.Fprintf(sink, "record 0\n")
	_, _ = fmt.Fprintf(sink, "record 1\n")
	deadline := time.Now().Add(5 * time.Second)
	for sink.failed.Load() < 2 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	refusing.Store(false)
	_, _ = fmt.Fprintf(sink, "record 2\n")
	out.waitFor(t, "audit: 2 records could not be written to the file\nrecord 2\n")
}
