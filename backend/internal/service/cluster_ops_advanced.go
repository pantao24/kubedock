package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/kubedock/kubedock/internal/engine/cd"
)

func (s *KubeDockService) isProdClusterLocked(cfg ClusterConfig) bool {
	if strings.EqualFold(cfg.Environment, "prod") {
		return true
	}
	return slices.Contains(s.boundEnvCodesLocked(cfg.Name), "prod")
}

// DrainClusterNode safely cordons a node and evicts eligible Pods via policy/v1 Eviction,
// enforcing high-privilege RBAC, production freeze protection, node write-locking, and full audit logging.
func (s *KubeDockService) DrainClusterNode(ctx context.Context, id int64, nodeName string, opts cd.NodeDrainOptions, actor string) (*cd.NodeDrainResult, error) {
	nodeName = strings.TrimSpace(nodeName)
	s.mu.Lock()
	actorName, actorRole := s.resolveActorLocked(actor)
	cfg, d, err := s.clusterByIDLocked(id)
	target := fmt.Sprintf("cluster/%d/node/%s", id, nodeName)
	if cfg.Name != "" {
		target = fmt.Sprintf("cluster/%s/node/%s", cfg.Name, nodeName)
	}

	authErr := s.authorizeClusterActionLocked(id, "", "cluster:node_cordon", actor)
	if authErr == nil && !opts.DryRun && s.freeze.Enabled && s.isProdClusterLocked(cfg) {
		authErr = errors.New("生产封网中：禁止对生产集群节点执行驱逐（可使用 dry_run=true 进行预演）")
	}
	if authErr == nil && !opts.DryRun && err == nil {
		var release func()
		release, authErr = s.claimConsoleLocked(cfg.Name, "", "node", nodeName)
		if release != nil {
			defer release()
		}
	}
	if authErr != nil {
		s.recordAuditLocked(actorName, actorRole, "cluster_node_drain", target, "blocked", authErr.Error())
		s.mu.Unlock()
		return nil, authErr
	}
	s.mu.Unlock()
	if err != nil {
		return nil, err
	}

	qctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	res, drainErr := d.DrainNode(qctx, nodeName, opts)

	s.mu.Lock()
	defer s.mu.Unlock()
	if drainErr != nil {
		s.recordAuditLocked(actorName, actorRole, "cluster_node_drain", target, "blocked", fmt.Sprintf("节点驱逐失败：%v", drainErr))
		return nil, drainErr
	}
	if opts.DryRun {
		s.recordAuditLocked(
			actorName,
			actorRole,
			"cluster_node_drain",
			target,
			"allowed",
			fmt.Sprintf("节点 %s 驱逐预演（dry_run）：预计驱逐 %d 个 Pod，跳过 %d 个 Pod，告警 %d 项", nodeName, len(res.EvictedPods), len(res.SkippedPods), len(res.Errors)),
		)
	} else {
		s.recordAuditLocked(
			actorName,
			actorRole,
			"cluster_node_drain",
			target,
			"allowed",
			fmt.Sprintf("节点 %s 安全驱逐完成（cordoned=%v）：已驱逐 %d 个 Pod，跳过 %d 个 Pod，失败 %d 项", nodeName, res.Cordoned, len(res.EvictedPods), len(res.SkippedPods), len(res.Errors)),
		)
	}
	return res, nil
}

