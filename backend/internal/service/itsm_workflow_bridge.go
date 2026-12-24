package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/kubedock/kubedock/internal/db"
	"github.com/kubedock/kubedock/internal/engine/cd"
	"github.com/kubedock/kubedock/internal/engine/dag"
	"github.com/kubedock/kubedock/internal/workflow"
	corev1 "k8s.io/api/core/v1"
)

// registerBuiltinWorkflowCallbacks wires the unified ITSM workflow engine into
// KubeDock's core delivery (app_release) and production K8s operations (k8s_change).
func (s *KubeDockService) registerBuiltinWorkflowCallbacks() {
	s.RegisterWorkflowActionCallback(workflow.ActionAppRelease, s.handleWorkflowAppReleaseCallback)
	s.RegisterWorkflowActionCallback(workflow.ActionK8sChange, s.handleWorkflowK8sChangeCallback)
}

func (s *KubeDockService) resolveUsernameLocked(actorRaw string) string {
	trimmed := strings.TrimSpace(actorRaw)
	if trimmed == "" {
		return ""
	}
	if m, ok := s.activeMemberLocked(trimmed); ok {
		return m.Username
	}
	for _, m := range s.members {
		if (m.Status == "" || m.Status == "active") && (m.Username == trimmed || m.DisplayName == trimmed) {
			return m.Username
		}
	}
	return trimmed
}

func (s *KubeDockService) resolveUsername(actorRaw string) string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.resolveUsernameLocked(actorRaw)
}

// maybeStartAppReleaseWorkflow checks whether an enabled "app_release" trigger binding
// matches triggerCtx and, if so, starts the frozen workflow definition instance (CHG-...).
// Deduplicated per (run_id, step_key) so PromoteArtifact and pipeline callbacks never spawn duplicates.
func (s *KubeDockService) maybeStartAppReleaseWorkflow(ctx context.Context, triggerCtx map[string]any, actorRaw string) (*WorkflowInstanceDetail, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	runID := int64Value(triggerCtx["run_id"])
	stepKey := strings.TrimSpace(fmt.Sprint(triggerCtx["step_key"]))
	if stepKey == "<nil>" {
		stepKey = ""
	}
	linkKey := ""
	if runID > 0 && stepKey != "" {
		linkKey = fmt.Sprintf("%d:%s", runID, stepKey)
	}

	rt := s.getWorkflowRuntime()
	if linkKey != "" {
		rt.mu.Lock()
		if existingID, ok := rt.runLinks[linkKey]; ok {
			rt.mu.Unlock()
			if existingID > 0 {
				return s.GetWorkflowInstanceDetail(ctx, existingID)
			}
			return nil, nil
		}
		// Reserve key to prevent concurrent double-spawn from DAG callback & PromoteArtifact.
		rt.runLinks[linkKey] = -1
		rt.mu.Unlock()
	}

	releaseReservation := func(instID int64) {
		if linkKey == "" {
			return
		}
		rt.mu.Lock()
		if instID > 0 {
			rt.runLinks[linkKey] = instID
		} else {
			delete(rt.runLinks, linkKey)
		}
		rt.mu.Unlock()
	}

	resolved, err := s.ResolveTriggerBinding(ctx, "app_release", triggerCtx)
	if err != nil {
		releaseReservation(0)
		return nil, err
	}
	if !resolved.Matched || resolved.Definition == nil {
		releaseReservation(0)
		return nil, nil
	}

	requester := s.resolveUsername(actorRaw)
	if requester == "" {
		requester = s.resolveUsername(stringParam(triggerCtx, "requester"))
	}
	if requester == "" {
		requester = "system"
	}

	inst, err := s.StartWorkflowByTrigger(ctx, "app_release", triggerCtx, requester)
	if err != nil {
		releaseReservation(0)
		return nil, err
	}
	releaseReservation(inst.ID)
	return inst, nil
}

