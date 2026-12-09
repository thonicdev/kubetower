package launch

import (
	"context"
	"fmt"
	"io"
	"log"
	"os"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/thonicdev/kubetower/internal/api"
	"github.com/thonicdev/kubetower/internal/audit"
	"github.com/thonicdev/kubetower/internal/auth"
	"github.com/thonicdev/kubetower/internal/mcp/mcpserver"
	"github.com/thonicdev/kubetower/internal/mcp/mcpswitch"
	"github.com/thonicdev/kubetower/internal/statefile"
)

// `kubetower mcp`, and the console's half of it.
//
// The command is internal/mcp/mcpserver; the session it reads with is handed over
// by the same mutual handoff a second launch uses (internal/auth), so it exists
// exactly where that handoff does: the loopback desktop. The console mints one
// only while the Settings switch is on, and internal/mcp/mcpgate holds it to reads.

// mcpSettings is api.MCPSwitch: the switch, where it is available.
type mcpSettings struct {
	store *mcpswitch.Store
}

func (m mcpSettings) MCPSettings() api.MCPSettings {
	if m.store == nil {
		return api.MCPSettings{}
	}
	return api.MCPSettings{Available: true, Enabled: m.store.Enabled()}
}

func (m mcpSettings) SetMCPEnabled(on bool) (api.MCPSettings, error) {
	if m.store == nil {
		return api.MCPSettings{}, fmt.Errorf("%w: kubetower mcp reaches the desktop console on this machine only",
			api.ErrNotInProfile)
	}
	if err := m.store.Set(on); err != nil {
		return m.MCPSettings(), fmt.Errorf("%w: %v", api.ErrNotSaved, err)
	}
	return m.MCPSettings(), nil
}

// wireMCP is the switch, read from the state directory, wherever the front
// door takes handoffs (the loopback desktop); elsewhere a switch that is not
// available, and no MCP code is ever minted.
func wireMCP(front *auth.Auth) api.MCPSwitch {
	if !front.AcceptsHandoffs() {
		return mcpSettings{}
	}
	store := mcpswitch.New(statefile.Dir(), logf)
	front.AllowMCP(store.Enabled)
	front.RevokeMCPSessions(store.OffAt)
	return mcpSettings{store: store}
}

// mcpOn is what internal/mcp/mcpgate reads the switch through: available and on.
func mcpOn(sw api.MCPSwitch) func() bool {
	return func() bool {
		if sw == nil {
			return false
		}
		s := sw.MCPSettings()
		return s.Available && s.Enabled
	}
}

// mcpAuditLog is where the records of `kubetower mcp`'s requests go: the
// process log on the desktop, one JSON object per line among its other lines,
// where the records of the console's own acts go too (auditLog), and where the
// audit view reads them back (auditview.go). Unlike those, a record of
// `kubetower mcp` refuses the read it is about when it cannot be written. Its file never
// fails a write (logfile.go), so a record that cannot be written there refuses
// the read rather than passing silently. Nowhere under the server profile,
// where no MCP session is ever handed.
func mcpAuditLog(inCluster bool) *audit.Log {
	if inCluster {
		return nil
	}
	return audit.New(processLog{})
}

// processLog writes to wherever the standard logger writes now: the log file
// once startLog has pointed it there.
type processLog struct{}

func (processLog) Write(p []byte) (int, error) { return log.Writer().Write(p) }

// runMCP is `kubetower mcp`: the MCP server on this process's standard input
// and output, until the assistant that started it closes them.
//
// Nothing else is written to standard output, which carries the protocol;
// what this process has to say goes to standard error.
func runMCP(ctx context.Context, in io.ReadCloser, out io.WriteCloser) error {
	log.SetOutput(os.Stderr)
	console := mcpserver.NewConsole(findConsole)
	server := mcpserver.NewServer(console, version)
	return server.Run(ctx, &mcp.IOTransport{Reader: in, Writer: out})
}

// findConsole is the running console's address and this account's launcher
// secret, as a second launch finds them (instanceAddress, launcherSecret). It
// never resolves a name and never reads a kubeconfig.
func findConsole() (addr, secret string, err error) {
	addr, err = instanceAddress(envOr("KT_LISTEN", defaultListen))
	if err != nil {
		return "", "", err
	}
	secret, err = launcherSecret(false)
	if err != nil {
		return "", "", err
	}
	return addr, secret, nil
}
