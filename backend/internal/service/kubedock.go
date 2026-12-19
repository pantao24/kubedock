package service

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/kubedock/kubedock/internal/engine/cd"
	"github.com/kubedock/kubedock/internal/engine/ci"
	"github.com/kubedock/kubedock/internal/engine/dag"
	"github.com/kubedock/kubedock/internal/realtime"
)

type AppSummary struct {
	ID              int64              `json:"id"`
	Code            string             `json:"code"`
	Name            string             `json:"name"`
	RepoURL         string             `json:"repo_url"`
	DefaultBranch   string             `json:"default_branch"`
	ImageRepository string             `json:"image_repository"`
	RegistryType    string             `json:"registry_type"`
	Environments    []EnvState         `json:"environments"`
	PipelineSteps   []dag.StepDef      `json:"pipeline_steps"`
}

type EnvState struct {
	Code           string      `json:"code"`
	Name           string      `json:"name"`
	Cluster        string      `json:"cluster"`
	Namespace      string      `json:"namespace"`
	Strategy       cd.Strategy `json:"strategy"`
	ActiveColor    string      `json:"active_color"`
	CurrentImage   string      `json:"current_image"`
	Replicas       int32       `json:"replicas"`
	RequireApprove bool        `json:"require_approve"`
}

type LogRecord struct {
	Seq       int       `json:"seq"`
	Level     string    `json:"level"`
	Message   string    `json:"message"`
	Timestamp time.Time `json:"timestamp"`
}

type Artifact struct {
	ID         int64     `json:"id"`
	AppCode    string    `json:"app_code"`
	RunID      int64     `json:"run_id"`
	Tag        string    `json:"tag"`
	FullImage  string    `json:"full_image"`
	Digest     string    `json:"digest"`
	Branch     string    `json:"branch"`
	Commit     string    `json:"commit"`
	CreatedAt  time.Time `json:"created_at"`
}

type ReleaseRecord struct {
	ID            int64       `json:"id"`
	AppCode       string      `json:"app_code"`
	Environment   string      `json:"environment"`
	Strategy      cd.Strategy `json:"strategy"`
	Action        string      `json:"action"` // deploy / rollback
	Image         string      `json:"image"`
	PreviousImage string      `json:"previous_image"`
	ActiveColor   string      `json:"active_color"`
	Status        string      `json:"status"`
	RenderedYAML  string      `json:"rendered_yaml"`
	CreatedAt     time.Time   `json:"created_at"`
}

type PipelineRun struct {
	ID           int64                `json:"id"`
	RunNumber    int                  `json:"run_number"`
	AppCode      string               `json:"app_code"`
	Branch       string               `json:"branch"`
	Commit       string               `json:"commit"`
	Strategy     cd.Strategy          `json:"strategy"`
	Status       string               `json:"status"` // running / waiting_approval / succeeded / failed / canceled / rejected
	Steps        []dag.StepState      `json:"steps"`
	Artifact     *Artifact            `json:"artifact,omitempty"`
	RenderedYAML string               `json:"rendered_yaml,omitempty"`
	CreatedAt    time.Time            `json:"created_at"`
	FinishedAt   *time.Time           `json:"finished_at,omitempty"`
	stepLogs     map[string][]LogRecord
	engine       *dag.Engine
}

type KubeDockService struct {
	mu           sync.RWMutex
	ciRunner     ci.StepRunner
	cdDeployer   cd.Deployer
	hub          *realtime.Hub
	apps         map[string]*AppSummary
	runs         map[int64]*PipelineRun
	artifacts    []Artifact
	releases     []ReleaseRecord
	activeEnv    map[string]bool // app:env lock
	nextRunID    int64
	nextArtID    int64
	nextRelID    int64
}

func NewKubeDockService(ciRunner ci.StepRunner, cdDeployer cd.Deployer, hub *realtime.Hub) *KubeDockService {
	svc := &KubeDockService{
		ciRunner:   ciRunner,
		cdDeployer: cdDeployer,
		hub:        hub,
		apps:       make(map[string]*AppSummary),
		runs:       make(map[int64]*PipelineRun),
		activeEnv:  make(map[string]bool),
		nextRunID:  1,
		nextArtID:  1,
		nextRelID:  1,
	}
	svc.seedDemoData()
	return svc
}

