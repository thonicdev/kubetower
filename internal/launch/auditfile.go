package launch

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"github.com/thonicdev/kubetower/internal/statefile"
)

// The desktop's audit records are kept in a file of their own, `audit.log`
// beside `kubetower.log` in the state directory, and nothing but the audit
// logs writes there (auditLog, mcpAuditLog).
//
// Not the process log: it runs without a prefix (log.SetFlags(0)), so any
// text logged with a newline in it - an API server's or a Prometheus's error
// message - would begin a line of its own, and a line shaped as a record
// would be read back by the audit view as an act that never happened. In a
// file only the records are written to, every line is one json.Marshal made,
// and the structure is the escaping.
//
// The same discipline as the process log: set aside as `audit.log.1` once it
// reaches logSizeCap, at start and while the process runs (logFile), one
// previous generation kept. Under the server profile there is no such file:
// the records go to stdout (auditLog).

const auditFileName = "audit.log"

// auditFiles is the file the desktop's records go to, once startLog has
// opened it, and what became of opening it.
var auditFiles struct {
	mu     sync.Mutex
	file   *logFile
	err    error
	opened bool
}

// errNoAuditFile is the records' file never opened in this process.
var errNoAuditFile = errors.New("the audit file was not opened")

// openAuditFile opens the records' file in dir, setting the previous
// generation aside first when it is large enough. A failure is kept and
// answered by auditFileState, so the audit view says the records could not be
// kept rather than that there are none.
func openAuditFile(dir string) (string, error) {
	path := filepath.Join(dir, auditFileName)
	auditFiles.mu.Lock()
	defer auditFiles.mu.Unlock()
	if auditFiles.file != nil {
		_ = auditFiles.file.Close()
	}
	auditFiles.file, auditFiles.err, auditFiles.opened = nil, nil, true
	err := os.MkdirAll(dir, statefile.DirPerm)
	if err == nil {
		rotate(path)
		auditFiles.file, err = openLogFile(path, logSizeCap)
	}
	if err == nil {
		// A record that does not reach the file is an error, never a quiet
		// success: it is what refuses a read of `kubetower mcp` (logFile).
		auditFiles.file.strict = true
	}
	if err != nil {
		auditFiles.err = fmt.Errorf("%s could not be opened: %w", auditFileName, err)
		return "", auditFiles.err
	}
	return path, nil
}

// auditFileState is nil while the records' file is open, and why it is not
// otherwise.
func auditFileState() error {
	auditFiles.mu.Lock()
	defer auditFiles.mu.Unlock()
	switch {
	case !auditFiles.opened:
		return errNoAuditFile
	case auditFiles.err != nil:
		return auditFiles.err
	}
	return nil
}

// auditFile writes to the records' file. A write before it is open, after
// opening it failed, or that does not reach it (a rotation whose reopen
// failed: the file is strict) is an error: a record of `kubetower mcp` then
// refuses its read, and the desktop's own records are dropped (desktopSink).
type auditFile struct{}

func (auditFile) Write(p []byte) (int, error) {
	auditFiles.mu.Lock()
	file, err := auditFiles.file, auditFiles.err
	if !auditFiles.opened {
		err = errNoAuditFile
	}
	auditFiles.mu.Unlock()
	if file == nil {
		return 0, err
	}
	return file.Write(p)
}
