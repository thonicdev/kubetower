package cluster

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const notAKubeconfig = "contexts: [unclosed\n"

// A console on a computer opens whatever its kubeconfig files hold, and has
// their contexts once they read, without a restart.
func TestAWaitingManagerPicksUpItsFileWithoutARestart(t *testing.T) {
	for _, tc := range []struct {
		name string
		// start leaves the file at path as the console finds it.
		start   func(t *testing.T, path string)
		absent  bool
		problem bool
	}{
		{"no directory", func(*testing.T, string) {}, true, false},
		{"an empty directory", func(t *testing.T, path string) { mkdir(t, filepath.Dir(path)) }, true, false},
		{"a file that does not parse", func(t *testing.T, path string) {
			mkdir(t, filepath.Dir(path))
			put(t, path, notAKubeconfig)
		}, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), ".kube", "config")
			tc.start(t, path)
			if _, err := NewManager(path); err == nil {
				t.Fatal("NewManager accepted it: the container would start on an empty mount")
			}

			m := NewWaitingManager(path)
			var added []string
			m.OnAdded(func(names []string) { added = append(added, names...) })
			if got := m.Contexts(); len(got) != 0 || m.Known("alpha") {
				t.Fatalf("contexts %v at the start, want none", got)
			}
			file := m.Survey().Files[0]
			if file.Absent != tc.absent || (file.Problem != "") != tc.problem {
				t.Fatalf("surveyed absent=%v problem=%q", file.Absent, file.Problem)
			}
			if changed, err := m.ReloadIfChanged(); changed || err != nil {
				t.Fatalf("an unchanged file: changed=%v err=%v", changed, err)
			}

			mkdir(t, filepath.Dir(path))
			twoContexts(t, path, "alpha", "https://beta.example:6443")
			if changed, err := m.ReloadIfChanged(); !changed || err != nil {
				t.Fatalf("the file is there: changed=%v err=%v", changed, err)
			}
			if got := m.Contexts(); !slices.Equal(got, []string{"alpha", "beta"}) {
				t.Errorf("contexts %v, want alpha and beta", got)
			}
			if !slices.Equal(added, []string{"alpha", "beta"}) {
				t.Errorf("told of %v, want alpha and beta", added)
			}
		})
	}
}

// One file that does not parse does not take away the clusters of the others.
func TestAWaitingManagerUsesTheFilesThatRead(t *testing.T) {
	dir := t.TempDir()
	good, broken, missing := filepath.Join(dir, "good"), filepath.Join(dir, "broken"), filepath.Join(dir, "missing")
	twoContexts(t, good, "alpha", "https://beta.example:6443")
	put(t, broken, notAKubeconfig)
	m := NewWaitingManager(broken, good, missing)
	if got := m.Contexts(); !slices.Equal(got, []string{"alpha", "beta"}) {
		t.Fatalf("contexts %v, want those of the file that reads", got)
	}
	files := m.Survey().Files
	if files[0].Problem == "" || !files[1].Read() || !files[2].Absent {
		t.Errorf("surveyed %+v, want broken, read and absent", files)
	}
}

// With no context held, a broken file that is deleted is absent and no longer
// broken; a missing one written wrong is broken and no longer absent.
func TestAWaitingManagerFollowsWhatTheFileBecomes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config")
	put(t, path, notAKubeconfig)
	m := NewWaitingManager(path)

	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if _, err := m.ReloadIfChanged(); err == nil {
		t.Error("the only file gone was not said")
	}
	if file := m.Survey().Files[0]; !file.Absent || file.Problem != "" {
		t.Errorf("after the delete: %+v, want absent", file)
	}

	put(t, path, notAKubeconfig)
	if _, err := m.ReloadIfChanged(); err == nil {
		t.Error("a file that does not parse was not said")
	}
	if file := m.Survey().Files[0]; file.Absent || file.Problem == "" {
		t.Errorf("after the write: %+v, want a problem", file)
	}
}

func mkdir(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
}

func put(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// What a page shows of a file that does not read is its line and the parser's
// words, never what the file holds.
func TestWhyAFileDoesNotReadQuotesNothingOfIt(t *testing.T) {
	const secret = "hunter2"
	for _, tc := range []struct{ name, body, want string }{
		{"unclosed", "users:\n- name: [a\n  token: " + secret + "\n", "line "},
		{"an anchor", "users:\n- name: u\n  user:\n    password: *" + secret + "\n", ""},
		{"another kind", "apiVersion: v1\nkind: " + secret + "\n", ""},
		{"a wrong type", "apiVersion: v1\nkind: Config\nusers: " + secret + "\n", ""},
		{"not YAML", secret, "not a kubeconfig"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config")
			put(t, path, tc.body)
			file := NewWaitingManager(path).Survey().Files[0]
			if file.Problem == "" {
				t.Fatal("this file reads: the case proves nothing")
			}
			why := file.Why()
			t.Logf("%s: %s", tc.name, why)
			if why == "" || strings.Contains(why, secret) || !strings.HasPrefix(why, tc.want) {
				t.Errorf("why = %q, want %q… and nothing of the file", why, tc.want)
			}
		})
	}
}

// A cluster named in KT_READONLY_CLUSTERS is read-only as soon as its file is
// there, under each spelling of its name, and is no longer said to match nothing.
func TestAWaitingManagerMarksReadOnlyAClusterThatArrivesLater(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".kube", "config")
	m := NewWaitingManager(path)
	marks := newReadOnly("alpha,"+MakeDNSFriendly(theARN)+",typo", m.Resolve, m.Contexts, func(string, ...any) {})
	if got := marks.Unmatched(); len(got) != 3 {
		t.Fatalf("unmatched %v with no kubeconfig, want all three", got)
	}

	body, err := os.ReadFile(kubeconfigWithContexts(t, "https://127.0.0.1:6443", "", "alpha", "beta", theARN))
	if err != nil {
		t.Fatal(err)
	}
	mkdir(t, filepath.Dir(path))
	put(t, path, string(body))
	if changed, err := m.ReloadIfChanged(); !changed || err != nil {
		t.Fatalf("ReloadIfChanged: changed=%v err=%v", changed, err)
	}

	for name, want := range map[string]bool{"alpha": true, theARN: true, MakeDNSFriendly(theARN): true, "beta": false} {
		if got := marks.Has(name); got != want {
			t.Errorf("%s read-only %v, want %v", name, got, want)
		}
	}
	if got := marks.Unmatched(); !slices.Equal(got, []string{"typo"}) {
		t.Errorf("unmatched %v, want the typo alone", got)
	}
}