// handleWorkflowAppReleaseCallback executes when an app_release workflow passes all
// approval gates & freeze_gate and reaches service_task(action="app_release").
func (s *KubeDockService) handleWorkflowAppReleaseCallback(ctx context.Context, actCtx WorkflowActionContext) (map[string]any, error) {
	runID := lookupWorkflowInt64(actCtx, "run_id")
	stepKey := lookupWorkflowString(actCtx, "step_key")
	appCode := lookupWorkflowString(actCtx, "app_code")
	envCode := lookupWorkflowString(actCtx, "env")
	image := lookupWorkflowString(actCtx, "image")
	artifactID := lookupWorkflowInt64(actCtx, "artifact_id")

	// Path 1: Resume & release a waiting PipelineRun / PromoteArtifact approval gate.
	if runID > 0 && stepKey != "" {
		return s.releaseLinkedPipelineRun(ctx, actCtx, runID, stepKey, appCode, envCode, image)
	}

	// Path 2: Standalone app_release ticket initiated directly from /itsm/tickets.
	if appCode == "" {
		return nil, errors.New("app_release 缺少 app_code 参数")
	}
	if envCode == "" {
		envCode = "prod"
	}
	return s.executeDirectWorkflowAppRelease(ctx, actCtx, appCode, envCode, image, artifactID)
}

func (s *KubeDockService) releaseLinkedPipelineRun(
	ctx context.Context,
	actCtx WorkflowActionContext,
	runID int64,
	stepKey, appCode, envCode, image string,
) (map[string]any, error) {
	s.mu.Lock()
	run, ok := s.runs[runID]
	if !ok {
		s.mu.Unlock()
		return nil, fmt.Errorf("未找到关联流水线 Run #%d", runID)
	}
	if appCode == "" {
		appCode = run.AppCode
	}
	if image == "" {
		image = run.image
	}
	if envCode == "" {
		envCode = "prod"
	}
	var stepState *dag.StepState
	if run.engine != nil {
		for _, st := range run.engine.Snapshot() {
			if st.Key == stepKey {
				cp := st
				stepState = &cp
				break
			}
		}
	}
	if stepState == nil {
		s.mu.Unlock()
		return nil, fmt.Errorf("流水线 Run #%d 中未找到审批步骤 %q", runID, stepKey)
	}
	if stepState.Status == dag.StatusSucceeded {
		s.mu.Unlock()
		return map[string]any{
			"mode":         "pipeline_release_callback",
			"status":       "already_approved",
			"run_id":       runID,
			"step_key":     stepKey,
			"app_code":     appCode,
			"env":          envCode,
			"image":        image,
			"ticket_no":    actCtx.TicketNo,
			"external_ref": fmt.Sprintf("run:%d", runID),
		}, nil
	}
	if stepState.Status != dag.StatusWaitingApproval {
		s.mu.Unlock()
		return nil, fmt.Errorf("流水线 Run #%d 步骤 %q 当前状态为 %s，无法自动放行", runID, stepKey, stepState.Status)
	}

	beforeRelID := s.nextRelID
	if run.bindings == nil {
		run.bindings = map[string][32]byte{}
	}
	if run.signers == nil {
		run.signers = map[string][]int64{}
	}
	if run.workflowApproved == nil {
		run.workflowApproved = map[string]int64{}
	}
	run.bindings[stepKey] = s.releaseBindingLocked(run, stepKey)
	run.workflowApproved[stepKey] = actCtx.InstanceID

	// Record all workflow approvers into run.signers & s.runApprovals for audit completeness.
	key := fmt.Sprintf("run:%d:%s", runID, stepKey)
	approverUsers := extractWorkflowApprovers(actCtx.Variables, actCtx.Actor)
	for _, u := range approverUsers {
		if m, active := s.activeMemberLocked(u); active {
			if !slices.Contains(run.signers[stepKey], m.ID) {
				run.signers[stepKey] = append(run.signers[stepKey], m.ID)
			}
			if !slices.Contains(s.runApprovals[key], m.DisplayName) {
				s.runApprovals[key] = append(s.runApprovals[key], m.DisplayName)
			}
		}
	}

	comment := fmt.Sprintf("ITSM 流程 %s 审批通过自动回调放行", actCtx.TicketNo)
	if err := run.engine.Approve(stepKey, true, comment); err != nil {
		s.mu.Unlock()
		return nil, fmt.Errorf("唤醒流水线 Run #%d 审批步骤 %q 失败: %w", runID, stepKey, err)
	}
	actorName, actorRole := s.resolveActorLocked(actCtx.Actor)
	resource := fmt.Sprintf("app/%s#run-%d/%s", run.AppCode, run.RunNumber, stepKey)
	s.recordAuditLocked(actorName, actorRole, "workflow_app_release_approve", resource, "allowed", comment)
	s.persistAsyncLocked()
	s.mu.Unlock()

	// Wait briefly for downstream deploy step to settle so we can report real ReleaseID & catch errors.
	waitDeadline := time.NewTimer(15 * time.Second)
	defer waitDeadline.Stop()
	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()

	finalStatus := "running"
	finalErr := ""
	for {
		s.mu.RLock()
		curRun := s.runs[runID]
		if curRun != nil {
			finalStatus = curRun.Status
			finalErr = curRun.Error
			for _, st := range curRun.Steps {
				if st.Error != "" && finalErr == "" {
					finalErr = st.Error
				}
			}
		}
		s.mu.RUnlock()

		if finalStatus == "succeeded" || finalStatus == "failed" || finalStatus == "rejected" || finalStatus == "canceled" {
			break
		}
		select {
		case <-ctx.Done():
			goto doneWaiting
		case <-waitDeadline.C:
			goto doneWaiting
		case <-ticker.C:
		}
	}

doneWaiting:
	if finalStatus == "failed" || finalStatus == "rejected" || finalStatus == "canceled" {
		if finalErr == "" {
			finalErr = fmt.Sprintf("流水线 Run #%d 发布阶段执行结果: %s", runID, finalStatus)
		}
		return nil, errors.New(finalErr)
	}

	out := map[string]any{
		"mode":         "pipeline_release_callback",
		"status":       "released",
		"run_id":       runID,
		"step_key":     stepKey,
		"run_status":   finalStatus,
		"app_code":     appCode,
		"env":          envCode,
		"image":        image,
		"ticket_no":    actCtx.TicketNo,
		"external_ref": fmt.Sprintf("run:%d", runID),
	}

	s.mu.RLock()
	for i := len(s.releases) - 1; i >= 0; i-- {
		rel := s.releases[i]
		if rel.ID >= beforeRelID && rel.AppCode == appCode && (envCode == "" || rel.Environment == envCode) {
			out["release_id"] = rel.ID
			out["strategy"] = string(rel.Strategy)
			out["release_status"] = rel.Status
			out["execution_mode"] = rel.ExecutionMode
			if rel.BlueGreenState != "" {
				out["bluegreen_state"] = rel.BlueGreenState
			}
			if rel.CanaryState != "" {
				out["canary_state"] = rel.CanaryState
			}
			out["external_ref"] = fmt.Sprintf("release:%d", rel.ID)
			break
		}
	}
	s.mu.RUnlock()

	return out, nil
}

