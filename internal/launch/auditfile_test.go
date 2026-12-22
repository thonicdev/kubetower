package launch

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/thonicdev/kubetower/internal/api"
	"github.com/thonicdev/kubetower/internal/audit"
	"github.com/thonicdev/kubetower/internal/identity"
	"github.com/thonicdev/kubetower/internal/mcp/mcpgate"
	"github.com/thonicdev/kubetower/internal/statefile"
)

// startedIn starts the log as a desktop start does - the process log and the
// audit file in a state directory of the test's - and puts everything back
// afterwards.
func startedIn(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv(statefile.EnvDir, dir)
	restore, flags := log.Writer(), log.Flags()
	t.Cleanup(func() {
		log.SetOutput(restore)
		log.SetFlags(flags)
		forgetAuditFile()
		// The process log too: Windows will not remove the test's directory
		// while a file in it is open.
		if processLog != nil {
			_ = processLog.Close()
			processLog = nil
		}
	})
	log.SetFlags(0) // as Run does
	startLog(runOptions{noWindow: true})
	if err := auditFileState(); err != nil {
		t.Fatalf("the audit file did not open: %v", err)
	}
	return dir
}

// forgetAuditFile closes the audit file and forgets it was ever opened.
func forgetAuditFile() {
	auditFiles.mu.Lock()
	defer auditFiles.mu.Unlock()
	if auditFiles.file != nil {
		_ = auditFiles.file.Close()
	}
	auditFiles.file, auditFiles.err, auditFiles.opened = nil, nil, false
}

// The reviewer's forged record: an outcome nobody wrote, for a delete nobody
// made, carried in the error text of a Prometheus answer.
const forgedRecord = `{"time":"2026-12-09T10:00:00Z","id":"0123456789abcdef0123456789abcdef","phase":"outcome",` +
	`"act":"write","who":"thomas","verb":"delete","resource":"namespaces","name":"payments","outcome":"succeeded"}`

// Text logged with a newline in it begins a line of its own in the process
// log, so a line shaped as a record can be planted there by whoever writes an
// error message - a Prometheus target of a connected cluster, among others.
// The records are kept in a file nothing else writes to, and the audit view
// reads only that file: the planted line is in the process log and never in
// the view.
func TestNoLoggedTextIsReadBackAsAnAct(t *testing.T) {
	dir := startedIn(t)

	// What internal/web logs when a Prometheus rejects a query: the answer's
	// error, wrapped (internal/overview), behind log.Printf.
	promError := "x\n" + forgedRecord
	log.Printf("volume metrics for %s/%s: %v", "web", "data-0", fmt.Errorf("Prometheus rejected the query: %s", promError))

	// One real act, so the view has a file to read.
	mcp := mcpgate.New(func() bool { return true }, mcpAuditLog(false), nil)
	served := mcp.Wrap(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))
	req := httptest.NewRequest(http.MethodGet, "/api/c/prod/r/pods?namespace=web", nil)
	req.Header.Set(mcpgate.ToolHeader, "list_resources")
	req = req.WithContext(identity.With(req.Context(), identity.Who{Name: "operator", Method: identity.Launch, MCP: true}))
	served.ServeHTTP(httptest.NewRecorder(), req)

	// The line was planted where a reader of the process log would take it:
	// the process log holds it at the start of a line, and read as records,
	// it is one.
	processLog, err := os.ReadFile(filepath.Join(dir, logFileName))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(processLog, []byte("\n"+forgedRecord+"\n")) {
		t.Fatalf("the process log does not hold the planted line at the start of a line:\n%s", processLog)
	}
	planted, _ := audit.Read(bytes.NewReader(processLog))
	if !slices.ContainsFunc(planted, func(r audit.Record) bool { return r.Who == "thomas" }) {
		t.Fatalf("the planted line does not read as a record (%+v): the test plants nothing", planted)
	}

	trail := auditTrail{dir: statefile.Dir, opened: auditFileState}.AuditTrail(context.Background())
	if trail.State != api.AuditKept || len(trail.Acts) != 1 {
		t.Fatalf("the view answered %s (%s) with %d acts, want kept with the one MCP call: %+v",
			trail.State, trail.Reason, len(trail.Acts), trail.Acts)
	}
	for _, act := range trail.Acts {
		if act.Who == "thomas" || act.Name == "payments" {
			t.Fatalf("a logged line was listed as an act: %+v", act)
		}
	}
	if a := trail.Acts[0]; a.Tool != "list_resources" || a.Source != api.AuditFromMCP {
		t.Errorf("the one act is %+v, want the MCP call", a)
	}
}

