package cluster

import (
	gocontext "context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// apiServer answers every request with an empty namespace list and counts
// what reached it.
func apiServer(t *testing.T) (*httptest.Server, *atomic.Int64) {
	t.Helper()
	var hits atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"kind":"NamespaceList","apiVersion":"v1","items":[]}`))
	}))
	t.Cleanup(srv.Close)
	return srv, &hits
}

func listNamespaces(c *Client) error {
	ctx, cancel := gocontext.WithTimeout(gocontext.Background(), 5*time.Second)
	defer cancel()
	_, err := c.Clients.CoreV1().Namespaces().List(ctx, metav1.ListOptions{})
	return err
}

// After Disconnect nothing reaches the API server: not through a new client,
// and not through one held from before.
func TestADisconnectedClusterIsSentNothing(t *testing.T) {
	srv, hits := apiServer(t)
	path := filepath.Join(t.TempDir(), "config")
	oneContext(t, path, "alpha", srv.URL)
	m, err := NewManager(path)
	if err != nil {
		t.Fatal(err)
	}
	held, err := m.Client("alpha")
	if err != nil {
		t.Fatal(err)
	}
	streaming, err := m.StreamingClient("alpha")
	if err != nil {
		t.Fatal(err)
	}
	if err := listNamespaces(held); err != nil {
		t.Fatal(err)
	}
	before := hits.Load()

	if err := m.Disconnect("alpha"); err != nil {
		t.Fatal(err)
	}
	if !m.Disconnected("alpha") {
		t.Fatal("not disconnected")
	}
	for _, c := range []*Client{held, streaming} {
		if err := listNamespaces(c); !errors.Is(err, ErrDisconnected) {
			t.Fatalf("a held client was not refused: %v", err)
		}
	}
	if _, err := m.Client("alpha"); !errors.Is(err, ErrDisconnected) {
		t.Fatalf("a new client was handed out: %v", err)
	}
	if _, err := m.StreamingClient("alpha"); !errors.Is(err, ErrDisconnected) {
		t.Fatalf("a new streaming client was handed out: %v", err)
	}
	if got := hits.Load(); got != before {
		t.Fatalf("%d requests reached a disconnected cluster", got-before)
	}
	if got := m.Connected(); slices.Contains(got, "alpha") {
		t.Fatalf("a disconnected context is in Connected: %v", got)
	}
	if !m.Known("alpha") {
		t.Fatal("a disconnected context must stay known: the rail still draws it")
	}
}

// Connect builds a new client from the kubeconfig as it is on disk now: a
// context fixed in the file is reached at its new server, without a restart.
func TestConnectBuildsAFreshClientFromTheFileAsItIsNow(t *testing.T) {
	broken := httptest.NewServer(http.NotFoundHandler())
	broken.Close() // nothing listens there any more
	srv, hits := apiServer(t)
	path := filepath.Join(t.TempDir(), "config")
	oneContext(t, path, "alpha", broken.URL)
	m, err := NewManager(path)
	if err != nil {
		t.Fatal(err)
	}
	old, err := m.Client("alpha")
	if err != nil {
		t.Fatal(err)
	}
	if err := listNamespaces(old); err == nil {
		t.Fatal("the broken server answered")
	}

	if err := m.Disconnect("alpha"); err != nil {
		t.Fatal(err)
	}
	// Fixed on disk while disconnected; the watcher has not run.
	oneContext(t, path, "alpha", srv.URL)
	m.mu.Lock()
	m.files = nil // the test's write may land within the same mtime tick
	m.mu.Unlock()
	if err := m.Connect("alpha"); err != nil {
		t.Fatal(err)
	}
	fresh, err := m.Client("alpha")
	if err != nil {
		t.Fatal(err)
	}
	if fresh == old || fresh.MapperKey() == old.MapperKey() {
		t.Fatal("Connect handed back the old client")
	}
	if err := listNamespaces(fresh); err != nil {
		t.Fatalf("the fixed context was not reached: %v", err)
	}
	if hits.Load() == 0 {
		t.Fatal("nothing reached the fixed server")
	}
}

// Connect on a context that was never disconnected is Reconnect: a new client,
// and the forgetters run.
func TestConnectOnAConnectedClusterRebuildsIt(t *testing.T) {
	srv, _ := apiServer(t)
	path := filepath.Join(t.TempDir(), "config")
	oneContext(t, path, "alpha", srv.URL)
	m, err := NewManager(path)
	if err != nil {
		t.Fatal(err)
	}
	var forgotten []string
	m.OnDisconnect(func(name string) { forgotten = append(forgotten, name) })
	old, err := m.Client("alpha")
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Connect("alpha"); err != nil {
		t.Fatal(err)
	}
	fresh, err := m.Client("alpha")
	if err != nil {
		t.Fatal(err)
	}
	if fresh == old {
		t.Fatal("Connect kept the old client")
	}
	if !slices.Equal(forgotten, []string{"alpha"}) {
		t.Fatalf("forgetters: %v", forgotten)
	}
	if err := m.Disconnect("nope"); err == nil {
		t.Fatal("an unknown context was disconnected")
	}
	if err := m.Connect("nope"); err == nil {
		t.Fatal("an unknown context was connected")
	}
}

// Gone is closed by Disconnect, and a Connect afterwards hands out a new,
// open one, while the old one stays closed.
func TestGoneClosesOnDisconnectAndReopensOnConnect(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config")
	oneContext(t, path, "alpha", "https://alpha.invalid")
	m, err := NewManager(path)
	if err != nil {
		t.Fatal(err)
	}
	first := m.Gone("alpha")
	select {
	case <-first:
		t.Fatal("closed while connected")
	default:
	}
	if err := m.Disconnect("alpha"); err != nil {
		t.Fatal(err)
	}
	if err := m.Disconnect("alpha"); err != nil {
		t.Fatalf("a second Disconnect: %v", err)
	}
	select {
	case <-first:
	default:
		t.Fatal("Disconnect did not close Gone")
	}
	select {
	case <-m.Gone("alpha"):
	default:
		t.Fatal("Gone of a disconnected context is open")
	}
	if err := m.Connect("alpha"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-m.Gone("alpha"):
		t.Fatal("Gone after Connect is closed")
	default:
	}
}
