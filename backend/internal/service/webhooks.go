package service

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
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
	b := make([]byte, 32)
	if _, e := rand.Read(b); e != nil {
		return "", e
	}
	v := hex.EncodeToString(b)
	s.webhookSecrets[code] = v
	s.persistAsyncLocked()
	return v, nil
}
func (s *KubeDockService) HandleGitWebhook(provider, code string, h http.Header, body []byte, mode string) (WebhookDelivery, *PipelineRun, error) {
	s.mu.Lock()
	if s.apps[code] == nil {
		s.mu.Unlock()
		return WebhookDelivery{}, nil, fmt.Errorf("app not found")
	}
	secret := s.ensureWebhookSecretLocked(code)
	s.mu.Unlock()
	e, err := gitwebhook.ParseAndVerify(provider, h, body, secret)
	d := WebhookDelivery{AppCode: code, Provider: provider, EventType: e.EventType, Branch: e.Branch, Commit: e.Commit, Pusher: e.Pusher, SignatureValid: err == nil, Status: "rejected", Message: "signature invalid", CreatedAt: time.Now()}
	if err == nil {
		d.Status = "ignored"
		d.Message = "event ignored"
	}
	var run *PipelineRun
	if err == nil && !e.IsPing && !e.IsDeleted && e.Branch != "" {
		run, err = s.TriggerRunWithOptions(code, e.Branch, cd.StrategyBlueGreen, mode, "", "webhook")
		if err == nil {
			d.Status = "triggered"
			d.Message = "pipeline run triggered"
			d.RunID = run.ID
			d.RunNumber = run.RunNumber
		}
	}
	s.mu.Lock()
	d.ID = int64(len(s.webhookDeliveries) + 1)
	s.webhookDeliveries = append(s.webhookDeliveries, d)
	if len(s.webhookDeliveries) > 100 {
		s.webhookDeliveries = s.webhookDeliveries[len(s.webhookDeliveries)-100:]
	}
	s.persistAsyncLocked()
	s.mu.Unlock()
	return d, run, err
}
func (s *KubeDockService) SimulateAppWebhook(code, provider, branch, message, mode string) (WebhookDelivery, *PipelineRun, error) {
	s.mu.RLock()
	app := s.apps[code]
	secret := s.webhookSecrets[code]
	if app != nil && secret == "" {
		s.mu.RUnlock()
		s.mu.Lock()
		secret = s.ensureWebhookSecretLocked(code)
		s.mu.Unlock()
	} else {
		s.mu.RUnlock()
	}
	if app == nil {
		return WebhookDelivery{}, nil, fmt.Errorf("app not found")
	}
	if branch == "" {
		branch = app.DefaultBranch
	}
	payload := map[string]any{"ref": "refs/heads/" + branch, "after": "simulated", "deleted": false, "repository": map[string]string{"html_url": app.RepoURL}, "head_commit": map[string]string{"id": "simulated", "message": message}, "pusher": map[string]string{"name": "KubeDock UI"}, "user_name": "KubeDock UI"}
	body, _ := json.Marshal(payload)
	h := http.Header{}
	h.Set(map[string]string{"github": "X-GitHub-Event", "gitlab": "X-Gitlab-Event", "gitea": "X-Gitea-Event"}[strings.ToLower(provider)], map[string]string{"github": "push", "gitlab": "Push Hook", "gitea": "push"}[strings.ToLower(provider)])
	n, v := gitwebhook.SignPayload(provider, secret, body)
	h.Set(n, v)
	return s.HandleGitWebhook(provider, code, h, body, mode)
}
