package launch

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

// TestTheLogGoesBesideTheRestOfTheState. One directory for what this console
// keeps, so "where did it go" has one answer — and so that the operator being
// asked to mount a volume at it is mounting the log too.
func TestTheLogGoesBesideTheRestOfTheState(t *testing.T) {
	dir := stateDir(t)
	previous := log.Writer()
	t.Cleanup(func() { log.SetOutput(previous) })

	path, file := logToFile()
	if path == "" {
		t.Fatal("logToFile could not open a file in a directory it had just been given")
	}
	// Closed here and not in the process: main() holds this open for its whole
	// life, which is right there and makes the temporary directory undeletable
	// on Windows here.
	t.Cleanup(func() { _ = file.Close() })
	if filepath.Dir(path) != dir {
		t.Errorf("the log went to %s, not to the state directory %s", path, dir)
	}

	log.Printf("a line that must survive")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading the log: %v", err)
	}
	if !strings.Contains(string(raw), "a line that must survive") {
		t.Error("logToFile returned a path but the logger is not writing to it")
	}
	// Stamped, because a file accumulating across launches with nothing marking
	// the boundaries reads as one long run.
	if !strings.Contains(string(raw), "kubetower") {
		t.Error("the log carries no version stamp, so a reader cannot tell which build wrote it")
	}
}

// TestTheLogReachesTheTerminalAsWellAsTheFile.
//
// Two channels, not one: the terminal and the file are not alternatives,
// because on a macOS `.app` launch the flag that would decide between them is
// a hardcoded `true`. And the terminal half must not be lost: the container's
// whole debugging channel is `docker compose logs`, and a
// log that moved into a file inside the container would take it away.
//
// The order is asserted too, at the end. `io.MultiWriter` stops at the first
// writer that errors and does not continue down the list, so stderr placed first
// takes the file's copy of every later line with it the moment the pipe on the
// other end goes.
func TestTheLogReachesTheTerminalAsWellAsTheFile(t *testing.T) {
	stateDir(t)
	previous := log.Writer()
	t.Cleanup(func() { log.SetOutput(previous) })
	withConsole(t, true)

	var path string
	var file *logFile
	terminal := capturingStderr(t, func() {
		path, file = logToFile()
		if path == "" {
			t.Error("logToFile could not open a file in a directory it had just been given")
			return
		}
		log.Printf("a line the operator is watching for")
	})
	if t.Failed() {
		return
	}
	t.Cleanup(func() { _ = file.Close() })

	if !strings.Contains(terminal, "a line the operator is watching for") {
		t.Error("the log no longer reaches stderr once it has a file. In the container that is " +
			"`docker compose logs`, which is the channel this whole project is debugged " +
			"through, and it would go silent with nothing saying so")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading the log: %v", err)
	}
	if !strings.Contains(string(raw), "a line the operator is watching for") {
		t.Error("the log did not reach the file although a console was reported. That is the " +
			"macOS case: a .app launched from the Finder has an ordinary stderr going nowhere, " +
			"so the file is the only copy there is")
	}

	source, err := os.ReadFile("logfile.go")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(source), "io.MultiWriter(file, os.Stderr)") {
		t.Error("the tee no longer writes to the file first. io.MultiWriter stops at the first " +
			"writer that errors, so a stderr that has gone away — a broken pipe after " +
			"`kubetower | head` — silently ends the file's copy of the log as well")
	}
}

// TestNothingGatesTheLogOnThereBeingNoConsole.
//
// A source assertion, because `main` is not callable from a test and the whole
// of the property is where the call sits. The bug it keeps out: `if
// !consoleAttached { logToFile() }` reads as careful and is Windows-only
// reasoning — off Windows that flag is a hardcoded `true`, so a macOS `.app`
// and a Linux `.desktop` launch, both of which have exactly the discarded
// stderr the gate exists for, would get no log at all.
func TestNothingGatesTheLogOnThereBeingNoConsole(t *testing.T) {
	source, err := os.ReadFile("run.go")
	if err != nil {
		t.Fatal(err)
	}
	text := string(source)

	if !strings.Contains(text, "logToFile()") {
		t.Fatal("logToFile is gone from run.go")
	}
	if strings.Contains(text, "if !consoleAttached") {
		t.Error("run.go opens the log only when it believes there is no console. That belief " +
			"is a hardcoded true off Windows, so a .app opened from the Finder and a .desktop " +
			"entry opened from a menu — the two launches with no terminal that are not Windows " +
			"— write every diagnostic to a discarded stderr and leave no file behind")
	}
}

