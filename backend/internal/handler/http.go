package handler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"

	"github.com/kubedock/kubedock/internal/engine/cd"
	"github.com/kubedock/kubedock/internal/realtime"
	"github.com/kubedock/kubedock/internal/service"
)

type Server struct {
	svc *service.KubeDockService
	hub *realtime.Hub
	mux *http.ServeMux
}

func NewServer(svc *service.KubeDockService, hub *realtime.Hub) *Server {
	s := &Server{svc: svc, hub: hub, mux: http.NewServeMux()}
	s.routes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, Last-Event-ID")
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	s.mux.HandleFunc("GET /api/v1/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "mode": "local-mock", "service": "kubedock"})
	})
	s.mux.HandleFunc("GET /api/v1/apps", s.handleListApps)
	s.mux.HandleFunc("PUT /api/v1/apps/{code}/strategy", s.handleUpdateStrategy)
	s.mux.HandleFunc("GET /api/v1/apps/{code}/artifacts", s.handleListArtifacts)
	s.mux.HandleFunc("GET /api/v1/apps/{code}/releases", s.handleListReleases)
	s.mux.HandleFunc("GET /api/v1/runs", s.handleListRuns)
	s.mux.HandleFunc("POST /api/v1/apps/{code}/runs", s.handleTriggerRun)
	s.mux.HandleFunc("GET /api/v1/runs/{id}", s.handleGetRun)
	s.mux.HandleFunc("GET /api/v1/runs/{id}/events/stream", s.handleRunEventsSSE)
	s.mux.HandleFunc("GET /api/v1/runs/{id}/steps/{stepKey}/logs", s.handleGetStepLogs)
	s.mux.HandleFunc("GET /api/v1/runs/{id}/steps/{stepKey}/logs/stream", s.handleStepLogsSSE)
	s.mux.HandleFunc("POST /api/v1/runs/{id}/steps/{stepKey}/approve", s.handleApproveStep)
	s.mux.HandleFunc("POST /api/v1/runs/{id}/cancel", s.handleCancelRun)
	s.mux.HandleFunc("POST /api/v1/releases/{id}/rollback", s.handleRollbackRelease)
}

func (s *Server) handleListApps(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"apps": s.svc.ListApps()})
}

func (s *Server) handleUpdateStrategy(w http.ResponseWriter, r *http.Request) {
	code := r.PathValue("code")
	var req struct {
		Strategy cd.Strategy `json:"strategy"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	if err := s.svc.UpdateProdStrategy(code, req.Strategy); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "updated"})
}

func (s *Server) handleListArtifacts(w http.ResponseWriter, r *http.Request) {
	code := r.PathValue("code")
	writeJSON(w, http.StatusOK, map[string]any{"artifacts": s.svc.ListArtifacts(code)})
}

func (s *Server) handleListReleases(w http.ResponseWriter, r *http.Request) {
	code := r.PathValue("code")
	writeJSON(w, http.StatusOK, map[string]any{"releases": s.svc.ListReleases(code)})
}

func (s *Server) handleListRuns(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"runs": s.svc.ListRuns()})
}

func (s *Server) handleTriggerRun(w http.ResponseWriter, r *http.Request) {
	code := r.PathValue("code")
	var req struct {
		Branch   string      `json:"branch"`
		Strategy cd.Strategy `json:"strategy"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	run, err := s.svc.TriggerRun(code, req.Branch, req.Strategy)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, run)
}

func (s *Server) handleGetRun(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid run id")
		return
	}
	run, err := s.svc.GetRun(id)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, run)
}

func (s *Server) handleGetStepLogs(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid run id")
		return
	}
	stepKey := r.PathValue("stepKey")
	logs, err := s.svc.GetStepLogs(id, stepKey)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"logs": logs})
}

func (s *Server) handleApproveStep(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid run id")
		return
	}
	stepKey := r.PathValue("stepKey")
	var req struct {
		Approved bool   `json:"approved"`
		Comment  string `json:"comment"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	if err := s.svc.ApproveStep(id, stepKey, req.Approved, req.Comment); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "recorded"})
}

func (s *Server) handleCancelRun(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid run id")
		return
	}
	if err := s.svc.CancelRun(id); err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "canceling"})
}

func (s *Server) handleRollbackRelease(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid release id")
		return
	}
	rec, err := s.svc.RollbackRelease(id)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, rec)
}

func (s *Server) handleRunEventsSSE(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid run id")
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	// Send current snapshot immediately on connect.
	if run, err := s.svc.GetRun(id); err == nil {
		if b, err := json.Marshal(realtime.Event{Type: "run_update", Data: run}); err == nil {
			fmt.Fprintf(w, "data: %s\n\n", b)
			flusher.Flush()
		}
	}

	ch, unsub := s.hub.Subscribe(fmt.Sprintf("run:%d", id))
	defer unsub()

	for {
		select {
		case <-r.Context().Done():
			return
		case msg, ok := <-ch:
			if !ok {
				return
			}
			fmt.Fprintf(w, "data: %s\n\n", msg)
			flusher.Flush()
		}
	}
}

func (s *Server) handleStepLogsSSE(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid run id")
		return
	}
	stepKey := r.PathValue("stepKey")
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	ch, unsub := s.hub.Subscribe(fmt.Sprintf("run:%d:step:%s", id, stepKey))
	defer unsub()

	lastSeq := 0
	if existing, err := s.svc.GetStepLogs(id, stepKey); err == nil {
		for _, rec := range existing {
			if b, err := json.Marshal(realtime.Event{Type: "log", Data: rec}); err == nil {
				fmt.Fprintf(w, "id: %d\ndata: %s\n\n", rec.Seq, b)
				lastSeq = rec.Seq
			}
		}
		flusher.Flush()
	}

	for {
		select {
		case <-r.Context().Done():
			return
		case msg, ok := <-ch:
			if !ok {
				return
			}
			var evt struct {
				Data service.LogRecord `json:"data"`
			}
			if json.Unmarshal(msg, &evt) == nil && evt.Data.Seq <= lastSeq {
				continue
			}
			lastSeq = evt.Data.Seq
			fmt.Fprintf(w, "id: %d\ndata: %s\n\n", lastSeq, msg)
			flusher.Flush()
		}
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}
