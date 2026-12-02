package render

import (
	"context"
	"iter"
	"sync"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/chromedp"
)

type networkIdle struct {
	mu       sync.Mutex
	requests map[network.RequestID]int
	last     time.Time
	changed  chan struct{}
}

func newNetworkIdle() *networkIdle {
	return &networkIdle{requests: make(map[network.RequestID]int), last: time.Now(), changed: make(chan struct{}, 1)}
}

// Each network ID has one initial request and one terminal event. Redirects
// reuse that ID and do not start additional in-flight requests. A signed
// balance handles independent event consumers: -1 means the terminal consumer
// overtook the initial-request consumer. Both orders delete the entry at zero.
func (n *networkIdle) update(id network.RequestID, delta int) {
	n.mu.Lock()
	if delta != 0 {
		balance := n.requests[id] + delta
		if balance == 0 {
			delete(n.requests, id)
		} else {
			n.requests[id] = balance
		}
	}
	n.last = time.Now()
	n.mu.Unlock()
	select {
	case n.changed <- struct{}{}:
	default:
	}
}

func consumeEvents[E any](ctx context.Context, events iter.Seq2[E, error], fail context.CancelCauseFunc, apply func(E)) {
	go func() {
		for event, err := range events {
			if err != nil {
				if ctx.Err() == nil {
					fail(err)
				}
				return
			}
			apply(event)
		}
	}()
}

func (n *networkIdle) observe(ctx context.Context, t *chromedp.Target, fail context.CancelCauseFunc) {
	consumeEvents(ctx, cdp.Events(ctx, t, network.RequestWillBeSent), fail, func(e network.EventRequestWillBeSent) {
		delta := 1
		if e.RedirectResponse != nil {
			delta = 0
		}
		n.update(e.RequestID, delta)
	})
	consumeEvents(ctx, cdp.Events(ctx, t, network.LoadingFinished), fail, func(e network.EventLoadingFinished) { n.update(e.RequestID, -1) })
	consumeEvents(ctx, cdp.Events(ctx, t, network.LoadingFailed), fail, func(e network.EventLoadingFailed) { n.update(e.RequestID, -1) })
}

func (n *networkIdle) wait(ctx context.Context, delay time.Duration) error {
	// Require a full quiet window after navigation has returned, even if the
	// network was last active earlier during load.
	quietSince := time.Now()
	for {
		n.mu.Lock()
		active := len(n.requests) > 0
		last := n.last
		n.mu.Unlock()
		if last.After(quietSince) {
			quietSince = last
		}
		remaining := time.Until(quietSince.Add(delay))
		if !active && remaining <= 0 {
			return ctx.Err()
		}
		if active {
			remaining = delay
		}
		timer := time.NewTimer(remaining)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-n.changed:
			timer.Stop()
		case <-timer.C:
		}
	}
}
