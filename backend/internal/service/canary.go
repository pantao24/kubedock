package service

import (
	"context"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"time"

	"github.com/kubedock/kubedock/internal/engine/cd"
)

const (
	canaryDeploying = "canary_deploying"
	canaryWaiting   = "waiting_promote"
	canaryPromoting = "promoting"
	canaryAborting  = "aborting"
)

type canaryStart struct {
	cancel context.CancelCauseFunc
	done   <-chan struct{}
}

var errCanaryInterrupted = errors.New("操作人请求中止金丝雀部署")

// CanaryControl is the request body for POST /api/v1/releases/{id}/canary/promote
// and POST /api/v1/releases/{id}/canary/abort. An empty promote body advances one
// step. Full overrides TargetWeight. Abort accepts Reason and remains available
// during a production freeze. A partially applied promotion can retry its saved
// target; an abort is available until the stable Deployment may have been changed.
// The control-plane snapshot stores the operation intent before any Kubernetes write.
type CanaryControl struct {
	TargetWeight int    `json:"target_weight"`
	Full         bool   `json:"full"`
	Reason       string `json:"reason"`
}

var (
	ErrCanaryPermission = errors.New("权限不足，无法操作金丝雀发布")
	ErrCanaryConflict   = errors.New("当前发布状态不允许该操作，或环境正在变更")
	ErrCanaryMissing    = errors.New("金丝雀发布单不存在")
)

func canaryActive(state string) bool {
	return state == canaryDeploying || state == canaryWaiting || state == canaryPromoting || state == canaryAborting
}

func (s *KubeDockService) canaryIndexLocked(id int64) int {
	return slices.IndexFunc(s.releases, func(r ReleaseRecord) bool { return r.ID == id && r.CanaryState != "" })
}

func (s *KubeDockService) saveCanaryLocked(i int, r ReleaseRecord) error {
	r.Status = r.CanaryState
	r.CanaryChangedAt = time.Now()
	if i == -1 {
		s.releases = append(s.releases, r)
		if err := s.flushSnapshotLocked(); err != nil {
			s.releases = s.releases[:len(s.releases)-1]
			return err
		}
	} else {
		prev := s.releases[i]
		s.releases[i] = r
		if err := s.flushSnapshotLocked(); err != nil {
			s.releases[i] = prev
			return err
		}
	}
	return nil
}

func canaryTimeout(env *EnvState) time.Duration {
	if env.DeployTimeoutSec > 0 {
		return time.Duration(env.DeployTimeoutSec) * time.Second
	}
	return 300 * time.Second
}

