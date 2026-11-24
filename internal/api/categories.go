package api

import (
	"fmt"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/go-chi/chi/v5"

	"downstream/internal/store"
)

const (
	msgCategoryTaken   = "A category with this name already exists."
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
		h.failConflict(w, r, err, msgCategoryTaken, fmt.Errorf("update category: %w", err))
		return
	}
	writeJSON(w, http.StatusOK, categoryToDTO(c))
}

// deleteCategory serves DELETE /api/categories/{id}: 204, 409 for the
// Default category.
func (h *handlers) deleteCategory(w http.ResponseWriter, r *http.Request) {
	err := h.deps.Store.DeleteCategory(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		h.failConflict(w, r, err, msgDefaultCategory, fmt.Errorf("delete category: %w", err))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