// GetClusterPodLogsWithOptions fetches Pod logs with previous, timestamps, since_seconds, and download options.
func (s *KubeDockService) GetClusterPodLogsWithOptions(ctx context.Context, id int64, namespace, podName string, opts cd.PodLogOptions, actor string) (string, error) {
	s.mu.Lock()
	actorName, actorRole := s.resolveActorLocked(actor)
	cfg, d, err := s.clusterByIDLocked(id)
	authErr := s.authorizeClusterActionLocked(id, namespace, "logs", actor)
	if authErr != nil {
		s.recordAuditLocked(actorName, actorRole, "cluster_pod_logs", fmt.Sprintf("cluster/%d/%s/%s", id, namespace, podName), "blocked", authErr.Error())
		s.mu.Unlock()
		return "", authErr
	}
	s.mu.Unlock()
	if err != nil {
		return "", err
	}

	timeout := 15 * time.Second
	if opts.Download {
		timeout = 45 * time.Second
	}
	qctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	logs, err := d.GetClusterPodLogsWithOptions(qctx, namespace, podName, opts)

	s.mu.Lock()
	defer s.mu.Unlock()
	status := "allowed"
	if err != nil && !errors.Is(err, cd.ErrNoPreviousContainerLog) {
		status = "blocked"
	}
	detail := fmt.Sprintf("读取容器日志（container=%s, previous=%v, download=%v）", opts.Container, opts.Previous, opts.Download)
	if errors.Is(err, cd.ErrNoPreviousContainerLog) {
		detail = fmt.Sprintf("读取上一次崩溃日志：容器无重启历史（container=%s）", opts.Container)
	}
	s.recordAuditLocked(actorName, actorRole, "cluster_pod_logs", fmt.Sprintf("cluster/%s/%s/%s", cfg.Name, namespace, podName), status, detail)
	return logs, err
}

// OpenClusterPodLogStreamWithOptions opens a Pod log stream supporting previous, timestamps, and since_seconds.
func (s *KubeDockService) OpenClusterPodLogStreamWithOptions(ctx context.Context, id int64, namespace, podName string, opts cd.PodLogOptions, actor string) (io.ReadCloser, error) {
	s.mu.Lock()
	actorName, actorRole := s.resolveActorLocked(actor)
	cfg, d, err := s.clusterByIDLocked(id)
	authErr := s.authorizeClusterActionLocked(id, namespace, "logs", actor)
	if authErr != nil {
		s.recordAuditLocked(actorName, actorRole, "cluster_pod_logs_stream", fmt.Sprintf("cluster/%d/%s/%s", id, namespace, podName), "blocked", authErr.Error())
		s.mu.Unlock()
		return nil, authErr
	}
	s.mu.Unlock()
	if err != nil {
		return nil, err
	}

	stream, err := d.StreamPodLogsWithOptions(ctx, namespace, podName, opts)
	if err != nil {
		s.mu.Lock()
		status := "blocked"
		detail := "开启容器日志流失败"
		if errors.Is(err, cd.ErrNoPreviousContainerLog) {
			detail = "读取上一次崩溃日志流：容器无重启历史"
		}
		s.recordAuditLocked(actorName, actorRole, "cluster_pod_logs_stream", fmt.Sprintf("cluster/%s/%s/%s", cfg.Name, namespace, podName), status, detail)
		s.mu.Unlock()
		return nil, err
	}
	s.mu.Lock()
	s.recordAuditLocked(actorName, actorRole, "cluster_pod_logs_stream", fmt.Sprintf("cluster/%s/%s/%s", cfg.Name, namespace, podName), "allowed", fmt.Sprintf("开启容器日志流（container=%s, follow=%v, previous=%v）", opts.Container, opts.Follow, opts.Previous))
	s.mu.Unlock()
	return stream, nil
}

// GetEnvPodLogsWithOptions fetches logs for a Pod belonging to an app environment with container/previous/timestamps/since_seconds/download support.
func (s *KubeDockService) GetEnvPodLogsWithOptions(ctx context.Context, appCode, envCode, podName string, opts cd.PodLogOptions) (string, error) {
	s.mu.RLock()
	app, ok := s.apps[appCode]
	if !ok {
		s.mu.RUnlock()
		return "", fmt.Errorf("app %q not found", appCode)
	}
	env := findEnv(app, envCode)
	if env == nil {
		s.mu.RUnlock()
		return "", fmt.Errorf("environment %q not found", envCode)
	}
	ns := env.Namespace
	k8s, err := s.clusterLocked(env.Cluster, true)
	s.mu.RUnlock()
	if err != nil {
		return "", err
	}
	return k8s.GetEnvPodLogsWithOptions(ctx, ns, appCode, podName, opts)
}

