// Package updatertest builds executables for the tests of what an update or an
// install sets aside. **Tests only.**
package updatertest

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The module and the package a release is built from.
const (
	Module  = "github.com/thonicdev/kubetower"
	Command = "cmd/kubetower"
)

// Build links a small program for goos as command of module, with the flags a
// release is linked with unless flags are given, and returns its bytes. With KubeTower's own Module
// and Command it carries the build information of a KubeTower executable, at a
// fraction of its size.
func Build(t testing.TB, goos, module, command string, flags ...string) []byte {
	t.Helper()
	// Nothing imported, so only the runtime is linked.
	return BuildSource(t, goos, module, command, "package main\n\nfunc main() {}\n", flags...)
}

// BuildSource is Build for the main.go given.
func BuildSource(t testing.TB, goos, module, command, source string, flags ...string) []byte {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, filepath.FromSlash(command))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for path, body := range map[string]string{
		filepath.Join(root, "go.mod"): "module " + module + "\n\ngo 1.26.0\n",
		filepath.Join(dir, "main.go"): source,
	} {
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if len(flags) == 0 {
		flags = []string{"-trimpath", "-ldflags", "-s -w"}
	}
	out := filepath.Join(root, "built")
	cmd := exec.Command("go", append(append([]string{"build", "-o", out}, flags...), "./"+command)...)
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "GOOS="+goos, "GOARCH=amd64", "CGO_ENABLED=0", "GOWORK=off", "GOFLAGS=", "GOTOOLCHAIN=local")
	if said, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("building a %s executable of %s: %v\n%s", goos, module, err, strings.TrimSpace(string(said)))
	}
	built, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	return built
}

// KubeTower is what a release's executable for goos looks like.
func KubeTower(t testing.TB, goos string) []byte {
	t.Helper()
	return Build(t, goos, Module, Command)
}