// TestTheLogIsSetAsideRatherThanGrowingForever.
//
// A desktop application left open for a week must not fill a disk, and the run
// *before* the one that misbehaved is routinely the interesting one — which is
// the argument for one generation rather than none or many.
func TestTheLogIsSetAsideRatherThanGrowingForever(t *testing.T) {
	dir := stateDir(t)
	previous := log.Writer()
	t.Cleanup(func() { log.SetOutput(previous) })

	path := filepath.Join(dir, logFileName)
	if err := os.WriteFile(path, make([]byte, logSizeCap+1), 0o600); err != nil {
		t.Fatal(err)
	}
	got, file := logToFile()
	if got != path {
		t.Fatalf("logToFile returned %q, want %q", got, path)
	}
	t.Cleanup(func() { _ = file.Close() })

	if _, err := os.Stat(path + ".1"); err != nil {
		t.Errorf("an oversized log was not set aside: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("no new log was opened: %v", err)
	}
	if info.Size() > logSizeCap {
		t.Error("the log was reopened onto the oversized file rather than a fresh one")
	}
}

// TestAnUnwritableStateDirectoryDoesNotStopTheConsole. The log is how you find
// out what went wrong; it is not a thing that must go right. Refusing to start
// because a log file could not be opened trades a diagnosable console for none.
func TestAnUnwritableStateDirectoryDoesNotStopTheConsole(t *testing.T) {
	previous := log.Writer()
	t.Cleanup(func() { log.SetOutput(previous) })

	// A path whose parent is a *file*, so neither MkdirAll nor OpenFile can win.
	blocker := filepath.Join(t.TempDir(), "not-a-directory")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("KT_STATE_DIR", filepath.Join(blocker, "state"))

	if path, file := logToFile(); path != "" {
		_ = file.Close()
		t.Errorf("logToFile claimed %q under a file, which cannot be a directory", path)
	}
}

// TestTheLogStaysUnderItsCapWhileItRuns. Rotation at start-up alone would leave
// a process that runs for weeks with a log bounded by nothing; the writer
// itself sets the file aside when the next line would pass the cap.
func TestTheLogStaysUnderItsCapWhileItRuns(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, logFileName)
	const capBytes = 1 << 10
	file, err := openLogFile(path, capBytes)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = file.Close() })

	// 100 KiB from several goroutines at once, as the log package writes.
	line := []byte(strings.Repeat("x", 99) + "\n")
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 128; i++ {
				if n, err := file.Write(line); err != nil || n != len(line) {
					t.Errorf("write: %d, %v", n, err)
					return
				}
			}
		}()
	}
	wg.Wait()

	for _, name := range []string{path, path + ".1"} {
		info, err := os.Stat(name)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if info.Size() > capBytes {
			t.Errorf("%s holds %d bytes, past the cap of %d", name, info.Size(), capBytes)
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Errorf("the directory holds %d files, want the log and one .1", len(entries))
	}
}

// TestAFailedRotationKeepsLoggingAndTheBound. A rename that cannot happen
// starts the file again rather than letting it grow or stopping the log.
func TestAFailedRotationKeepsLoggingAndTheBound(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, logFileName)
	// A non-empty directory where the previous generation goes: no rename
	// onto it can succeed.
	if err := os.MkdirAll(filepath.Join(path+".1", "held"), 0o700); err != nil {
		t.Fatal(err)
	}
	const capBytes = 1 << 10
	file, err := openLogFile(path, capBytes)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = file.Close() })

	for i := 0; i < 100; i++ {
		if _, err := file.Write([]byte(strings.Repeat("y", 99) + "\n")); err != nil {
			t.Fatalf("a write failed once rotation could not rename: %v", err)
		}
	}
	if _, err := file.Write([]byte("the last line\n")); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) > capBytes {
		t.Errorf("the log holds %d bytes, past the cap of %d", len(raw), capBytes)
	}
	if !strings.HasSuffix(string(raw), "the last line\n") {
		t.Error("the log stopped taking lines once a rotation failed")
	}
}

