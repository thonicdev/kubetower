package terminal

import (
	"testing"

	"github.com/thonicdev/kubetower/extension"
)

func TestAToolsNameIsReadBackOnlyAsThisConsoleWritesIt(t *testing.T) {
	if p, ok := ToolsPurposeOf(ToolsName(extension.ToolsJVM)); !ok || p != extension.ToolsJVM {
		t.Errorf("a name written reads back %q, %v", p, ok)
	}
	for _, name := range []string{"kt-tools-proc-python-x", "kt-tools-proc-", "kt-tools--abcde", "kt-tools-proc", "kt-debug-abcde", "x-kt-tools-proc-a"} {
		if p, ok := ToolsPurposeOf(name); ok {
			t.Errorf("%s reads back %q", name, p)
		}
	}
}
