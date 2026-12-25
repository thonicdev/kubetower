package kafka

import (
	"context"
	"net/http"
	"slices"
	"sync/atomic"
	"time"

	"github.com/thonicdev/kubetower/safego"
)

// maxFirst is how many brokers are asked for the metadata before giving up.
const maxFirst = 4

// nextBroker is how long one is waited for before another is asked beside it.
// A variable for the tests.
var nextBroker = 2500 * time.Millisecond

// final are the answers another broker would only repeat.
var final = []string{CodeReadOnly, CodeUnknownCluster, CodeSecretDenied, CodeSecretUnsure, CodeSecretFailed, CodeSecretBad, CodeUserRefused}

// first is the metadata from the first broker that answers, and then's reads
// of that same broker while its tunnel is open. A broker that says nothing does
// not keep the others from being asked: maxTunnels are waited for at a time,
// and the oldest is given up for the next.
func (l *link) first(ctx context.Context, t target, then func(context.Context, Pod, broker, metadata) error) (metadata, *problem) {
	nodes := brokerNodes(t)
	if len(nodes) == 0 {
		return metadata{}, problemf(http.StatusConflict, CodeNoBroker, "No broker pod of this Kafka cluster is running, or you may read none.", nil)
	}
	nodes = nodes[:min(maxFirst, len(nodes))]
	type answer struct {
		node Pod
		won  bool
		m    metadata
		err  error
	}
	ended := make(chan answer, len(nodes))
	won := make(chan int, 1)
	var taken atomic.Bool
	type attempt struct {
		id   int
		stop context.CancelFunc
	}
	open := []attempt{}
	start := func(node Pod) {
		ctx, stop := context.WithCancel(ctx)
		open = append(open, attempt{node.ID, stop})
		out := answer{node: node}
		safego.Go("kafka: a first broker", func() error {
			return l.with(ctx, node.Name, func(ctx context.Context, b broker) error {
				m, err := readMetadata(ctx, b)
				if err != nil {
					return err
				}
				// One alone is read further.
				if !taken.CompareAndSwap(false, true) {
					return context.Canceled
				}
				out.won, out.m = true, m
				won <- node.ID
				return then(ctx, node, b, m)
			})
		}, func(err error) {
			stop()
			out.err = err
			ended <- out
		})
	}
	giveUp := func(but int) {
		for _, a := range open {
			if a.id != but {
				a.stop()
			}
		}
	}
	var last *problem
	next, due, over := 0, true, false
	timer := time.NewTimer(nextBroker)
	defer timer.Stop()
	for {
		if !over && next < len(nodes) && len(open) < maxTunnels && (due || len(open) == 0) {
			start(nodes[next])
			next, due = next+1, false
			timer.Reset(nextBroker)
		}
		select {
		case id := <-won:
			over = true
			giveUp(id)
		case <-timer.C:
			due = true
			if !over && next < len(nodes) && len(open) == maxTunnels {
				open[0].stop()
			}
		case a := <-ended:
			open = slices.DeleteFunc(open, func(x attempt) bool { return x.id == a.node.ID })
			if a.won {
				giveUp(a.node.ID)
				for range len(open) {
					<-ended
				}
				if a.err != nil {
					// A problem then hands up is the request's own answer (no
					// such topic).
					return a.m, l.said(a.node.Name, a.err)
				}
				return a.m, nil
			}
			if taken.Load() {
				continue
			}
			last = l.said(a.node.Name, a.err)
			if slices.Contains(final, last.Code) {
				over = true
				giveUp(-1)
			}
			if len(open) == 0 && (over || next == len(nodes)) {
				return metadata{}, last
			}
		}
	}
}
