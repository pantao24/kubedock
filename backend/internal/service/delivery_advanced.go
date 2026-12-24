package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/kubedock/kubedock/internal/engine/cd"
	"github.com/kubedock/kubedock/internal/engine/dag"
	"github.com/kubedock/kubedock/internal/provider/notify"
	"github.com/kubedock/kubedock/internal/realtime"
)

const (
	BlueGreenDeployingPreview = "deploying_preview"
	BlueGreenWaitingCutover   = "waiting_cutover"
	BlueGreenCutoverDone      = "cutover_done"
	BlueGreenCleanedUp        = "cleaned_up"
	BlueGreenRolledBack       = "rolled_back"
)

var (
	ErrBlueGreenPermission = errors.New("权限不足，无法操作蓝绿发布")
	ErrBlueGreenConflict   = errors.New("当前蓝绿发布状态不允许该操作，或环境正在变更")
	ErrBlueGreenMissing    = errors.New("蓝绿发布单不存在")

	ErrPromotePermission = errors.New("权限不足，无法执行制品跨环境晋级")
	ErrPromoteNotFound   = errors.New("应用、制品或目标环境不存在")
	ErrPromoteBlocked    = errors.New("制品晋级被安全护栏拦截")
)

// BlueGreenControl is the optional request body for Blue-Green cutover, rollback, and cleanup APIs.
type BlueGreenControl struct {
	Reason string `json:"reason"`
}

// PromoteArtifactRequest is the request body for POST /api/v1/apps/{code}/artifacts/{artifactId}/promote.
type PromoteArtifactRequest struct {
	TargetEnv string `json:"target_env"`
	Reason    string `json:"reason"`
}

// PromoteArtifactResult is returned by PromoteArtifact when either a direct release is created
// or a controlled approval workflow is triggered.
type PromoteArtifactResult struct {
	Mode               string         `json:"mode"` // "released" | "waiting_approval"
	ArtifactID         int64          `json:"artifact_id"`
	FullImage          string         `json:"full_image"`
	ImageDigest        string         `json:"image_digest,omitempty"`
	ImmutableRef       string         `json:"immutable_ref"`
	TargetEnv          string         `json:"target_env"`
	Strategy           cd.Strategy    `json:"strategy"`
	ExecutionMode      string         `json:"execution_mode"`
	Release            *ReleaseRecord `json:"release,omitempty"`
	Approval           *ApprovalItem  `json:"approval,omitempty"`
	Run                *PipelineRun   `json:"run,omitempty"`
	WorkflowInstanceID int64          `json:"workflow_instance_id,omitempty"`
	WorkflowTicketNo   string         `json:"workflow_ticket_no,omitempty"`
	Message            string         `json:"message"`
}

func blueGreenActive(state string) bool {
	return state == BlueGreenDeployingPreview || state == BlueGreenWaitingCutover || state == BlueGreenCutoverDone
}

func (s *KubeDockService) blueGreenIndexLocked(id int64) int {
	return slices.IndexFunc(s.releases, func(r ReleaseRecord) bool {
		return r.ID == id && r.BlueGreenState != ""
	})
}

func (s *KubeDockService) saveBlueGreenLocked(i int, r ReleaseRecord) error {
	r.Status = r.BlueGreenState
	r.BlueGreenChangedAt = time.Now()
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
	s.persistReleaseAsyncLocked(r)
	return nil
}

func (s *KubeDockService) isProdEnvLocked(env *EnvState) bool {
	if env == nil {
		return false
	}
	if env.Code == "prod" || strings.HasPrefix(env.Namespace, "prod-") {
		return true
	}
	for _, c := range s.clusters {
		if c.Name == env.Cluster {
			return c.Environment == "prod"
		}
	}
	return false
}

// ImmutableImageRef combines a repository image reference with its immutable sha256 digest
// without losing registry host port numbers (e.g. localhost:5001/app:v1 + sha256:... -> localhost:5001/app@sha256:...).
func ImmutableImageRef(fullImage, digest string) string {
	img := strings.TrimSpace(fullImage)
	dig := strings.TrimSpace(digest)
	if dig == "" || strings.Contains(img, "@") {
		return img
	}
	repo := img
	lastSlash := strings.LastIndex(img, "/")
	lastColon := strings.LastIndex(img, ":")
	if lastColon > lastSlash {
		repo = img[:lastColon]
	}
	return repo + "@" + dig
}

