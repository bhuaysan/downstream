package search

import "sync"

// subscriberBuffer is the number of snapshots a subscriber may fall behind
// before it is dropped (the engine broker's rule).
const subscriberBuffer = 256

// broker fans snapshots out to the subscribers. It never blocks: a
// subscriber whose buffer is full is dropped and its channel closed. It is
// safe for concurrent use.
type broker struct {
	mu     sync.Mutex
	subs   map[chan Snapshot]struct{}
	closed bool
}

func newBroker() *broker {
	return &broker{subs: map[chan Snapshot]struct{}{}}
}

// subscribe returns a new subscription and the function that ends it.
// After close it returns a closed channel.
func (b *broker) subscribe() (<-chan Snapshot, func()) {
	ch := make(chan Snapshot, subscriberBuffer)
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		close(ch)
		return ch, func() {}
	}
	b.subs[ch] = struct{}{}
	return ch, func() { b.unsubscribe(ch) }
}

// unsubscribe ends a subscription; it is a no-op when it already ended.
func (b *broker) unsubscribe(ch chan Snapshot) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, ok := b.subs[ch]; ok {
		delete(b.subs, ch)
		close(ch)
	}
}

// publish sends a snapshot to every subscriber, dropping those that are
// full.
func (b *broker) publish(s Snapshot) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for ch := range b.subs {
		select {
		case ch <- s:
		default:
			delete(b.subs, ch)
			close(ch)
		}
	}
}

// close ends every subscription; later subscriptions get a closed
// channel.
func (b *broker) close() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.closed = true
	for ch := range b.subs {
		close(ch)
	}
	clear(b.subs)
}