func (s *KubeDockService) seedDemoData() {
	steps := []dag.StepDef{
		{Key: "clone", Name: "拉取代码 (Git Clone)", Type: dag.StepTypeContainer},
		{Key: "unit-test", Name: "单元测试 (Go Test)", Type: dag.StepTypeContainer, DependsOn: []string{"clone"}},
		{Key: "lint", Name: "代码检查 (Lint)", Type: dag.StepTypeContainer, DependsOn: []string{"clone"}},
		{Key: "kaniko-build", Name: "构建推送镜像 (Kaniko)", Type: dag.StepTypeKanikoBuild, DependsOn: []string{"unit-test", "lint"}},
		{Key: "deploy-dev", Name: "发布开发环境 (Dev)", Type: dag.StepTypeK8sDeploy, DependsOn: []string{"kaniko-build"}, Config: map[string]string{"env": "dev"}},
		{Key: "approve-prod", Name: "生产环境审批", Type: dag.StepTypeApproval, DependsOn: []string{"deploy-dev"}},
		{Key: "deploy-prod", Name: "发布生产环境 (Prod)", Type: dag.StepTypeK8sDeploy, DependsOn: []string{"approve-prod"}, Config: map[string]string{"env": "prod"}},
	}

	s.apps["order-api"] = &AppSummary{
		ID:              1,
		Code:            "order-api",
		Name:            "订单核心服务",
		RepoURL:         "https://github.com/acme/order-api.git",
		DefaultBranch:   "main",
		ImageRepository: "ghcr.io/acme/order-api",
		RegistryType:    "ghcr (OCI V2)",
		PipelineSteps:   steps,
		Environments: []EnvState{
			{
				Code:           "dev",
				Name:           "开发环境",
				Cluster:        "k8s-dev-cluster",
				Namespace:      "dev-trade",
				Strategy:       cd.StrategyRolling,
				ActiveColor:    "blue",
				CurrentImage:   "ghcr.io/acme/order-api:v1.4.0",
				Replicas:       2,
				RequireApprove: false,
			},
			{
				Code:           "prod",
				Name:           "生产环境",
				Cluster:        "k8s-prod-cluster",
				Namespace:      "prod-trade",
				Strategy:       cd.StrategyBlueGreen,
				ActiveColor:    "blue",
				CurrentImage:   "ghcr.io/acme/order-api:v1.4.0",
				Replicas:       4,
				RequireApprove: true,
			},
		},
	}

	baseArt := Artifact{
		ID:        s.nextArtID,
		AppCode:   "order-api",
		RunID:     0,
		Tag:       "v1.4.0",
		FullImage: "ghcr.io/acme/order-api:v1.4.0",
		Digest:    "sha256:4a1f9c88e0b27c61e5a1d9b34410f3c2",
		Branch:    "main",
		Commit:    "8c1a3f2",
		CreatedAt: time.Now().Add(-2 * time.Hour),
	}
	s.nextArtID++
	s.artifacts = append(s.artifacts, baseArt)

	s.releases = append(s.releases, ReleaseRecord{
		ID:            s.nextRelID,
		AppCode:       "order-api",
		Environment:   "prod",
		Strategy:      cd.StrategyBlueGreen,
		Action:        "deploy",
		Image:         baseArt.FullImage,
		PreviousImage: "ghcr.io/acme/order-api:v1.3.9",
		ActiveColor:   "blue",
		Status:        "succeeded",
		RenderedYAML: cd.RenderDeploymentYAML(cd.DeploySpec{
			ReleaseID:    s.nextRelID,
			AppCode:      "order-api",
			Namespace:    "prod-trade",
			WorkloadName: "order-api",
			Image:        baseArt.FullImage,
			Strategy:     cd.StrategyBlueGreen,
			Replicas:     4,
		}, "blue"),
		CreatedAt: time.Now().Add(-2 * time.Hour),
	})
	s.nextRelID++
}

func (s *KubeDockService) ListApps() []AppSummary {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]AppSummary, 0, len(s.apps))
	for _, a := range s.apps {
		cp := *a
		cp.Environments = append([]EnvState(nil), a.Environments...)
		out = append(out, cp)
	}
	return out
}