// An audit file that could not be opened at start answers unreadable, with
// why - the records went nowhere, which is not "no act" - and refuses every
// read of `kubetower mcp`, whose record is the only one there is.
func TestAnAuditFileThatDidNotOpenIsUnreadableNotEmpty(t *testing.T) {
	t.Cleanup(forgetAuditFile)

	trail := auditTrail{dir: t.TempDir, opened: auditFileState}.AuditTrail(context.Background())
	if trail.State != api.AuditUnreadable || trail.Reason == "" {
		t.Errorf("a console that never opened its audit file answered %+v, want unreadable", trail)
	}

	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, auditFileName), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := openAuditFile(dir); err == nil {
		t.Fatal("a directory in the audit file's place opened")
	}
	trail = auditTrail{dir: func() string { return dir }, opened: auditFileState}.AuditTrail(context.Background())
	if trail.State != api.AuditUnreadable || !strings.Contains(trail.Reason, auditFileName) || len(trail.Acts) != 0 {
		t.Errorf("an audit file that did not open answered %+v, want unreadable naming it", trail)
	}
	if err := mcpAuditLog(false).Once(audit.Record{Act: audit.MCP, Cluster: "prod", Decision: "allowed"}); err == nil {
		t.Error("a read of kubetower mcp was recorded nowhere and not refused")
	}
}