func (s *KubeDockService) startBlueGreen(
	ctx context.Context,
	d cd.Deployer,
	spec cd.DeploySpec,
	mode string,
	run *PipelineRun,
	artifactID int64,
	imageDigest string,
	action string,
	unlock func(),
	emit func(cd.LogEntry),
) error {
	if emit == nil {
		emit = func(cd.LogEntry) {}
	}
	if action == "" {
		action = "deploy"
	}

	s.mu.Lock()
	env := findEnv(s.apps[spec.AppCode], spec.Environment)
	timeout := canaryTimeout(env)
	if env != nil && env.DeployTimeoutSec > 0 {
		spec.RolloutTimeout = timeout
	}
	stableColor, previewColor := cd.NormalizeBlueGreenColors(spec.ActiveColor)
	r := ReleaseRecord{
		ID:             spec.ReleaseID,
		AppCode:        spec.AppCode,
		Environment:    spec.Environment,
		Cluster:        spec.ClusterName,
		Namespace:      spec.Namespace,
		Strategy:       cd.StrategyBlueGreen,
		ExecutionMode:  mode,
		Action:         action,
		Image:          spec.Image,
		PreviousImage:  spec.PreviousImage,
		ActiveColor:    stableColor,
		PreviousColor:  stableColor,
		PreviewColor:   previewColor,
		PreviewService: fmt.Sprintf("%s-preview.%s.svc", spec.WorkloadName, spec.Namespace),
		PreviewImage:   spec.Image,
		StableImage:    spec.PreviousImage,
		ArtifactID:     artifactID,
		ImageDigest:    imageDigest,
		BlueGreenState: BlueGreenDeployingPreview,
		DiagnosticSummary: fmt.Sprintf(
			"正在部署蓝绿预览版本（color=%s，镜像=%s），主流量保持在 color=%s。",
			previewColor, spec.Image, stableColor,
		),
		CreatedAt: time.Now(),
	}
	deployCtx, cancel := context.WithTimeout(ctx, timeout)
	defer func() {
		cancel()
		s.mu.Lock()
		unlock()
		s.mu.Unlock()
	}()
	err := s.saveBlueGreenLocked(-1, r)
	s.mu.Unlock()
	if err != nil {
		return err
	}

	var previewRes *cd.BlueGreenPreviewResult
	if live, ok := d.(*cd.K8sDeployer); ok {
		previewRes, err = live.DeployBlueGreenPreview(deployCtx, spec, emit)
	} else {
		// Mock / custom deployer preview mode: never switches primary Service until explicit cutover.
		emit(cd.LogEntry{Level: "info", Message: fmt.Sprintf("[blue-green] 准备预览部署 %s/%s（当前活跃色=%s，预览新色=%s，镜像=%s）", spec.Namespace, spec.WorkloadName, stableColor, previewColor, spec.Image)})
		emit(cd.LogEntry{Level: "info", Message: fmt.Sprintf("[blue-green] 预览 Deployment/%s-%s 全部 %d 副本健康就绪，预览 Service/%s-preview 已指向 color=%s", spec.WorkloadName, previewColor, spec.Replicas, spec.WorkloadName, previewColor)})
		emit(cd.LogEntry{Level: "info", Message: fmt.Sprintf("[blue-green] 停留在 waiting_cutover 状态：主 Service/%s 仍指向旧色 color=%s，等待验货后切流。", spec.WorkloadName, stableColor)})
		previewRes = &cd.BlueGreenPreviewResult{
			ActiveColor:    stableColor,
			PreviewColor:   previewColor,
			PreviewService: fmt.Sprintf("%s-preview.%s.svc", spec.WorkloadName, spec.Namespace),
			RenderedYAML:   cd.RenderBlueGreenPreviewYAML(spec, stableColor, previewColor),
		}
	}

	if err != nil {
		r.BlueGreenState = BlueGreenRolledBack
		r.PreviewService = ""
		r.DiagnosticSummary = "蓝绿预览部署失败：" + err.Error()
		if errors.Is(deployCtx.Err(), context.DeadlineExceeded) {
			r.DiagnosticSummary = "等待蓝绿预览版本就绪超时，主流量未受影响。"
		}
		s.mu.Lock()
		saveErr := s.saveBlueGreenLocked(s.blueGreenIndexLocked(r.ID), r)
		s.mu.Unlock()
		return errors.Join(err, saveErr)
	}

	r.ActiveColor = previewRes.ActiveColor
	r.PreviousColor = previewRes.ActiveColor
	r.PreviewColor = previewRes.PreviewColor
	r.PreviewService = previewRes.PreviewService
	r.RenderedYAML = previewRes.RenderedYAML
	r.BlueGreenState = BlueGreenWaitingCutover
	r.DiagnosticSummary = fmt.Sprintf(
		"蓝绿预览版本（color=%s）已全部就绪，当前停留在等待切流态（waiting_cutover）。主流量仍由 color=%s 承载，请通过 %s 验货后执行切流。",
		r.PreviewColor, r.ActiveColor, r.PreviewService,
	)

	s.mu.Lock()
	if run != nil {
		run.RenderedYAML = previewRes.RenderedYAML
	}
	saveErr := s.saveBlueGreenLocked(s.blueGreenIndexLocked(r.ID), r)
	s.mu.Unlock()
	return saveErr
}

func (s *KubeDockService) blueGreenSpecLocked(r ReleaseRecord) (cd.Deployer, cd.DeploySpec, error) {
	app := s.apps[r.AppCode]
	if app == nil {
		return nil, cd.DeploySpec{}, ErrBlueGreenConflict
	}
	env := findEnv(app, r.Environment)
	if env == nil || (r.Cluster != "" && env.Cluster != r.Cluster) || (r.Namespace != "" && env.Namespace != r.Namespace) {
		return nil, cd.DeploySpec{}, ErrBlueGreenConflict
	}
	d := s.cdDeployer
	if r.ExecutionMode != "mock" {
		live, err := s.clusterLocked(env.Cluster, true)
		if err != nil {
			return nil, cd.DeploySpec{}, err
		}
		d = live
	}
	spec := cd.DeploySpec{
		ReleaseID:     r.ID,
		AppCode:       r.AppCode,
		WorkloadName:  r.AppCode,
		Environment:   r.Environment,
		Namespace:     env.Namespace,
		ClusterName:   env.Cluster,
		Image:         r.PreviewImage,
		PreviousImage: r.StableImage,
		Strategy:      cd.StrategyBlueGreen,
		ActiveColor:   r.ActiveColor,
		Replicas:      env.Replicas,
		Manifest:      env.Manifest,
	}
	if spec.Image == "" {
		spec.Image = r.Image
	}
	return d, spec, nil
}

