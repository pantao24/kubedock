package handler

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/kubedock/kubedock/internal/service"
)

func (s *Server) registerDeliveryAdvancedRoutes() {
	s.mux.HandleFunc("POST /api/v1/releases/{id}/bluegreen/cutover", s.handleBlueGreenControl("cutover"))
	s.mux.HandleFunc("POST /api/v1/releases/{id}/bluegreen/rollback", s.handleBlueGreenControl("rollback"))
	s.mux.HandleFunc("POST /api/v1/releases/{id}/bluegreen/cleanup", s.handleBlueGreenControl("cleanup"))
	s.mux.HandleFunc("POST /api/v1/apps/{code}/artifacts/{artifactId}/promote", s.handlePromoteArtifact)
}

func (s *Server) handleBlueGreenControl(op string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		actor, ok := s.requestPrincipal(w, r)
		if !ok {
			return
		}
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || id <= 0 {
			writeError(w, http.StatusBadRequest, "invalid release id")
			return
		}
		var req service.BlueGreenControl
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&req); err != io.EOF {
			if err != nil || dec.Decode(new(any)) != io.EOF {
				writeError(w, http.StatusBadRequest, "invalid blue-green control request")
				return
			}
		}

		rec, err := s.svc.ControlBlueGreen(r.Context(), id, actor.Username, op, req)
		if err != nil {
			status := http.StatusBadRequest
			switch {
			case errors.Is(err, service.ErrBlueGreenPermission):
				status = http.StatusForbidden
			case errors.Is(err, service.ErrBlueGreenConflict):
				status = http.StatusConflict
			case errors.Is(err, service.ErrBlueGreenMissing):
				status = http.StatusNotFound
			}
			writeError(w, status, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, rec)
	}
}

func (s *Server) handlePromoteArtifact(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.requestPrincipal(w, r)
	if !ok {
		return
	}
	code := r.PathValue("code")
	artifactID, err := strconv.ParseInt(r.PathValue("artifactId"), 10, 64)
	if err != nil || artifactID <= 0 {
		writeError(w, http.StatusBadRequest, "invalid artifact id")
		return
	}
	var req service.PromoteArtifactRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid promote artifact request")
		return
	}

	res, err := s.svc.PromoteArtifact(r.Context(), code, artifactID, req, actor.Username)
	if err != nil {
		status := http.StatusBadRequest
		switch {
		case errors.Is(err, service.ErrPromotePermission):
			status = http.StatusForbidden
		case errors.Is(err, service.ErrPromoteNotFound):
			status = http.StatusNotFound
		case errors.Is(err, service.ErrPromoteBlocked):
			status = http.StatusConflict
		}
		writeError(w, status, err.Error())
		return
	}

	status := http.StatusCreated
	if res.Mode == "waiting_approval" {
		status = http.StatusAccepted
	}
	writeJSON(w, status, res)
}
