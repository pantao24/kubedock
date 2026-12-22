package handler

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"github.com/kubedock/kubedock/internal/engine/cd"
)

const (
	execIdleTimeout  = 15 * time.Minute
	execPingInterval = 30 * time.Second
	execPongWait     = 60 * time.Second
	execWriteWait    = 10 * time.Second
)

// handleClusterPodLogsStream streams real-time Kubernetes Pod logs via Server-Sent Events (SSE).
func (s *Server) handleClusterPodLogsStream(w http.ResponseWriter, r *http.Request) {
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

	tail := int64(200)
	if v := r.URL.Query().Get("tail"); v != "" {
		if n, parseErr := strconv.ParseInt(v, 10, 64); parseErr == nil && n > 0 {
			tail = n
		}
	}
	follow := r.URL.Query().Get("follow") != "false"
	previous := r.URL.Query().Get("previous") == "true"
	timestamps := r.URL.Query().Get("timestamps") == "true"
	container := r.URL.Query().Get("container")

	stream, err := s.svc.OpenClusterPodLogStream(
		r.Context(),
		id,
		r.PathValue("namespace"),
		r.PathValue("podName"),
		container,
		tail,
		follow,
		previous,
		timestamps,
		principal(r).Username,
	)
	if err != nil {
		writeClusterErr(w, err)
		return
	}
	defer stream.Close()

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("Content-Encoding", "identity")
	w.Header().Set("X-Accel-Buffering", "no")

	// Signal initial connection establishment immediately.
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

// handleClusterPodExecTicket mints a short-lived (30s) single-use ticket for WebSocket container exec.
func (s *Server) handleClusterPodExecTicket(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid cluster id")
		return
	}
	var req struct {
		Container string `json:"container"`
		Shell     string `json:"shell"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req)

	resp, err := s.svc.IssueClusterPodExecTicket(
		id,
		r.PathValue("namespace"),
		r.PathValue("podName"),
		req.Container,
		req.Shell,
		principal(r).Username,
	)
	if err != nil {
		writeClusterErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) checkWSOrigin(r *http.Request) bool {
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" {
		return true
	}
	if s.origins[origin] {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	return strings.EqualFold(u.Host, r.Host)
}

type wsClientMessage struct {
	Type string `json:"type"` // "input" | "resize" | "ping"
	Data string `json:"data,omitempty"`
	Cols uint16 `json:"cols,omitempty"`
	Rows uint16 `json:"rows,omitempty"`
}

type wsServerMessage struct {
	Type      string `json:"type"` // "ready" | "output" | "error" | "exit" | "pong"
	Data      string `json:"data,omitempty"`
	Message   string `json:"message,omitempty"`
	Reason    string `json:"reason,omitempty"`
	Cluster   string `json:"cluster,omitempty"`
	Namespace string `json:"namespace,omitempty"`
	Pod       string `json:"pod,omitempty"`
	Container string `json:"container,omitempty"`
	Shell     string `json:"shell,omitempty"`
}

type wsOutputWriter struct {
	mu   *sync.Mutex
	conn *websocket.Conn
}

func (w *wsOutputWriter) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	msg := wsServerMessage{
		Type: "output",
		Data: strings.ToValidUTF8(string(p), "\uFFFD"),
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	_ = w.conn.SetWriteDeadline(time.Now().Add(execWriteWait))
	if err := w.conn.WriteJSON(msg); err != nil {
		return 0, err
	}
	return len(p), nil
}

// handleClusterPodExecWS upgrades a single-use ticket request to a WebSocket bridged to client-go Pod exec.
func (s *Server) handleClusterPodExecWS(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid cluster id")
		return
	}
	if !s.checkWSOrigin(r) {
		writeError(w, http.StatusForbidden, "WebSocket 来源未获授权")
		return
	}

	ticket, deployer, err := s.svc.ConsumeClusterPodExecTicket(
		r.URL.Query().Get("ticket"),
		id,
		r.PathValue("namespace"),
		r.PathValue("podName"),
	)
	if err != nil {
		writeError(w, http.StatusUnauthorized, err.Error())
		return
	}

	upgrader := websocket.Upgrader{
		ReadBufferSize:  8192,
		WriteBufferSize: 8192,
		CheckOrigin:     s.checkWSOrigin,
	}
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()

	startedAt := time.Now()
	var writeMu sync.Mutex
	sendJSON := func(m wsServerMessage) {
		writeMu.Lock()
		defer writeMu.Unlock()
		_ = conn.SetWriteDeadline(time.Now().Add(execWriteWait))
		_ = conn.WriteJSON(m)
	}

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	stdinR, stdinW := io.Pipe()
	defer stdinR.Close()
	defer stdinW.Close()

	sizeQueue := cd.NewTerminalSizeChannel()
	defer sizeQueue.Close()
	// Seed sensible default terminal dimensions; frontend sends exact cols/rows on open.
	sizeQueue.Push(120, 32)

	sendJSON(wsServerMessage{
		Type:      "ready",
		Cluster:   ticket.ClusterName,
		Namespace: ticket.Namespace,
		Pod:       ticket.PodName,
		Container: ticket.Container,
		Shell:     ticket.Shell,
	})

	// Idle timer automatically closes abandoned interactive sessions.
	idleTimer := time.NewTimer(execIdleTimeout)
	defer idleTimer.Stop()
	resetIdle := make(chan struct{}, 1)
	touchIdle := func() {
		select {
		case resetIdle <- struct{}{}:
		default:
		}
	}

	var exitMu sync.Mutex
	exitReason := "客户端关闭连接"
	setExitReason := func(reason string) {
		exitMu.Lock()
		if exitReason == "客户端关闭连接" && reason != "" {
			exitReason = reason
		}
		exitMu.Unlock()
	}

	go func() {
		authTicker := time.NewTicker(5 * time.Second)
		defer authTicker.Stop()
		pingTicker := time.NewTicker(execPingInterval)
		defer pingTicker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-resetIdle:
				if !idleTimer.Stop() {
					select {
					case <-idleTimer.C:
					default:
					}
				}
				idleTimer.Reset(execIdleTimeout)
			case <-idleTimer.C:
				setExitReason("空闲超时（15分钟自动断开）")
				sendJSON(wsServerMessage{Type: "exit", Reason: "空闲超时（15 分钟无操作，已自动断开连接）"})
				cancel()
				_ = stdinW.Close()
				return
			case <-authTicker.C:
				if !s.svc.ClusterExecAuthorized(ticket) {
					setExitReason("终端权限已失效")
					cancel()
					_ = stdinW.Close()
					return
				}
			case <-pingTicker.C:
				writeMu.Lock()
				_ = conn.SetWriteDeadline(time.Now().Add(execWriteWait))
				pingErr := conn.WriteMessage(websocket.PingMessage, nil)
				writeMu.Unlock()
				if pingErr != nil {
					cancel()
					return
				}
			}
		}
	}()

	// WebSocket reader goroutine: forwards user keystrokes and terminal resize events into Pod stdin/TTY.
	go func() {
		defer func() {
			_ = stdinW.Close()
			cancel()
		}()
		conn.SetReadLimit(64 * 1024)
		_ = conn.SetReadDeadline(time.Now().Add(execPongWait))
		conn.SetPongHandler(func(string) error {
			_ = conn.SetReadDeadline(time.Now().Add(execPongWait))
			return nil
		})
		for {
			_, raw, readErr := conn.ReadMessage()
			if readErr != nil {
				return
			}
			_ = conn.SetReadDeadline(time.Now().Add(execPongWait))
			var msg wsClientMessage
			if json.Unmarshal(raw, &msg) != nil {
				continue
			}
			switch msg.Type {
			case "input":
				touchIdle()
				if msg.Data != "" {
					if _, wErr := io.WriteString(stdinW, msg.Data); wErr != nil {
						return
					}
				}
			case "resize":
				sizeQueue.Push(msg.Cols, msg.Rows)
			case "ping":
				sendJSON(wsServerMessage{Type: "pong"})
			}
		}
	}()

	stdoutWriter := &wsOutputWriter{mu: &writeMu, conn: conn}
	execErr := deployer.ExecPod(ctx, cd.ExecPodOptions{
		Namespace:         ticket.Namespace,
		PodName:           ticket.PodName,
		Container:         ticket.Container,
		Shell:             ticket.Shell,
		Stdin:             stdinR,
		Stdout:            stdoutWriter,
		TTY:               true,
		TerminalSizeQueue: sizeQueue,
	})

	if execErr != nil && ctx.Err() == nil {
		setExitReason(fmt.Sprintf("执行异常：%v", execErr))
		sendJSON(wsServerMessage{Type: "error", Message: fmt.Sprintf("容器终端异常中断：%v", execErr)})
	} else if ctx.Err() == nil {
		setExitReason("容器 Shell 正常退出")
		sendJSON(wsServerMessage{Type: "exit", Reason: "容器 Shell 进程已退出"})
	}

	exitMu.Lock()
	finalReason := exitReason
	exitMu.Unlock()
	s.svc.RecordClusterPodExecAudit(ticket, startedAt, finalReason)
}
