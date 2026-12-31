package cluster

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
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

// A file that stays broken holds back none of the others: what is written,
// repaired or edited beside it is followed without a restart. One that has just
// broken keeps what it gave.
func TestAFileThatStaysBrokenHoldsBackNoOther(t *testing.T) {
	const alpha, moved, gamma = "https://alpha.invalid", "https://moved.invalid", "https://gamma.invalid"
	for _, tc := range []struct {
		name string
		// third is the third file at the start, "" for none.
		third string
		act   func(t *testing.T, good, third string)
		want  []string
		host  string
	}{
		{"another broken file is repaired", notAKubeconfig, func(t *testing.T, _, third string) {
			writeKubeconfigAt(t, third, map[string]string{"gamma": gamma})
		}, []string{"alpha", "gamma"}, alpha},
		{"a missing file is written", "", func(t *testing.T, _, third string) {
			writeKubeconfigAt(t, third, map[string]string{"gamma": gamma})
		}, []string{"alpha", "gamma"}, alpha},
		{"a missing file is written broken", "", func(t *testing.T, good, third string) {
			put(t, third, notAKubeconfig)
			writeKubeconfigAt(t, good, map[string]string{"alpha": alpha, "beta": alpha})
		}, []string{"alpha", "beta"}, alpha},
		{"a context moves to another server", "", func(t *testing.T, good, _ string) {
			writeKubeconfigAt(t, good, map[string]string{"alpha": moved})
		}, []string{"alpha"}, moved},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			good, broken, third := filepath.Join(dir, "good"), filepath.Join(dir, "broken"), filepath.Join(dir, "third")
			writeKubeconfigAt(t, good, map[string]string{"alpha": alpha})
			put(t, broken, notAKubeconfig)
			if tc.third != "" {
				put(t, third, tc.third)
			}
			m := NewWaitingManager(good, broken, third)
			if before, err := m.Client("alpha"); err != nil || before.Config.Host != alpha {
				t.Fatalf("alpha at the start: %v", err)
			}

			tc.act(t, good, third)
			if changed, err := m.ReloadIfChanged(); !changed || err == nil {
				t.Fatalf("changed=%v err=%v, want the change and the broken file said", changed, err)
			}
			if got := m.Contexts(); !slices.Equal(got, tc.want) {
				t.Errorf("contexts %v, want %v", got, tc.want)
			}
			if after, err := m.Client("alpha"); err != nil || after.Config.Host != tc.host {
				t.Errorf("alpha is not asked at %s: %v", tc.host, err)
			}
			files := m.Survey().Files
			if files[1].Problem == "" || files[2].Read() != slices.Contains(tc.want, "gamma") {
				t.Errorf("surveyed %+v", files)
			}
			if changed, err := m.ReloadIfChanged(); changed || err != nil {
				t.Errorf("nothing changed since: changed=%v err=%v", changed, err)
			}
		})
	}
}

// A context added to a file, then taken out of it, beside one that stays
// broken; then the file breaks too, and what it gave stays.
func TestAnEditBesideABrokenFileIsFollowedUntilTheFileBreaksToo(t *testing.T) {
	const server = "https://alpha.invalid"
	dir := t.TempDir()
	good, broken, third := filepath.Join(dir, "good"), filepath.Join(dir, "broken"), filepath.Join(dir, "third")
	writeKubeconfigAt(t, good, map[string]string{"alpha": server})
	put(t, broken, notAKubeconfig)
	m := NewWaitingManager(good, broken, third)
	var added []string
	m.OnAdded(func(names []string) { added = append(added, names...) })

	for _, want := range [][]string{{"alpha", "beta"}, {"alpha"}, {"alpha", "beta"}} {
		servers := map[string]string{}
		for _, name := range want {
			servers[name] = server
		}
		writeKubeconfigAt(t, good, servers)
		if changed, err := m.ReloadIfChanged(); !changed || err == nil {
			t.Fatalf("changed=%v err=%v", changed, err)
		}
		if got := m.Contexts(); !slices.Equal(got, want) {
			t.Fatalf("contexts %v, want %v", got, want)
		}
	}
	if !slices.Equal(added, []string{"beta", "beta"}) {
		t.Errorf("told of %v, want beta each time it came", added)
	}

	put(t, good, notAKubeconfig)
	writeKubeconfigAt(t, third, map[string]string{"gamma": server})
	if changed, err := m.ReloadIfChanged(); changed || err == nil {
		t.Fatalf("a file that has just broken: changed=%v err=%v", changed, err)
	}
	if got := m.Contexts(); !slices.Equal(got, []string{"alpha", "beta"}) {
		t.Errorf("contexts %v, want what the file gave", got)
	}
	// The same with the file gone, and none left that reads.
	if err := errors.Join(os.Remove(good), os.Remove(third)); err != nil {
		t.Fatal(err)
	}
	if changed, err := m.ReloadIfChanged(); changed || err == nil {
		t.Fatalf("no file reads any more: changed=%v err=%v", changed, err)
	}
	if got := m.Contexts(); !slices.Equal(got, []string{"alpha", "beta"}) {
		t.Errorf("contexts %v, want what the file gave", got)
	}
}

