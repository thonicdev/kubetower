package cluster

import (
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"time"
)

// serverClock is how far a cluster's API server's clock is from this
// process's, as the Date header of its answers says: an age taken against
// this process's clock alone reads a pod made on a clock ahead of it as
// young until the skew has passed. Second-accurate, as the header is.
type serverClock struct {
	// offset is the server's time minus this process's, in nanoseconds;
	// known once an answer carried a Date.
	offset atomic.Int64
	known  atomic.Bool
}

// observe notes one answer's Date, read as it arrives.
func (c *serverClock) observe(header http.Header, at time.Time) {
	raw := header.Get("Date")
	if raw == "" {
		return
	}
	date, err := http.ParseTime(raw)
	if err != nil {
		return
	}
	c.offset.Store(int64(date.Sub(at)))
	c.known.Store(true)
}

// now is this process's time moved by the last offset seen, or this
// process's time while no answer has said one.
func (c *serverClock) now(local time.Time) time.Time {
	if c == nil || !c.known.Load() {
		return local
	}
	return local.Add(time.Duration(c.offset.Load()))
}

// clockTransport reads into clock the Date of every answer the API server
// certainly makes itself (ownAnswer). A proxied answer (nodes/proxy,
// services/proxy, pods/proxy) or an aggregated API's (metrics.k8s.io, any
// group an APIService serves elsewhere) keeps its backend's Date, on another
// machine's clock: it is left out.
type clockTransport struct {
	base  http.RoundTripper
	clock *serverClock
	// root is the API server's base path, without its trailing slash: empty
	// at a host's root, `/k8s/clusters/c-1` behind a proxy that serves
	// several clusters.
	root string
}

func (t *clockTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.base.RoundTrip(req)
	if err == nil && resp != nil && ownAnswer(req, t.root) {
		t.clock.observe(resp.Header, time.Now())
	}
	return resp, err
}

// WrappedRoundTripper lets client-go's own helpers (closing idle
// connections, reading the TLS configuration) reach the transport beneath.
func (t *clockTransport) WrappedRoundTripper() http.RoundTripper { return t.base }

// ownAnswer says whether the API server under root answers req itself:
// below root, /version, the
// core group (/api/...), or a built-in group named without a dot (apps,
// batch, policy, autoscaling...), never through the proxy subresource of a
// node, a Service or a pod (`.../nodes/<name>/proxy...`). A dotted group may
// be aggregated, served by another server whose clock it carries; the core
// group is read often enough to keep the clock.
func ownAnswer(req *http.Request, root string) bool {
	if req.URL == nil {
		return false
	}
	path, ok := strings.CutPrefix(req.URL.Path, root+"/")
	if !ok {
		return false
	}
	seg := strings.Split(path, "/")
	switch {
	case seg[0] == "version", seg[0] == "api":
	case seg[0] == "apis" && len(seg) > 1 && seg[1] != "" && !strings.Contains(seg[1], "."):
	default:
		return false
	}
	for i := 2; i < len(seg); i++ {
		if seg[i] == "proxy" && slices.Contains([]string{"nodes", "services", "pods"}, seg[i-2]) {
			return false
		}
	}
	return true
}

// ServerNow is the time on this cluster's API server, as near as its last
// answer's Date tells: this process's time where no answer has come yet.
func (c *Client) ServerNow() time.Time {
	return c.clock.now(time.Now())
}

// SetServerOffset sets how far the API server's clock is ahead of this
// process's, as an answer's Date would: for a test whose client has no
// server to answer.
func (c *Client) SetServerOffset(offset time.Duration) {
	if c.clock == nil {
		c.clock = &serverClock{}
	}
	c.clock.offset.Store(int64(offset))
	c.clock.known.Store(true)
}