func (s *KubeDockService) executeDirectWorkflowAppRelease(
	ctx context.Context,
	actCtx WorkflowActionContext,
	appCode, envCode, image string,
	artifactID int64,
) (map[string]any, error) {
	s.mu.Lock()
	app, ok := s.apps[appCode]
	if !ok {
		s.mu.Unlock()
		return nil, fmt.Errorf("目标应用 %q 不存在", appCode)
	}
	env := findEnv(app, envCode)
	if env == nil {
		s.mu.Unlock()
		return nil, fmt.Errorf("应用 %q 未启用目标环境 %q", appCode, envCode)
	}
	if s.isProdEnvLocked(env) {
		if warning := s.computeOrphanWarningLocked(app); warning != "" {
			s.mu.Unlock()
			return nil, fmt.Errorf("孤儿服务拦截：%s", warning)
		}
	}

	var imageDigest string
	var artMode string
	if artifactID > 0 {
		for i := range s.artifacts {
			if s.artifacts[i].ID == artifactID && s.artifacts[i].AppCode == appCode {
				image = ImmutableImageRef(s.artifacts[i].FullImage, s.artifacts[i].Digest)
				imageDigest = s.artifacts[i].Digest
				artMode = s.artifacts[i].ExecutionMode
				break
			}
		}
	}
	if strings.TrimSpace(image) == "" {
		image = env.CurrentImage
	}
	if strings.TrimSpace(image) == "" {
		s.mu.Unlock()
		return nil, errors.New("缺少发布镜像 image")
	}

	liveDeployer, err := s.clusterLocked(env.Cluster, false)
	if err != nil {
		s.mu.Unlock()
		return nil, err
	}
	execMode := "mock"
	var activeDeployer cd.Deployer = s.cdDeployer
	if liveDeployer != nil {
		if artMode == "mock" || s.mockImageLocked(appCode, image) {
			s.mu.Unlock()
			return nil, errors.New("禁止向真实 K8s 集群发布 Mock 演练镜像")
		}
		execMode = "k8s_live"
		activeDeployer = liveDeployer
	}

	lockKey := app.Code + ":" + env.Code
	if s.busyLocked(s.envKeysLocked(lockKey)) {
		s.mu.Unlock()
		return nil, fmt.Errorf("环境 %s 当前已有进行中的发布任务", env.Code)
	}
	pullSecret, err := s.registryPullSecretLocked(app, image, execMode)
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
		Image:              image,
		RegistryPullSecret: pullSecret,
		PreviousImage:      env.CurrentImage,
		Strategy:           strat,
		ActiveColor:        env.ActiveColor,
		Replicas:           env.Replicas,
		Manifest:           env.Manifest,
	}
	actorName, actorRole := s.resolveActorLocked(actCtx.Actor)
	s.mu.Unlock()

	if strat == cd.StrategyBlueGreen {
		if err := s.startBlueGreen(ctx, activeDeployer, spec, execMode, nil, artifactID, imageDigest, "workflow_release", unlockWrite, nil); err != nil {
			return nil, err
		}
		s.mu.Lock()
		s.recordAuditLocked(actorName, actorRole, "workflow_app_release", fmt.Sprintf("app/%s/%s", appCode, envCode), "allowed",
			fmt.Sprintf("ITSM 流程 %s 自动触发蓝绿发布（Release #%d，镜像 %s）", actCtx.TicketNo, relID, image))
		s.persistAsyncLocked()
		s.mu.Unlock()
		return map[string]any{
			"mode":            "direct_release_callback",
			"status":          "released",
			"release_id":      relID,
			"app_code":        appCode,
			"env":             envCode,
			"image":           image,
			"strategy":        string(strat),
			"execution_mode":  execMode,
			"bluegreen_state": BlueGreenWaitingCutover,
			"ticket_no":       actCtx.TicketNo,
			"external_ref":    fmt.Sprintf("release:%d", relID),
		}, nil
	}

	if strat == cd.StrategyCanary {
		if err := s.startCanary(ctx, activeDeployer, spec, execMode, nil, unlockWrite, func(cd.LogEntry) {}); err != nil {
			return nil, err
		}
		s.mu.Lock()
		if idx := s.canaryIndexLocked(relID); idx >= 0 {
			s.releases[idx].Action = "workflow_release"
			s.releases[idx].ArtifactID = artifactID
			s.releases[idx].ImageDigest = imageDigest
			_ = s.flushSnapshotLocked()
		}
		s.recordAuditLocked(actorName, actorRole, "workflow_app_release", fmt.Sprintf("app/%s/%s", appCode, envCode), "allowed",
			fmt.Sprintf("ITSM 流程 %s 自动触发金丝雀发布（Release #%d，镜像 %s）", actCtx.TicketNo, relID, image))
		s.persistAsyncLocked()
		s.mu.Unlock()
		return map[string]any{
			"mode":           "direct_release_callback",
			"status":         "released",
			"release_id":     relID,
			"app_code":       appCode,
			"env":            envCode,
			"image":          image,
			"strategy":       string(strat),
			"execution_mode": execMode,
			"canary_state":   "waiting_promote",
			"ticket_no":      actCtx.TicketNo,
			"external_ref":   fmt.Sprintf("release:%d", relID),
		}, nil
	}

	defer func() {
		s.mu.Lock()
		unlockWrite()
		s.mu.Unlock()
	}()
	res, err := activeDeployer.Deploy(ctx, spec, func(cd.LogEntry) {})
	if err != nil {
		return nil, err
	}

	s.mu.Lock()
	env = findEnv(s.apps[appCode], envCode)
	if env == nil {
		s.mu.Unlock()
		return nil, fmt.Errorf("environment %q no longer exists", envCode)
	}
	env.Strategy = strat
	env.CurrentImage = image
	env.CurrentReleaseID = relID
	if res.NewActiveColor != "" {
		env.ActiveColor = res.NewActiveColor
	}
	env.LiveYAML = res.RenderedYAML
	rec := ReleaseRecord{
		ID:            relID,
		AppCode:       appCode,
		Environment:   envCode,
		Cluster:       spec.ClusterName,
		Namespace:     spec.Namespace,
		Strategy:      strat,
		ExecutionMode: execMode,
		Action:        "workflow_release",
		Image:         image,
		PreviousImage: spec.PreviousImage,
		ActiveColor:   res.NewActiveColor,
		ArtifactID:    artifactID,
		ImageDigest:   imageDigest,
		Status:        "succeeded",
		RenderedYAML:  res.RenderedYAML,
		CreatedAt:     time.Now(),
	}
	s.releases = append(s.releases, rec)
	s.recordAuditLocked(actorName, actorRole, "workflow_app_release", fmt.Sprintf("app/%s/%s", appCode, envCode), "allowed",
		fmt.Sprintf("ITSM 流程 %s 自动触发滚动发布（Release #%d，镜像 %s）", actCtx.TicketNo, relID, image))
	s.persistReleaseAsyncLocked(rec)
	_ = s.flushSnapshotLocked()
	s.mu.Unlock()

	return map[string]any{
		"mode":           "direct_release_callback",
		"status":         "released",
		"release_id":     relID,
		"app_code":       appCode,
		"env":            envCode,
		"image":          image,
		"strategy":       string(strat),
		"execution_mode": execMode,
		"ticket_no":      actCtx.TicketNo,
		"external_ref":   fmt.Sprintf("release:%d", relID),
	}, nil
}

