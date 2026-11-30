package engine

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"time"

	"downstream/internal/store"
)

const (
	// reportInterval is the time between two reporter runs.
	reportInterval = time.Second
	// historyLen is the number of one-second samples in
	// StatusView.SpeedHistory.
	historyLen = 60
	// rateWindow is the number of one-second samples a speed averages.
	rateWindow = 3
)

// meter turns a growing byte counter into one-second samples.
type meter struct {
	keep    int
	last    int64
	samples []int64 // oldest first, at most keep
}

func newMeter(keep int) *meter {
	return &meter{keep: keep}
}

// sample records the bytes added to total since the last sample.
func (m *meter) sample(total int64) {
	d := total - m.last
	m.last = total
	if len(m.samples) == m.keep {
		copy(m.samples, m.samples[1:])
		m.samples[len(m.samples)-1] = d
		return
	}
	m.samples = append(m.samples, d)
}

// rate returns the bytes per second over the last rateWindow samples.
func (m *meter) rate() int64 {
	n := min(len(m.samples), rateWindow)
	if n == 0 {
		return 0
	}
	var sum int64
	for _, d := range m.samples[len(m.samples)-n:] {
		sum += d
	}
	return sum / int64(n)
}

// eta returns the time to download left bytes at speed, or nil when the
// speed is 0.
func eta(left, speed int64) *time.Duration {
	if speed <= 0 || left <= 0 {
		return nil
	}
	d := time.Duration(float64(left) / float64(speed) * float64(time.Second))
	return &d
}

// reporter samples the speed and publishes progress once a second until
// ctx ends.
func (e *Engine) reporter(ctx context.Context) {
	t := time.NewTicker(reportInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			e.report()
		}
	}
}

// report takes one speed sample and publishes job.updated for
// downloading and post-processing jobs whose progress changed, and the
// status while anything is active.
func (e *Engine) report() {
	e.mu.Lock()
	path := e.paths.Incomplete
	e.mu.Unlock()
	free := freeSpace(path)

	e.mu.Lock()
	defer e.mu.Unlock()
	e.freeBytes = free
	before := e.meter.rate()
	e.meter.sample(e.received)
	active := before > 0 || e.meter.rate() > 0
	for _, j := range e.queue {
		j.meter.sample(j.received)
		if j.rec.State != store.StateDownloading && !isPostState(j.rec.State) {
			continue
		}
		active = true
		if j.progress() != j.reported {
			e.publishJob(j)
		}
	}
	if active {
		e.publishStatus()
	}
}

// progress returns what a job.updated would show now. The caller holds
// Engine.mu.
func (j *job) progress() progressMark {
	m := progressMark{done: j.rec.DoneBytes, missing: j.rec.MissingArticles, speed: j.speed()}
	if p := j.stage(); p != nil {
		m.stage = *p
	}
	return m
}

// speed returns the job's download speed; 0 when it is not downloading.
// The caller holds Engine.mu.
func (j *job) speed() int64 {
	if j.rec.State != store.StateDownloading {
		return 0
	}
	return j.meter.rate()
}

// publishJob publishes job.updated for a job. The caller holds e.mu.
func (e *Engine) publishJob(j *job) {
	j.reported = j.progress()
	e.events.publish(EventJobUpdated, j.view())
}

// publishChanged publishes job.updated for each of the jobs, or, when
// there are more than bulkJobEvents of them, one queue.changed instead so
// a large queue cannot overrun a subscriber's buffer. The caller holds
// e.mu.
func (e *Engine) publishChanged(jobs []*job) {
	if len(jobs) > bulkJobEvents {
		e.events.publish(EventQueueChanged, QueueChanged{})
		return
	}
	for _, j := range jobs {
		e.publishJob(j)
	}
}

// publishStatus publishes the status. The caller holds e.mu.
func (e *Engine) publishStatus() {
	e.events.publish(EventStatus, e.statusLocked())
}

// statusLocked builds the status. The caller holds e.mu.
func (e *Engine) statusLocked() StatusView {
	v := StatusView{
		Speed:        e.meter.rate(),
		Paused:       e.paused,
		SpeedLimit:   e.speedLimit,
		DownloadPath: e.paths.Incomplete,
		FreeBytes:    e.freeBytes,
		Warnings:     e.warnings(),
		SpeedHistory: slices.Clone(e.meter.samples),
	}
	for _, j := range e.queue {
		if isActiveState(j.rec.State) {
			v.JobsActive++
			if v.CurrentStage == "" {
				v.CurrentStage = j.rec.State
			}
		}
		v.QueueLeftBytes += j.leftBytes()
	}
	v.ETA = eta(v.QueueLeftBytes, v.Speed)
	return v
}

// isActiveState reports whether a job in the state is being worked on:
// downloading or in post-processing.
func isActiveState(s store.JobState) bool {
	return s == store.StateDownloading || isPostState(s)
}

// warnings returns the status bar warnings: no server, the server
// warnings by server id, the disk warnings, and one job-paused warning
// per job the engine paused on its own, in queue order. The caller holds
// e.mu.
func (e *Engine) warnings() []Warning {
	var out []Warning
	if e.run != nil && e.servers == 0 {
		out = append(out, Warning{Kind: WarnNoServer, Message: "No news server is set up. Add one in Settings to start downloading."})
	}
	out = append(out, slices.SortedFunc(maps.Values(e.serverWarnings), func(a, b Warning) int {
		return cmp.Compare(a.ServerID, b.ServerID)
	})...)
	if e.diskWarning != nil {
		out = append(out, *e.diskWarning)
	}
	if e.freeBytes >= 0 && e.freeBytes < diskLowBytes {
		out = append(out, Warning{
			Kind:    WarnDiskLow,
			Message: fmt.Sprintf("The download disk has only %d MB free.", e.freeBytes>>20),
		})
	}
	for _, j := range e.queue {
		if j.pausedReason == "" {
			continue
		}
		msg := j.rec.Name + " was paused: its files on disk changed or could not be saved."
		if j.folderGone {
			msg = j.rec.Name + " was paused: its folder was removed from the disk."
		}
		out = append(out, Warning{Kind: WarnJobPaused, JobID: j.rec.ID, Message: msg})
	}
	return out
}
