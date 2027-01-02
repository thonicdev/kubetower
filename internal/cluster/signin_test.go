package cluster

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// fiveOfOneProfile is five clusters of one profile, c0 to c4, whose program
// writes a line in count each time it starts, waits while hold is there, and
// fails until answer is.
func fiveOfOneProfile(t *testing.T) (m *Manager, write func(name, body string) string, starts func() int) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fixture is a shell script")
	}
	dir := t.TempDir()
	count, answer, hold := filepath.Join(dir, "count"), filepath.Join(dir, "answer"), filepath.Join(dir, "hold")
	write = func(name, body string) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(body), 0o700); err != nil {
			t.Fatal(err)
		}
		return path
	}
	program := write("program", "#!/bin/sh\necho x >> "+count+"\nwhile [ -e "+hold+" ]; do sleep 0.05; done\ncat "+answer+"\n")
	for name, value := range map[string]string{
		"HOME": dir, "USERPROFILE": dir, "XDG_CACHE_HOME": dir, "KUBECONFIG": "", EnvAWSExec: "",
		"AWS_CONFIG_FILE":             write("aws", "[profile ops]\nregion = eu-west-3\ncredential_process = "+program+"\n"),
		"AWS_SHARED_CREDENTIALS_FILE": write("keys", ""),
		"AWS_PROFILE":                 "", "AWS_DEFAULT_PROFILE": "", "AWS_ACCESS_KEY_ID": "", "AWS_SECRET_ACCESS_KEY": "",
	} {
		t.Setenv(name, value)
	}
	starts = func() int {
		lines, _ := os.ReadFile(count)
		return strings.Count(string(lines), "x")
	}

	// Over TLS: a kubeconfig's credentials are not read for a plain address.
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"kind":"NamespaceList","apiVersion":"v1","items":[]}`))
	}))
	t.Cleanup(srv.Close)
	var b strings.Builder
	b.WriteString("apiVersion: v1\nkind: Config\nclusters:\n- name: c\n  cluster: {insecure-skip-tls-verify: true, server: " + srv.URL + "}\ncontexts:\n")
	for i := range 5 {
		fmt.Fprintf(&b, "- name: c%d\n  context: {cluster: c, user: u%d}\n", i, i)
	}
	b.WriteString("users:\n")
	for i := range 5 {
		fmt.Fprintf(&b, "- name: u%d\n  user:\n    exec:\n      apiVersion: client.authentication.k8s.io/v1beta1\n"+
			"      command: aws\n      args: [--region, eu-west-3, eks, get-token, --cluster-name, c%d, --profile, ops]\n", i, i)
	}
	m, err := NewManager(write("config", b.String()))
	if err != nil {
		t.Fatal(err)
	}
	return m, write, starts
}

const signInAnswer = `{"Version":1,"AccessKeyId":"AKIAEXAMPLE","SecretAccessKey":"fixture"}`

// A client built while Connect drops the others is built on the new sign-in,
// not on the failure.
func TestAClientBuiltDuringConnectSignsIn(t *testing.T) {
	m, write, starts := fiveOfOneProfile(t)
	read := func(name string) error {
		c, err := m.Client(name)
		if err != nil {
			return err
		}
		return listNamespaces(c)
	}
	if read("c0") == nil {
		t.Fatal("the program failed and the cluster answers")
	}
	write("answer", signInAnswer)
	var during error
	m.OnDisconnect(func(name string) { during = read(name) })
	if err := m.Connect("c0"); err != nil {
		t.Fatal(err)
	}
	if during != nil || starts() != 2 {
		t.Errorf("%d starts and %v, want 2 and an answer", starts(), during)
	}
}

// Five clusters of one profile whose program fails: it starts once, once more
// on Connect, and that Connect serves the four others.
func TestConnectSignsInForEveryClusterOfTheProfile(t *testing.T) {
	m, write, starts := fiveOfOneProfile(t)
	ask := func(wantErr bool) {
		t.Helper()
		var wg sync.WaitGroup
		for i := range 20 {
			wg.Go(func() {
				c, err := m.Client(fmt.Sprintf("c%d", i%5))
				if err == nil {
					err = listNamespaces(c)
				}
				if (err != nil) != wantErr {
					t.Errorf("c%d: %v", i%5, err)
				}
			})
		}
		wg.Wait()
	}

	ask(true)
	ask(true)
	if got := starts(); got != 1 {
		t.Fatalf("the program started %d times, want 1", got)
	}
	write("answer", signInAnswer)
	hold := write("hold", "")
	if err := m.Connect("c0"); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	reads := func(name string) *Client {
		t.Helper()
		c, err := m.Client(name)
		if err != nil {
			t.Fatal(err)
		}
		wg.Go(func() {
			if err := listNamespaces(c); err != nil {
				t.Errorf("%s: %v", name, err)
			}
		})
		return c
	}
	first := reads("c0")
	for deadline := time.Now().Add(10 * time.Second); starts() != 2 || !first.EKS.SigningIn(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("the program did not start: %d starts", starts())
		}
	}
	// Connected again while it runs, from this cluster and from others of the
	// profile: the one under way serves them all.
	for _, name := range []string{"c0", "c1", "c0", "c2"} {
		if err := m.Connect(name); err != nil {
			t.Fatal(err)
		}
		if again := reads(name); !again.EKS.SigningIn() {
			t.Errorf("%s does not wait for the program under way", name)
		}
	}
	// Time enough for a second program to write its line.
	time.Sleep(300 * time.Millisecond)
	if got := starts(); got != 2 {
		t.Errorf("%d starts while the program runs, want 2", got)
	}
	if err := os.Remove(hold); err != nil {
		t.Fatal(err)
	}
	wg.Wait()
	ask(false)
	// Connected again by a person who saw it still red: what has just come serves.
	if err := m.Connect("c1"); err != nil {
		t.Fatal(err)
	}
	ask(false)
	if got := starts(); got != 2 {
		t.Errorf("the program started %d times, want one more", got)
	}
}