// A file set aside between the opens of a read is caught and the read begun
// again, so one answer never misses a generation.
func TestAFileSetAsideDuringAReadIsReadAgain(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, auditFileName)
	write := func(name, id string) {
		t.Helper()
		line := `{"time":"2026-12-09T10:00:00Z","id":"` + id + `","phase":"once","act":"mcp","cluster":"prod","decision":"allowed"}` + "\n"
		if err := os.WriteFile(name, []byte(line), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(path+".1", strings.Repeat("a", 32))
	write(path, strings.Repeat("b", 32))

	names := []string{path + ".1", path}
	files, err := openAll(names)
	if err != nil {
		t.Fatal(err)
	}
	if !stillAt(names, files) {
		t.Fatal("files nobody moved read as moved")
	}
	// The current file set aside, and a fresh one begun, after the opens.
	// Windows refuses it while the read holds the previous generation: the
	// rotation waits for the read (rotateLocked tries again), so what the read
	// opened stays what is there. It is set aside once the read lets go.
	err = os.Rename(path, path+".1")
	if runtime.GOOS == "windows" {
		if err == nil {
			t.Fatal("Windows set a file aside over a generation a read held open")
		}
		closeAll(files)
		if err := os.Rename(path, path+".1"); err != nil {
			t.Fatal(err)
		}
		write(path, strings.Repeat("c", 32))
	} else {
		if err != nil {
			t.Fatal(err)
		}
		write(path, strings.Repeat("c", 32))
		if stillAt(names, files) {
			t.Fatal("a file set aside after it was opened was not noticed")
		}
		closeAll(files)
	}

	records, _, err := readGenerations(path)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, r := range records {
		ids = append(ids, r.ID[:1])
	}
	if strings.Join(ids, "") != "bc" {
		t.Errorf("the read again found %v, want the two generations now there, b then c", ids)
	}

	// A generation that appears between the opens is caught the same way.
	if err := os.Remove(path + ".1"); err != nil {
		t.Fatal(err)
	}
	files, err = openAll(names)
	if err != nil {
		t.Fatal(err)
	}
	defer closeAll(files)
	write(path+".1", strings.Repeat("d", 32))
	if stillAt(names, files) {
		t.Error("a generation set aside after the opens was not noticed")
	}
}

// A read begun while the file is being set aside is begun again by the read
// itself: what it answers is the two generations there now, not the pair it
// had opened. A file set aside on every try is an error, not a partial answer.
func TestAReadBegunDuringARotationIsBegunAgain(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows refuses a rotation while a read holds the previous generation " +
			"(TestAReadHoldingThePreviousGenerationHoldsTheRotation); the rotations it lets land are " +
			"TestARotationLandingDuringAReadLosesNoRecord's")
	}
	path := filepath.Join(t.TempDir(), auditFileName)
	write := func(name, id string) {
		t.Helper()
		line := `{"time":"2026-12-09T10:00:00Z","id":"` + strings.Repeat(id, 32) + `","phase":"once","act":"mcp","cluster":"prod","decision":"allowed"}` + "\n"
		if err := os.WriteFile(name, []byte(line), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(path+".1", "a")
	write(path, "b")

	opens, rotations := 0, 1
	openGenerations = func(names []string) ([]*os.File, error) {
		files, err := openAll(names)
		opens++
		if err == nil && opens <= rotations {
			if err := os.Rename(path, path+".1"); err != nil {
				t.Fatal(err)
			}
			write(path, string(rune('b'+opens)))
		}
		return files, err
	}
	t.Cleanup(func() { openGenerations = openAll })

	records, _, err := readGenerations(path)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, r := range records {
		ids = append(ids, r.ID[:1])
	}
	if strings.Join(ids, "") != "bc" || opens != 2 {
		t.Errorf("a read during a rotation found %v in %d opens, want the two generations now there, b then c, in 2", ids, opens)
	}

	opens, rotations = 0, readTries
	if records, _, err := readGenerations(path); err == nil || len(records) != 0 || opens != readTries {
		t.Errorf("a file set aside on every try answered %d records, %v in %d opens, want an error after %d", len(records), err, opens, readTries)
	}
}

// A rotation the audit file's own writer makes while a read is opening the two
// generations: the read is begun again, and answers every record kept, once.
//
// Windows lets the first rotation land there, as there is no previous
// generation yet for the read to hold. It refuses a later one while the read
// holds the previous generation, the file that rotation replaces. The rotations
// are made from openGenerations, so where each one lands is fixed, not timed.
func TestARotationLandingDuringAReadLosesNoRecord(t *testing.T) {
	line := func(id string) []byte {
		return []byte(`{"time":"2026-12-09T10:00:00Z","id":"` + strings.Repeat(id, 32) + `","phase":"once","act":"mcp","cluster":"prod","decision":"allowed"}` + "\n")
	}
	for _, tc := range []struct {
		name string
		// What is written before, between and after the opens of each try. The
		// file holds one record, so each write past the first is a rotation.
		tries []struct{ before, between, after string }
		want  string
	}{
		{"the first rotation, between the two opens",
			[]struct{ before, between, after string }{{between: "b"}, {}}, "ab"},
		// Record a alone would be a whole answer, only an older one: what this
		// holds is that the read is begun again.
		{"the first rotation, after both opens",
			[]struct{ before, between, after string }{{after: "b"}, {}}, "ab"},
		// The first try opened record a's file, which the first rotation makes
		// the previous generation and the second one replaces: left open, it
		// would stop that rotation on Windows. Record a is then past the one
		// generation kept.
		{"the first rotation, then another before the read opens them again",
			[]struct{ before, between, after string }{{after: "b"}, {before: "c"}}, "bc"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), auditFileName)
			file, err := openLogFile(path, int64(len(line("a"))))
			if err != nil {
				t.Fatal(err)
			}
			file.strict = true // as openAuditFile opens it
			t.Cleanup(func() { _ = file.Close() })
			write := func(id string) {
				t.Helper()
				if id == "" {
					return
				}
				if _, err := file.Write(line(id)); err != nil {
					t.Fatalf("record %s was refused during the read: %v", id, err)
				}
			}
			write("a")
			if _, err := os.Stat(path + ".1"); !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("a previous generation is there before the first rotation (%v)", err)
			}

			opens := 0
			var current []*os.File // the last try's audit.log
			var opened os.FileInfo // which file that was
			openGenerations = func(names []string) ([]*os.File, error) {
				if opens >= len(tc.tries) {
					t.Fatalf("the read opened the generations more than %d times", len(tc.tries))
				}
				try := tc.tries[opens]
				opens++
				if try.before != "" {
					// The rotation about to be made replaces the file the last
					// try opened, and that try closed it.
					if replaced, err := os.Stat(path + ".1"); err != nil || !os.SameFile(replaced, opened) {
						t.Fatalf("the rotation does not replace the file the last try opened (%v)", err)
					}
					// Nothing has read it, so left open it still gives its
					// first byte. Which error a closed file gives depends on
					// the platform.
					if n, err := current[0].Read(make([]byte, 1)); err == nil {
						t.Errorf("the last try left open the file this rotation replaces: it still read %d byte", n)
					}
				}
				write(try.before)
				// openAll opens the names in turn: the same, with a pause.
				previous, err := openAll(names[:1])
				if err != nil {
					return nil, err
				}
				write(try.between)
				current, err = openAll(names[1:])
				if err != nil {
					closeAll(previous)
					return nil, err
				}
				if opened, err = current[0].Stat(); err != nil {
					t.Fatal(err)
				}
				write(try.after)
				return append(previous, current...), nil
			}
			t.Cleanup(func() { openGenerations = openAll })

			records, cut, err := readGenerations(path)
			if err != nil || cut {
				t.Fatalf("the read answered cut %v, %v", cut, err)
			}
			got := ""
			for _, r := range records {
				got += r.ID[:1]
			}
			if got != tc.want || opens != len(tc.tries) {
				t.Errorf("the read found records %q in %d opens, want %q, each once, in %d", got, opens, tc.want, len(tc.tries))
			}
		})
	}
}

