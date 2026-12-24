package handler

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/kubedock/kubedock/internal/service"
)

// POST /api/v1/swimlanes/{code}/extend adds whole days to the current expiry.
// The resulting expiry can be at most 30 days from the time of the request.
func (s *Server) handleExtendSwimlane(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ExtendDays int `json:"extend_days"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	lane, err := s.svc.ExtendSwimlane(principal(r).Username, r.PathValue("code"), req.ExtendDays)
	switch {
	case errors.Is(err, service.ErrSwimlaneForbidden):
		writeError(w, http.StatusForbidden, err.Error())
	case errors.Is(err, service.ErrSwimlaneNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, service.ErrSwimlanePersistence):
		writeError(w, http.StatusInternalServerError, err.Error())
	case err != nil:
		writeError(w, http.StatusBadRequest, err.Error())
	default:
		writeJSON(w, http.StatusOK, lane)
	}
}
