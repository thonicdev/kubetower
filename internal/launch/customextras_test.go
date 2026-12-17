package launch

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/thonicdev/kubetower/internal/cluster"
	"github.com/thonicdev/kubetower/internal/extras"
	"github.com/thonicdev/kubetower/internal/extras/custom"
	"github.com/thonicdev/kubetower/internal/statefile"
	"github.com/thonicdev/kubetower/internal/update"
)

const customFixture = `{"id":"up-board","name":"Up","version":"1.0.0","contract":1,
"sources":{"prometheus":[{"id":"up","query":"sum(up)"}]},
"views":[{"id":"now","title":"Targets up","widget":"value","source":"up"}]}`

// installed is a state directory holding one installed custom extra.
func installed(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if _, err := custom.Open(dir, t.Logf).Install([]byte(customFixture)); err != nil {
		t.Fatalf("Install: %v", err)
	}
	return dir
}

func captureStartupLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var said bytes.Buffer
	prev, flags := log.Writer(), log.Flags()
	log.SetOutput(&said)
	log.SetFlags(0)
	t.Cleanup(func() { log.SetOutput(prev); log.SetFlags(flags) })
	return &said
}

// **Nothing loads under the server profile**: no store, and the state
// directory is not read - here it is made unreadable, and nothing complains.
func TestNoCustomExtraUnderTheServerProfile(t *testing.T) {
	dir := installed(t)
	if err := os.WriteFile(filepath.Join(dir, custom.FileName), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	said := captureStartupLog(t)
	complaints := 0
	store := openCustomExtras(true, dir, func(string, ...any) { complaints++ })
	if store != nil {
		t.Fatalf("the server profile has a custom extras store: %+v", store)
	}
	if got := store.Load(); got != nil {
		t.Errorf("Load: %+v", got)
	}
	if complaints != 0 || strings.Contains(said.String(), "custom extra") {
		t.Errorf("the server profile read the custom extras: %d complaints, log %q", complaints, said.String())
	}
}

func TestTheDesktopLoadsItsCustomExtras(t *testing.T) {
	dir := installed(t)
	said := captureStartupLog(t)
	store := openCustomExtras(false, dir, t.Logf)
	all := store.Load()
	if len(all) != 1 || all[0].State != custom.StateActive || all[0].Manifest == nil {
		t.Fatalf("Load: %+v", all)
	}
	if !strings.Contains(said.String(), "custom extra up-board 1.0.0: active") {
		t.Errorf("the startup log does not say it: %q", said.String())
	}
}

func TestTheStartupLogCountsProposalsApart(t *testing.T) {
	dir := installed(t)
	next := strings.Replace(strings.Replace(customFixture, `"1.0.0"`, `"1.1.0"`, 1), "sum(up)", "sum(up) > 0", 1)
	if _, err := custom.Open(dir, t.Logf).Propose([]byte(next), custom.OriginClaude); err != nil {
		t.Fatal(err)
	}
	said := captureStartupLog(t)
	if all := openCustomExtras(false, dir, t.Logf).Load(); len(all) != 2 {
		t.Fatalf("Load: %+v", all)
	}
	for _, want := range []string{"custom extras: 1 installed, 1 proposed,", "custom extra up-board 1.1.0: review"} {
		if !strings.Contains(said.String(), want) {
			t.Errorf("the startup log does not say %q: %q", want, said.String())
		}
	}
}

func TestAModifiedCustomExtraIsSaidAtStartup(t *testing.T) {
	dir := installed(t)
	path := custom.Open(dir, t.Logf).ManifestPath("up-board", "1.0.0")
	if err := os.WriteFile(path, []byte(strings.Replace(customFixture, "sum(up)", "sum(up) > 0", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	said := captureStartupLog(t)
	if all := openCustomExtras(false, dir, t.Logf).Load(); len(all) != 1 || all[0].State != custom.StateModified {
		t.Fatalf("Load: %+v", all)
	}
	if !strings.Contains(said.String(), "custom extra up-board 1.0.0: modified (") {
		t.Errorf("the startup log does not say it: %q", said.String())
	}
}

// openProfile opens the custom extras through openCustomExtras, handing it
// the profile, and nothing else in this package opens a custom extras store:
// the nil under the server profile is the only way in.
func TestCustomExtrasAreOpenedThroughOpenCustomExtrasAlone(t *testing.T) {
	_, funcs := runSource(t)
	calls := callsTo(funcs["openProfile"], "openCustomExtras")
	if len(calls) != 1 {
		t.Fatalf("openProfile calls openCustomExtras %d times, want once", len(calls))
	}
	if arg, ok := calls[0].Args[0].(*ast.Ident); !ok || arg.Name != "inCluster" {
		t.Errorf("openCustomExtras is not handed openProfile's inCluster")
	}

	fset := token.NewFileSet()
	pkgs, err := parser.ParseDir(fset, ".", func(fi os.FileInfo) bool {
		return !strings.HasSuffix(fi.Name(), "_test.go")
	}, 0)
	if err != nil {
		t.Fatal(err)
	}
	var openers []string
	for _, pkg := range pkgs {
		for _, file := range pkg.Files {
			for _, decl := range file.Decls {
				fn, ok := decl.(*ast.FuncDecl)
				if !ok {
					continue
				}
				ast.Inspect(fn, func(n ast.Node) bool {
					sel, ok := n.(*ast.SelectorExpr)
					if !ok {
						return true
					}
					if pkgName, ok := sel.X.(*ast.Ident); ok && pkgName.Name == "custom" && sel.Sel.Name == "Open" {
						openers = append(openers, fn.Name.Name)
					}
					return true
				})
			}
		}
	}
	if len(openers) != 1 || openers[0] != "openCustomExtras" {
		t.Errorf("custom.Open is reached from %v, want openCustomExtras alone", openers)
	}
}

// openProfile itself, on the desktop: the extra installed in the state
// directory is loaded and said in the startup log.
func TestOpenProfileLoadsTheCustomExtras(t *testing.T) {
	dir := t.TempDir()
	state := filepath.Join(dir, "state")
	if _, err := custom.Open(state, t.Logf).Install([]byte(customFixture)); err != nil {
		t.Fatalf("Install: %v", err)
	}
	t.Setenv(extras.EnvExtras, "")
	t.Setenv("HOME", dir)
	t.Setenv(statefile.EnvDir, state)
	t.Setenv(update.EnvEnabled, "off")
	t.Setenv(cluster.EnvKubeconfig, writeContextKubeconfig(t, filepath.Join(dir, "kubeconfig"), "alpha"))
	said := captureStartupLog(t)

	p, err := openProfile(false)
	if err != nil {
		t.Fatalf("openProfile(false): %v", err)
	}
	if all := p.customExtras.Load(); len(all) != 1 || all[0].State != custom.StateActive {
		t.Errorf("the profile's custom extras: %+v", all)
	}
	if !strings.Contains(said.String(), "custom extra up-board 1.0.0: active") {
		t.Errorf("the startup log does not say it:\n%s", said.String())
	}
}

// **The server profile never reads a manifest placed in the state
// directory**: the generated custom extra (internal/extras/custom/testdata),
// proposed and accepted there, and the same manifest dropped by hand under a
// version nobody pinned. Every one of those paths is turned into a directory,
// which nobody reads as a file, root included, so a read would be a
// complaint; the desktop, over the same directory, complains.
func TestAManifestInTheStateDirectoryIsNeverReadUnderTheServerProfile(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "extras", "custom", "testdata", "generated-extra.json"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	store := custom.Open(dir, t.Logf)
	p, err := store.Propose(raw, custom.OriginClaude)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Accept(p.ID, p.Version, custom.Hash(raw)); err != nil {
		t.Fatal(err)
	}
	dropped := store.ManifestPath("apiserver-requests", "9.0.0")
	if err := os.MkdirAll(filepath.Dir(dropped), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dropped, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{filepath.Join(dir, custom.FileName), store.ManifestPath("apiserver-requests", "1.0.0"), dropped} {
		if err := os.Rename(path, path+".kept"); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(path, 0o700); err != nil {
			t.Fatal(err)
		}
		if _, err := os.ReadFile(path); err == nil {
			t.Fatalf("%s still reads as a file", path)
		}
	}

	said := captureStartupLog(t)
	complaints := 0
	if store := openCustomExtras(true, dir, func(string, ...any) { complaints++ }); store != nil || store.Load() != nil {
		t.Fatalf("the server profile has a custom extras store: %+v", store.Load())
	}
	if complaints != 0 || said.Len() != 0 {
		t.Errorf("the server profile read the state directory: %d complaints, log %q", complaints, said.String())
	}

	// The control: the desktop reads it, and the lock is noticed.
	complaints = 0
	if all := openCustomExtras(false, dir, func(string, ...any) { complaints++ }).Load(); len(all) != 0 || complaints == 0 {
		t.Errorf("the desktop over a locked state file: %+v, %d complaints", all, complaints)
	}
}

// On the desktop a state file that cannot be read is said at startup, once,
// and never counted as nothing installed.
func TestAnUnreadableStateFileIsSaidAtStartup(t *testing.T) {
	dir := installed(t)
	if err := os.WriteFile(filepath.Join(dir, custom.FileName), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	said := captureStartupLog(t)
	var complaints []string
	store := openCustomExtras(false, dir, func(format string, args ...any) {
		complaints = append(complaints, fmt.Sprintf(format, args...))
	})
	if store == nil || store.Unreadable() == nil {
		t.Fatalf("the store does not say its state file is unreadable: %v", store.Unreadable())
	}
	if len(complaints) != 1 || !strings.Contains(complaints[0], "cannot be read") {
		t.Errorf("complaints %q", complaints)
	}
	if strings.Contains(said.String(), "installed") {
		t.Errorf("the startup log counts an unreadable state file: %q", said.String())
	}
}
