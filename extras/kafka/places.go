package kafka

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"time"

	"github.com/thonicdev/kubetower/extension"
)

const (
	// maxPlaces is how many requests read brokers at a time, all people
	// together, and personPlaces how many of them one sign-in may hold.
	maxPlaces    = 6
	personPlaces = 2
	// maxSent is the largest answer sent.
	maxSent = 8 << 20
)

// Variables for the tests, which cannot wait that long.
var (
	// placeWait bounds the wait for a place.
	placeWait = 3 * time.Second
	// sendBudget bounds the sending of an answer. The server sets no limit of
	// its own, for its streams, and an answer nobody reads would be held for
	// ever.
	sendBudget = 15 * time.Second
)

// places bounds the memory of this extra. A request takes one before it reads
// anything and holds it until its answer is sent or given up, so all it reads,
// keeps and writes is counted, and it waits for nothing else on the way.
type places struct {
	mu    sync.Mutex
	taken int
	by    map[string]int
	// freed is closed when a place is given back.
	freed chan struct{}
}

func newPlaces() *places { return &places{by: map[string]int{}, freed: make(chan struct{})} }

// The console's places: reading for the requests that ask brokers, listing for
// those that ask Kubernetes alone, which silent brokers must not hold up.
var reading, listing = newPlaces(), newPlaces()

// take waits for a place for person, until ctx ends. What it returns gives the
// place back, once.
func (p *places) take(ctx context.Context, person string) (leave func(), ok bool) {
	for {
		p.mu.Lock()
		if p.taken < maxPlaces && p.by[person] < personPlaces {
			p.taken++
			p.by[person]++
			p.mu.Unlock()
			return sync.OnceFunc(func() { p.give(person) }), true
		}
		freed := p.freed
		p.mu.Unlock()
		select {
		case <-freed:
		case <-ctx.Done():
			return nil, false
		}
	}
}

func (p *places) give(person string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.taken--
	if p.by[person]--; p.by[person] == 0 {
		delete(p.by, person)
	}
	close(p.freed)
	p.freed = make(chan struct{})
}

// inPlace runs read in a place, for requestBudget at most, and sends what it
// answers from there. What the person sends is read before: the place waits for
// nobody but the cluster.
func inPlace[T any](w http.ResponseWriter, r *http.Request, in *places, read func(*http.Request) (T, *problem)) {
	// A sign-in, not a person: an extension is handed no identity. Someone
	// signed in twice has two shares, of the same total.
	person, _ := extension.Person(r)
	waiting, stop := context.WithTimeout(r.Context(), placeWait)
	defer stop()
	leave, ok := in.take(waiting, person)
	if !ok {
		answer(w, struct{}{}, problemf(http.StatusTooManyRequests, CodeBusy, "This console is busy with other Kafka reads.", nil))
		return
	}
	defer leave()
	ctx, cancel := context.WithTimeout(r.Context(), requestBudget)
	defer cancel()
	out, p := read(r.WithContext(ctx))
	send(w, out, p)
}

// send writes an answer within sendBudget, and is done with it when it returns.
func send[T any](w http.ResponseWriter, body T, p *problem) {
	status := http.StatusOK
	raw, err := json.Marshal(body)
	switch {
	case p != nil:
	case err != nil:
		p = problemf(http.StatusInternalServerError, CodeReadFailed, "The answer could not be written.", err)
	case len(raw) > maxSent:
		p = problemf(http.StatusBadGateway, CodeTooLarge, "There is more to show here than this console sends.", nil)
	}
	if p != nil {
		status = p.status
		raw, _ = json.Marshal(p)
	}
	rc := http.NewResponseController(w)
	// Every writer net/http hands a handler takes a deadline. It is taken off
	// the connection, which outlives this answer.
	_ = rc.SetWriteDeadline(time.Now().Add(sendBudget))
	defer func() { _ = rc.SetWriteDeadline(time.Time{}) }()
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if _, err := w.Write(raw); err == nil {
		_ = rc.Flush()
	}
}
