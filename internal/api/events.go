package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"downstream/internal/engine"
	"downstream/internal/store"
)

// searchSnapshotEvent is the SSE event type of a search.Snapshot.
const searchSnapshotEvent = "search.snapshot"

// jobRemovedDTO is the data of job.removed.
type jobRemovedDTO struct {
	ID string `json:"id"`
}

// queuePausedDTO is the data of queue.paused.
type queuePausedDTO struct {
	Paused bool `json:"paused"`
}

// events serves GET /api/events as Server-Sent Events: Content-Type
// text/event-stream, Cache-Control no-cache. Each engine.Event becomes
// "event: <type>\ndata: <json DTO>\n\n" (status → statusDTO, job.updated →
// jobDTO, job.removed {"id"}, queue.paused {"paused"}, history.added →
// historyItemDTO) and is flushed at once. Every search.Snapshot from
// Deps.Search.Subscribe becomes "event: search.snapshot" with
// searchSnapshotDTO. A ": ping" comment
// every 15 s keeps proxies from closing the stream. The stream ends when
// the request context ends or the engine or the search service closes its
// subscription (the browser then reconnects). No initial dump is sent.
func (h *handlers) events(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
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

	ping := time.NewTicker(pingInterval)
	defer ping.Stop()
	for {
		var frame string
		select {
		case <-ctx.Done():
			return
		case <-ping.C:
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

// eventData encodes the data of an engine event as its wire type.
func eventData(ev engine.Event) ([]byte, error) {
	var dto any
	switch d := ev.Data.(type) {
	case engine.StatusView:
		dto = statusToDTO(d)
	case engine.JobView:
		dto = jobToDTO(d)
	case engine.JobRemoved:
		dto = jobRemovedDTO{ID: d.ID}
	case engine.QueuePaused:
		dto = queuePausedDTO{Paused: d.Paused}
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
