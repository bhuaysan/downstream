package engine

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
)

// Event is one published event. Data is the value named for its Type.
type Event struct {
	Type EventType
	Data any
}

// JobRemoved is the data of EventJobRemoved.
type JobRemoved struct {
	ID string
}

// QueuePaused is the data of EventQueuePaused.
type QueuePaused struct {
	Paused bool
}
