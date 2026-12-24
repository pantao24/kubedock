package handler

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/kubedock/kubedock/internal/engine/cd"
)

func (s *Server) registerClusterOpsAdvanced() {
	s.route("POST /api/v1/clusters/{id}/nodes/{nodeName}/drain", s.handleClusterNodeDrain)
	s.route("PUT /api/v1/clusters/{id}/resources/{kind}/{namespace}/{name}/yaml", s.handleClusterUpdateResourceYAML)
}

func parseBoolQuery(r *http.Request, key string) bool {
	v := strings.TrimSpace(strings.ToLower(r.URL.Query().Get(key)))
	return v == "true" || v == "1" || v == "yes"
}

func sanitizeDownloadSegment(raw, fallback string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return fallback
	}
	var b strings.Builder
	for _, r := range raw {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	out := strings.Trim(b.String(), ".")
	if out == "" {
		return fallback
	}
	return out
}

func parsePodLogQueryOptions(r *http.Request, defaultTail int64, streaming bool) (cd.PodLogOptions, error) {
	q := r.URL.Query()
	opts := cd.PodLogOptions{
		Container:  strings.TrimSpace(q.Get("container")),
		TailLines:  defaultTail,
		Previous:   parseBoolQuery(r, "previous"),
		Timestamps: parseBoolQuery(r, "timestamps"),
		Download:   !streaming && parseBoolQuery(r, "download"),
		Follow:     streaming && q.Get("follow") != "false",
	}
	if v := strings.TrimSpace(q.Get("tail")); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n <= 0 {
			return opts, errors.New("tail 参数必须为正整数")
		}
		opts.TailLines = n
		opts.HasTailLines = true
	}
	if v := strings.TrimSpace(q.Get("since_seconds")); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n <= 0 {
			return opts, errors.New("since_seconds 参数必须为正整数")
		}
		opts.SinceSeconds = &n
	}
	return opts, nil
}

func writePodLogErr(w http.ResponseWriter, err error) {
	if errors.Is(err, cd.ErrNoPreviousContainerLog) {
		writeJSON(w, http.StatusNotFound, map[string]any{
			"error":        err.Error(),
			"code":         "NO_PREVIOUS_CONTAINER",
			"has_previous": false,
		})
		return
	}
	writeClusterErr(w, err)
}

func writePodLogDownload(w http.ResponseWriter, podName, container, logs string) {
	podPart := sanitizeDownloadSegment(podName, "pod")
	ctrPart := sanitizeDownloadSegment(container, "all")
	filename := fmt.Sprintf("%s-%s.log", podPart, ctrPart)
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, logs)
}

func (s *Server) handleClusterNodeDrain(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid cluster id")
		return
	}
	var req struct {
		IgnoreDaemonSets   *bool  `json:"ignore_daemonsets"`
		DeleteEmptyDirData bool   `json:"delete_empty_dir_data"`
		GracePeriodSeconds *int64 `json:"grace_period_seconds"`
		DryRun             bool   `json:"dry_run"`
	}
	if r.Body != nil {
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
			writeError(w, http.StatusBadRequest, "invalid json body")
			return
		}
	}
	ignoreDS := true
	if req.IgnoreDaemonSets != nil {
		ignoreDS = *req.IgnoreDaemonSets
	}
	dryRun := req.DryRun || parseBoolQuery(r, "dry_run")

	res, err := s.svc.DrainClusterNode(r.Context(), id, r.PathValue("nodeName"), cd.NodeDrainOptions{
		IgnoreDaemonSets:   ignoreDS,
		DeleteEmptyDirData: req.DeleteEmptyDirData,
		GracePeriodSeconds: req.GracePeriodSeconds,
		DryRun:             dryRun,
	}, principal(r).Username)
	if err != nil {
		writeClusterErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleClusterPodLogsAdvanced(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid cluster id")
		return
	}
	opts, err := parsePodLogQueryOptions(r, 200, false)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	podName := r.PathValue("podName")
	logs, err := s.svc.GetClusterPodLogsWithOptions(r.Context(), id, r.PathValue("namespace"), podName, opts, principal(r).Username)
	if err != nil {
		writePodLogErr(w, err)
		return
	}
	if opts.Download {
		writePodLogDownload(w, podName, opts.Container, logs)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"logs":      logs,
		"previous":  opts.Previous,
		"container": opts.Container,
	})
}

