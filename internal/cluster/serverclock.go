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

// clockTransport reads the Date of every answer the API server makes itself
// into clock. A proxied answer (nodes/proxy, services/proxy, pods/proxy)
// keeps its backend's Date, on another machine's clock: it is left out.
type clockTransport struct {
	base  http.RoundTripper
	clock *serverClock
}

func (t *clockTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.base.RoundTrip(req)
	if err == nil && resp != nil && !proxied(req) {
		t.clock.observe(resp.Header, time.Now())
	}
	return resp, err
}

// WrappedRoundTripper lets client-go's own helpers (closing idle
// connections, reading the TLS configuration) reach the transport beneath.
func (t *clockTransport) WrappedRoundTripper() http.RoundTripper { return t.base }

// proxied says whether req goes through the API server's proxy to another
// server: the proxy subresource of a node, a Service or a pod
// (`.../nodes/<name>/proxy...`), never a namespace or an object that only
// happens to be named proxy.
func proxied(req *http.Request) bool {
	if req.URL == nil {
		return false
	}
	seg := strings.Split(req.URL.Path, "/")
	for i := 2; i < len(seg); i++ {
		if seg[i] == "proxy" && slices.Contains([]string{"nodes", "services", "pods"}, seg[i-2]) {
			return true
		}
	}
	return false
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
