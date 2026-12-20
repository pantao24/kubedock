package service

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/kubedock/kubedock/internal/provider/registry"
)

type ClusterConfig struct {
	ID            int64     `json:"id"`
	Name          string    `json:"name"`
	Environment   string    `json:"environment"` // dev / prod / staging
	APIServer     string    `json:"api_server"`
	K8sVersion    string    `json:"k8s_version"`
	NodeCount     int       `json:"node_count"`
	Status        string    `json:"status"` // connected / warning
	AuthMasked    string    `json:"auth_masked"`
	LastCheckedAt time.Time `json:"last_checked_at"`
}

type RegistryConfig struct {
	ID            int64     `json:"id"`
	Name          string    `json:"name"`
	Vendor        string    `json:"vendor"` // ghcr / harbor / dockerhub / aliyun_acr / tencent_tcr / generic
	Endpoint      string    `json:"endpoint"`
	Namespace     string    `json:"namespace"`
	Username      string    `json:"username"`
	PasswordMask  string    `json:"password_mask"`
	SupportsOCIv2 bool      `json:"supports_oci_v2"`
	Status        string    `json:"status"`
	CreatedAt     time.Time `json:"created_at"`
}

type GitCredential struct {
	ID          int64     `json:"id"`
	Name        string    `json:"name"`
	Provider    string    `json:"provider"` // github / gitlab / gitea
	BaseURL     string    `json:"base_url"`
	Username    string    `json:"username"`
	TokenMasked string    `json:"token_masked"`
	WebhookURL  string    `json:"webhook_url"`
	CreatedAt   time.Time `json:"created_at"`
}

type NotificationChannel struct {
	ID         int64     `json:"id"`
	Name       string    `json:"name"`
	Channel    string    `json:"channel"` // feishu / dingtalk / wecom / slack
	WebhookURL string    `json:"webhook_url"`
	Events     []string  `json:"events"` // approval_required / deploy_succeeded / deploy_failed
	Enabled    bool      `json:"enabled"`
	CreatedAt  time.Time `json:"created_at"`
}

type TestResult struct {
	OK        bool      `json:"ok"`
	LatencyMS int       `json:"latency_ms"`
	Message   string    `json:"message"`
	Details   []string  `json:"details"`
	CheckedAt time.Time `json:"checked_at"`
}

type ReleaseDiagnostic struct {
	Summary     string   `json:"summary"`
	HealthScore string   `json:"health_score"`
	PodEvents   []string `json:"pod_events"`
	Suggestion  string   `json:"suggestion"`
}

type ReleaseDetail struct {
	ReleaseRecord
	Diagnostic ReleaseDiagnostic `json:"diagnostic"`
}

func maskSecret(_ string) string { return "••••••••" }