func (s *KubeDockService) startCanary(ctx context.Context, d cd.Deployer, spec cd.DeploySpec, mode string, run *PipelineRun, unlock func(), emit func(cd.LogEntry)) error {
	weight := spec.Manifest.CanaryWeight
	if weight <= 0 || weight >= 100 {
		weight = 10
	}
	spec.Manifest.CanaryWeight = weight
	steps := []int{weight}
	for _, step := range []int{30, 50, 100} {
		if step > weight {
			steps = append(steps, step)
		}
	}
	spec.CanaryTrafficMode = cd.CanaryMode(spec.Manifest)
	if live, ok := d.(*cd.K8sDeployer); ok {
		probe, stop := context.WithTimeout(ctx, 5*time.Second)
		var err error
		spec.CanaryTrafficMode, err = live.ResolveCanaryMode(probe, spec.Manifest)
		stop()
		if err != nil {
			s.mu.Lock()
			unlock()
			s.mu.Unlock()
			return err
		}
	}
	s.mu.Lock()
	env := findEnv(s.apps[spec.AppCode], spec.Environment)
	timeout, auto := canaryTimeout(env), env.AutoRollback
	if env.DeployTimeoutSec > 0 {
		spec.RolloutTimeout = timeout
	}
	if auto == nil {
		enabled := true
		auto = &enabled
	}
	r := ReleaseRecord{
		ID: spec.ReleaseID, AppCode: spec.AppCode, Environment: spec.Environment,
		Cluster: spec.ClusterName, Namespace: spec.Namespace, Strategy: spec.Strategy,
		ExecutionMode: mode, Action: "deploy", Image: spec.Image, PreviousImage: spec.PreviousImage,
		CanaryState: canaryDeploying, CanaryImage: spec.Image, StableImage: spec.PreviousImage,
		CanaryTarget: weight, CanarySteps: steps, CanaryMode: spec.CanaryTrafficMode,
		AutoRollback: auto, CreatedAt: time.Now(),
		CanaryPreviewService: fmt.Sprintf("%s-canary.%s.svc", spec.WorkloadName, spec.Namespace),
	}
	deployCtx, cancel := context.WithTimeout(ctx, timeout)
	deployCtx, interrupt := context.WithCancelCause(deployCtx)
	done := make(chan struct{})
	if s.canaryStarts == nil {
		s.canaryStarts = make(map[int64]canaryStart)
	}
	s.canaryStarts[r.ID] = canaryStart{interrupt, done}
	defer func() {
		cancel()
		interrupt(nil)
		s.mu.Lock()
		delete(s.canaryStarts, r.ID)
		unlock()
		close(done)
		s.mu.Unlock()
	}()
	err := s.saveCanaryLocked(-1, r)
	s.mu.Unlock()
	if err != nil {
		return err
	}
	result, err := d.Deploy(deployCtx, spec, emit)
	if err != nil {
		r.DiagnosticSummary = "金丝雀部署失败：" + err.Error()
		if errors.Is(deployCtx.Err(), context.DeadlineExceeded) {
			r.DiagnosticSummary = "等待金丝雀实例就绪超时"
		}
		if live, ok := d.(*cd.K8sDeployer); ok && !errors.Is(context.Cause(deployCtx), errCanaryInterrupted) {
			diagCtx, stop := context.WithTimeout(context.Background(), 5*time.Second)
			diagnosis, logs, _ := live.CanaryProblem(diagCtx, spec)
			stop()
			if diagnosis != "" {
				r.DiagnosticSummary += "；" + diagnosis
			}
			r.CanaryLogs = logs
		}
		r.CanaryState = canaryDeploying
		if *auto && !errors.Is(context.Cause(deployCtx), errCanaryInterrupted) {
			r.CanaryState = canaryAborting
			r.CanaryActor = "system"
		}
	} else {
		r.CanaryState = canaryWaiting
		r.CanaryWeight, r.CanaryTarget = weight, 0
		r.RenderedYAML = result.RenderedYAML
		r.DiagnosticSummary = waitingCanarySummary(r)
	}
	s.mu.Lock()
	if result != nil && run != nil {
		run.RenderedYAML = result.RenderedYAML
	}
	if r.CanaryState == canaryAborting {
		s.recordAuditLocked("system", RolePlatformAdmin, "canary_auto_rollback", fmt.Sprintf("release/%d", r.ID), "allowed", r.DiagnosticSummary)
	}
	saveErr := s.saveCanaryLocked(s.canaryIndexLocked(r.ID), r)
	s.mu.Unlock()
	if saveErr == nil && r.CanaryState == canaryAborting {
		saveErr = s.finishCanaryAbort(r, d, spec)
	}
	return errors.Join(err, saveErr)
}

func waitingCanarySummary(r ReleaseRecord) string {
	if r.CanaryMode == "replica_ratio" {
		return fmt.Sprintf("金丝雀暂停观察，目标比例 %d%%，实际流量按就绪副本数近似分配。", r.CanaryWeight)
	}
	return fmt.Sprintf("金丝雀暂停观察，Ingress 权重 %d%%。", r.CanaryWeight)
}

func (s *KubeDockService) canarySpecLocked(r ReleaseRecord) (cd.Deployer, cd.DeploySpec, error) {
	app := s.apps[r.AppCode]
	if app == nil {
		return nil, cd.DeploySpec{}, ErrCanaryConflict
	}
	env := findEnv(app, r.Environment)
	if env == nil || env.Cluster != r.Cluster || env.Namespace != r.Namespace {
		return nil, cd.DeploySpec{}, ErrCanaryConflict
	}
	d := s.cdDeployer
	if r.ExecutionMode != "mock" {
		live, err := s.clusterLocked(r.Cluster, true)
		if err != nil {
			return nil, cd.DeploySpec{}, err
		}
		d = live
	}
	return d, cd.DeploySpec{ReleaseID: r.ID, AppCode: r.AppCode, WorkloadName: r.AppCode, Environment: r.Environment,
		Namespace: r.Namespace, ClusterName: r.Cluster, Image: r.Image, PreviousImage: r.StableImage,
		Strategy: cd.StrategyCanary, Replicas: env.Replicas, Manifest: env.Manifest, ActiveColor: env.ActiveColor, CanaryTrafficMode: r.CanaryMode}, nil
}

