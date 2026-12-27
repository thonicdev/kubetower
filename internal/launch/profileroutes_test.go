package launch

import "testing"

// TestEveryKnownArgumentIsKnownToTheDiagnostics guards a list that drifts in
// silence.
//
// `main`'s switch and `argvNote`'s map are the same vocabulary written twice. A
// flag added to one and missed in the other is reported as an argument nobody
// recognizes — in the one document somebody reads when the console is behaving
// oddly, which is the worst place for a wrong answer.
func TestEveryKnownArgumentIsKnownToTheDiagnostics(t *testing.T) {
	for _, spelling := range []string{"--incluster", "-incluster", "incluster"} {
		if got := argvNote([]string{spelling}); got != spelling {
			t.Errorf("argvNote(%q) = %q, want the argument itself.\n"+
				"An argument main understands and diagnostics does not is counted as unrecognized.",
				spelling, got)
		}
	}
}