// A file cut short while the others are merged is read again, beside a broken
// one too: the merge applied is that of the bytes recorded.
func TestAFileCutShortBesideABrokenOneIsReadAgain(t *testing.T) {
	dir := t.TempDir()
	good, broken := filepath.Join(dir, "good"), filepath.Join(dir, "broken")
	writeKubeconfigAt(t, good, map[string]string{"alpha": "https://alpha.invalid"})
	put(t, broken, notAKubeconfig)
	m := NewWaitingManager(good, broken)
	writeKubeconfigAt(t, good, map[string]string{"alpha": "https://alpha.invalid", "beta": "https://beta.invalid"})
	whole, err := os.ReadFile(good)
	if err != nil {
		t.Fatal(err)
	}
	reads := 0
	m.betweenReads = func() {
		reads++
		switch reads {
		case 2: // The first is the merge of every file, which the broken one ends.
			put(t, good, "")
		case 3:
			put(t, good, string(whole))
		}
	}
	if changed, err := m.ReloadIfChanged(); !changed || err == nil || reads != 4 {
		t.Fatalf("changed=%v err=%v after %d reads", changed, err, reads)
	}
	if got := m.Contexts(); !slices.Equal(got, []string{"alpha", "beta"}) {
		t.Errorf("contexts %v, want alpha and beta", got)
	}
}

// The log says that the previous kubeconfig stays only when one does.
func TestTheLogSaysWhetherThePreviousKubeconfigStays(t *testing.T) {
	for _, tc := range []struct {
		name  string
		start string
		want  string
	}{
		{"none before", "", "kubeconfig changed: only the files that read are used, 0 context(s): "},
		{"one before", "apiVersion: v1\nkind: Config\nclusters: [{name: a, cluster: {server: 'https://a.invalid'}}]\ncontexts: [{name: a, context: {cluster: a}}]\n",
			"kubeconfig changed and could not be read, the previous one stays: "},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config")
			if tc.start != "" {
				put(t, path, tc.start)
			}
			m := NewWaitingManager(path)
			put(t, path, notAKubeconfig)
			ctx, stop := context.WithTimeout(context.Background(), 10*time.Second)
			defer stop()
			var said []string
			m.Watch(ctx, time.Millisecond, func(format string, args ...any) {
				said = append(said, fmt.Sprintf(format, args...))
				stop()
			})
			if len(said) == 0 || !strings.HasPrefix(said[0], tc.want) {
				t.Errorf("logged %q, want %q…", said, tc.want)
			}
		})
	}
}

// Connect on a cluster beside a broken file says no failure: what was read is
// what the cluster is asked with.
func TestConnectBesideABrokenFileTakesTheEdit(t *testing.T) {
	dir := t.TempDir()
	good, broken := filepath.Join(dir, "good"), filepath.Join(dir, "broken")
	writeKubeconfigAt(t, good, map[string]string{"alpha": "https://alpha.invalid"})
	put(t, broken, notAKubeconfig)
	m := NewWaitingManager(good, broken)
	writeKubeconfigAt(t, good, map[string]string{"alpha": "https://moved.invalid"})
	if err := m.Connect("alpha"); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	if c, err := m.Client("alpha"); err != nil || c.Config.Host != "https://moved.invalid" {
		t.Errorf("alpha is not asked at its new server: %v", err)
	}
}