func (s *KubeDockService) authorizeManifestLocked(id int64, cfg ClusterConfig, manifest *cd.ResourceManifest, actor string) error {
	kind, ns, name := manifest.Target()
	action := "cluster:yaml_apply"
	if kind == "Namespace" {
		action = "cluster:namespace_create"
		ns = name
	}
	authErr := s.authorizeClusterActionLocked(id, ns, action, actor)
	if authErr == nil && kind == "Namespace" && !s.hasPermissionLocked(actor, "cluster:yaml_apply") {
		authErr = errors.New("权限不足：缺少下发清单权限")
	}
	if authErr == nil && kind == "Deployment" {
		a, env, unique := s.bindingLocked(cfg.Name, ns, name)
		ec := "dev"
		if env != nil {
			ec = env.Code
		}
		if !unique || a != nil && s.appDecisionLocked(actor, a.Code, ec, "release:deploy").Decision != Allow {
			authErr = errors.New("权限不足：托管工作负载需要发布权限或审批")
		}
	}
	if authErr == nil && kind != "Namespace" {
		required := map[string][]string{
			"ConfigMap":             {"resource:configmap_write"},
			"Secret":                {"resource:secret_rotate"},
			"PersistentVolumeClaim": {"resource:pvc_create"},
			"Service":               {"resource:service_write"},
			"Ingress":               {"resource:ingress_write"},
			"Deployment":            {"resource:edit_workload_spec", "resource:edit_compute", "resource:edit_env", "resource:scale", "resource:pvc_mount", "resource:restart"},
		}[kind]
		if len(required) == 0 {
			authErr = errors.New("权限不足：未授权的资源类型")
		}
		for _, c := range required {
			if authErr = s.authorizeClusterActionLocked(id, ns, c, actor); authErr != nil {
				decision := s.evaluateTargetLocked(id, ns, c, actor, name)
				if decision.Decision == Approve {
					switch c {
					case "resource:edit_compute":
						authErr = &ApprovalRequiredError{Kind: "prod_edit_compute", Policy: decision}
					case "resource:edit_env":
						authErr = &ApprovalRequiredError{Kind: "prod_edit_env", Policy: decision}
					case "resource:configmap_write":
						authErr = &ApprovalRequiredError{Kind: "prod_configmap_write", Policy: decision}
					}
				}
				break
			}
		}
	}
	if cd.IsProtectedService(kind, ns, name) {
		authErr = errors.New("权限不足：禁止修改或删除 default/kubernetes 服务")
	}
	return authErr
}

// DryRunApplyClusterYAML validates one or more Kubernetes YAML manifests via Server-Side Dry-Run without modifying cluster state.
func (s *KubeDockService) DryRunApplyClusterYAML(ctx context.Context, id int64, rawYAML, defaultNamespace, actor string) (*cd.DryRunApplyResult, error) {
	manifests, parseErr := cd.ParseResourceYAMLs(rawYAML, defaultNamespace)
	if parseErr != nil {
		s.mu.Lock()
		actorName, actorRole := s.resolveActorLocked(actor)
		s.recordAuditLocked(actorName, actorRole, "cluster_apply_yaml_dry_run", fmt.Sprintf("cluster/%d", id), "blocked", "YAML Dry-Run 解析失败")
		s.mu.Unlock()
		return &cd.DryRunApplyResult{
			DryRun:    true,
			Valid:     false,
			Resources: []cd.DryRunResourceResult{},
			Warnings:  []string{},
			Error:     parseErr.Error(),
		}, nil
	}

	s.mu.Lock()
	actorName, actorRole := s.resolveActorLocked(actor)
	cfg, d, err := s.clusterByIDLocked(id)
	for _, m := range manifests {
		if authErr := s.authorizeManifestLocked(id, cfg, m, actor); authErr != nil {
			s.recordAuditLocked(actorName, actorRole, "cluster_apply_yaml_dry_run", fmt.Sprintf("cluster/%d", id), "blocked", authErr.Error())
			s.mu.Unlock()
			return nil, authErr
		}
	}
	s.mu.Unlock()
	if err != nil {
		return nil, err
	}

	qctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	res := d.DryRunApplyManifests(qctx, manifests, actor)

	s.mu.Lock()
	defer s.mu.Unlock()
	status := "allowed"
	detail := fmt.Sprintf("YAML Server-Side Dry-Run 预检通过（共 %d 份资源，警告 %d 条）", len(res.Resources), len(res.Warnings))
	if !res.Valid {
		status = "blocked"
		detail = fmt.Sprintf("YAML Server-Side Dry-Run 预检未通过（共 %d 份资源）", len(res.Resources))
	}
	s.recordAuditLocked(actorName, actorRole, "cluster_apply_yaml_dry_run", fmt.Sprintf("cluster/%s", cfg.Name), status, detail)
	return res, nil
}