func (s *KubeDockService) ControlCanary(id int64, actor string, abort bool, req CanaryControl) (*ReleaseRecord, error) {
	s.mu.Lock()
	i := s.canaryIndexLocked(id)
	if i < 0 {
		s.mu.Unlock()
		return nil, ErrCanaryMissing
	}
	r := s.releases[i]
	action, permission := "canary_promote", "release:deploy"
	if abort {
		action, permission = "canary_abort", "release:rollback"
	}
	name, role := s.resolveActorLocked(actor)
	resource := fmt.Sprintf("release/%d", id)
	decision := s.appDecisionLocked(actor, r.AppCode, r.Environment, permission).Decision
	// Approval was granted at deployment admission. Promote still needs the app's deploy permission.
	if decision != Allow && (abort || decision != Approve || !s.canWriteAppLocked(actor, r.AppCode)) {
		s.recordAuditLocked(name, role, action, resource, "blocked", ErrCanaryPermission.Error())
		s.persistAsyncLocked()
		s.mu.Unlock()
		return nil, ErrCanaryPermission
	}
	if !abort && s.freeze.Enabled && s.canaryProductionLocked(r) {
		err := errors.New("封网期间禁止金丝雀放量")
		s.recordAuditLocked(name, role, action, resource, "blocked", err.Error())
		s.persistAsyncLocked()
		s.mu.Unlock()
		return nil, fmt.Errorf("%w：%s", ErrCanaryConflict, err)
	}
	if abort {
		if start, ok := s.canaryStarts[id]; ok {
			start.cancel(errCanaryInterrupted)
			s.mu.Unlock()
			select {
			case <-start.done:
				return s.ControlCanary(id, actor, abort, req)
			case <-time.After(8 * time.Second):
				return nil, ErrCanaryConflict
			}
		}
	}
	keys := s.envKeysLocked(r.AppCode + ":" + r.Environment)
	unlock := s.claimWriteLocked(keys)
	if unlock == nil {
		s.mu.Unlock()
		return nil, ErrCanaryConflict
	}
	defer func() { s.mu.Lock(); unlock(); s.mu.Unlock() }()
	if (abort && r.CanaryState != canaryWaiting && r.CanaryState != canaryDeploying && r.CanaryState != canaryAborting && !(r.CanaryState == canaryPromoting && r.CanaryTarget < 100)) ||
		(!abort && r.CanaryState != canaryWaiting && r.CanaryState != canaryPromoting) {
		s.mu.Unlock()
		return nil, ErrCanaryConflict
	}
	d, spec, err := s.canarySpecLocked(r)
	if err != nil {
		s.mu.Unlock()
		return nil, err
	}
	r.CanaryActor = name
	if abort {
		r.CanaryState = canaryAborting
		r.DiagnosticSummary = "金丝雀发布已由 " + name + " 中止"
		if req.Reason != "" {
			r.DiagnosticSummary += "：" + req.Reason
		}
	} else {
		target := req.TargetWeight
		if req.Full {
			target = 100
		}
		if r.CanaryState == canaryPromoting {
			if target == 0 {
				target = r.CanaryTarget
			}
			if target != r.CanaryTarget {
				s.mu.Unlock()
				return nil, ErrCanaryConflict
			}
		}
		if target == 0 {
			for _, step := range r.CanarySteps {
				if step > r.CanaryWeight {
					target = step
					break
				}
			}
		}
		if target <= r.CanaryWeight || !slices.Contains(r.CanarySteps, target) {
			s.mu.Unlock()
			return nil, errors.New("目标权重必须是高于当前权重的预设档位")
		}
		r.CanaryState, r.CanaryTarget = canaryPromoting, target
		r.DiagnosticSummary = fmt.Sprintf("金丝雀正在推进至 %d%%。", target)
	}
	s.recordAuditLocked(name, role, action, resource, "allowed", r.DiagnosticSummary)
	err = s.saveCanaryLocked(i, r)
	s.mu.Unlock()
	if err != nil {
		return nil, err
	}
	if abort {
		err = s.finishCanaryAbort(r, d, spec)
	} else {
		err = s.finishCanaryPromote(r, d, spec)
	}
	if err != nil {
		s.mu.Lock()
		failed := s.releases[i]
		failed.DiagnosticSummary += " 操作未完成：" + err.Error()
		s.recordAuditLocked(name, role, action, resource, "failed", failed.DiagnosticSummary)
		saveErr := s.saveCanaryLocked(i, failed)
		s.mu.Unlock()
		return nil, errors.Join(err, saveErr)
	}
	detail, err := s.GetRelease(id)
	if err != nil {
		return nil, err
	}
	return &detail.ReleaseRecord, nil
}