// TestALineLongerThanTheCapIsClipped. The bound holds for every write, not
// only for ordinary lines.
func TestALineLongerThanTheCapIsClipped(t *testing.T) {
	path := filepath.Join(t.TempDir(), logFileName)
	file, err := openLogFile(path, 64)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = file.Close() })
	long := []byte(strings.Repeat("z", 200))
	if n, err := file.Write(long); err != nil || n != len(long) {
		t.Fatalf("write: %d, %v", n, err)
	}
	if info, err := os.Stat(path); err != nil || info.Size() > 64 {
		t.Errorf("a long line took the log past its cap: %v, %v", info, err)
	}
}

// loseFile puts l in the state a rotation leaves it in when its reopen fails:
// no file held, and a path that cannot be opened again (a directory stands
// there), so the next write's reopen fails too.
func loseFile(t *testing.T, l *logFile) {
	t.Helper()
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.file != nil {
		_ = l.file.Close()
		l.file = nil
	}
	if err := os.Remove(l.path); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if err := os.Mkdir(l.path, 0o700); err != nil {
		t.Fatal(err)
	}
}

// TestALostFileStopsOnlyAStrictLog. The process log, whose file is lost,
// still reports success, so the stderr behind it in the tee keeps every
// line. A strict log - the audit file's - reports the loss, so its record
// is known not to have been kept.
func TestALostFileStopsOnlyAStrictLog(t *testing.T) {
	dir := t.TempDir()

	plain, err := openLogFile(filepath.Join(dir, logFileName), 1<<10)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = plain.Close() })
	loseFile(t, plain)
	var stderr bytes.Buffer
	if _, err := io.MultiWriter(plain, &stderr).Write([]byte("a line\n")); err != nil {
		t.Fatalf("the process log failed once its file was lost: %v", err)
	}
	if stderr.String() != "a line\n" {
		t.Errorf("stderr got %q behind a lost process log file, want the line", stderr.String())
	}

	strict, err := openLogFile(filepath.Join(dir, auditFileName), 1<<10)
	if err != nil {
		t.Fatal(err)
	}
	strict.strict = true
	t.Cleanup(func() { _ = strict.Close() })
	if n, err := strict.Write([]byte("kept\n")); err != nil || n != 5 {
		t.Fatalf("a strict write to a working file answered %d, %v", n, err)
	}
	if n, err := strict.Write([]byte(strings.Repeat("z", 2<<10))); err == nil || n != 0 {
		t.Errorf("a strict write past the cap answered %d, %v, want nothing written and an error", n, err)
	}
	if raw, err := os.ReadFile(strict.path); err != nil || string(raw) != "kept\n" {
		t.Errorf("a strict write past the cap left the file holding %q (%v), want it untouched", raw, err)
	}
	loseFile(t, strict)
	n, err := strict.Write([]byte("lost\n"))
	if err == nil || n != 0 {
		t.Errorf("a strict write to a lost file answered %d, %v, want nothing written and an error", n, err)
	}
	// The error carries why the file could not be reopened, not a bare
	// "did not take the record".
	var opened *fs.PathError
	if !errors.As(err, &opened) {
		t.Errorf("a strict write to a lost file answered %v, which does not say why the reopen failed", err)
	}
	_ = strict.Close()
	if n, err := strict.Write([]byte("late\n")); err == nil || n != 0 {
		t.Errorf("a strict write after Close answered %d, %v, want an error", n, err)
	}
}