// UpdateClusterResourceYAML updates (or dry-runs) a specific cluster resource YAML after validating target identity.
func (s *KubeDockService) UpdateClusterResourceYAML(ctx context.Context, id int64, kind, namespace, name, rawYAML string, dryRun bool, actor string) (*cd.ApplyYAMLResult, *cd.DryRunApplyResult, error) {
	wantKind := cd.NormalizeResourceKind(kind)
	wantNS := strings.TrimSpace(namespace)
	wantName := strings.TrimSpace(name)

	manifest, parseErr := cd.ParseResourceYAML(rawYAML, wantNS)
	if parseErr != nil {
		if dryRun {
			return nil, &cd.DryRunApplyResult{
				DryRun:    true,
				Valid:     false,
				Resources: []cd.DryRunResourceResult{},
				Warnings:  []string{},
				Error:     parseErr.Error(),
			}, nil
		}
		return nil, nil, parseErr
	}
	gotKind, gotNS, gotName := manifest.Target()
	if !strings.EqualFold(gotKind, wantKind) || gotName != wantName || (wantKind != "Namespace" && gotNS != wantNS) {
		mismatch := fmt.Errorf("YAML 目标资源 (%s %s/%s) 与请求路径 (%s %s/%s) 不一致", gotKind, gotNS, gotName, wantKind, wantNS, wantName)
		if dryRun {
			return nil, &cd.DryRunApplyResult{
				DryRun:    true,
				Valid:     false,
				Resources: []cd.DryRunResourceResult{{Kind: gotKind, Namespace: gotNS, Name: gotName, Valid: false, Error: mismatch.Error()}},
				Warnings:  []string{},
				Error:     mismatch.Error(),
			}, nil
		}
		return nil, nil, mismatch
	}

	if dryRun {
		dr, err := s.DryRunApplyClusterYAML(ctx, id, rawYAML, wantNS, actor)
		return nil, dr, err
	}
	res, err := s.ApplyClusterYAML(ctx, id, rawYAML, wantNS, actor)
	return res, nil, err
}

// QueryClusterEvents lists cluster events with multi-dimensional filtering (type/namespace/kind/q) and summary counts.
func (s *KubeDockService) QueryClusterEvents(ctx context.Context, id int64, query cd.ClusterEventsQuery, actor string) (*cd.ClusterEventsResponse, error) {
	perms, err := s.consoleRead(id, query.Namespace, actor, "list_cluster_events_filtered", true)
	if err != nil {
		return nil, err
	}
	s.mu.RLock()
	_, d, err := s.clusterByIDLocked(id)
	s.mu.RUnlock()
	if err != nil {
		return nil, err
	}
	qctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	return d.ListClusterEventsWithQuery(qctx, query, func(ev cd.ClusterEventInfo) bool {
		return perms.AllNamespaces || ev.Namespace != "" && !strings.EqualFold(ev.ObjectKind, "Node") && perms.canRead(ev.Namespace) && !perms.Namespaces[ev.Namespace].shared
	})
}