// ControlBlueGreen drives the explicit Blue-Green release state machine:
//   - op="cutover": waiting_cutover -> cutover_done (atomic Service selector Patch to preview_color; blocked during prod freeze)
//   - op="rollback": cutover_done|waiting_cutover -> rolled_back (atomic Service selector Patch back to old color; ALLOWED during prod freeze)
//   - op="cleanup": cutover_done -> cleaned_up (scales old color Deployment replicas to 0)
func (s *KubeDockService) ControlBlueGreen(ctx context.Context, id int64, actor, op string, req BlueGreenControl) (*ReleaseRecord, error) {
	var auditAction, permission, opLabel string
	switch op {
	case "cutover":
		auditAction, permission, opLabel = "bluegreen_cutover", "release:deploy", "切流"
	case "rollback":
		auditAction, permission, opLabel = "bluegreen_rollback", "release:rollback", "回滚"
	case "cleanup":
		auditAction, permission, opLabel = "bluegreen_cleanup", "release:deploy", "清理旧版本"
	default:
		return nil, fmt.Errorf("不支持的蓝绿操作: %q", op)
	}

	s.mu.Lock()
	i := s.blueGreenIndexLocked(id)
	if i < 0 {
		s.mu.Unlock()
		return nil, ErrBlueGreenMissing
	}
	r := s.releases[i]
	name, role := s.resolveActorLocked(actor)
	resource := fmt.Sprintf("release/%d", id)

	decision := s.appDecisionLocked(actor, r.AppCode, r.Environment, permission).Decision
	if decision != Allow && (op == "rollback" || decision != Approve || !s.canWriteAppLocked(actor, r.AppCode)) {
		s.recordAuditLocked(name, role, auditAction, resource, "blocked", ErrBlueGreenPermission.Error())
		s.persistAsyncLocked()
		s.mu.Unlock()
		return nil, ErrBlueGreenPermission
	}

	// Production freeze blocks cutover and cleanup, while emergency rollback is ALWAYS permitted.
	isProd := s.canaryProductionLocked(r)
	if op != "rollback" && s.freeze.Enabled && isProd {
		errMsg := fmt.Sprintf("全局生产封网生效中，禁止蓝绿%s", opLabel)
		s.recordAuditLocked(name, role, auditAction, resource, "blocked", errMsg)
		s.persistAsyncLocked()
		s.mu.Unlock()
		return nil, fmt.Errorf("%w：%s", ErrBlueGreenConflict, errMsg)
	}

	keys := s.envKeysLocked(r.AppCode + ":" + r.Environment)
	unlock := s.claimWriteLocked(keys)
	if unlock == nil {
		s.mu.Unlock()
		return nil, ErrBlueGreenConflict
	}
	defer func() {
		s.mu.Lock()
		unlock()
		s.mu.Unlock()
	}()

	// Re-read after lock acquisition.
	i = s.blueGreenIndexLocked(id)
	if i < 0 {
		s.mu.Unlock()
		return nil, ErrBlueGreenMissing
	}
	r = s.releases[i]

	switch op {
	case "cutover":
		if r.BlueGreenState != BlueGreenWaitingCutover {
			s.mu.Unlock()
			return nil, fmt.Errorf("%w：仅 waiting_cutover 状态可执行切流（当前：%s）", ErrBlueGreenConflict, r.BlueGreenState)
		}
	case "rollback":
		if r.BlueGreenState != BlueGreenCutoverDone && r.BlueGreenState != BlueGreenWaitingCutover {
			s.mu.Unlock()
			return nil, fmt.Errorf("%w：仅 cutover_done 或 waiting_cutover 状态可执行蓝绿回滚（当前：%s）", ErrBlueGreenConflict, r.BlueGreenState)
		}
	case "cleanup":
		if r.BlueGreenState != BlueGreenCutoverDone {
			s.mu.Unlock()
			return nil, fmt.Errorf("%w：仅 cutover_done 状态可执行旧版本清理（当前：%s）", ErrBlueGreenConflict, r.BlueGreenState)
		}
	}

	d, spec, err := s.blueGreenSpecLocked(r)
	if err != nil {
		s.mu.Unlock()
		return nil, err
	}
	wasCutover := r.BlueGreenState == BlueGreenCutoverDone
	stableColor := r.PreviousColor
	if stableColor == "" {
		stableColor = cd.OppositeColor(r.PreviewColor)
	}
	previewColor := r.PreviewColor
	if previewColor == "" {
		previewColor = cd.OppositeColor(stableColor)
	}
	freezeActive := s.freeze.Enabled
	s.mu.Unlock()

	opCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	var opErr error
	if live, ok := d.(*cd.K8sDeployer); ok {
		switch op {
		case "cutover":
			opErr = live.CutoverBlueGreen(opCtx, spec, previewColor, nil)
		case "rollback":
			opErr = live.RollbackBlueGreen(opCtx, spec, stableColor, previewColor, wasCutover, nil)
		case "cleanup":
			opErr = live.CleanupBlueGreen(opCtx, spec, stableColor, nil)
		}
	}

	s.mu.Lock()
	i = s.blueGreenIndexLocked(id)
	if i < 0 {
		s.mu.Unlock()
		return nil, ErrBlueGreenMissing
	}
	if opErr != nil {
		s.recordAuditLocked(name, role, auditAction, resource, "failed", fmt.Sprintf("蓝绿%s失败：%v", opLabel, opErr))
		s.persistAsyncLocked()
		s.mu.Unlock()
		return nil, opErr
	}

	env := findEnv(s.apps[r.AppCode], r.Environment)
	if env == nil {
		s.mu.Unlock()
		return nil, fmt.Errorf("environment %q no longer exists", r.Environment)
	}
	envBefore := *env
	r = s.releases[i]
	r.BlueGreenActor = name
	reasonSuffix := ""
	if strings.TrimSpace(req.Reason) != "" {
		reasonSuffix = "（原因：" + strings.TrimSpace(req.Reason) + "）"
	}

	switch op {
	case "cutover":
		r.BlueGreenState = BlueGreenCutoverDone
		r.ActiveColor = previewColor
		r.PreviousColor = stableColor
		r.RenderedYAML = cd.RenderDeploymentYAML(spec, previewColor)
		r.DiagnosticSummary = fmt.Sprintf(
			"已完成蓝绿切流：主 Service 已原子切至 color=%s（镜像 %s），旧色 color=%s 保留观察态。%s",
			previewColor, r.PreviewImage, stableColor, reasonSuffix,
		)
		env.Strategy = cd.StrategyBlueGreen
		env.CurrentImage = r.PreviewImage
		env.CurrentReleaseID = r.ID
		env.ActiveColor = previewColor
		env.LiveYAML = r.RenderedYAML
		s.recordAuditLocked(name, role, auditAction, resource, "allowed",
			fmt.Sprintf("蓝绿切流完成：%s/%s 主流量 color=%s -> color=%s（镜像 %s）%s", r.AppCode, r.Environment, stableColor, previewColor, r.PreviewImage, reasonSuffix))

	case "rollback":
		r.BlueGreenState = BlueGreenRolledBack
		r.ActiveColor = stableColor
		r.PreviewService = ""
		freezeNote := ""
		if freezeActive && isProd {
			freezeNote = "（封网期间紧急回滚放行止血）"
		}
		if wasCutover {
			stableSpec := spec
			stableSpec.Image = r.StableImage
			stableSpec.ActiveColor = stableColor
			r.RenderedYAML = cd.RenderDeploymentYAML(stableSpec, stableColor)
			env.CurrentImage = r.StableImage
			env.ActiveColor = stableColor
			env.LiveYAML = r.RenderedYAML
			r.DiagnosticSummary = fmt.Sprintf(
				"蓝绿观察期回滚完成：主 Service 已毫秒切回旧色 color=%s（镜像 %s）。%s%s",
				stableColor, r.StableImage, freezeNote, reasonSuffix,
			)
		} else {
			r.DiagnosticSummary = fmt.Sprintf(
				"已中止蓝绿预览版本（color=%s），主流量保持在稳定色 color=%s。%s%s",
				previewColor, stableColor, freezeNote, reasonSuffix,
			)
		}
		s.recordAuditLocked(name, role, auditAction, resource, "allowed",
			fmt.Sprintf("蓝绿回滚完成：%s/%s 恢复至 color=%s%s%s", r.AppCode, r.Environment, stableColor, freezeNote, reasonSuffix))

	case "cleanup":
		r.BlueGreenState = BlueGreenCleanedUp
		r.PreviewService = ""
		r.DiagnosticSummary = fmt.Sprintf(
			"蓝绿发布已收口：旧色 Deployment/%s-%s 副本已缩容至 0，释放集群资源；主流量稳定运行于 color=%s。%s",
			r.AppCode, stableColor, r.ActiveColor, reasonSuffix,
		)
		s.recordAuditLocked(name, role, auditAction, resource, "allowed",
			fmt.Sprintf("蓝绿清理完成：%s/%s 旧色 color=%s 缩容至 0%s", r.AppCode, r.Environment, stableColor, reasonSuffix))
	}

	if err := s.saveBlueGreenLocked(i, r); err != nil {
		*env = envBefore
		s.mu.Unlock()
		return nil, err
	}
	out := s.releases[i]
	s.mu.Unlock()
	return &out, nil
}