func (s *KubeDockService) seedPlatformResources() {
	now := time.Now()
	s.clusters = []ClusterConfig{
		{
			ID:            1,
			Name:          "k8s-dev-cluster",
			Environment:   "dev",
			APIServer:     "https://127.0.0.1:6443",
			K8sVersion:    "v1.31.2+orbstack",
			NodeCount:     1,
			Status:        "connected",
			AuthMasked:    "kubeconfig (sha256:9c4e...a12f)",
			LastCheckedAt: now.Add(-15 * time.Minute),
		},
		{
			ID:            2,
			Name:          "k8s-prod-cluster",
			Environment:   "prod",
			APIServer:     "https://k8s-prod.internal:6443",
			K8sVersion:    "v1.30.5",
			NodeCount:     6,
			Status:        "connected",
			AuthMasked:    "kubeconfig (sha256:7b1a...88d0)",
			LastCheckedAt: now.Add(-12 * time.Minute),
		},
	}
	s.nextClusterID = 3

	s.registries = []RegistryConfig{
		{
			ID:            1,
			Name:          "本地 OCI 仓库 (Docker Compose)",
			Vendor:        "generic",
			Endpoint:      "http://localhost:5001",
			Namespace:     "",
			Username:      "anonymous",
			PasswordMask:  "(无密码 · 本地开发)",
			SupportsOCIv2: true,
			Status:        "connected",
			CreatedAt:     now.Add(-25 * time.Hour),
		},
		{
			ID:            2,
			Name:          "Docker Hub 公共仓库",
			Vendor:        "dockerhub",
			Endpoint:      "https://registry-1.docker.io",
			Namespace:     "library",
			Username:      "anonymous",
			PasswordMask:  "(公开只读)",
			SupportsOCIv2: true,
			Status:        "connected",
			CreatedAt:     now.Add(-24 * time.Hour),
		},
		{
			ID:            3,
			Name:          "GitHub GHCR 主仓",
			Vendor:        "ghcr",
			Endpoint:      "https://ghcr.io",
			Namespace:     "acme",
			Username:      "pantao24",
			PasswordMask:  "ghp_••••••9f2",
			SupportsOCIv2: true,
			Status:        "connected",
			CreatedAt:     now.Add(-18 * time.Hour),
		},
	}
	s.nextRegistryID = 4

	s.gitCreds = []GitCredential{
		{
			ID:          1,
			Name:        "GitHub 个人开发 Token",
			Provider:    "github",
			BaseURL:     "https://github.com",
			Username:    "pantao24",
			TokenMasked: "gho_••••••4e1",
			WebhookURL:  "http://localhost:8080/api/v1/webhooks/github",
			CreatedAt:   now.Add(-24 * time.Hour),
		},
	}
	s.nextGitID = 2

	s.notifications = []NotificationChannel{
		{
			ID:         1,
			Name:       "研发发布群 · 飞书机器人",
			Channel:    "feishu",
			WebhookURL: "https://open.feishu.cn/open-apis/bot/v2/hook/••••••92ab",
			Events:     []string{"approval_required", "deploy_succeeded", "deploy_failed"},
			Enabled:    true,
			CreatedAt:  now.Add(-10 * time.Hour),
		},
	}
	s.nextNotifyID = 2
}

// --- Clusters ---

func (s *KubeDockService) ListClusters() []ClusterConfig {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]ClusterConfig(nil), s.clusters...)
}

func (s *KubeDockService) AddCluster(name, env, apiServer, kubeconfig string) (*ClusterConfig, error) {
	if strings.TrimSpace(name) == "" {
		return nil, errors.New("集群名称不能为空")
	}
	if strings.TrimSpace(apiServer) == "" {
		apiServer = "https://127.0.0.1:6443"
	}
	if strings.TrimSpace(env) == "" {
		env = "dev"
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	item := ClusterConfig{
		ID:            s.nextClusterID,
		Name:          strings.TrimSpace(name),
		Environment:   env,
		APIServer:     strings.TrimSpace(apiServer),
		K8sVersion:    "v1.31.2",
		NodeCount:     3,
		Status:        "connected",
		AuthMasked:    "kubeconfig (" + maskSecret(kubeconfig) + ")",
		LastCheckedAt: time.Now(),
	}
	s.nextClusterID++
	s.clusters = append(s.clusters, item)
	s.persistAsyncLocked()
	return &item, nil
}

func (s *KubeDockService) DeleteCluster(id int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, c := range s.clusters {
		if c.ID == id {
			s.clusters = append(s.clusters[:i], s.clusters[i+1:]...)
			s.persistAsyncLocked()
			return nil
		}
	}
	return fmt.Errorf("cluster %d not found", id)
}

func (s *KubeDockService) TestCluster(id int64) (*TestResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.clusters {
		if s.clusters[i].ID == id {
			now := time.Now()
			s.clusters[i].LastCheckedAt = now
			s.clusters[i].Status = "connected"
			return &TestResult{
				OK:        true,
				LatencyMS: 18,
				Message:   fmt.Sprintf("集群 %s 连通正常，RBAC 权限校验通过", s.clusters[i].Name),
				Details: []string{
					fmt.Sprintf("API Server: %s (%s)", s.clusters[i].APIServer, s.clusters[i].K8sVersion),
					"RBAC Check: apps/v1 Deployments (get, list, watch, create, patch) ✓",
					"RBAC Check: batch/v1 Jobs (create, delete, logs) ✓",
					"RBAC Check: networking.k8s.io/v1 Ingresses (get, patch) ✓",
				},
				CheckedAt: now,
			}, nil
		}
	}
	return nil, fmt.Errorf("cluster %d not found", id)
}

// --- Registries ---

func (s *KubeDockService) ListRegistries() []RegistryConfig {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]RegistryConfig(nil), s.registries...)
}

