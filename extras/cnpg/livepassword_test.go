package cnpg

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Every role the live suites create, and log in as, takes its password from
// livePassword (#744): where CI draws a password, no role's is its own name,
// so none - kt_su, a superuser, least of all - is a door anyone on the runner
// can open while the suites run. Read from the suites' own source, so a role
// created with a literal password fails here and not only on a shared runner.
func TestEveryLiveRoleTakesADerivedPassword(t *testing.T) {
	t.Setenv("KT_TEST_POSTGRES_PASSWORD", "drawn")
	for user, want := range map[string]string{"postgres": "drawn", "kt_su": "drawn-kt_su", "kt_app": "drawn-kt_app"} {
		if got := livePassword(user); got != want {
			t.Errorf("livePassword(%q) with a drawn password = %q, want %q", user, got, want)
		}
	}
	t.Setenv("KT_TEST_POSTGRES_PASSWORD", "")
	for user, want := range map[string]string{"postgres": "postgres", "kt_su": "kt_su"} {
		if got := livePassword(user); got != want {
			t.Errorf("livePassword(%q) for a local run = %q, want %q", user, got, want)
		}
	}

	files, err := filepath.Glob("*_live_test.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("no live suite found to read (%v)", err)
	}
	literal := regexp.MustCompile(`(?i)password\s+'[^']*'|password:\s*"[^"]*"`)
	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(raw), "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), "//") {
				continue
			}
			m := literal.FindString(line)
			dial := strings.Contains(line, "cfg.Password") || strings.Contains(line, "password: ")
			if (m != "" || dial) && !strings.Contains(line, "livePassword(") {
				t.Errorf("%s:%d sets a password that is not livePassword's: %s", file, i+1, strings.TrimSpace(line))
			}
		}
	}
}