// TestAStrictFileIsNeverEmptiedByAFailedRotation. When the rename that sets
// a full file aside fails, the process log starts again from empty to keep
// its bound; an audit file must not, since its records are the audit. The
// write is refused instead, and the file keeps what it held.
func TestAStrictFileIsNeverEmptiedByAFailedRotation(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a read-only directory does not stop a rename on Windows")
	}
	if os.Getuid() == 0 {
		t.Skip("root renames in a read-only directory")
	}
	dir := t.TempDir()
	strict, err := openLogFile(filepath.Join(dir, auditFileName), 16)
	if err != nil {
		t.Fatal(err)
	}
	strict.strict = true
	t.Cleanup(func() { _ = strict.Close() })
	if _, err := strict.Write([]byte("0123456789\n")); err != nil {
		t.Fatal(err)
	}

	// The directory read-only: the file can still be written, but not set
	// aside.
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })

	n, err := strict.Write([]byte("abcdefghij\n"))
	if err == nil || n != 0 {
		t.Errorf("a strict write whose rotation failed answered %d, %v, want nothing written and an error", n, err)
	}
	var renamed *os.LinkError
	if !errors.As(err, &renamed) {
		t.Errorf("the refusal %v does not say the file could not be set aside", err)
	}
	if raw, err := os.ReadFile(strict.path); err != nil || string(raw) != "0123456789\n" {
		t.Errorf("a failed rotation left the audit file holding %q (%v), want its record kept", raw, err)
	}
	if n, err := strict.Write([]byte("klmnopqrst\n")); err == nil || n != 0 {
		t.Errorf("the next strict write answered %d, %v, want it refused while the file cannot be set aside", n, err)
	}
}

// The current generation held open as Settings › Audit holds it, across the
// write that sets it aside: no record is lost, neither from the files nor from
// what the reader reads. Only Windows can refuse to rename an open file, so on
// another system this says nothing of that refusal.
func TestAGenerationReadDuringItsRotationLosesNoRecord(t *testing.T) {
	path := filepath.Join(t.TempDir(), auditFileName)
	strict, err := openLogFile(path, 16)
	if err != nil {
		t.Fatal(err)
	}
	strict.strict = true
	t.Cleanup(func() { _ = strict.Close() })
	if _, err := strict.Write([]byte("0123456789\n")); err != nil {
		t.Fatal(err)
	}
	reader, err := openShared(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = reader.Close() }()

	if n, err := strict.Write([]byte("abcdefghij\n")); err != nil || n != 11 {
		t.Fatalf("a write that rotates a file being read answered %d, %v, want it written", n, err)
	}
	if raw, err := io.ReadAll(reader); err != nil || string(raw) != "0123456789\n" {
		t.Errorf("the reader read %q (%v) across the rotation, want the record it had opened", raw, err)
	}
	for name, want := range map[string]string{path + ".1": "0123456789\n", path: "abcdefghij\n"} {
		if raw, err := os.ReadFile(name); err != nil || string(raw) != want {
			t.Errorf("%s holds %q (%v), want %q", filepath.Base(name), raw, err, want)
		}
	}
}

// A rename refused for a moment - on Windows, while Settings › Audit or an
// antivirus holds the file - is tried again, and the strict file rotates
// rather than refusing every later read of `kubetower mcp`.
func TestARotationTriesAHeldRenameAgain(t *testing.T) {
	dir := t.TempDir()
	strict, err := openLogFile(filepath.Join(dir, auditFileName), 16)
	if err != nil {
		t.Fatal(err)
	}
	strict.strict = true
	t.Cleanup(func() { _ = strict.Close() })
	if _, err := strict.Write([]byte("0123456789\n")); err != nil {
		t.Fatal(err)
	}

	// Held for three tries: a reader that lets go within ~60 ms.
	const held = 3
	tries := 0
	setAside = func(from, to string) error {
		tries++
		if tries <= held {
			return &os.LinkError{Op: "rename", Old: from, New: to, Err: errors.New("the file is held by another process")}
		}
		return os.Rename(from, to)
	}
	t.Cleanup(func() { setAside = os.Rename })

	if n, err := strict.Write([]byte("abcdefghij\n")); err != nil || n != 11 {
		t.Fatalf("a strict write whose rename was held %d times answered %d, %v, want it rotated and written", held, n, err)
	}
	if tries != held+1 {
		t.Errorf("the rename was tried %d times, want %d", tries, held+1)
	}
	if raw, err := os.ReadFile(strict.path + ".1"); err != nil || string(raw) != "0123456789\n" {
		t.Errorf("the previous generation holds %q (%v), want the first record", raw, err)
	}
	if raw, err := os.ReadFile(strict.path); err != nil || string(raw) != "abcdefghij\n" {
		t.Errorf("the file holds %q (%v), want the second record", raw, err)
	}
}