func (s *KubeDockService) ListRuns() []*PipelineRun {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*PipelineRun, 0, len(s.runs))
	for _, r := range s.runs {
		out = append(out, s.cloneRunLocked(r))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID > out[j].ID })
	return out
}

func (s *KubeDockService) GetRun(id int64) (*PipelineRun, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	r, ok := s.runs[id]
	if !ok {
		return nil, fmt.Errorf("run %d not found", id)
	}
	return s.cloneRunLocked(r), nil
}

func (s *KubeDockService) GetStepLogs(runID int64, stepKey string) ([]LogRecord, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	r, ok := s.runs[runID]
	if !ok {
		return nil, fmt.Errorf("run %d not found", runID)
	}
	logs := r.stepLogs[stepKey]
	out := make([]LogRecord, len(logs))
	copy(out, logs)
	return out, nil
}

func (s *KubeDockService) ListArtifacts(appCode string) []Artifact {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Artifact, 0, len(s.artifacts))
	for i := len(s.artifacts) - 1; i >= 0; i-- {
		if appCode == "" || s.artifacts[i].AppCode == appCode {
			out = append(out, s.artifacts[i])
		}
	}
	return out
}

func (s *KubeDockService) ListReleases(appCode string) []ReleaseRecord {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]ReleaseRecord, 0, len(s.releases))
	for i := len(s.releases) - 1; i >= 0; i-- {
		if appCode == "" || s.releases[i].AppCode == appCode {
			out = append(out, s.releases[i])
		}
	}
	return out
}

