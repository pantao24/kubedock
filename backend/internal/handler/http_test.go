package handler

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/kubedock/kubedock/internal/engine/cd"
	"github.com/kubedock/kubedock/internal/engine/ci"
	"github.com/kubedock/kubedock/internal/engine/dag"
	"github.com/kubedock/kubedock/internal/realtime"
	"github.com/kubedock/kubedock/internal/service"
)

func TestRollbackForwardsActor(t *testing.T) {
	hub := realtime.NewHub()
	svc := service.NewKubeDockService(ci.NewMockRunner(), cd.NewMockDeployer(), hub)
	srv := NewServer(svc, hub)
	id := svc.ListReleases("order-api")[0].ID
	req := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/releases/%d/rollback", id), nil)
	req.Header.Set("X-KubeDock-User", "auditor")
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)
	if w.Code < 400 || !strings.Contains(w.Body.String(), "权限不足") {
		t.Fatal(w.Code, w.Body.String())
	}
	if a := svc.ListAuditLogs()[0]; a.Role != service.RoleViewer || a.Status != "blocked" {
		t.Fatal(a)
	}
}

type streamRecorder struct {
	*httptest.ResponseRecorder
	onFlush func()
}

func (w streamRecorder) Flush() {
	w.ResponseRecorder.Flush()
	w.onFlush()
}

func TestRunStreamSubscribesBeforeSnapshotFlush(t *testing.T) {
	hub := realtime.NewHub()
	svc := service.NewKubeDockService(ci.NewMockRunner(), cd.NewMockDeployer(), hub)
	srv := NewServer(svc, hub)
	if _, err := svc.UpdateAppPipeline("order-api", []dag.StepDef{{Key: "gate", Type: dag.StepTypeApproval}}); err != nil {
		t.Fatal(err)
	}
	run, err := svc.TriggerRun("order-api", "main", cd.StrategyRolling, "xiaoming")
	if err != nil {
		t.Fatal(err)
	}
	defer svc.CancelRun(run.ID)
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	req := httptest.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("/api/v1/runs/%d/events/stream", run.ID), nil)
	req.Header.Set("X-KubeDock-User", "xiaoming")
	recorder := httptest.NewRecorder()
	first := true
	w := streamRecorder{recorder, func() {
		if first {
			first = false
			hub.Publish(fmt.Sprintf("run:%d", run.ID), realtime.Event{Type: "run_update", Data: "terminal-marker"})
		} else if strings.Contains(recorder.Body.String(), "terminal-marker") {
			cancel()
		}
	}}
	srv.ServeHTTP(w, req)
	if !strings.Contains(recorder.Body.String(), "terminal-marker") {
		t.Fatal("lost event during first flush")
	}
}
