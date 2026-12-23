package service

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/kubedock/kubedock/internal/engine/cd"
	"github.com/kubedock/kubedock/internal/provider/gitwebhook"
)

type WebhookDelivery struct {
	ID             int64     `json:"id"`
	AppCode        string    `json:"app_code"`
	Provider       string    `json:"provider"`
	EventType      string    `json:"event_type"`
	Branch         string    `json:"branch"`
	Commit         string    `json:"commit"`
	Pusher         string    `json:"pusher"`
	SignatureValid bool      `json:"signature_valid"`
	Status         string    `json:"status"`
	RunID          int64     `json:"run_id,omitempty"`
	RunNumber      int       `json:"run_number,omitempty"`
	Message        string    `json:"message"`
	CreatedAt      time.Time `json:"created_at"`
}
type AppWebhookInfo struct {
	WebhookURL         string            `json:"webhook_url"`
	SecretMasked       string            `json:"secret_masked"`
	SecretHint         string            `json:"secret_hint"`
	SupportedProviders []string          `json:"supported_providers"`
	Deliveries         []WebhookDelivery `json:"deliveries"`
}

var webhookProviders = []string{"github", "gitlab", "gitea"}

func (s *KubeDockService) ensureWebhookSecretLocked(code string) string {
	if s.webhookSecrets == nil {
		s.webhookSecrets = map[string]string{}
	}
	if s.webhookSecrets[code] == "" {
		b := make([]byte, 32)
		_, _ = rand.Read(b)
		s.webhookSecrets[code] = hex.EncodeToString(b)
		s.persistAsyncLocked()
	}
	return s.webhookSecrets[code]
}
func (s *KubeDockService) GetAppWebhookInfo(code string) (AppWebhookInfo, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.apps[code] == nil {
		return AppWebhookInfo{}, fmt.Errorf("app not found")
	}
	secret := s.ensureWebhookSecretLocked(code)
	ds := []WebhookDelivery{}
	for i := len(s.webhookDeliveries) - 1; i >= 0 && len(ds) < 100; i-- {
		if s.webhookDeliveries[i].AppCode == code {
			ds = append(ds, s.webhookDeliveries[i])
		}
	}
	hint := secret
	if len(hint) > 4 {
		hint = hint[len(hint)-4:]
	}
	return AppWebhookInfo{WebhookURL: "/api/v1/webhooks/{provider}/" + code, SecretMasked: "••••••••", SecretHint: "末尾 " + hint, SupportedProviders: webhookProviders, Deliveries: ds}, nil
}
func (s *KubeDockService) RotateAppWebhookSecret(code, actor string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.apps[code] == nil {
		return "", fmt.Errorf("app not found")
	}
	m, ok := s.activeMemberLocked(actor)
	if !ok || !(s.hasPermissionLocked(actor, "git_webhook:manage") || s.hasPermissionLocked(actor, "pipeline:edit")) || !ownsApp(m, s.apps[code]) {
		return "", fmt.Errorf("权限不足，仅平台管理员或应用负责人可以轮换密钥")
	}
	b := make([]byte, 32)
	if _, e := rand.Read(b); e != nil {
		return "", e
	}
	v := hex.EncodeToString(b)
	s.webhookSecrets[code] = v
	s.recordAuditLocked(m.DisplayName, m.Role, "rotate_webhook", "app/"+code, "allowed", "轮换应用 Webhook 密钥")
	s.persistAsyncLocked()
	return v, nil
}

type deliveryKey struct {
	ProviderID string `json:"provider_id,omitempty"`
	BodyHash   string `json:"body_hash"`
}

