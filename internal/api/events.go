package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"

	"downstream/internal/engine"
	"downstream/internal/store"
)

// searchSnapshotEvent is the SSE event type of a search.Snapshot.
const searchSnapshotEvent = "search.snapshot"

// jobRemovedDTO is the data of job.removed.
type jobRemovedDTO struct {
	ID  string `json:"id"`
	Seq uint64 `json:"seq"`
}

// jobUpdatedDTO is the data of job.updated: the job and the event number.
type jobUpdatedDTO struct {
	jobDTO
	Seq uint64 `json:"seq"`
}

// queuePausedDTO is the data of queue.paused.
type queuePausedDTO struct {
	Paused bool   `json:"paused"`
	Seq    uint64 `json:"seq"`
}

// queueChangedDTO is the data of queue.changed.
type queueChangedDTO struct {
	Seq uint64 `json:"seq"`
}

// events serves GET /api/events as Server-Sent Events: Content-Type
// text/event-stream, Cache-Control no-cache. Each engine.Event becomes
// "event: <type>\ndata: <json DTO>\n\n" (status → statusDTO, job.updated →
// jobDTO plus "seq", job.removed {"id","seq"}, queue.paused
// {"paused","seq"}, queue.changed {"seq"}, history.added →
// historyItemDTO) and is flushed at once. Every search.Snapshot from
// Deps.Search.Subscribe becomes "event: search.snapshot" with
// searchSnapshotDTO. A ": ping" comment every 15 s keeps proxies from closing the stream. The stream ends when
// the request context ends or the engine or the search service closes its
// subscription (the browser then reconnects). No initial dump is sent.
//
// A stream opened without X-Api-Key (session cookie, or login mode off)
// checks the session again on every ping with sessionAllowed and ends when
// it no longer passes: a login change, an API key change, an expired
// cookie, the login turned on. Logout ends the streams of its cookie value
// at once (sessionStreams). A stream opened with X-Api-Key is not checked
// again: the key is fixed for the daemon's run.
func (h *handlers) events(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	_, byKey := r.Header["X-Api-Key"]
	if !byKey {
		if c, err := r.Cookie(sessionCookieKey); err == nil {
			var stop func()
			ctx, stop = h.streams.add(ctx, c.Value)
			defer stop()
		}
	}
	// Subscribe before the headers go out: a client that sees the stream
	// open must not miss events published afterwards.
	ch, unsubscribe := h.deps.Engine.Subscribe()
	defer unsubscribe()
	searchCh, unsubscribeSearch := h.deps.Search.Subscribe()
	defer unsubscribeSearch()

	rc := http.NewResponseController(w)
	// The stream outlives any server write timeout. A writer that cannot
	// change its deadline has none to extend, so the error is not needed.
	_ = rc.SetWriteDeadline(time.Time{})

	hdr := w.Header()
	hdr.Set("Content-Type", "text/event-stream")
	hdr.Set("Cache-Control", "no-cache")
	hdr.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	if err := rc.Flush(); err != nil {
		h.log.WarnContext(ctx, "event stream cannot flush", "error", err)
		return
	}

	every := h.pingInterval
	if every == 0 {
		every = pingInterval
	}
	ping := time.NewTicker(every)
	defer ping.Stop()
	for {
		var frame string
		select {
		case <-ctx.Done():
			return
		case <-ping.C:
			if !byKey && !h.sessionStillValid(r.WithContext(ctx)) {
				return
			}
			frame = ": ping\n\n"
		case ev, ok := <-ch:
			if !ok {
				return
			}
			payload, err := eventData(ev)
			if err != nil {
				h.log.ErrorContext(ctx, "encode event", "type", string(ev.Type), "error", err)
				continue
			}
			frame = fmt.Sprintf("event: %s\ndata: %s\n\n", ev.Type, payload)
		case snap, ok := <-searchCh:
			if !ok {
				return
			}
			payload, err := json.Marshal(snapshotToDTO(snap))
			if err != nil {
				h.log.ErrorContext(ctx, "encode event", "type", searchSnapshotEvent, "error", err)
				continue
			}
			frame = fmt.Sprintf("event: %s\ndata: %s\n\n", searchSnapshotEvent, payload)
		}
		// A write or flush error means the client went away.
		if _, err := fmt.Fprint(w, frame); err != nil {
			return
		}
		if err := rc.Flush(); err != nil {
			return
		}
	}
}

// sessionStillValid checks the session of an event stream again. A store
// error is logged and ends the stream too; the browser reconnects and the
// auth middleware decides afresh.
func (h *handlers) sessionStillValid(r *http.Request) bool {
	now := time.Now
	if h.now != nil {
		now = h.now
	}
	ok, err := sessionAllowed(r, h.deps.Store, h.deps.APIKey, now())
	if err != nil {
		h.log.ErrorContext(r.Context(), "event stream: check session", "error", err)
		return false
	}
	return ok
}

// sessionStreams holds the cancel functions of the event streams opened
// with a session cookie, by cookie value. The zero value is ready to use.
type sessionStreams struct {
	mu   sync.Mutex
	byID map[string]map[*context.CancelFunc]struct{}
}

// add derives a context from ctx, registered under the cookie value so
// that end(value) cancels it. The returned stop unregisters and cancels it.
func (s *sessionStreams) add(ctx context.Context, value string) (context.Context, func()) {
	ctx, cancel := context.WithCancel(ctx)
	ref := &cancel
	s.mu.Lock()
	if s.byID == nil {
		s.byID = make(map[string]map[*context.CancelFunc]struct{})
	}
	if s.byID[value] == nil {
		s.byID[value] = make(map[*context.CancelFunc]struct{})
	}
	s.byID[value][ref] = struct{}{}
	s.mu.Unlock()
	return ctx, func() {
		s.mu.Lock()
		delete(s.byID[value], ref)
		if len(s.byID[value]) == 0 {
			delete(s.byID, value)
		}
		s.mu.Unlock()
		cancel()
	}
}

// end cancels every stream opened with the cookie value.
func (s *sessionStreams) end(value string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for ref := range s.byID[value] {
		(*ref)()
	}
}

// eventData encodes the data of an engine event as its wire type.
func eventData(ev engine.Event) ([]byte, error) {
	var dto any
	switch d := ev.Data.(type) {
	case engine.StatusView:
		dto = statusToDTO(d)
	case engine.JobView:
		dto = jobUpdatedDTO{jobDTO: jobToDTO(d), Seq: ev.Seq}
	case engine.JobRemoved:
		dto = jobRemovedDTO{ID: d.ID, Seq: ev.Seq}
	case engine.QueuePaused:
		dto = queuePausedDTO{Paused: d.Paused, Seq: ev.Seq}
	case engine.QueueChanged:
		dto = queueChangedDTO{Seq: ev.Seq}
	case store.HistoryEntry:
		dto = historyToDTO(d)
	default:
		return nil, fmt.Errorf("unknown data %T", ev.Data)
	}
	b, err := json.Marshal(dto)
	if err != nil {
		return nil, fmt.Errorf("marshal %s: %w", ev.Type, err)
	}
	return b, nil
}