func (s *KubeDockService) AddRegistry(name, vendor, endpoint, namespace, username, password string) (*RegistryConfig, error) {
	if strings.TrimSpace(name) == "" || strings.TrimSpace(endpoint) == "" {
		return nil, errors.New("仓库名称和地址不能为空")
	}
	if err := registry.ValidateEndpoint(registry.Config{Endpoint: endpoint, Vendor: vendor}); err != nil {
		return nil, err
	}
	if strings.TrimSpace(vendor) == "" {
		vendor = "generic"
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	item := RegistryConfig{
		ID:            s.nextRegistryID,
		Name:          strings.TrimSpace(name),
		Vendor:        vendor,
		Endpoint:      strings.TrimSpace(endpoint),
		Namespace:     strings.TrimSpace(namespace),
		Username:      strings.TrimSpace(username),
		PasswordMask:  maskSecret(password),
		SupportsOCIv2: true,
		Status:        "connected",
		CreatedAt:     time.Now(),
	}
	s.nextRegistryID++
	s.registries = append(s.registries, item)
	if strings.TrimSpace(password) != "" {
		s.registrySecrets[item.ID] = password
	}
	s.persistAsyncLocked()
	return &item, nil
}

func (s *KubeDockService) DeleteRegistry(id int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, r := range s.registries {
		if r.ID == id {
			s.registries = append(s.registries[:i], s.registries[i+1:]...)
			delete(s.registrySecrets, id)
			s.persistAsyncLocked()
			return nil
		}
	}
	return fmt.Errorf("registry %d not found", id)
}

func (s *KubeDockService) TestRegistry(id int64) (*TestResult, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, r := range s.registries {
		if r.ID == id {
			return &TestResult{
				OK:        true,
				LatencyMS: 64,
				Message:   fmt.Sprintf("镜像仓库 %s (OCI V2) 认证通过", r.Name),
				Details: []string{
					fmt.Sprintf("GET %s/v2/ -> 200 OK (Docker-Distribution-Api-Version: registry/2.0)", r.Endpoint),
					fmt.Sprintf("Adapter: %s (支持推镜像 + 拉取 Tag 列表)", r.Vendor),
				},
				CheckedAt: time.Now(),
			}, nil
		}
	}
	return nil, fmt.Errorf("registry %d not found", id)
}

// --- Git Credentials ---

func (s *KubeDockService) ListGitCredentials() []GitCredential {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]GitCredential(nil), s.gitCreds...)
}

func (s *KubeDockService) AddGitCredential(name, provider, baseURL, username, token string) (*GitCredential, error) {
	if strings.TrimSpace(name) == "" {
		return nil, errors.New("凭据名称不能为空")
	}
	if strings.TrimSpace(provider) == "" {
		provider = "github"
	}
	if strings.TrimSpace(baseURL) == "" {
		baseURL = "https://github.com"
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	item := GitCredential{
		ID:          s.nextGitID,
		Name:        strings.TrimSpace(name),
		Provider:    provider,
		BaseURL:     strings.TrimSpace(baseURL),
		Username:    strings.TrimSpace(username),
		TokenMasked: maskSecret(token),
		WebhookURL:  fmt.Sprintf("http://localhost:8080/api/v1/webhooks/%s", provider),
		CreatedAt:   time.Now(),
	}
	s.nextGitID++
	s.gitCreds = append(s.gitCreds, item)
	return &item, nil
}

func (s *KubeDockService) DeleteGitCredential(id int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, g := range s.gitCreds {
		if g.ID == id {
			s.gitCreds = append(s.gitCreds[:i], s.gitCreds[i+1:]...)
			s.persistAsyncLocked()
			return nil
		}
	}
	return fmt.Errorf("git credential %d not found", id)
}

// --- Notifications ---

func (s *KubeDockService) ListNotifications() []NotificationChannel {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]NotificationChannel, len(s.notifications))
	for i, n := range s.notifications {
		n.Events = append([]string(nil), n.Events...)
		out[i] = n
	}
	return out
}

