package cluster

import (
	"net/http"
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

// clockTransport reads the Date of every answer into clock.
type clockTransport struct {
	base  http.RoundTripper
	clock *serverClock
}

func (t *clockTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.base.RoundTrip(req)
	if err == nil && resp != nil {
		t.clock.observe(resp.Header, time.Now())
	}
	return resp, err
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