// A write to an audit file never opened is an error, not a silent drop.
func TestAWriteBeforeTheAuditFileOpensIsAnError(t *testing.T) {
	t.Cleanup(forgetAuditFile)
	forgetAuditFile()
	if _, err := (auditFile{}).Write([]byte("x\n")); !errors.Is(err, errNoAuditFile) {
		t.Errorf("a write before the open answered %v, want errNoAuditFile", err)
	}
}

// A read of `kubetower mcp` whose record is lost - the audit file's reopen
// failed after a rotation - is refused and said, never let through
// unrecorded, as docs/MCP.md promises.
func TestAnMCPReadWhoseRecordIsLostIsRefused(t *testing.T) {
	dir := startedIn(t)
	auditFiles.mu.Lock()
	file := auditFiles.file
	auditFiles.mu.Unlock()
	loseFile(t, file)

	var said []string
	logf := func(format string, args ...any) { said = append(said, fmt.Sprintf(format, args...)) }
	mcp := mcpgate.New(func() bool { return true }, mcpAuditLog(false), logf)
	reached := false
	served := mcp.Wrap(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		reached = true
		w.WriteHeader(http.StatusOK)
	}))
	req := httptest.NewRequest(http.MethodGet, "/api/c/prod/r/pods?namespace=web", nil)
	req.Header.Set(mcpgate.ToolHeader, "list_resources")
	req = req.WithContext(identity.With(req.Context(), identity.Who{Name: "operator", Method: identity.Launch, MCP: true}))
	got := httptest.NewRecorder()
	served.ServeHTTP(got, req)

	if reached {
		t.Fatal("a read of kubetower mcp went through with its audit record lost")
	}
	if got.Code != http.StatusServiceUnavailable || !strings.Contains(got.Body.String(), string(api.ProblemAccessUnreviewable)) {
		t.Errorf("the read was answered %d %s, want 503 %s", got.Code, got.Body.String(), api.ProblemAccessUnreviewable)
	}
	if !slices.ContainsFunc(said, func(line string) bool {
		return strings.Contains(line, "refused because its audit record could not be written") &&
			strings.Contains(line, auditFileName)
	}) {
		t.Errorf("the refusal was not said, naming the audit file: %q", said)
	}
	if info, err := os.Stat(filepath.Join(dir, auditFileName)); err != nil || !info.IsDir() {
		t.Errorf("the audit file's place changed under the test: %v, %v", info, err)
	}
}
