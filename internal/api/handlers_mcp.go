package api

import (
	"errors"
	"net/http"
)

// MCPSettings is the Settings switch of `kubetower mcp`, the read-only MCP
// server a person's own assistant starts against this console.
type MCPSettings struct {
	// Available is whether this console offers it: the loopback desktop,
	// where `kubetower mcp` is handed its session. False under the server
	// profile, where no switch is drawn and the write is refused.
	Available bool `json:"available"`
	// Enabled is whether the switch is on. Off until the person turns it on.
	Enabled bool `json:"enabled"`
}

// MCPSettingsWrite turns the switch on or off.
type MCPSettingsWrite struct {
	Enabled *bool `json:"enabled"`
}

// MCPSwitch reads and sets the switch.
type MCPSwitch interface {
	MCPSettings() MCPSettings
	// SetMCPEnabled turns it on or off. ErrNotInProfile where it is not
	// available; ErrNotSaved for a change in effect that could not be kept;
	// ErrMCPStaysOff where it could not be turned on.
	SetMCPEnabled(on bool) (MCPSettings, error)
}

func (a *API) getMCPSettings(w http.ResponseWriter, _ *http.Request) {
	writeOK(w, a.deps.MCP.MCPSettings())
}

func (a *API) setMCPSettings(w http.ResponseWriter, r *http.Request) {
	var body MCPSettingsWrite
	if !decode(w, r, maxBody, &body) || !requireAll(w, "enabled", body.Enabled) {
		return
	}
	out, err := a.deps.MCP.SetMCPEnabled(*body.Enabled)
	if errors.Is(err, ErrMCPStaysOff) {
		WriteProblem(w, http.StatusInternalServerError, ProblemInternal, "Not changed",
			"The MCP server stays off: its file cannot be replaced")
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	consoleWrite(r, "the MCP server was turned %s", onOff(out.Enabled))
	writeOK(w, out)
}

func onOff(on bool) string {
	if on {
		return "on"
	}
	return "off"
}