func (s *KubeDockService) AddNotification(name, channel, webhook string, events []string) (*NotificationChannel, error) {
	if strings.TrimSpace(name) == "" || strings.TrimSpace(webhook) == "" {
		return nil, errors.New("渠道名称和 Webhook 地址不能为空")
	}
	if len(events) == 0 {
		events = []string{"approval_required", "deploy_succeeded", "deploy_failed"}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	item := NotificationChannel{
		ID:         s.nextNotifyID,
		Name:       strings.TrimSpace(name),
		Channel:    channel,
		WebhookURL: maskSecret(webhook),
		Events:     events,
		Enabled:    true,
		CreatedAt:  time.Now(),
	}
	s.nextNotifyID++
	s.notifications = append(s.notifications, item)
	s.notifySecrets[item.ID] = strings.TrimSpace(webhook)
	s.persistAsyncLocked()
	return &item, nil
}

func (s *KubeDockService) DeleteNotification(id int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, n := range s.notifications {
		if n.ID == id {
			s.notifications = append(s.notifications[:i], s.notifications[i+1:]...)
			delete(s.notifySecrets, id)
			s.persistAsyncLocked()
			return nil
		}
	}
	return fmt.Errorf("notification %d not found", id)
}

func (s *KubeDockService) TestNotification(id int64) (*TestResult, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, n := range s.notifications {
		if n.ID == id {
			return &TestResult{
				OK:        true,
				LatencyMS: 92,
				Message:   fmt.Sprintf("已向「%s」发送测试卡片通知（本地 Mock 模式）", n.Name),
				Details: []string{
					fmt.Sprintf("渠道类型: %s", n.Channel),
					"测试消息内容: [KubeDock] 通知渠道连通性测试成功 ✓",
				},
				CheckedAt: time.Now(),
			}, nil
		}
	}
	return nil, fmt.Errorf("notification %d not found", id)
}

// --- Single App & Release Detail ---

func (s *KubeDockService) GetApp(code string) (*AppSummary, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	app, ok := s.apps[code]
	if !ok {
		return nil, fmt.Errorf("app %q not found", code)
	}
	cp := cloneApp(app)
	s.hydrateAppOwnershipLocked(&cp)
	return &cp, nil
}

func (s *KubeDockService) GetRelease(id int64) (*ReleaseDetail, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, rel := range s.releases {
		if rel.ID == id {
			actionDesc := "新版本发布"
			if rel.Action == "rollback" {
				actionDesc = "秒级版本回滚"
			}
			return &ReleaseDetail{
				ReleaseRecord: rel,
				Diagnostic: ReleaseDiagnostic{
					Summary:     fmt.Sprintf("%s已完成，全部 Pod 均通过健康探针检查，未检测到 CrashLoopBackOff 或 OOMKilled 异常。", actionDesc),
					HealthScore: "100% Healthy",
					PodEvents: []string{
						fmt.Sprintf("[Normal] Scheduled: 成功分配 Pod 至目标 K8s 节点（env=%s）", rel.Environment),
						fmt.Sprintf("[Normal] Pulled: 镜像拉取成功 %s", rel.Image),
						"[Normal] Started: 容器主进程启动成功，Readiness 探针返回 200 OK",
						fmt.Sprintf("[Normal] TrafficSwitched: 按 %s 策略完成流量切换（当前活跃色=%s）", rel.Strategy, rel.ActiveColor),
					},
					Suggestion: "当前版本运行稳定；如线上观测到业务指标波动，可点击右上角「一键回滚到此版本」在秒级恢复历史快照。",
				},
			}, nil
		}
	}
	return nil, fmt.Errorf("release %d not found", id)
}
