package engine

import "slices"

// compactMin is the number of dead entries at the head of a failover
// queue below which it is not worth compacting.
const compactMin = 64

// failoverQueue is the FIFO failover queue of one tier.
//
// A segment taken from the middle is marked dead instead of removed, so
// the positions of the others stay put and every server keeps a cursor:
// no live segment before it is one the server has not tried. A next call
// therefore never rescans the segments its server already passed over,
// and taking from the head is O(1). Requeued segments go to a short front
// list instead, which is scanned first.
type failoverQueue struct {
	front []*pending // requeued to the front; the last one is first
	items []*pending
	// head: every item before it is dead.
	head int
	// cursor holds per server an index into items: every item before it
	// is dead or tried by that server.
	cursor map[string]int
	live   int
}

func newFailoverQueue() *failoverQueue {
	return &failoverQueue{cursor: map[string]int{}}
}

// pushBack appends a segment.
func (q *failoverQueue) pushBack(p *pending) {
	q.items = append(q.items, p)
	q.live++
}

// pushFront puts a segment before all others.
func (q *failoverQueue) pushFront(p *pending) {
	q.front = append(q.front, p)
	q.live++
}

// take removes and returns the first segment that server has not tried.
func (q *failoverQueue) take(server string) (*pending, bool) {
	for i := len(q.front) - 1; i >= 0; i-- {
		if p := q.front[i]; !slices.Contains(p.tried, server) {
			q.front = slices.Delete(q.front, i, i+1)
			q.live--
			return p, true
		}
	}
	i := max(q.cursor[server], q.head)
	for ; i < len(q.items); i++ {
		p := q.items[i]
		if p.dead || slices.Contains(p.tried, server) {
			continue
		}
		p.dead = true
		q.live--
		q.cursor[server] = i + 1
		q.trim()
		return p, true
	}
	q.cursor[server] = i
	return nil, false
}

// remove drops the live segments that match and returns them.
func (q *failoverQueue) remove(match func(*pending) bool) []*pending {
	var out []*pending
	q.front = slices.DeleteFunc(q.front, func(p *pending) bool {
		if match(p) {
			out = append(out, p)
			return true
		}
		return false
	})
	for _, p := range q.items[q.head:] {
		if !p.dead && match(p) {
			p.dead = true
			out = append(out, p)
		}
	}
	q.live -= len(out)
	q.trim()
	return out
}

// all returns the live segments in queue order.
func (q *failoverQueue) all() []*pending {
	out := make([]*pending, 0, q.live)
	for i := len(q.front) - 1; i >= 0; i-- {
		out = append(out, q.front[i])
	}
	for _, p := range q.items[q.head:] {
		if !p.dead {
			out = append(out, p)
		}
	}
	return out
}

// trim moves the head past dead items and compacts the slice once the
// dead head is larger than the rest.
func (q *failoverQueue) trim() {
	for q.head < len(q.items) && q.items[q.head].dead {
		q.items[q.head] = nil
		q.head++
	}
	if q.head < compactMin || q.head < len(q.items)/2 {
		return
	}
	n := copy(q.items, q.items[q.head:])
	clear(q.items[n:])
	q.items = q.items[:n]
	for id, c := range q.cursor {
		q.cursor[id] = max(c-q.head, 0)
	}
	q.head = 0
}