var branchPattern = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9._/-]{0,254}$`)

func validBranch(branch string) bool {
	if !branchPattern.MatchString(branch) || strings.Contains(branch, "..") || strings.HasSuffix(branch, ".") {
		return false
	}
	for _, part := range strings.Split(branch, "/") {
		if part == "" || strings.HasPrefix(part, ".") || strings.HasSuffix(part, ".lock") {
			return false
		}
	}
	return true
}

func repoIdentity(raw string) string {
	if strings.HasPrefix(raw, "git@") {
		raw = "ssh://" + strings.Replace(strings.TrimPrefix(raw, "git@"), ":", "/", 1)
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https" && u.Scheme != "ssh" && u.Scheme != "git") {
		return ""
	}
	path := strings.TrimSuffix(strings.TrimSuffix(u.Path, "/"), ".git")
	if len(path) < 2 || strings.Contains(path, "..") {
		return ""
	}
	return strings.ToLower(u.Host) + path
}

func (s *KubeDockService) HandleGitWebhook(provider, code string, h http.Header, body []byte, mode string) (WebhookDelivery, *PipelineRun, error) {
	return s.handleGitWebhook(provider, code, h, body, mode, "")
}

func (s *KubeDockService) handleGitWebhook(provider, code string, h http.Header, body []byte, mode, simulator string) (WebhookDelivery, *PipelineRun, error) {
	provider = strings.ToLower(strings.TrimSpace(provider))
	s.mu.Lock()
	app := s.apps[code]
	if app == nil {
		s.mu.Unlock()
		return WebhookDelivery{}, nil, fmt.Errorf("app not found")
	}
	secret := s.ensureWebhookSecretLocked(code)
	repo := repoIdentity(app.RepoURL)
	s.mu.Unlock()
	e, err := gitwebhook.ParseAndVerify(provider, h, body, secret)
	d := WebhookDelivery{AppCode: code, Provider: provider, EventType: e.EventType, Branch: e.Branch, Commit: e.Commit, Pusher: e.Pusher, SignatureValid: err == nil, Status: "rejected", Message: "invalid webhook", CreatedAt: time.Now()}
	trigger := err == nil && !e.IsPing && !e.IsDeleted
	if trigger && (!validBranch(e.Branch) || repo == "" || repoIdentity(e.RepoURL) != repo) {
		err = fmt.Errorf("webhook branch or repository mismatch")
		d.Message = err.Error()
	}
	// The delivery header is unsigned. Also bind deduplication to the verified
	// payload so a changed or omitted delivery ID cannot replay the same push.
	prefix := code + "/" + provider + "/"
	key := deliveryKey{BodyHash: fmt.Sprintf("%s%x", prefix, sha256.Sum256(body))}
	if id := gitwebhook.DeliveryID(provider, h); id != "" {
		key.ProviderID = fmt.Sprintf("%s%x", prefix, sha256.Sum256([]byte(id)))
	}
	s.mu.Lock()
	if s.webhookSecrets[code] != secret {
		err = fmt.Errorf("webhook secret rotated")
	}
	if err == nil {
		d.Status, d.Message = "ignored", "event ignored"
		if trigger {
			for _, prev := range s.deliveryKeys {
				if prev.BodyHash == key.BodyHash || (key.ProviderID != "" && prev.ProviderID == key.ProviderID) {
					d.Message = "duplicate delivery"
					trigger = false
					break
				}
			}
			if trigger {
				s.deliveryKeys = append(s.deliveryKeys, key)
				if len(s.deliveryKeys) > 512 {
					s.deliveryKeys = s.deliveryKeys[1:]
				}
			}
		}
	}
	s.mu.Unlock()
	var run *PipelineRun
	if err == nil && trigger {
		commit := e.Commit
		if simulator != "" {
			commit = ""
		}
		run, err = s.triggerRun(code, e.Branch, cd.StrategyBlueGreen, mode, "", simulator, simulator == "", commit)
		if err == nil {
			d.Status, d.Message = "triggered", "pipeline run triggered"
			d.RunID, d.RunNumber = run.ID, run.RunNumber
		} else {
			d.Status, d.Message = "failed", "pipeline trigger failed"
		}
	}
	s.mu.Lock()
	if d.Status == "failed" {
		for i, k := range s.deliveryKeys {
			if k == key {
				s.deliveryKeys = append(s.deliveryKeys[:i], s.deliveryKeys[i+1:]...)
				break
			}
		}
	}
	d.ID = s.nextDeliveryID
	s.nextDeliveryID++
	s.webhookDeliveries = append(s.webhookDeliveries, d)
	if len(s.webhookDeliveries) > 100 {
		s.webhookDeliveries = s.webhookDeliveries[1:]
	}
	s.persistAsyncLocked()
	s.mu.Unlock()
	return d, run, err
}

func (s *KubeDockService) SimulateAppWebhook(code, provider, branch, message, mode, actor string) (WebhookDelivery, *PipelineRun, error) {
	s.mu.Lock()
	if !s.canWriteAppLocked(actor, code) {
		s.mu.Unlock()
		return WebhookDelivery{}, nil, fmt.Errorf("权限不足，无法模拟该应用的 Webhook")
	}
	if (mode == "k8s_kaniko" || mode == "k8s_live") && s.k8sCIRunner == nil {
		s.mu.Unlock()
		return WebhookDelivery{}, nil, fmt.Errorf("当前未连接真实 K8s 集群")
	}
	app := s.apps[code]
	if branch == "" {
		branch = app.DefaultBranch
	}
	repoURL := app.RepoURL
	secret := s.ensureWebhookSecretLocked(code)
	s.mu.Unlock()
	commit := rand.Text()
	payload := map[string]any{"ref": "refs/heads/" + branch, "after": commit, "deleted": false, "repository": map[string]string{"html_url": repoURL}, "head_commit": map[string]string{"id": commit, "message": message}, "pusher": map[string]string{"name": "KubeDock UI"}, "user_name": "KubeDock UI"}
	body, _ := json.Marshal(payload)
	h := gitwebhook.SignedPushHeaders(provider, secret, body)
	return s.handleGitWebhook(provider, code, h, body, mode, actor)
}
