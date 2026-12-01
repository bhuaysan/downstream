package search

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"downstream/internal/indexer"
	"downstream/internal/nzb"
	"downstream/internal/store"
)

// callContext returns a context that ends with ctx or with the service
// context, and the function that releases it.
func (s *Service) callContext(ctx context.Context) (context.Context, context.CancelFunc) {
	s.mu.Lock()
	svcCtx := s.ctx
	s.mu.Unlock()
	ctx, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(svcCtx, cancel)
	return ctx, func() {
		stop()
		cancel()
	}
}

// Grab downloads the NZB of result resultID from its best source and
// checks it with nzb.Parse, falling back to the next source on a fetch
// error or an NZB that does not parse (docs/search.md, "Grab"). It
// returns ErrNotFound when no live run has the result and ErrNotRunning
// outside Run. When every source fails, the error matches ErrGrabFailed
// and its text is the plain message of the last failure (see Message).
func (s *Service) Grab(ctx context.Context, resultID string) (Grabbed, error) {
	res, ok, err := s.findResult(resultID)
	if err != nil {
		return Grabbed{}, err
	}
	if !ok {
		return Grabbed{}, ErrNotFound
	}
	ctx, cancel := s.callContext(ctx)
	defer cancel()

	var lastMsg string
	for _, src := range OrderSources(res.Sources) {
		body, ours, err := s.fetchNZB(ctx, src)
		if err == nil {
			s.recordGrab(ctx, src.IndexerName, s.now())
			return Grabbed{Title: res.Title, SuggestedCategory: res.SuggestedCategory, IndexerName: src.IndexerName, NZB: body}, nil
		}
		if ctx.Err() != nil {
			if s.checkRunning() != nil {
				return Grabbed{}, ErrNotRunning
			}
			return Grabbed{}, fmt.Errorf("grab %s: %w", resultID, ctx.Err())
		}
		s.log.WarnContext(ctx, "grab from indexer failed", "indexer_id", src.IndexerID, "indexer", src.IndexerName,
			"timeout", ours, "error", err)
		var timeout time.Duration
		if ours {
			timeout = GrabTimeout
		}
		lastMsg = Message(src.IndexerName, err, timeout, s.now().Add(retryDelay(err)))
	}
	return Grabbed{}, &grabError{msg: lastMsg}
}

// findResult looks for the result in the live runs, most recently used
// first, and renews the run that has it.
func (s *Service) findResult(resultID string) (Result, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.running {
		return Result{}, false, ErrNotRunning
	}
	now := s.now()
	runs := make([]*run, 0, len(s.runs))
	for _, r := range s.runs {
		runs = append(runs, r)
	}
	slices.SortFunc(runs, func(a, b *run) int {
		switch {
		case a.seq > b.seq:
			return -1
		case a.seq < b.seq:
			return 1
		}
		return 0
	})
	for _, r := range runs {
		if s.liveLocked(r.id, now) == nil {
			continue
		}
		for _, res := range r.snap.Results {
			if res.ID == resultID {
				s.touchLocked(r, now)
				return res, true, nil
			}
		}
	}
	return Result{}, false, nil
}

// fetchNZB downloads the NZB of one source within GrabTimeout and checks
// it. ours is true when that deadline ended the request.
func (s *Service) fetchNZB(ctx context.Context, src Source) (body []byte, ours bool, err error) {
	ix, err := s.deps.Store.Indexer(ctx, src.IndexerID)
	if err != nil {
		return nil, false, fmt.Errorf("get indexer: %w", err)
	}
	client, err := target{ix: ix}.client(s.deps.HTTPClient)
	if err != nil {
		return nil, false, err
	}
	fctx, cancel := context.WithTimeout(ctx, GrabTimeout)
	defer cancel()
	body, err = client.FetchNZB(fctx, src.Item)
	if err != nil {
		return nil, ctx.Err() == nil && ourTimeout(fctx, err), fmt.Errorf("fetch from %s: %w", ix.ID, err)
	}
	if _, err := nzb.Parse(bytes.NewReader(body)); err != nil {
		return nil, false, fmt.Errorf("check nzb: %w", err)
	}
	return body, false, nil
}

// RefreshCaps fetches the caps of a stored indexer, stores them and sets
// the indexer's status from the outcome (POST /api/indexers/{id}/test).
// It returns store.ErrNotFound (wrapped) for an unknown id and the
// indexer error on failure.
func (s *Service) RefreshCaps(ctx context.Context, indexerID string) (indexer.Caps, error) {
	if err := s.checkRunning(); err != nil {
		return indexer.Caps{}, err
	}
	ix, err := s.deps.Store.Indexer(ctx, indexerID)
	if err != nil {
		return indexer.Caps{}, fmt.Errorf("refresh caps: get indexer: %w", err)
	}
	client, err := target{ix: ix}.client(s.deps.HTTPClient)
	if err != nil {
		return indexer.Caps{}, fmt.Errorf("refresh caps: %w", err)
	}
	ctx, cancel := s.callContext(ctx)
	defer cancel()
	tctx, tcancel := context.WithTimeout(ctx, s.timeout)
	defer tcancel()

	caps, err := client.Caps(tctx)
	if err != nil {
		if ctx.Err() == nil {
			if status, change, _ := failureStatus(err, ourTimeout(tctx, err)); change {
				s.setStatus(ctx, ix, status, time.Time{})
			}
		} else if s.checkRunning() != nil {
			return indexer.Caps{}, ErrNotRunning
		}
		return indexer.Caps{}, fmt.Errorf("refresh caps of %s: %w", ix.Name, err)
	}
	b, err := json.Marshal(caps)
	if err != nil {
		return indexer.Caps{}, fmt.Errorf("refresh caps: encode: %w", err)
	}
	if err := s.deps.Store.SetIndexerCaps(ctx, ix.ID, b, s.now()); err != nil {
		s.log.WarnContext(ctx, "store caps failed", "indexer_id", ix.ID, "indexer", ix.Name, "error", err)
	}
	s.setStatus(ctx, ix, store.IndexerOK, time.Time{})
	// A caps answer that works ends a rate-limit backoff. The key or URL
	// may have changed since it began.
	s.mu.Lock()
	delete(s.backoff, ix.ID)
	s.mu.Unlock()
	return caps, nil
}
