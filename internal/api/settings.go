package api

import (
	"encoding/json"
	"fmt"
	"net/http"
)

// getDownloadSettings serves GET /api/settings/downloads: the speed limit
// (null when there is none) and the cleanup flag, both from the store, so
// it works while the engine is not running.
func (h *handlers) getDownloadSettings(w http.ResponseWriter, r *http.Request) {
	res, err := h.downloadSettings(r)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *handlers) downloadSettings(r *http.Request) (downloadSettingsDTO, error) {
	limit, err := h.deps.Store.SpeedLimit(r.Context())
	if err != nil {
		return downloadSettingsDTO{}, fmt.Errorf("read speed limit: %w", err)
	}
	cleanup, err := h.deps.Store.CleanupAfterSuccess(r.Context())
	if err != nil {
		return downloadSettingsDTO{}, fmt.Errorf("read cleanup setting: %w", err)
	}
	res := downloadSettingsDTO{CleanupAfterSuccess: cleanup}
	if limit > 0 {
		res.SpeedLimit = &limit
	}
	return res, nil
}

// putDownloadSettings serves PUT /api/settings/downloads with a full
// DownloadSettings body: speedLimit null or 0 means no limit, a negative
// number is 400. The limit is applied with Engine.SetSpeedLimit, which
// works only while the engine runs (503 otherwise, before anything is
// stored). A missing field is 400. It answers 200 with the stored settings.
// The two writes are not one transaction: if storing the cleanup flag
// fails after the limit was applied, the request is 500 while the new
// limit stays active. Accepted: the flag is a single-row upsert.
func (h *handlers) putDownloadSettings(w http.ResponseWriter, r *http.Request) {
	// RawMessage tells a missing speedLimit from an explicit null.
	var body struct {
		SpeedLimit          json.RawMessage `json:"speedLimit"`
		CleanupAfterSuccess *bool           `json:"cleanupAfterSuccess"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	var limit *int64
	if body.SpeedLimit == nil || body.CleanupAfterSuccess == nil ||
		json.Unmarshal(body.SpeedLimit, &limit) != nil {
		writeError(w, http.StatusBadRequest, "Send speedLimit (a number of bytes per second or null) and cleanupAfterSuccess (true or false).")
		return
	}
	var bytesPerSecond int64
	if limit != nil {
		if *limit < 0 {
			writeError(w, http.StatusBadRequest, "speedLimit must not be negative.")
			return
		}
		bytesPerSecond = *limit
	}

	if err := h.deps.Engine.SetSpeedLimit(r.Context(), bytesPerSecond); err != nil {
		h.fail(w, r, fmt.Errorf("set speed limit: %w", err))
		return
	}
	if err := h.deps.Store.SetCleanupAfterSuccess(r.Context(), *body.CleanupAfterSuccess); err != nil {
		h.fail(w, r, fmt.Errorf("store cleanup setting: %w", err))
		return
	}
	res, err := h.downloadSettings(r)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}
