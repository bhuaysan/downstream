package api

// Category changes and the queue: the engine keeps the category name of every
// queued job in memory, so a rename or delete must reach it
// (engine.CategoriesChanged, docs/postproc.md).

import (
	"net/http"
	"testing"
	"time"

	"downstream/internal/engine"
	"downstream/internal/store"
)

// addCategorized queues a paused job in a category through the engine.
func (e *testEnv) addCategorized(t *testing.T, name, category string, seed uint64) string {
	t.Helper()
	v, err := e.eng.AddNZB(t.Context(), engine.AddRequest{
		Name:     name,
		Data:     mustNZB(t, name, seed),
		Category: category,
		Paused:   true,
		Source:   store.SourceUpload,
	})
	if err != nil {
		t.Fatalf("Engine.AddNZB(%s, %s): %v", name, category, err)
	}
	return v.ID
}

// wantQueueCategory checks the category of a queued job in the queue and in
// its job detail.
func (e *testEnv) wantQueueCategory(t *testing.T, id, want string) {
	t.Helper()
	if got := e.queueJob(t, id)["category"]; got != want {
		t.Errorf("queue category of %s = %v, want %q", id, got, want)
	}
	detail := e.get(t, "/api/jobs/"+id).want(t, http.StatusOK).object(t)
	job, ok := detail["job"].(map[string]any)
	if !ok {
		t.Fatalf("job detail has no job object: %v", detail)
	}
	if got := job["category"]; got != want {
		t.Errorf("job detail category of %s = %v, want %q", id, got, want)
	}
}

// engine.CategoriesChanged: a renamed category shows its new name on the
// queued jobs at once, without a restart. Jobs of other categories keep
// theirs.
func TestRenameCategoryReachesQueuedJobs(t *testing.T) {
	env := newEnv(t, envOpts{})
	movie := env.addCategorized(t, "A-Movie", "Movies", 51)
	other := env.addCategorized(t, "A-Show", "TV", 52)
	plain := env.addCategorized(t, "Plain", "", 53)
	env.wantQueueCategory(t, movie, "Movies")

	id := env.categoryID(t, "Movies")
	env.send(t, http.MethodPut, "/api/categories/"+id, categoryBody(func(m map[string]any) { m["name"] = "Films" })).
		want(t, http.StatusOK)

	env.wantQueueCategory(t, movie, "Films")
	env.wantQueueCategory(t, other, "TV")
	env.wantQueueCategory(t, plain, "Default")
}

// engine.CategoriesChanged: deleting a category moves its queued jobs to
// Default (store.DeleteCategory), and the queue shows it.
func TestDeleteCategoryReachesQueuedJobs(t *testing.T) {
	env := newEnv(t, envOpts{})
	show := env.addCategorized(t, "A-Show", "TV", 54)
	movie := env.addCategorized(t, "A-Movie", "Movies", 55)
	env.wantQueueCategory(t, show, "TV")

	env.send(t, http.MethodDelete, "/api/categories/"+env.categoryID(t, "TV"), nil).wantNoContent(t)

	env.wantQueueCategory(t, show, "Default")
	env.wantQueueCategory(t, movie, "Movies")
}

// engine.CategoriesChanged: a changed category publishes job.updated with the
// new name (docs/api.md "Events").
func TestRenameCategoryPublishesJobUpdated(t *testing.T) {
	env := newEnv(t, envOpts{})
	movie := env.addCategorized(t, "A-Movie", "Movies", 56)

	events, stop := env.eng.Subscribe()
	defer stop()

	env.send(t, http.MethodPut, "/api/categories/"+env.categoryID(t, "Movies"),
		categoryBody(func(m map[string]any) { m["name"] = "Films" })).want(t, http.StatusOK)

	deadline := time.After(5 * time.Second)
	for {
		select {
		case ev, ok := <-events:
			if !ok {
				t.Fatal("event channel closed before job.updated arrived")
			}
			if v, ok := ev.Data.(engine.JobView); ok && ev.Type == engine.EventJobUpdated &&
				v.ID == movie && v.Category == "Films" {
				return
			}
		case <-deadline:
			t.Fatalf("no job.updated for %s with category Films within 5s", movie)
		}
	}
}