func (s *Server) handleClusterPodLogsStreamAdvanced(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid cluster id")
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}
	opts, err := parsePodLogQueryOptions(r, 200, true)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	stream, err := s.svc.OpenClusterPodLogStreamWithOptions(
		r.Context(),
		id,
		r.PathValue("namespace"),
		r.PathValue("podName"),
		opts,
		principal(r).Username,
	)
	if err != nil {
		writePodLogErr(w, err)
		return
	}
	defer stream.Close()

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("Content-Encoding", "identity")
	w.Header().Set("X-Accel-Buffering", "no")

	fmt.Fprintf(w, "event: ready\ndata: {\"streaming\":true}\n\n")
	flusher.Flush()

	type logChunk struct {
		line string
		err  error
	}
	lines := make(chan logChunk, 64)
	go func() {
		defer close(lines)
		reader := bufio.NewReaderSize(stream, 32*1024)
		for {
			line, readErr := reader.ReadString('\n')
			if len(line) > 0 {
				line = strings.TrimSuffix(line, "\n")
				line = strings.TrimSuffix(line, "\r")
				select {
				case lines <- logChunk{line: strings.ToValidUTF8(line, "\uFFFD")}:
				case <-r.Context().Done():
					return
				}
			}
			if readErr != nil {
				if readErr != io.EOF {
					select {
					case lines <- logChunk{err: readErr}:
					case <-r.Context().Done():
					}
				}
				return
			}
		}
	}()

	keepalive := time.NewTicker(15 * time.Second)
	defer keepalive.Stop()
	lastAuthCheck := time.Now()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-keepalive.C:
			if !s.streamAuthorized(r) {
				return
			}
			fmt.Fprintf(w, ": keepalive\n\n")
			flusher.Flush()
		case chunk, ok := <-lines:
			if !ok {
				fmt.Fprintf(w, "event: eof\ndata: {\"eof\":true}\n\n")
				flusher.Flush()
				return
			}
			if time.Since(lastAuthCheck) >= 5*time.Second {
				if !s.streamAuthorized(r) {
					return
				}
				lastAuthCheck = time.Now()
			}
			if chunk.err != nil {
				if b, mErr := json.Marshal(map[string]string{"error": chunk.err.Error()}); mErr == nil {
					fmt.Fprintf(w, "event: error\ndata: %s\n\n", b)
					flusher.Flush()
				}
				return
			}
			if b, mErr := json.Marshal(map[string]string{"line": chunk.line}); mErr == nil {
				fmt.Fprintf(w, "data: %s\n\n", b)
				flusher.Flush()
			}
		}
	}
}

func (s *Server) handleEnvPodLogsAdvanced(w http.ResponseWriter, r *http.Request) {
	code := r.PathValue("code")
	envCode := r.PathValue("envCode")
	podName := r.PathValue("podName")
	opts, err := parsePodLogQueryOptions(r, 100, false)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	logs, err := s.svc.GetEnvPodLogsWithOptions(r.Context(), code, envCode, podName, opts)
	if err != nil {
		writePodLogErr(w, err)
		return
	}
	if opts.Download {
		writePodLogDownload(w, podName, opts.Container, logs)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"pod":       podName,
		"container": opts.Container,
		"previous":  opts.Previous,
		"logs":      logs,
	})
}

func (s *Server) handleClusterApplyYAMLAdvanced(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid cluster id")
		return
	}
	var req struct {
		YAML             string `json:"yaml"`
		DefaultNamespace string `json:"default_namespace"`
		DryRun           bool   `json:"dry_run"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	dryRun := req.DryRun || parseBoolQuery(r, "dry_run")
	if dryRun {
		dr, err := s.svc.DryRunApplyClusterYAML(r.Context(), id, req.YAML, req.DefaultNamespace, principal(r).Username)
		if err != nil {
			writeClusterErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, dr)
		return
	}
	res, err := s.svc.ApplyClusterYAML(r.Context(), id, req.YAML, req.DefaultNamespace, principal(r).Username)
	if err != nil {
		writeClusterErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleClusterUpdateResourceYAML(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid cluster id")
		return
	}
	var req struct {
		YAML   string `json:"yaml"`
		DryRun bool   `json:"dry_run"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	dryRun := req.DryRun || parseBoolQuery(r, "dry_run")
	applied, dryRunRes, err := s.svc.UpdateClusterResourceYAML(
		r.Context(),
		id,
		r.PathValue("kind"),
		r.PathValue("namespace"),
		r.PathValue("name"),
		req.YAML,
		dryRun,
		principal(r).Username,
	)
	if err != nil {
		writeClusterErr(w, err)
		return
	}
	if dryRun {
		writeJSON(w, http.StatusOK, dryRunRes)
		return
	}
	writeJSON(w, http.StatusOK, applied)
}

func (s *Server) handleClusterEventsAdvanced(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid cluster id")
		return
	}
	q := r.URL.Query()
	limit := 100
	if v := q.Get("limit"); v != "" {
		if n, parseErr := strconv.Atoi(v); parseErr == nil && n > 0 {
			limit = n
		}
	}
	kind := strings.TrimSpace(q.Get("kind"))
	if kind == "" {
		kind = strings.TrimSpace(q.Get("object_kind"))
	}
	res, err := s.svc.QueryClusterEvents(r.Context(), id, cd.ClusterEventsQuery{
		Namespace:  q.Get("namespace"),
		Type:       q.Get("type"),
		ObjectKind: kind,
		ObjectName: q.Get("object_name"),
		Query:      q.Get("q"),
		Limit:      limit,
	}, principal(r).Username)
	if err != nil {
		writeClusterErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}