// PromoteArtifact promotes an immutable artifact (reusing its exact full_image and sha256 digest
// without recompiling code) to targetEnv, enforcing RBAC, freeze windows, orphan service guardrails,
// and standard environment/production approval rules.
func (s *KubeDockService) PromoteArtifact(ctx context.Context, appCode string, artifactID int64, req PromoteArtifactRequest, actor string) (*PromoteArtifactResult, error) {
	targetEnv := strings.TrimSpace(req.TargetEnv)
	if targetEnv == "" {
		return nil, errors.New("目标环境 target_env 不能为空")
	}

	s.mu.Lock()
	actorName, actorRole := s.resolveActorLocked(actor)
	app, ok := s.apps[appCode]
	if !ok {
		s.mu.Unlock()
		return nil, fmt.Errorf("%w：应用 %q 不存在", ErrPromoteNotFound, appCode)
	}
	var art *Artifact
	for i := range s.artifacts {
		if s.artifacts[i].ID == artifactID && s.artifacts[i].AppCode == appCode {
			cp := s.artifacts[i]
			art = &cp
			break
		}
	}
	if art == nil {
		s.mu.Unlock()
		return nil, fmt.Errorf("%w：应用 %q 下未找到制品 #%d", ErrPromoteNotFound, appCode, artifactID)
	}
	env := findEnv(app, targetEnv)
	if env == nil {
		s.mu.Unlock()
		return nil, fmt.Errorf("%w：应用 %q 未启用目标环境 %q", ErrPromoteNotFound, appCode, targetEnv)
	}

	resource := fmt.Sprintf("app/%s/artifact/%d->%s", appCode, artifactID, targetEnv)
	isProd := s.isProdEnvLocked(env)
	decision := s.appDecisionLocked(actor, appCode, targetEnv, "release:deploy")
	canPipelineRun := s.hasAppPermissionForActorLocked(actor, appCode, PermPipelineRun)
	member, memberOK := s.activeMemberLocked(actor)
	roleDef := s.roleLocked(string(member.Role))

	// Check authorization: viewers / unauthorized members are blocked immediately.
	authorized := memberOK && (decision.Decision == Allow || decision.Decision == Approve)
	if !authorized && memberOK && canPipelineRun {
		if !isProd {
			authorized = true
		} else if roleDef != nil && roleDef.ProdRules["release:deploy"] != Deny {
			authorized = true
		}
	}
	if !authorized {
		s.recordAuditLocked(actorName, actorRole, "promote_artifact", resource, "blocked", "权限不足，无法将制品晋级至目标环境")
		s.persistAsyncLocked()
		s.mu.Unlock()
		return nil, ErrPromotePermission
	}

	// Production safety guardrails: freeze window & orphan service detection.
	if isProd {
		if s.freeze.Enabled {
			reason := s.freeze.Reason
			s.recordAuditLocked(actorName, actorRole, "promote_artifact", resource, "blocked", "全局生产封网拦截制品晋级："+reason)
			s.persistAsyncLocked()
			s.mu.Unlock()
			return nil, fmt.Errorf("%w：全局生产封网生效中（%s），禁止向生产环境晋级制品", ErrPromoteBlocked, reason)
		}
		if orphanMsg := s.computeOrphanWarningLocked(app); orphanMsg != "" {
			s.recordAuditLocked(actorName, actorRole, "promote_artifact", resource, "blocked", "孤儿服务拦截制品晋级："+orphanMsg)
			s.persistAsyncLocked()
			s.mu.Unlock()
			return nil, fmt.Errorf("%w：孤儿服务拦截（%s），请先认领有效负责人后再晋级生产", ErrPromoteBlocked, orphanMsg)
		}
	}

	// Resolve target cluster deployer (real K8s or demo mock fallback).
	liveDeployer, err := s.clusterLocked(env.Cluster, false)
	if err != nil {
		s.mu.Unlock()
		return nil, err
	}
	execMode := "mock"
	var activeDeployer cd.Deployer = s.cdDeployer
	if liveDeployer != nil {
		if art.ExecutionMode == "mock" {
			s.recordAuditLocked(actorName, actorRole, "promote_artifact", resource, "blocked", "禁止将 Mock 演练制品晋级至真实 K8s 集群")
			s.persistAsyncLocked()
			s.mu.Unlock()
			return nil, fmt.Errorf("%w：不能将 Mock 演练制品晋级至真实 K8s 集群", ErrPromoteBlocked)
		}
		execMode = "k8s_live"
		activeDeployer = liveDeployer
	}

	immutableRef := ImmutableImageRef(art.FullImage, art.Digest)
	if execMode != "mock" && s.mockImageLocked(appCode, art.FullImage) {
		s.mu.Unlock()
		return nil, fmt.Errorf("%w：不能发布 Mock 演练镜像", ErrPromoteBlocked)
	}

	// Determine whether approval redline applies.
	needsApproval := env.RequireApprove
	if isProd {
		if decision.Decision == Approve || s.policyLocked("release:deploy", "prod", app.Tier).MinDecision == Approve {
			needsApproval = true
		}
		if roleDef == nil || roleDef.ProdRules["release:deploy"] != Allow {
			needsApproval = true
		}
	}

	if needsApproval {
		return s.createPromoteApprovalRunLocked(ctx, app, env, art, immutableRef, execMode, req.Reason, actor, actorName, actorRole, resource)
	}

	// Direct promotion path (non-prod or un-gated target).
	lockKey := app.Code + ":" + env.Code
	if s.busyLocked(s.envKeysLocked(lockKey)) {
		s.mu.Unlock()
		return nil, fmt.Errorf("环境 %s 当前已有进行中的发布任务，请稍候", env.Code)
	}
	pullSecret, err := s.registryPullSecretLocked(app, immutableRef, execMode)
	if err != nil {
		s.mu.Unlock()
		return nil, err
	}
	unlockWrite := s.claimLocked(s.envKeysLocked(lockKey))
	if unlockWrite == nil {
		s.mu.Unlock()
		return nil, fmt.Errorf("目标环境 %s 正在变更或无法取得写锁", env.Code)
	}

	relID := s.nextRelID
	s.nextRelID++
	strat := env.Strategy
	if !isValidStrategy(strat) {
		strat = cd.StrategyRolling
	}
	spec := cd.DeploySpec{
		ReleaseID:          relID,
		AppCode:            app.Code,
		Environment:        env.Code,
		ClusterName:        env.Cluster,
		Namespace:          env.Namespace,
		WorkloadName:       app.Code,
		Image:              immutableRef,
		RegistryPullSecret: pullSecret,
		PreviousImage:      env.CurrentImage,
		Strategy:           strat,
		ActiveColor:        env.ActiveColor,
		Replicas:           env.Replicas,
		Manifest:           env.Manifest,
	}
	s.mu.Unlock()

	if strat == cd.StrategyBlueGreen {
		if err := s.startBlueGreen(ctx, activeDeployer, spec, execMode, nil, art.ID, art.Digest, "promote", unlockWrite, nil); err != nil {
			return nil, err
		}
		detail, err := s.GetRelease(relID)
		if err != nil {
			return nil, err
		}
		s.mu.Lock()
		s.recordAuditLocked(actorName, actorRole, "promote_artifact", resource, "allowed",
			fmt.Sprintf("制品 #%d（%s，digest=%s）已晋级至 %s（Blue-Green 预览就绪，等待切流）", art.ID, art.FullImage, art.Digest, env.Code))
		s.persistAsyncLocked()
		s.mu.Unlock()
		rec := detail.ReleaseRecord
		return &PromoteArtifactResult{
			Mode:          "released",
			ArtifactID:    art.ID,
			FullImage:     art.FullImage,
			ImageDigest:   art.Digest,
			ImmutableRef:  immutableRef,
			TargetEnv:     env.Code,
			Strategy:      strat,
			ExecutionMode: execMode,
			Release:       &rec,
			Message:       fmt.Sprintf("制品 %s 已按蓝绿策略部署预览版本至 %s，等待验货切流。", art.Tag, env.Name),
		}, nil
	}

	if strat == cd.StrategyCanary {
		if err := s.startCanary(ctx, activeDeployer, spec, execMode, nil, unlockWrite, func(cd.LogEntry) {}); err != nil {
			return nil, err
		}
		s.mu.Lock()
		if idx := s.canaryIndexLocked(relID); idx >= 0 {
			s.releases[idx].Action = "promote"
			s.releases[idx].ArtifactID = art.ID
			s.releases[idx].ImageDigest = art.Digest
			_ = s.flushSnapshotLocked()
		}
		s.recordAuditLocked(actorName, actorRole, "promote_artifact", resource, "allowed",
			fmt.Sprintf("制品 #%d（%s，digest=%s）已晋级至 %s（Canary 灰度观察中）", art.ID, art.FullImage, art.Digest, env.Code))
		s.persistAsyncLocked()
		s.mu.Unlock()
		detail, err := s.GetRelease(relID)
		if err != nil {
			return nil, err
		}
		rec := detail.ReleaseRecord
		return &PromoteArtifactResult{
			Mode:          "released",
			ArtifactID:    art.ID,
			FullImage:     art.FullImage,
			ImageDigest:   art.Digest,
			ImmutableRef:  immutableRef,
			TargetEnv:     env.Code,
			Strategy:      strat,
			ExecutionMode: execMode,
			Release:       &rec,
			Message:       fmt.Sprintf("制品 %s 已按金丝雀策略晋级至 %s，等待放量推进。", art.Tag, env.Name),
		}, nil
	}

	// Rolling strategy
	defer func() {
		s.mu.Lock()
		unlockWrite()
		s.mu.Unlock()
	}()
	res, err := activeDeployer.Deploy(ctx, spec, func(cd.LogEntry) {})
	if err != nil {
		s.mu.Lock()
		s.recordAuditLocked(actorName, actorRole, "promote_artifact", resource, "failed", fmt.Sprintf("制品晋级部署失败：%v", err))
		s.persistAsyncLocked()
		s.mu.Unlock()
		return nil, err
	}

	s.mu.Lock()
	env = findEnv(s.apps[appCode], targetEnv)
	if env == nil {
		s.mu.Unlock()
		return nil, fmt.Errorf("environment %q no longer exists", targetEnv)
	}
	env.Strategy = strat
	env.CurrentImage = immutableRef
	env.CurrentReleaseID = relID
	if res.NewActiveColor != "" {
		env.ActiveColor = res.NewActiveColor
	}
	env.LiveYAML = res.RenderedYAML

	rec := ReleaseRecord{
		ID:            relID,
		AppCode:       app.Code,
		Environment:   env.Code,
		Cluster:       spec.ClusterName,
		Namespace:     spec.Namespace,
		Strategy:      strat,
		ExecutionMode: execMode,
		Action:        "promote",
		Image:         immutableRef,
		PreviousImage: spec.PreviousImage,
		ActiveColor:   res.NewActiveColor,
		ArtifactID:    art.ID,
		ImageDigest:   art.Digest,
		Status:        "succeeded",
		RenderedYAML:  res.RenderedYAML,
		CreatedAt:     time.Now(),
	}
	s.releases = append(s.releases, rec)
	s.recordAuditLocked(actorName, actorRole, "promote_artifact", resource, "allowed",
		fmt.Sprintf("制品 #%d（%s，digest=%s）已直接晋级发布至 %s（策略=%s，未重新构建）", art.ID, art.FullImage, art.Digest, env.Code, strat))
	s.persistReleaseAsyncLocked(rec)
	if err := s.flushSnapshotLocked(); err != nil {
		s.mu.Unlock()
		return nil, err
	}
	s.mu.Unlock()

	return &PromoteArtifactResult{
		Mode:          "released",
		ArtifactID:    art.ID,
		FullImage:     art.FullImage,
		ImageDigest:   art.Digest,
		ImmutableRef:  immutableRef,
		TargetEnv:     env.Code,
		Strategy:      strat,
		ExecutionMode: execMode,
		Release:       &rec,
		Message:       fmt.Sprintf("制品 %s（不可变摘要 %s）已成功晋级发布至 %s。", art.Tag, art.Digest, env.Name),
	}, nil
}

