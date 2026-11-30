package engine

import "sync"

// EventType is the SSE event name.
type EventType string

// Event types published by the engine, as in docs/api.md.
const (
	// EventStatus carries a StatusView: once a second while anything is
	// active, and on every change otherwise.
	EventStatus EventType = "status"
	// EventJobUpdated carries a JobView: progress at most once a second
	// per job; state, position and category changes and new jobs at once.
	EventJobUpdated EventType = "job.updated"
	// EventJobRemoved carries a JobRemoved when a job leaves the queue
	// (finished, failed or deleted).
	EventJobRemoved EventType = "job.removed"
	// EventQueuePaused carries a QueuePaused on global pause or resume.
	EventQueuePaused EventType = "queue.paused"
	// EventHistoryAdded carries a store.HistoryEntry when a job finished
	// or failed.
	EventHistoryAdded EventType = "history.added"
	// EventQueueChanged carries a QueueChanged when more than
	// bulkJobEvents jobs changed at once (a reorder, a category rename):
	// it stands in for their job.updated events, and the client fetches
	// the queue again.
	EventQueueChanged EventType = "queue.changed"
)

// bulkJobEvents is the most job.updated events one command publishes;
// above it the command publishes one queue.changed instead, so a large
// queue cannot overrun a subscriber's buffer (subscriberBuffer).
const bulkJobEvents = 32

// Event is one published event. Data is the value named for its Type.
type Event struct {
	Type EventType
	Data any
	// Seq numbers the events of one engine: it starts at 1 and grows by
	// one with every published event, of any type. QueueView.Seq is the
	// Seq of the last event the snapshot already reflects. It restarts
	// with the process.
	Seq uint64
}

// JobRemoved is the data of EventJobRemoved.
type JobRemoved struct {
	ID string
}

// QueuePaused is the data of EventQueuePaused.
type QueuePaused struct {
	Paused bool
}

// QueueChanged is the data of EventQueueChanged.
type QueueChanged struct{}

// subscriberBuffer is the number of events a subscriber may fall behind
// before it is dropped.
const subscriberBuffer = 256

// broker fans events out to the subscribers. It never blocks: a
// subscriber whose buffer is full is dropped and its channel closed. It is
// safe for concurrent use; the engine publishes while it holds its mutex,
// so subscribers see events in the order of the state changes.
type broker struct {
	mu     sync.Mutex
	subs   map[chan Event]struct{}
	closed bool
	seq    uint64 // Seq of the last published event
}

func newBroker() *broker {
	return &broker{subs: map[chan Event]struct{}{}}
}

// subscribe returns a new subscription and the function that ends it.
// After close it returns a closed channel.
func (b *broker) subscribe() (<-chan Event, func()) {
	ch := make(chan Event, subscriberBuffer)
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		close(ch)
		return ch, func() {}
	}
	b.subs[ch] = struct{}{}
	return ch, func() { b.unsubscribe(ch) }
}

// unsubscribe ends a subscription; it is a no-op when the subscription
// already ended.
func (b *broker) unsubscribe(ch chan Event) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, ok := b.subs[ch]; ok {
		delete(b.subs, ch)
		close(ch)
	}
}

// publish stamps an event with the next Seq and sends it to every
// subscriber, dropping those that are full.
func (b *broker) publish(t EventType, data any) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.seq++
	ev := Event{Type: t, Data: data, Seq: b.seq}
	for ch := range b.subs {
		select {
		case ch <- ev:
		default:
			delete(b.subs, ch)
			close(ch)
		}
	}
}

// lastSeq returns the Seq of the last published event, 0 before the first.
func (b *broker) lastSeq() uint64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.seq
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
