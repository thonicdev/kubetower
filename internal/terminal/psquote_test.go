package terminal

import "testing"

// Inside a PowerShell single-quoted literal the only escape is doubling the
// quote; without it the rest of a name is run as script.
func TestAQuoteCannotEndThePowerShellLiteral(t *testing.T) {
	if got := psQuote("it's here"); got != "'it''s here'" {
		t.Errorf("psQuote = %s, want 'it''s here'", got)
	}
}