// createPromoteApprovalRunLocked creates a zero-build 2-step DAG run (approval gate -> deploy)
// bound to the immutable artifact, releases s.mu, waits for the approval gate to enter waiting_approval,
// and returns the created approval ticket & run snapshot.
func (s *KubeDockService) createPromoteApprovalRunLocked(
	ctx context.Context,
	app *AppSummary,
	env *EnvState,
	art *Artifact,
	immutableRef string,
	execMode string,
	reason string,
	actorRaw string,
	actorName string,
	actorRole Role,
	resource string,
) (*PromoteArtifactResult, error) {
	approveKey := "approve-" + env.Code
	deployKey := "deploy-" + env.Code
	steps := []dag.StepDef{
		{
			Key:  approveKey,
			Name: fmt.Sprintf("制品晋级审批（%s → %s）", art.Tag, env.Name),
			Type: dag.StepTypeApproval,
		},
		{
			Key:       deployKey,
			Name:      fmt.Sprintf("晋级部署至 %s（复用不可变制品）", env.Name),
			Type:      dag.StepTypeK8sDeploy,
			DependsOn: []string{approveKey},
			Config:    map[string]string{"env": env.Code},
		},
	}

	runID := s.nextRunID
	s.nextRunID++
	runNum := int(runID)
	artCopy := *art
	strat := env.Strategy
	if !isValidStrategy(strat) {
		strat = cd.StrategyRolling
	}
	branch := art.Branch
	if branch == "" {
		branch = app.DefaultBranch
	}

	run := &PipelineRun{
		plan:          cloneSteps(steps),
		image:         immutableRef,
		bindings:      map[string][32]byte{},
		signers:       map[string][]int64{},
		ID:            runID,
		RunNumber:     runNum,
		AppCode:       app.Code,
		Branch:        branch,
		Commit:        art.Commit,
		Initiator:     actorName,
		ExecutionMode: execMode,
		Strategy:      strat,
		Status:        "running",
		Artifact:      &artCopy,
		CreatedAt:     time.Now(),
		stepLogs:      make(map[string][]LogRecord),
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
		s.hub.Publish(fmt.Sprintf("run:%d:step:%s", runID, stepKey), realtime.Event{Type: "log", Data: rec})
	}

	appCode := app.Code
	envCode := env.Code
	appName := app.Name
	appTier := app.Tier
	if appTier == "" {
		appTier = "P1"
	}
	requesterUsername := s.resolveUsernameLocked(actorRaw)
	if requesterUsername == "" {
		requesterUsername = actorName
	}
	waitingCh := make(chan struct{}, 1)

	eng, err := dag.NewEngine(steps, 2, func(stepCtx context.Context, step dag.StepDef) error {
		if step.Type != dag.StepTypeK8sDeploy {
			return fmt.Errorf("unsupported promotion step type %q", step.Type)
		}
		lockKey := appCode + ":" + envCode
		s.mu.Lock()
		curApp := s.apps[appCode]
		curEnv := findEnv(curApp, envCode)
		if curApp == nil || curEnv == nil {
			s.mu.Unlock()
			return fmt.Errorf("target environment %s/%s not found", appCode, envCode)
		}
		if s.busyLocked(s.envKeysLocked(lockKey)) {
			s.mu.Unlock()
			return fmt.Errorf("environment %s already has an active deployment", envCode)
		}
		if s.isProdEnvLocked(curEnv) {
			if err := s.checkProductionStepLocked(curApp, run, step, true); err != nil {
				s.recordAuditLocked(actorName, actorRole, "promote_artifact", resource, "blocked", err.Error())
				s.mu.Unlock()
				return err
			}
		}
		var activeDeployer cd.Deployer = s.cdDeployer
		if execMode != "mock" {
			d, err := s.clusterLocked(curEnv.Cluster, true)
			if err != nil {
				s.mu.Unlock()
				return err
			}
			activeDeployer = d
		}
		pullSecret, err := s.registryPullSecretLocked(curApp, immutableRef, execMode)
		if err != nil {
			s.mu.Unlock()
			return err
		}
		unlockWrite := s.claimLocked(s.envKeysLocked(lockKey))
		if unlockWrite == nil {
			s.mu.Unlock()
			return fmt.Errorf("目标环境正在变更或无法取得写锁")
		}
		relID := s.nextRelID
		s.nextRelID++
		deployStrat := curEnv.Strategy
		if !isValidStrategy(deployStrat) {
			deployStrat = cd.StrategyRolling
		}
		spec := cd.DeploySpec{
			ReleaseID:          relID,
			AppCode:            curApp.Code,
			Environment:        curEnv.Code,
			ClusterName:        curEnv.Cluster,
			Namespace:          curEnv.Namespace,
			WorkloadName:       curApp.Code,
			Image:              immutableRef,
			RegistryPullSecret: pullSecret,
			PreviousImage:      curEnv.CurrentImage,
			Strategy:           deployStrat,
			ActiveColor:        curEnv.ActiveColor,
			Replicas:           curEnv.Replicas,
			Manifest:           curEnv.Manifest,
		}
		s.mu.Unlock()

		if deployStrat == cd.StrategyBlueGreen {
			return s.startBlueGreen(stepCtx, activeDeployer, spec, execMode, run, artCopy.ID, artCopy.Digest, "promote", unlockWrite, func(e cd.LogEntry) {
				appendLog(step.Key, e.Level, e.Message)
			})
		}
		if deployStrat == cd.StrategyCanary {
			err := s.startCanary(stepCtx, activeDeployer, spec, execMode, run, unlockWrite, func(e cd.LogEntry) {
				appendLog(step.Key, e.Level, e.Message)
			})
			if err == nil {
				s.mu.Lock()
				if idx := s.canaryIndexLocked(relID); idx >= 0 {
					s.releases[idx].Action = "promote"
					s.releases[idx].ArtifactID = artCopy.ID
					s.releases[idx].ImageDigest = artCopy.Digest
					_ = s.flushSnapshotLocked()
				}
				s.mu.Unlock()
			}
			return err
		}

		defer func() {
			s.mu.Lock()
			unlockWrite()
			s.mu.Unlock()
		}()
		res, err := activeDeployer.Deploy(stepCtx, spec, func(e cd.LogEntry) {
			appendLog(step.Key, e.Level, e.Message)
		})
		if err != nil {
			return err
		}
		s.mu.Lock()
		curEnv = findEnv(s.apps[appCode], envCode)
		if curEnv == nil {
			s.mu.Unlock()
			return fmt.Errorf("environment %q no longer exists", envCode)
		}
		curEnv.Strategy = deployStrat
		curEnv.CurrentImage = immutableRef
		curEnv.CurrentReleaseID = relID
		if res.NewActiveColor != "" {
			curEnv.ActiveColor = res.NewActiveColor
		}
		curEnv.LiveYAML = res.RenderedYAML
		run.RenderedYAML = res.RenderedYAML
		rec := ReleaseRecord{
			ID:            relID,
			AppCode:       appCode,
			Environment:   envCode,
			Cluster:       spec.ClusterName,
			Namespace:     spec.Namespace,
			Strategy:      deployStrat,
			ExecutionMode: execMode,
			Action:        "promote",
			Image:         immutableRef,
			PreviousImage: spec.PreviousImage,
			ActiveColor:   res.NewActiveColor,
			ArtifactID:    artCopy.ID,
			ImageDigest:   artCopy.Digest,
			Status:        "succeeded",
			RenderedYAML:  res.RenderedYAML,
			CreatedAt:     time.Now(),
		}
		s.releases = append(s.releases, rec)
		s.persistReleaseAsyncLocked(rec)
		s.persistAsyncLocked()
		s.mu.Unlock()
		return nil
	}, func(st dag.StepState) {
		s.mu.Lock()
		run.Steps = run.engine.Snapshot()
		triggerNotify := false
		if st.Status == dag.StatusWaitingApproval {
			run.Status = "waiting_approval"
			triggerNotify = true
		} else if run.Status == "waiting_approval" && st.Status == dag.StatusSucceeded {
			run.Status = "running"
		}
		s.recordRunLocked(run)
		snap := s.cloneRunLocked(run)
		s.mu.Unlock()

		if triggerNotify {
			select {
			case waitingCh <- struct{}{}:
			default:
			}
			s.dispatchNotificationsAsync(notify.EventApprovalRequired, notify.Message{
				EventType:   notify.EventApprovalRequired,
				Title:       fmt.Sprintf("【制品晋级待审批】%s 晋级至 %s", appName, envCode),
				AppCode:     appCode,
				Environment: envCode,
				Status:      "waiting_approval",
				Actor:       actorName,
				Summary:     fmt.Sprintf("制品 #%d（%s，digest=%s）申请晋级至 %s，请前往审批中心放行。", artCopy.ID, artCopy.FullImage, artCopy.Digest, envCode),
				DetailURL:   publicURL(fmt.Sprintf("/runs/%d", runID)),
				Timestamp:   time.Now(),
			})
		}
		s.hub.Publish(fmt.Sprintf("run:%d", runID), realtime.Event{Type: "run_update", Data: snap})
	})
	if err != nil {
		s.mu.Unlock()
		return nil, err
	}

	run.engine = eng
	run.Steps = eng.Snapshot()
	if err := s.saveRunLocked(run); err != nil {
		s.mu.Unlock()
		return nil, fmt.Errorf("persist promotion run: %w", err)
	}
	s.runs[runID] = run
	detail := fmt.Sprintf("发起制品 #%d（%s，digest=%s）晋级至 %s，已进入审批流（Run #%d）", artCopy.ID, artCopy.FullImage, artCopy.Digest, envCode, runNum)
	if strings.TrimSpace(reason) != "" {
		detail += "，原因：" + strings.TrimSpace(reason)
	}
	s.recordAuditLocked(actorName, actorRole, "promote_artifact_approval_requested", resource, "allowed", detail)
	s.persistAsyncLocked()

	policy := s.releasePolicyLocked(app, actorName)
	approval := ApprovalItem{
		ID:          fmt.Sprintf("run:%d:%s", runID, approveKey),
		RunID:       runID,
		RunNumber:   runNum,
		StepKey:     approveKey,
		StepName:    steps[0].Name,
		AppCode:     app.Code,
		AppName:     app.Name,
		ProjectCode: app.ProjectCode,
		ProjectName: app.ProjectName,
		Tier:        app.Tier,
		Branch:      branch,
		Commit:      artCopy.Commit,
		Initiator:   actorName,
		Policy:      policy,
		ApprovedBy:  []string{},
		Comment:     strings.TrimSpace(reason),
		Status:      "pending",
		CreatedAt:   run.CreatedAt,
		UpdatedAt:   run.CreatedAt,
	}
	s.mu.Unlock()

	go func() {
		runErr := eng.Run(context.Background())
		s.mu.Lock()
		now := time.Now()
		run.FinishedAt = &now
		run.Steps = eng.Snapshot()
		switch {
		case runErr == nil:
			run.Status = "succeeded"
		case hasRejected(run.Steps):
			run.Status = "rejected"
		case errors.Is(runErr, context.Canceled):
			run.Status = "canceled"
		default:
			run.Status = "failed"
		}
		s.recordRunLocked(run)
		finalSnap := s.cloneRunLocked(run)
		s.mu.Unlock()
		s.hub.Publish(fmt.Sprintf("run:%d", runID), realtime.Event{Type: "run_update", Data: finalSnap})
		s.notifyRunEnd(finalSnap, steps, immutableRef)
	}()

	select {
	case <-waitingCh:
	case <-time.After(1 * time.Second):
	}

	// Automatically bind to unified ITSM workflow engine when an enabled "app_release" trigger matches.
	var wfInstanceID int64
	var wfTicketNo string
	wfReason := strings.TrimSpace(reason)
	if wfReason == "" {
		wfReason = fmt.Sprintf("制品 %s 跨环境晋级至 %s", artCopy.Tag, envCode)
	}
	wfTriggerCtx := map[string]any{
		"app_code":    appCode,
		"env":         envCode,
		"tier":        appTier,
		"image":       immutableRef,
		"artifact_id": artCopy.ID,
		"run_id":      runID,
		"step_key":    approveKey,
		"requester":   requesterUsername,
		"reason":      wfReason,
		"title":       fmt.Sprintf("制品晋级生产审批 · %s (%s -> %s)", appName, artCopy.Tag, envCode),
	}
	if wfInst, wfErr := s.maybeStartAppReleaseWorkflow(ctx, wfTriggerCtx, requesterUsername); wfErr == nil && wfInst != nil {
		wfInstanceID = wfInst.ID
		wfTicketNo = wfInst.TicketNo
	}

	runSnap, _ := s.GetRun(runID)
	msg := fmt.Sprintf("目标环境 %s 触发审批红线，已创建受控晋级审批单（%s），审批通过后将直接复用不可变制品执行发布。", envCode, approval.ID)
	if wfTicketNo != "" {
		msg = fmt.Sprintf("目标环境 %s 命中统一发布流程，已自动创建审批工单 %s，全部审批通过后将自动回调落地发布。", envCode, wfTicketNo)
	}
	return &PromoteArtifactResult{
		Mode:               "waiting_approval",
		ArtifactID:         artCopy.ID,
		FullImage:          artCopy.FullImage,
		ImageDigest:        artCopy.Digest,
		ImmutableRef:       immutableRef,
		TargetEnv:          envCode,
		Strategy:           strat,
		ExecutionMode:      execMode,
		Approval:           &approval,
		Run:                runSnap,
		WorkflowInstanceID: wfInstanceID,
		WorkflowTicketNo:   wfTicketNo,
		Message:            msg,
	}, nil
}
