package api

import (
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/go-chi/chi/v5"

	"downstream/internal/store"
)

const (
	msgCategoryTaken   = "A category with this name already exists."
	errCategoryGone    = "This category no longer exists."
	msgDefaultCategory = "The Default category cannot be deleted."
)

// listCategories serves GET /api/categories: []categoryDTO.
func (h *handlers) listCategories(w http.ResponseWriter, r *http.Request) {
	cats, err := h.deps.Store.ListCategories(r.Context())
	if err != nil {
		h.fail(w, r, fmt.Errorf("list categories: %w", err))
		return
	}
	out := make([]categoryDTO, len(cats))
	for i, c := range cats {
		out[i] = categoryToDTO(c)
	}
	writeJSON(w, http.StatusOK, out)
}

// decodeCategoryInput reads and validates a CategoryInput. When ok is
// false the request has been answered.
func decodeCategoryInput(w http.ResponseWriter, r *http.Request) (in store.CategoryInput, ok bool) {
	var req categoryInputDTO
	if !decodeJSON(w, r, &req) {
		return in, false
	}
	name := strings.TrimSpace(req.Name)
	switch {
	case name == "":
		writeError(w, http.StatusBadRequest, "name must not be empty.")
		return in, false
	// The folder is joined to the completed path, so it must stay inside.
	case req.Folder != "" && !filepath.IsLocal(req.Folder):
		writeError(w, http.StatusBadRequest, "folder must be a relative path inside the completed folder.")
		return in, false
	}
	return store.CategoryInput{
		Name:              name,
		Folder:            req.Folder,
		IndexerCategories: req.IndexerCategories,
		PostProcess:       req.PostProcess,
	}, true
}

// createCategory serves POST /api/categories: 201 with the categoryDTO,
// 409 when the name is taken (ignoring case).
// failCategory answers the store errors of the category routes; conflict
// is the message for store.ErrConflict.
func (h *handlers) failCategory(w http.ResponseWriter, r *http.Request, err error, conflict string, what string) {
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, errCategoryGone)
		return
	}
	h.failConflict(w, r, err, conflict, fmt.Errorf("%s: %w", what, err))
}

func (h *handlers) createCategory(w http.ResponseWriter, r *http.Request) {
	in, ok := decodeCategoryInput(w, r)
	if !ok {
		return
	}
	c, err := h.deps.Store.CreateCategory(r.Context(), in)
	if err != nil {
		h.failConflict(w, r, err, msgCategoryTaken, fmt.Errorf("create category: %w", err))
		return
	}
	writeJSON(w, http.StatusCreated, categoryToDTO(c))
}

// updateCategory serves PUT /api/categories/{id}: 200 with the categoryDTO.
func (h *handlers) updateCategory(w http.ResponseWriter, r *http.Request) {
	in, ok := decodeCategoryInput(w, r)
	if !ok {
		return
	}
	c, err := h.deps.Store.UpdateCategory(r.Context(), chi.URLParam(r, "id"), in)
	if err != nil {
		h.failCategory(w, r, err, msgCategoryTaken, "update category")
		return
	}
	h.categoriesChanged(r)
	writeJSON(w, http.StatusOK, categoryToDTO(c))
}

// deleteCategory serves DELETE /api/categories/{id}: 204, 409 for the
// Default category.
func (h *handlers) deleteCategory(w http.ResponseWriter, r *http.Request) {
	err := h.deps.Store.DeleteCategory(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		h.failCategory(w, r, err, msgDefaultCategory, "delete category")
		return
	}
	h.categoriesChanged(r)
	w.WriteHeader(http.StatusNoContent)
}

// categoriesChanged tells the engine that category names changed, so the
// jobs in the queue show the new ones. The change is saved already; when
// the engine cannot reload the names, the queue shows the old ones until
// the next restart, which is logged and not an error of the request.
func (h *handlers) categoriesChanged(r *http.Request) {
	if err := h.deps.Engine.CategoriesChanged(r.Context()); err != nil {
		h.log.WarnContext(r.Context(), "reload category names of queued jobs", "err", err)
	}
}
