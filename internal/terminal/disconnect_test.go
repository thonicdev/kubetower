package terminal

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/gorilla/websocket"

	"github.com/thonicdev/kubetower/internal/access/accesstest"
	"github.com/thonicdev/kubetower/internal/cluster"
)

// The shell and the assistant run a local process with a kubeconfig of their
// own, so neither the manager nor the transport gate sees what they send: a
// disconnected cluster is refused at the door, and an open session ends with
// the disconnect.

func disconnectRig(t *testing.T) (*Terminal, *cluster.Manager) {
	t.Helper()
	t.Setenv("KT_IN_CONTAINER", "0")
	kubeconfig := execKubeconfig(t, "somewhere")
	opts := Options{Kubeconfig: cluster.Kubeconfig{kubeconfig}, Access: accesstest.Allow(),
		WorkRoot: filepath.Join(t.TempDir(), "work")}
	if runtime.GOOS != "windows" {
		opts.Shell = []string{"/bin/sh"}
	}
	clusters := managerFor(t, kubeconfig)
	term, err := New(clusters, opts)
	if err != nil {
		t.Fatal(err)
	}
	return term, clusters
}

func dialDisconnect(t *testing.T, srv *httptest.Server) *websocket.Conn {
	t.Helper()
	client, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http")+"/?cluster=somewhere", nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	return client
}

func endedDisconnected(t *testing.T, frames []serverFrame) {
	t.Helper()
	last := lastFrame(t, frames)
	if last.State != stateUnreachable || last.Reason == nil || last.Reason.Code != codeClusterDisconnected {
		t.Fatalf("the last frame is %+v, want unreachable with %s", last, codeClusterDisconnected)
	}
}

func TestAShellIsNotOpenedOnADisconnectedCluster(t *testing.T) {
	term, clusters := disconnectRig(t)
	if err := clusters.Disconnect("somewhere"); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(term.FramedShellHandler())
	t.Cleanup(srv.Close)
	endedDisconnected(t, framesUntilClose(t, dialDisconnect(t, srv)))
}

func TestAnOpenShellEndsWhenItsClusterIsDisconnected(t *testing.T) {
	if !PTYSupported() {
		t.Skip("no pseudo-terminal on this host")
	}
	term, clusters := disconnectRig(t)
	srv := httptest.NewServer(term.FramedShellHandler())
	t.Cleanup(srv.Close)
	client := dialDisconnect(t, srv)
	// The shell is open once it has said anything.
	if _, _, err := client.ReadMessage(); err != nil {
		t.Fatalf("the shell did not open: %v", err)
	}
	if err := clusters.Disconnect("somewhere"); err != nil {
		t.Fatal(err)
	}
	endedDisconnected(t, framesUntilClose(t, client))
}

func TestTheAssistantIsNotOpenedOnADisconnectedCluster(t *testing.T) {
	term, clusters := disconnectRig(t)
	if err := clusters.Disconnect("somewhere"); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(term.FramedAssistantHandler())
	t.Cleanup(srv.Close)
	endedDisconnected(t, framesUntilClose(t, dialDisconnect(t, srv)))
}

func TestAnOpenAssistantEndsWhenItsClusterIsDisconnected(t *testing.T) {
	if !PTYSupported() || runtime.GOOS == "windows" {
		t.Skip("no pseudo-terminal or POSIX shell on this host")
	}
	term, clusters := disconnectRig(t)
	// A stand-in for Claude Code that stays open until its terminal goes.
	dir := t.TempDir()
	stand := filepath.Join(dir, "claude")
	if err := os.WriteFile(stand, []byte("#!/bin/sh\necho assistant ready\nexec cat\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	term.claudeBin = stand
	if err := os.MkdirAll(term.claudeWorkspace(), 0o700); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(term.FramedAssistantHandler())
	t.Cleanup(srv.Close)
	client := dialDisconnect(t, srv)
	// The assistant is open once it has said anything.
	if _, _, err := client.ReadMessage(); err != nil {
		t.Fatalf("the assistant did not open: %v", err)
	}
	if err := clusters.Disconnect("somewhere"); err != nil {
		t.Fatal(err)
	}
	endedDisconnected(t, framesUntilClose(t, client))
}