// onWorkflowTerminated safely aborts any linked waiting PipelineRun approval step
// when the controlling ITSM workflow instance is rejected or withdrawn.
func (s *KubeDockService) onWorkflowTerminated(ctx context.Context, row db.WorkflowInstanceRow, vars map[string]any, status, actor, reason string) {
	triggerMap, _ := vars["trigger"].(map[string]any)
	formMap, _ := vars["form"].(map[string]any)
	runID := int64Value(triggerMap["run_id"])
	if runID <= 0 {
		runID = int64Value(formMap["run_id"])
	}
	stepKey := strings.TrimSpace(stringParam(triggerMap, "step_key"))
	if stepKey == "" {
		stepKey = strings.TrimSpace(stringParam(formMap, "step_key"))
	}
	if runID <= 0 || stepKey == "" {
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	run, ok := s.runs[runID]
	if !ok || run.engine == nil {
		return
	}
	waiting := slices.ContainsFunc(run.engine.Snapshot(), func(st dag.StepState) bool {
		return st.Key == stepKey && st.Type == dag.StepTypeApproval && st.Status == dag.StatusWaitingApproval
	})
	if !waiting {
		return
	}
	statusLabel := "驳回"
	if status == wfStatusWithdrawn {
		statusLabel = "撤回"
	}
	msg := fmt.Sprintf("ITSM 流程 %s 已%s，安全中止发布步骤", row.TicketNo, statusLabel)
	if strings.TrimSpace(reason) != "" {
		msg += "：" + strings.TrimSpace(reason)
	}
	if err := run.engine.Approve(stepKey, false, msg); err == nil {
		actorName, actorRole := s.resolveActorLocked(actor)
		resource := fmt.Sprintf("app/%s#run-%d/%s", run.AppCode, run.RunNumber, stepKey)
		s.recordAuditLocked(actorName, actorRole, "workflow_app_release_abort", resource, "allowed", msg)
		s.persistAsyncLocked()
	}
}

// handleWorkflowK8sChangeCallback bridges approved k8s_prod_* workflow instances
// directly into KubeDock's existing production Kubernetes change executors
// (scale / timed pod exec / compute quota / env vars / configmap write).
func (s *KubeDockService) handleWorkflowK8sChangeCallback(ctx context.Context, actCtx WorkflowActionContext) (map[string]any, error) {
	kind := lookupWorkflowString(actCtx, "change_kind")
	if kind == "" {
		kind = lookupWorkflowString(actCtx, "kind")
	}
	action, resourceKind := changeAction(kind)
	if action == "" {
		return nil, fmt.Errorf("不支持的 K8s 生产变更类型 %q", kind)
	}

	clusterID := lookupWorkflowInt64(actCtx, "cluster_id")
	if clusterID <= 0 {
		clusterID = 1
	}
	namespace := lookupWorkflowString(actCtx, "namespace")
	resourceName := lookupWorkflowString(actCtx, "resource_name")
	if resourceName == "" {
		switch resourceKind {
		case "Pod":
			resourceName = lookupWorkflowString(actCtx, "pod")
		case "ConfigMap":
			resourceName = lookupWorkflowString(actCtx, "name")
		default:
			resourceName = lookupWorkflowString(actCtx, "deployment")
		}
	}
	if namespace == "" || resourceName == "" {
		return nil, errors.New("k8s_change 缺少 namespace 或 resource_name")
	}
	if isSystemNamespace(namespace) {
		return nil, fmt.Errorf("禁止对系统命名空间 %q 执行生产变更", namespace)
	}

	container := lookupWorkflowString(actCtx, "container")
	reason := lookupWorkflowString(actCtx, "reason")
	if reason == "" {
		reason = fmt.Sprintf("ITSM 工单 %s 审批通过执行", actCtx.TicketNo)
	}

	// Build ChangeFields for compute / env / configmap / exec.
	fields := cd.ChangeFields{
		Container:     container,
		CPURequest:    lookupWorkflowString(actCtx, "cpu_request"),
		CPULimit:      lookupWorkflowString(actCtx, "cpu_limit"),
		MemoryRequest: lookupWorkflowString(actCtx, "memory_request"),
		MemoryLimit:   lookupWorkflowString(actCtx, "memory_limit"),
	}
	if rawEnv := lookupWorkflowAny(actCtx, "env_vars"); rawEnv != nil {
		if b, err := json.Marshal(rawEnv); err == nil {
			var parsed []corev1.EnvVar
			if json.Unmarshal(b, &parsed) == nil {
				fields.EnvVars = parsed
			}
		}
	}
	if rawData := lookupWorkflowAny(actCtx, "data"); rawData != nil {
		if b, err := json.Marshal(rawData); err == nil {
			var parsed map[string]string
			if json.Unmarshal(b, &parsed) == nil {
				fields.Data = parsed
			}
		}
	}

	var targetReplicas *int32
	if rawRep := lookupWorkflowAny(actCtx, "target_replicas"); rawRep != nil {
		if rep, ok := parseInt32Any(rawRep); ok {
			targetReplicas = &rep
		}
	}
	if kind == "prod_scale" && targetReplicas != nil && (*targetReplicas < 0 || *targetReplicas > 100) {
		return nil, errors.New("副本数必须在 0 到 100 之间")
	}

	s.mu.RLock()
	cfg, d, clusterErr := s.clusterByIDLocked(clusterID)
	s.mu.RUnlock()

	// Graceful mock fallback when no live K8s cluster deployer is connected (pure demo/mock mode).
	if clusterErr != nil || d == nil {
		s.auditWorkflow(actCtx.Actor, "workflow_"+kind, fmt.Sprintf("k8s/cluster/%d/%s/%s", clusterID, namespace, resourceName), "allowed",
			fmt.Sprintf("ITSM 流程 %s 演练模式执行 %s (%s/%s)", actCtx.TicketNo, kind, namespace, resourceName))
		return map[string]any{
			"mode":          "mock_fallback",
			"status":        "succeeded",
			"change_kind":   kind,
			"cluster_id":    clusterID,
			"namespace":     namespace,
			"resource_name": resourceName,
			"ticket_no":     actCtx.TicketNo,
			"note":          "当前集群未连接真实 K8s API，已记录演练级变更回调",
			"external_ref":  fmt.Sprintf("k8s-mock:%s:%s/%s", kind, namespace, resourceName),
		}, nil
	}

	// Validate fields for live K8s write operations.
	if kind == "prod_scale" && targetReplicas == nil {
		return nil, errors.New("prod_scale 缺少 target_replicas 参数")
	}
	if err := fields.Validate(kind); err != nil {
		return nil, err
	}

	// Acquire cluster resource write lock matching change_requests.go semantics.
	s.mu.Lock()
	a, env, _ := s.changeBindingLocked(cfg.Name, namespace, resourceName, resourceKind)
	keys := scaleKeys(cfg.Name, namespace, resourceName, a, env)
	if kind == "prod_configmap_write" {
		keys = []string{objectKey(cfg.Name, namespace, "ConfigMap", resourceName)}
	}
	releaseLock := s.claimLocked(keys)
	if releaseLock == nil {
		s.mu.Unlock()
		return nil, fmt.Errorf("目标资源 %s/%s 当前存在并发变更锁，请稍后重试", namespace, resourceName)
	}
	defer func() {
		s.mu.Lock()
		releaseLock()
		s.mu.Unlock()
	}()
	requesterUsername := s.resolveUsernameLocked(actCtx.Requester)
	reqMember, _ := s.activeMemberLocked(requesterUsername)
	approverUsername := s.resolveUsernameLocked(actCtx.Actor)
	if approverUsername == "" {
		approverUsername = "itsm-workflow"
	}
	s.mu.Unlock()

	switch kind {
	case "prod_scale":
		base, err := d.ReadScaleBase(ctx, namespace, resourceName)
		if err != nil {
			return nil, fmt.Errorf("读取 Deployment 副本基线失败: %w", err)
		}
		if _, err := d.ScaleIfUnchanged(ctx, namespace, resourceName, base, *targetReplicas, requesterUsername, approverUsername, actCtx.InstanceID); err != nil {
			return nil, fmt.Errorf("执行生产扩缩容失败: %w", err)
		}
		s.mu.Lock()
		a, env, _ = s.bindingLocked(cfg.Name, namespace, resourceName)
		syncScale(a, env, *targetReplicas)
		_ = s.flushSnapshotLocked()
		s.auditChangeLocked(approverUsername, kind, actCtx.InstanceID, "succeeded",
			fmt.Sprintf("[%s] 集群 %s %s/%s 副本 %d → %d", actCtx.TicketNo, cfg.Name, namespace, resourceName, base.Replicas, *targetReplicas))
		s.mu.Unlock()
		return map[string]any{
			"mode":            "k8s_live",
			"status":          "succeeded",
			"change_kind":     kind,
			"cluster_id":      clusterID,
			"cluster_name":    cfg.Name,
			"namespace":       namespace,
			"resource_name":   resourceName,
			"base_replicas":   base.Replicas,
			"target_replicas": *targetReplicas,
			"ticket_no":       actCtx.TicketNo,
			"external_ref":    fmt.Sprintf("k8s-scale:%d:%s/%s", clusterID, namespace, resourceName),
		}, nil

	case "prod_exec":
		snapshot, err := d.ReadWriteSnapshot(ctx, "prod_exec", namespace, resourceName, fields.Container)
		if err != nil {
			return nil, fmt.Errorf("读取目标 Pod 快照失败: %w", err)
		}
		if snapshot.UID == "" {
			return nil, fmt.Errorf("目标 Pod %s/%s 不存在或缺少 UID", namespace, resourceName)
		}
		now := time.Now().UTC()
		execUntil := now.Add(30 * time.Minute)
		s.mu.Lock()
		dec := s.execDecisionLocked(clusterID, namespace, requesterUsername)
		policy := s.changePolicyLocked(dec.PolicyID).clone()
		cr := ChangeRequest{
			ClusterName: cfg.Name,
			WriteBase:   snapshot,
			ExecUntil:   execUntil,
			CreateChangeRequest: CreateChangeRequest{
				ChangeFields: fields,
				Pod:          resourceName,
				Kind:         "prod_exec",
				ClusterID:    clusterID,
				Namespace:    namespace,
				ResourceKind: "Pod",
				ResourceName: resourceName,
				Reason:       fmt.Sprintf("[%s] %s", actCtx.TicketNo, reason),
			},
			Status:      "succeeded",
			Message:     fmt.Sprintf("ITSM 流程 %s 审批通过，签发 30 分钟生产终端放行窗口", actCtx.TicketNo),
			RequesterID: reqMember.ID,
			Requester:   requesterUsername,
			EnvCode:     "prod",
			Base:        snapshot.ScaleBase,
			Policy:      policy,
			CreatedAt:   now,
			ExpiresAt:   execUntil,
			UpdatedAt:   now,
		}
		rawBytes, _ := json.Marshal(cr)
		changeID, createErr := s.changes.CreateChange(ctx, rawBytes)
		if createErr == nil {
			cr.ID = changeID
			finalBytes, _ := json.Marshal(cr)
			_ = s.changes.MutateChange(ctx, changeID, 0, nil, func([]byte) (string, []byte, error) {
				return "succeeded", finalBytes, nil
			})
		}
		s.auditChangeLocked(approverUsername, kind, changeID, "succeeded",
			fmt.Sprintf("[%s] 集群 %s %s/%s 签发限时 Exec 放行至 %s", actCtx.TicketNo, cfg.Name, namespace, resourceName, execUntil.Format(time.RFC3339)))
		s.mu.Unlock()
		return map[string]any{
			"mode":          "k8s_live",
			"status":        "succeeded",
			"change_kind":   kind,
			"cluster_id":    clusterID,
			"cluster_name":  cfg.Name,
			"namespace":     namespace,
			"resource_name": resourceName,
			"container":     fields.Container,
			"change_id":     changeID,
			"exec_until":    execUntil.Format(time.RFC3339),
			"ticket_no":     actCtx.TicketNo,
			"external_ref":  fmt.Sprintf("k8s-exec:%d:%s/%s", changeID, namespace, resourceName),
		}, nil

	default:
		// prod_edit_compute | prod_edit_env | prod_configmap_write
		snapshot, err := d.ReadWriteSnapshot(ctx, kind, namespace, resourceName, fields.Container)
		if err != nil {
			return nil, fmt.Errorf("读取目标资源基线快照失败: %w", err)
		}
		if err := d.ApplyApprovedWrite(ctx, kind, namespace, resourceName, fields, snapshot, requesterUsername, approverUsername, actCtx.InstanceID); err != nil {
			return nil, fmt.Errorf("执行生产 K8s 资源变更 (%s) 失败: %w", kind, err)
		}
		s.mu.Lock()
		s.auditChangeLocked(approverUsername, kind, actCtx.InstanceID, "succeeded",
			fmt.Sprintf("[%s] 集群 %s %s/%s 已执行 %s", actCtx.TicketNo, cfg.Name, namespace, resourceName, kind))
		s.mu.Unlock()
		return map[string]any{
			"mode":          "k8s_live",
			"status":        "succeeded",
			"change_kind":   kind,
			"cluster_id":    clusterID,
			"cluster_name":  cfg.Name,
			"namespace":     namespace,
			"resource_name": resourceName,
			"ticket_no":     actCtx.TicketNo,
			"external_ref":  fmt.Sprintf("k8s-write:%s:%d:%s/%s", kind, clusterID, namespace, resourceName),
		}, nil
	}
}

// --- Workflow Context Extraction Helpers ---

func lookupWorkflowAny(actCtx WorkflowActionContext, key string) any {
	if actCtx.Params != nil {
		if v, ok := actCtx.Params[key]; ok && v != nil && fmt.Sprint(v) != "" {
			return v
		}
	}
	if actCtx.Variables != nil {
		if trig, ok := actCtx.Variables["trigger"].(map[string]any); ok {
			if v, ok := trig[key]; ok && v != nil && fmt.Sprint(v) != "" {
				return v
			}
		}
		if form, ok := actCtx.Variables["form"].(map[string]any); ok {
			if v, ok := form[key]; ok && v != nil && fmt.Sprint(v) != "" {
				return v
			}
		}
	}
	return nil
}

func lookupWorkflowString(actCtx WorkflowActionContext, key string) string {
	v := lookupWorkflowAny(actCtx, key)
	if v == nil {
		return ""
	}
	s := strings.TrimSpace(fmt.Sprint(v))
	if s == "<nil>" {
		return ""
	}
	return s
}

func lookupWorkflowInt64(actCtx WorkflowActionContext, key string) int64 {
	return int64Value(lookupWorkflowAny(actCtx, key))
}

func int64Value(v any) int64 {
	if v == nil {
		return 0
	}
	switch x := v.(type) {
	case int64:
		return x
	case int:
		return int64(x)
	case int32:
		return int64(x)
	case float64:
		return int64(x)
	case json.Number:
		if n, err := x.Int64(); err == nil {
			return n
		}
	case string:
		if n, err := strconv.ParseInt(strings.TrimSpace(x), 10, 64); err == nil {
			return n
		}
	}
	return 0
}

func parseInt32Any(v any) (int32, bool) {
	if v == nil {
		return 0, false
	}
	switch x := v.(type) {
	case int32:
		return x, true
	case int:
		return int32(x), true
	case int64:
		return int32(x), true
	case float64:
		return int32(x), true
	case json.Number:
		if n, err := x.Int64(); err == nil {
			return int32(n), true
		}
	case string:
		s := strings.TrimSpace(x)
		if s == "" {
			return 0, false
		}
		if n, err := strconv.ParseInt(s, 10, 32); err == nil {
			return int32(n), true
		}
	}
	return 0, false
}

func extractWorkflowApprovers(vars map[string]any, fallbackActor string) []string {
	seen := map[string]bool{}
	out := make([]string, 0)
	add := func(u string) {
		u = strings.TrimSpace(u)
		if u == "" || seen[u] {
			return
		}
		seen[u] = true
		out = append(out, u)
	}
	if steps, ok := vars["steps"].(map[string]any); ok {
		for _, raw := range steps {
			m, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			switch list := m["approved_by"].(type) {
			case []string:
				for _, u := range list {
					add(u)
				}
			case []any:
				for _, item := range list {
					add(fmt.Sprint(item))
				}
			}
		}
	}
	add(fallbackActor)
	return out
}