func (s *KubeDockService) finishCanaryAbort(r ReleaseRecord, d cd.Deployer, spec cd.DeploySpec) error {
	if live, ok := d.(*cd.K8sDeployer); ok {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := live.CleanupCanary(ctx, spec); err != nil {
			return err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	r.CanaryState, r.CanaryWeight, r.CanaryTarget = "rolled_back", 0, 0
	r.CanaryPreviewService = ""
	return s.saveCanaryLocked(s.canaryIndexLocked(r.ID), r)
}

func (s *KubeDockService) finishCanaryPromote(r ReleaseRecord, d cd.Deployer, spec cd.DeploySpec) error {
	target := r.CanaryTarget
	var result *cd.DeployResult
	if live, ok := d.(*cd.K8sDeployer); ok {
		s.mu.Lock()
		app := s.apps[r.AppCode]
		env := findEnv(app, r.Environment)
		timeout := canaryTimeout(env)
		if env.DeployTimeoutSec > 0 {
			spec.RolloutTimeout = timeout
		}
		var err error
		if target == 100 {
			spec.RegistryPullSecret, err = s.registryPullSecretLocked(app, spec.Image, r.ExecutionMode)
		}
		s.mu.Unlock()
		if err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		if target == 100 {
			stable := spec
			stable.Strategy = cd.StrategyRolling
			stable.KeepCanaryPool = r.CanaryMode == "replica_ratio"
			result, err = live.Deploy(ctx, stable, nil)
			if err == nil {
				err = live.CleanupCanary(ctx, spec)
			}
		} else {
			err = live.SetCanaryWeight(ctx, spec, target)
		}
		if err != nil {
			return err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.canaryIndexLocked(r.ID)
	r.CanaryWeight, r.CanaryTarget = target, 0
	if target < 100 {
		r.CanaryState = canaryWaiting
		spec.Manifest.CanaryWeight = target
		r.RenderedYAML = cd.RenderDeploymentYAML(spec, r.ActiveColor)
		r.DiagnosticSummary = waitingCanarySummary(r)
		return s.saveCanaryLocked(i, r)
	}
	r.CanaryPreviewService = ""
	r.CanaryState, r.DiagnosticSummary = "succeeded", "稳定版已就绪，金丝雀临时资源已清理。"
	env := findEnv(s.apps[r.AppCode], r.Environment)
	before := *env
	if result != nil {
		env.CurrentImage, env.CurrentReleaseID, env.Strategy = r.Image, r.ID, cd.StrategyCanary
		env.LiveYAML = result.RenderedYAML
		env.ActiveColor = ""
		r.RenderedYAML = result.RenderedYAML
	}
	if err := s.saveCanaryLocked(i, r); err != nil {
		*env = before
		return err
	}
	return nil
}

func (s *KubeDockService) canaryProductionLocked(r ReleaseRecord) bool {
	if r.Environment == "prod" || strings.HasPrefix(r.Namespace, "prod-") {
		return true
	}
	for _, c := range s.clusters {
		if c.Name == r.Cluster {
			return c.Environment == "prod"
		}
	}
	return false
}

// MonitorCanaries observes persisted releases after the Kubernetes clients are attached.
func (s *KubeDockService) MonitorCanaries(ctx context.Context) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	failures := make(map[int64]canaryHealth)
	for {
		s.observeCanaries(ctx, failures)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

type canaryHealth struct {
	diagnosis string
	since     time.Time
	revision  time.Time
}

func (s *KubeDockService) observeCanaries(ctx context.Context, failures map[int64]canaryHealth) {
	s.mu.RLock()
	var ids []int64
	for _, r := range s.releases {
		if r.CanaryState == canaryWaiting || r.CanaryState == canaryDeploying || r.CanaryState == canaryAborting {
			ids = append(ids, r.ID)
		}
	}
	s.mu.RUnlock()
	for id := range failures {
		if !slices.Contains(ids, id) {
			delete(failures, id)
		}
	}
	for _, id := range ids {
		if ctx.Err() != nil {
			return
		}
		if err := s.observeCanary(ctx, id, failures); err != nil {
			log.Printf("[canary] reconciliation of release %d failed", id)
		}
	}
}

func (s *KubeDockService) observeCanary(ctx context.Context, id int64, failures map[int64]canaryHealth) error {
	s.mu.Lock()
	i := s.canaryIndexLocked(id)
	if i < 0 {
		s.mu.Unlock()
		return nil
	}
	r := s.releases[i]
	if !canaryActive(r.CanaryState) || r.CanaryState == canaryPromoting ||
		(r.CanaryState != canaryAborting && (r.ExecutionMode == "mock" || r.AutoRollback != nil && !*r.AutoRollback)) {
		s.mu.Unlock()
		return nil
	}
	keys := s.envKeysLocked(r.AppCode + ":" + r.Environment)
	if s.writeBusyLocked(keys) {
		s.mu.Unlock()
		return nil
	}
	d, spec, err := s.canarySpecLocked(r)
	if err != nil {
		s.mu.Unlock()
		return err
	}
	timeout := canaryTimeout(findEnv(s.apps[r.AppCode], r.Environment))
	s.mu.Unlock()
	if r.CanaryState != canaryAborting {
		live, ok := d.(*cd.K8sDeployer)
		if !ok {
			return nil
		}
		probe, stop := context.WithTimeout(ctx, 5*time.Second)
		diagnosis, logs, err := live.CanaryProblem(probe, spec)
		ready, readyErr := live.CanaryReady(probe, spec)
		stop()
		previous := failures[id]
		if previous.revision != r.CanaryChangedAt {
			previous = canaryHealth{revision: r.CanaryChangedAt}
		}
		continuous := diagnosis != "" && diagnosis == previous.diagnosis
		previous.diagnosis = diagnosis
		if ready {
			previous.since = time.Time{}
		} else if readyErr == nil && previous.since.IsZero() {
			previous.since = time.Now()
			if r.CanaryState == canaryDeploying {
				previous.since = r.CanaryChangedAt
			}
		}
		failures[id] = previous
		if !continuous {
			if readyErr != nil {
				return readyErr
			}
			if r.CanaryState == canaryDeploying && ready && r.DiagnosticSummary == "" {
				return s.resumeCanary(ctx, r, live, spec, keys)
			}
			if ready || time.Since(previous.since) < timeout {
				return err
			}
			if diagnosis == "" {
				diagnosis = "等待金丝雀实例就绪超时"
			}
		}
		r.DiagnosticSummary = "金丝雀自动回滚：" + diagnosis
		r.CanaryLogs = logs
	}
	s.mu.Lock()
	if s.releases[i].CanaryChangedAt != r.CanaryChangedAt {
		s.mu.Unlock()
		return nil
	}
	unlock := s.claimWriteLocked(keys)
	if unlock == nil {
		s.mu.Unlock()
		return nil
	}
	defer func() { s.mu.Lock(); unlock(); s.mu.Unlock() }()
	if r.CanaryState != canaryAborting {
		r.CanaryState, r.CanaryActor = canaryAborting, "system"
		s.recordAuditLocked("system", RolePlatformAdmin, "canary_auto_rollback", fmt.Sprintf("release/%d", id), "allowed", r.DiagnosticSummary)
		if err := s.saveCanaryLocked(i, r); err != nil {
			s.mu.Unlock()
			return err
		}
	}
	s.mu.Unlock()
	return s.finishCanaryAbort(r, d, spec)
}

func (s *KubeDockService) resumeCanary(ctx context.Context, r ReleaseRecord, live *cd.K8sDeployer, spec cd.DeploySpec, keys []string) error {
	s.mu.Lock()
	i := s.canaryIndexLocked(r.ID)
	if s.releases[i].CanaryChangedAt != r.CanaryChangedAt {
		s.mu.Unlock()
		return nil
	}
	unlock := s.claimWriteLocked(keys)
	s.mu.Unlock()
	if unlock == nil {
		return nil
	}
	defer func() { s.mu.Lock(); unlock(); s.mu.Unlock() }()
	probe, stop := context.WithTimeout(ctx, 10*time.Second)
	defer stop()
	spec.Manifest.CanaryWeight = max(r.CanaryTarget, r.CanaryWeight)
	if err := live.ActivateCanary(probe, spec, func(cd.LogEntry) {}); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	r.CanaryState = canaryWaiting
	r.CanaryWeight, r.CanaryTarget = spec.Manifest.CanaryWeight, 0
	r.RenderedYAML = cd.RenderDeploymentYAML(spec, r.ActiveColor)
	r.DiagnosticSummary = waitingCanarySummary(r)
	return s.saveCanaryLocked(i, r)
}
