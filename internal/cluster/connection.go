package cluster

import (
	"errors"
	"fmt"
	"net/http"
	"sort"

	"k8s.io/client-go/rest"

	"github.com/thonicdev/kubetower/internal/ekstoken"
)

// A cluster's connection, as the operator holds it from the rail: Disconnect
// closes what this process holds for one context and refuses every request to
// it until Connect builds a fresh one.
//
// **The refusal is in two places, and both are needed.** Manager.client
// refuses to hand out a client, which stops every caller that asks per request
// and every credential plugin a new client would start. The transport gate
// (disconnectGate) refuses on the wire, which stops what already holds a
// client or a config built from one: a catalog refresh, a Prometheus session,
// an executor or a tunnel dialer. Neither alone is "no request leaves".
//
// **In memory only.** A restart connects every context again, except one the
// rail's Remove marked removed: that mark is the hotbars file's, and startup
// disconnects those contexts again (internal/launch, openRail).

// ErrDisconnected is a request to a context the operator disconnected. Nothing
// was sent: the cluster may be fine.
var ErrDisconnected = errors.New("disconnected from this console")

// DisconnectedError names the context, and is ErrDisconnected to errors.Is.
type DisconnectedError struct{ Context string }

func (e *DisconnectedError) Error() string {
	return fmt.Sprintf("%s is disconnected from this console: connect it again from the rail", e.Context)
}

func (e *DisconnectedError) Is(target error) bool { return target == ErrDisconnected }

// Disconnected reports whether the operator disconnected this context.
func (m *Manager) Disconnected(context string) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	_, ok := m.disconnected[context]
	return ok
}

// Connected is Contexts less the disconnected ones: what a background round
// may ask. A disconnected context is not a failure to record.
func (m *Manager) Connected() []string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	names := make([]string, 0, len(m.raw.Contexts))
	for name := range m.raw.Contexts {
		if _, off := m.disconnected[name]; !off {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names
}

// Gone is closed when this context is disconnected, so an open stream can end
// on it. Taken when the stream opens: a Connect afterwards makes a new one,
// and the stream opened before the disconnect stays ended.
func (m *Manager) Gone(context string) <-chan struct{} {
	m.mu.Lock()
	defer m.mu.Unlock()
	if ch, ok := m.disconnected[context]; ok {
		return ch
	}
	if m.gone == nil {
		m.gone = map[string]chan struct{}{}
	}
	ch, ok := m.gone[context]
	if !ok {
		ch = make(chan struct{})
		m.gone[context] = ch
	}
	return ch
}

// OnDisconnect registers what else holds something for one context: called,
// in registration order, by Disconnect and by Connect, after the clients are
// dropped. Registered at start-up, before any request.
func (m *Manager) OnDisconnect(forget func(context string)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.forgetters = append(m.forgetters, forget)
}

// Disconnect closes what this process holds for a context and refuses every
// request to it until Connect. An unknown context is an error; a context
// already disconnected is not, and is forgotten again.
func (m *Manager) Disconnect(context string) error {
	if !m.Known(context) {
		return fmt.Errorf("unknown cluster %q", context)
	}
	m.mu.Lock()
	if m.disconnected == nil {
		m.disconnected = map[string]chan struct{}{}
	}
	if _, already := m.disconnected[context]; !already {
		ch, ok := m.gone[context]
		if !ok {
			ch = make(chan struct{})
		}
		delete(m.gone, context)
		close(ch)
		m.disconnected[context] = ch
	}
	m.mu.Unlock()
	m.forget(context)
	return nil
}

// Connect builds a fresh connection to a context: the kubeconfig is read again
// from disk, every client and every answer held for it is dropped, and the
// next request builds a new client from the context as the file now says. It
// is not a retry of the old one, and on a context that was never disconnected
// it is the same thing: Reconnect.
//
// It is also what starts a profile's own sign-in program again after a failure.
// Before the clients are dropped, so none is rebuilt on the failure.
//
// A kubeconfig that does not read keeps the previous one, as the watcher does,
// and the error is returned with the context connected.
func (m *Manager) Connect(context string) error {
	if !m.Known(context) {
		return fmt.Errorf("unknown cluster %q", context)
	}
	changed, err := m.ReloadIfChanged()
	m.signInAgain(context)
	m.mu.Lock()
	delete(m.disconnected, context)
	m.mu.Unlock()
	m.forget(context)
	if err != nil && !changed {
		return fmt.Errorf("the kubeconfig changed and could not be read, the previous one stays: %w", err)
	}
	return nil
}

// signInAgain lets the context's AWS profile sign in again.
func (m *Manager) signInAgain(context string) {
	m.mu.RLock()
	var spec ekstoken.Spec
	var ours bool
	if entry := m.raw.Contexts[context]; entry != nil {
		if user := m.raw.AuthInfos[entry.AuthInfo]; user != nil {
			spec, ours = ekstoken.Parse(user.Exec)
		}
	}
	m.mu.RUnlock()
	if ours {
		// Outside the lock: it reads the AWS files.
		m.aws.SignInAgain(spec)
	}
}

// forget drops the context's clients, closes their idle connections, says its
// corrections again, and calls every forgetter.
func (m *Manager) forget(context string) {
	m.mu.Lock()
	var dropped []*Client
	for _, streaming := range []bool{false, true} {
		key := clientKey{context: context, streaming: streaming}
		if c, ok := m.clients[key]; ok {
			dropped = append(dropped, c)
			delete(m.clients, key)
		}
	}
	for key := range m.announced {
		if _, named, _ := cutContext(key); named == context {
			delete(m.announced, key)
		}
	}
	forgetters := append([]func(string){}, m.forgetters...)
	m.mu.Unlock()

	for _, c := range dropped {
		if c.httpClient != nil {
			c.httpClient.CloseIdleConnections()
		}
	}
	for _, f := range forgetters {
		f(context)
	}
}

// cutContext splits an announced key, subject NUL context.
func cutContext(key string) (string, string, bool) {
	for i := 0; i < len(key); i++ {
		if key[i] == 0 {
			return key[:i], key[i+1:], true
		}
	}
	return key, "", false
}

// disconnectGate refuses, on the wire, every request to a context while it is
// disconnected. Installed outermost on the config (after access.Guard), so a
// client held from before the disconnect sends nothing either.
func (m *Manager) disconnectGate(cfg *rest.Config, context string) {
	cfg.Wrap(func(next http.RoundTripper) http.RoundTripper {
		return &gate{next: next, context: context, off: m.Disconnected}
	})
}

type gate struct {
	next    http.RoundTripper
	context string
	off     func(string) bool
}

func (g *gate) RoundTrip(req *http.Request) (*http.Response, error) {
	if g.off(g.context) {
		return nil, &DisconnectedError{Context: g.context}
	}
	return g.next.RoundTrip(req)
}

// WrappedRoundTripper lets client-go's own helpers (closing idle connections,
// finding the transport under the wrappers) reach the transport.
func (g *gate) WrappedRoundTripper() http.RoundTripper { return g.next }
