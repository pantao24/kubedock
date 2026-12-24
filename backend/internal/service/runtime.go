package service

import (
	"context"
	"encoding/json"
	"log"
	"time"

	"github.com/kubedock/kubedock/internal/db"
	"github.com/kubedock/kubedock/internal/engine/dag"
)

func runtimeStore(store db.Store) db.RuntimeStore {
	runtime, _ := store.(db.RuntimeStore)
	return runtime
}

func saveRun(ctx context.Context, store db.RuntimeStore, run *PipelineRun) error {
	if store == nil {
		return nil
	}
	payload, err := json.Marshal(run)
	if err != nil {
		return err
	}
	steps := make(map[string]json.RawMessage, len(run.Steps))
	for _, step := range run.Steps {
		steps[step.Key], err = json.Marshal(step)
		if err != nil {
			return err
		}
	}
	return store.SaveRun(ctx, run.ID, run.AppCode, run.Status, run.CreatedAt, run.FinishedAt, payload, steps)
}

func (s *KubeDockService) saveRunLocked(run *PipelineRun) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return saveRun(ctx, runtimeStore(s.store), run)
}

func (s *KubeDockService) recordRunLocked(run *PipelineRun) {
	if err := s.saveRunLocked(run); err != nil {
		log.Printf("[postgres] persist run %d: %v", run.ID, err)
	}
}

func (s *KubeDockService) restoreRuntimeLocked(ctx context.Context, store db.RuntimeStore) error {
	if store == nil {
		return nil
	}
	rows, err := store.LoadRuns(ctx)
	if err != nil {
		return err
	}
	logs, err := store.LoadStepLogs(ctx)
	if err != nil {
		return err
	}
	sessions, err := store.LoadSessions(ctx)
	if err != nil {
		return err
	}
	now := time.Now()
	for _, row := range rows {
		run := new(PipelineRun)
		if err := json.Unmarshal(row, run); err != nil {
			return err
		}
		run.stepLogs = make(map[string][]LogRecord)
		switch run.Status {
		case "running", "queued", "waiting_approval":
			run.Status = "failed"
			run.FinishedAt = &now
			run.Error = "控制面重启中断"
			for i := range run.Steps {
				step := &run.Steps[i]
				switch string(step.Status) {
				case "running", "pending", "queued", "waiting_approval":
					step.Status = dag.StatusFailed
					step.Error = run.Error
					step.FinishedAt = &now
				}
			}
			if err := saveRun(ctx, store, run); err != nil {
				return err
			}
		}
		s.runs[run.ID] = run
		s.nextRunID = max(s.nextRunID, run.ID+1)
	}
	for _, l := range logs {
		if run := s.runs[l.RunID]; run != nil {
			run.stepLogs[l.StepKey] = append(run.stepLogs[l.StepKey], LogRecord{Seq: l.Seq, Level: l.Level, Message: l.Message, Timestamp: l.CreatedAt})
		}
	}
	for _, row := range sessions {
		s.auth.sessions[row.Hash] = session{memberID: row.UserID, username: row.Username, expires: row.Expires}
	}
	return nil
}