func (s *KubeDockService) UpdateProdStrategy(appCode string, strategy cd.Strategy) error {
	if strategy != cd.StrategyRolling && strategy != cd.StrategyBlueGreen && strategy != cd.StrategyCanary {
		return fmt.Errorf("unsupported strategy: %s", strategy)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	app, ok := s.apps[appCode]
	if !ok {
		return fmt.Errorf("app %q not found", appCode)
	}
	for i := range app.Environments {
		if app.Environments[i].Code == "prod" {
			app.Environments[i].Strategy = strategy
			return nil
		}
	}
	return errors.New("prod environment not found")
}

func (s *KubeDockService) TriggerRun(appCode, branch string, prodStrategy cd.Strategy) (*PipelineRun, error) {
	s.mu.Lock()
	app, ok := s.apps[appCode]
	if !ok {
		s.mu.Unlock()
		return nil, fmt.Errorf("app %q not found", appCode)
	}
	if branch == "" {
		branch = app.DefaultBranch
	}
	if prodStrategy == "" {
		prodStrategy = cd.StrategyBlueGreen
	}
	for i := range app.Environments {
		if app.Environments[i].Code == "prod" {
			app.Environments[i].Strategy = prodStrategy
		}
	}

	runID := s.nextRunID
	s.nextRunID++
	runNum := int(runID)
	tag := fmt.Sprintf("v1.4.%d", runNum)
	commit := fmt.Sprintf("%07x", time.Now().UnixNano()&0xfffffff)
	fullImage := fmt.Sprintf("%s:%s", app.ImageRepository, tag)

	run := &PipelineRun{
		ID:        runID,
		RunNumber: runNum,
		AppCode:   app.Code,
		Branch:    branch,
		Commit:    commit,
		Strategy:  prodStrategy,
		Status:    "running",
		CreatedAt: time.Now(),
		stepLogs:  make(map[string][]LogRecord),
	}

	appendLog := func(stepKey, level, msg string) {
		s.mu.Lock()
		seq := len(run.stepLogs[stepKey]) + 1
		rec := LogRecord{
			Seq:       seq,
			Level:     level,
			Message:   msg,
			Timestamp: time.Now(),
		}
		run.stepLogs[stepKey] = append(run.stepLogs[stepKey], rec)
		s.mu.Unlock()

		s.hub.Publish(fmt.Sprintf("run:%d:step:%s", runID, stepKey), realtime.Event{
			Type: "log",
			Data: rec,
		})
	}

	eng, err := dag.NewEngine(app.PipelineSteps, 4, func(ctx context.Context, step dag.StepDef) error {
		switch step.Type {
		case dag.StepTypeContainer, dag.StepTypeKanikoBuild:
			err := s.ciRunner.RunStep(ctx, ci.StepSpec{
				RunID:      runID,
				StepKey:    step.Key,
				StepName:   step.Name,
				StepType:   string(step.Type),
				Branch:     branch,
				Commit:     commit,
				Repository: app.RepoURL,
				Dockerfile: "./Dockerfile (Go Multi-Stage Template)",
				TargetTag:  fullImage,
			}, func(entry ci.LogEntry) {
				appendLog(step.Key, entry.Level, entry.Message)
			})
			if err != nil {
				return err
			}
			if step.Type == dag.StepTypeKanikoBuild {
				s.mu.Lock()
				art := Artifact{
					ID:        s.nextArtID,
					AppCode:   app.Code,
					RunID:     runID,
					Tag:       tag,
					FullImage: fullImage,
					Digest:    fmt.Sprintf("sha256:9f84c2a7e1d0b4431a8f0c7d9e3b2f%02d", runNum),
					Branch:    branch,
					Commit:    commit,
					CreatedAt: time.Now(),
				}
				s.nextArtID++
				s.artifacts = append(s.artifacts, art)
				run.Artifact = &art
				s.mu.Unlock()
			}
			return nil

		case dag.StepTypeK8sDeploy:
			envCode := step.Config["env"]
			if envCode == "" {
				envCode = "dev"
			}
			lockKey := fmt.Sprintf("%s:%s", app.Code, envCode)
			s.mu.Lock()
			if s.activeEnv[lockKey] {
				s.mu.Unlock()
				return fmt.Errorf("environment %s already has an active deployment", envCode)
			}
			s.activeEnv[lockKey] = true
			var env *EnvState
			for i := range app.Environments {
				if app.Environments[i].Code == envCode {
					env = &app.Environments[i]
					break
				}
			}
			relID := s.nextRelID
			s.nextRelID++
			spec := cd.DeploySpec{
				ReleaseID:     relID,
				AppCode:       app.Code,
				Environment:   envCode,
				ClusterName:   env.Cluster,
				Namespace:     env.Namespace,
				WorkloadName:  app.Code,
				Image:         fullImage,
				PreviousImage: env.CurrentImage,
				Strategy:      env.Strategy,
				ActiveColor:   env.ActiveColor,
				Replicas:      env.Replicas,
			}
			s.mu.Unlock()
			defer func() {
				s.mu.Lock()
				delete(s.activeEnv, lockKey)
				s.mu.Unlock()
			}()

			res, err := s.cdDeployer.Deploy(ctx, spec, func(entry cd.LogEntry) {
				appendLog(step.Key, entry.Level, entry.Message)
			})
			if err != nil {
				return err
			}

			s.mu.Lock()
			env.CurrentImage = fullImage
			env.ActiveColor = res.NewActiveColor
			run.RenderedYAML = res.RenderedYAML
			s.releases = append(s.releases, ReleaseRecord{
				ID:            relID,
				AppCode:       app.Code,
				Environment:   envCode,
				Strategy:      spec.Strategy,
				Action:        "deploy",
				Image:         fullImage,
				PreviousImage: spec.PreviousImage,
				ActiveColor:   res.NewActiveColor,
				Status:        "succeeded",
				RenderedYAML:  res.RenderedYAML,
				CreatedAt:     time.Now(),
			})
			s.mu.Unlock()
			return nil
		default:
			return nil
		}
	}, func(st dag.StepState) {
		s.mu.Lock()
		run.Steps = run.engine.Snapshot()
		if st.Status == dag.StatusWaitingApproval {
			run.Status = "waiting_approval"
		} else if run.Status == "waiting_approval" && st.Status == dag.StatusSucceeded {
			run.Status = "running"
		}
		snap := s.cloneRunLocked(run)
		s.mu.Unlock()

		s.hub.Publish(fmt.Sprintf("run:%d", runID), realtime.Event{
			Type: "run_update",
			Data: snap,
		})
	})
	if err != nil {
		s.mu.Unlock()
		return nil, err
	}

	run.engine = eng
	run.Steps = eng.Snapshot()
	s.runs[runID] = run
	initialSnap := s.cloneRunLocked(run)
	s.mu.Unlock()

	go func() {
		err := eng.Run(context.Background())
		s.mu.Lock()
		now := time.Now()
		run.FinishedAt = &now
		run.Steps = eng.Snapshot()
		switch {
		case err == nil:
			run.Status = "succeeded"
		case errors.Is(err, context.Canceled):
			run.Status = "canceled"
		default:
			if hasRejected(run.Steps) {
				run.Status = "rejected"
			} else {
				run.Status = "failed"
			}
		}
		finalSnap := s.cloneRunLocked(run)
		s.mu.Unlock()

		s.hub.Publish(fmt.Sprintf("run:%d", runID), realtime.Event{
			Type: "run_update",
			Data: finalSnap,
		})
	}()

	return initialSnap, nil
}

func (s *KubeDockService) ApproveStep(runID int64, stepKey string, approved bool, comment string) error {
	s.mu.RLock()
	run, ok := s.runs[runID]
	s.mu.RUnlock()
	if !ok {
		return fmt.Errorf("run %d not found", runID)
	}
	return run.engine.Approve(stepKey, approved, comment)
}

func (s *KubeDockService) CancelRun(runID int64) error {
	s.mu.RLock()
	run, ok := s.runs[runID]
	s.mu.RUnlock()
	if !ok {
		return fmt.Errorf("run %d not found", runID)
	}
	run.engine.Cancel()
	return nil
}

// RollbackRelease performs an instant rollback to a historical release record.
func (s *KubeDockService) RollbackRelease(releaseID int64) (*ReleaseRecord, error) {
	s.mu.Lock()
	var target *ReleaseRecord
	for i := range s.releases {
		if s.releases[i].ID == releaseID {
			cp := s.releases[i]
			target = &cp
			break
		}
	}
	if target == nil {
		s.mu.Unlock()
		return nil, fmt.Errorf("release %d not found", releaseID)
	}
	app, ok := s.apps[target.AppCode]
	if !ok {
		s.mu.Unlock()
		return nil, fmt.Errorf("app %q not found", target.AppCode)
	}
	var env *EnvState
	for i := range app.Environments {
		if app.Environments[i].Code == target.Environment {
			env = &app.Environments[i]
			break
		}
	}
	if env == nil {
		s.mu.Unlock()
		return nil, fmt.Errorf("environment %q not found", target.Environment)
	}

	newRelID := s.nextRelID
	s.nextRelID++
	prevImage := env.CurrentImage
	spec := cd.DeploySpec{
		ReleaseID:     newRelID,
		AppCode:       app.Code,
		Environment:   env.Code,
		ClusterName:   env.Cluster,
		Namespace:     env.Namespace,
		WorkloadName:  app.Code,
		Image:         target.Image,
		PreviousImage: prevImage,
		Strategy:      env.Strategy,
		ActiveColor:   env.ActiveColor,
		Replicas:      env.Replicas,
		IsRollback:    true,
	}
	s.mu.Unlock()

	res, err := s.cdDeployer.Deploy(context.Background(), spec, func(cd.LogEntry) {})
	if err != nil {
		return nil, err
	}

	s.mu.Lock()
	env.CurrentImage = target.Image
	env.ActiveColor = res.NewActiveColor
	rec := ReleaseRecord{
		ID:            newRelID,
		AppCode:       app.Code,
		Environment:   env.Code,
		Strategy:      spec.Strategy,
		Action:        "rollback",
		Image:         target.Image,
		PreviousImage: prevImage,
		ActiveColor:   res.NewActiveColor,
		Status:        "succeeded",
		RenderedYAML:  res.RenderedYAML,
		CreatedAt:     time.Now(),
	}
	s.releases = append(s.releases, rec)
	s.mu.Unlock()

	return &rec, nil
}

func (s *KubeDockService) cloneRunLocked(r *PipelineRun) *PipelineRun {
	cp := *r
	cp.Steps = append([]dag.StepState(nil), r.Steps...)
	cp.stepLogs = nil
	cp.engine = nil
	return &cp
}

func hasRejected(steps []dag.StepState) bool {
	for _, st := range steps {
		if st.Status == dag.StatusRejected {
			return true
		}
	}
	return false
}
