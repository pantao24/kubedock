// Package gitwebhook normalizes and verifies Git hosting push webhooks.
package gitwebhook

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

type PushEvent struct {
	Provider      string `json:"provider"`
	EventType     string `json:"event_type"`
	RepoURL       string `json:"repo_url"`
	Branch        string `json:"branch"`
	Commit        string `json:"commit"`
	CommitMessage string `json:"commit_message"`
	Pusher        string `json:"pusher"`
	IsPing        bool   `json:"is_ping"`
	IsDeleted     bool   `json:"is_deleted"`
}

var ErrSignature = errors.New("webhook signature verification failed")
var ErrEvent = errors.New("unsupported webhook event")

func SignPayload(provider, secret string, body []byte) (string, string) {
	switch strings.ToLower(provider) {
	case "github":
		return "X-Hub-Signature-256", "sha256=" + digest(secret, body)
	case "gitea":
		return "X-Gitea-Signature", digest(secret, body)
	case "gitlab":
		return "X-Gitlab-Token", secret
	default:
		return "", ""
	}
}

func ParseAndVerify(provider string, h http.Header, body []byte, secret string) (PushEvent, error) {
	p := strings.ToLower(strings.TrimSpace(provider))
	e := PushEvent{Provider: p}
	switch p {
	case "github":
		e.EventType = h.Get("X-GitHub-Event")
		if secret == "" || !hmac.Equal([]byte(h.Get("X-Hub-Signature-256")), []byte("sha256="+digest(secret, body))) {
			return e, ErrSignature
		}
	case "gitlab":
		e.EventType = h.Get("X-Gitlab-Event")
		t := h.Get("X-Gitlab-Token")
		if secret == "" || len(t) != len(secret) || subtle.ConstantTimeCompare([]byte(t), []byte(secret)) != 1 {
			return e, ErrSignature
		}
	case "gitea":
		e.EventType = h.Get("X-Gitea-Event")
		if secret == "" || !hmac.Equal([]byte(h.Get("X-Gitea-Signature")), []byte(digest(secret, body))) {
			return e, ErrSignature
		}
	default:
		return e, fmt.Errorf("unsupported provider %q", provider)
	}
	if p == "github" && e.EventType == "ping" {
		e.IsPing = true
		return e, nil
	}
	want := map[string]string{"github": "push", "gitlab": "Push Hook", "gitea": "push"}[p]
	if e.EventType != want {
		return e, ErrEvent
	}
	var v struct {
		Ref        string `json:"ref"`
		After      string `json:"after"`
		Deleted    bool   `json:"deleted"`
		Repository struct {
			HTMLURL    string `json:"html_url"`
			GitHTTPURL string `json:"git_http_url"`
			URL        string `json:"url"`
		} `json:"repository"`
		HeadCommit struct {
			ID      string `json:"id"`
			Message string `json:"message"`
		} `json:"head_commit"`
		UserName string `json:"user_name"`
		Pusher   struct {
			Name string `json:"name"`
		} `json:"pusher"`
	}
	if err := json.Unmarshal(body, &v); err != nil {
		return e, fmt.Errorf("decode webhook payload: %w", err)
	}
	if !strings.HasPrefix(v.Ref, "refs/heads/") {
		return e, ErrEvent
	}
	e.Branch = strings.TrimPrefix(v.Ref, "refs/heads/")
	e.Commit = v.After
	if v.HeadCommit.ID != "" {
		e.Commit = v.HeadCommit.ID
	}
	e.CommitMessage = v.HeadCommit.Message
	e.RepoURL = v.Repository.HTMLURL
	if e.RepoURL == "" {
		e.RepoURL = v.Repository.GitHTTPURL
	}
	if e.RepoURL == "" {
		e.RepoURL = v.Repository.URL
	}
	e.Pusher = v.UserName
	if e.Pusher == "" {
		e.Pusher = v.Pusher.Name
	}
	e.IsDeleted = v.Deleted
	return e, nil
}
func digest(secret string, body []byte) string {
	m := hmac.New(sha256.New, []byte(secret))
	_, _ = m.Write(body)
	return hex.EncodeToString(m.Sum(nil))
}

// DeliveryID returns the provider's retry identifier when available.
func DeliveryID(provider string, h http.Header) string {
	return h.Get(map[string]string{"github": "X-GitHub-Delivery", "gitea": "X-Gitea-Delivery", "gitlab": "X-Gitlab-Event-UUID"}[provider])
}

// SignedPushHeaders constructs the same provider-specific headers used by real push events.
func SignedPushHeaders(provider, secret string, body []byte) http.Header {
	provider = strings.ToLower(provider)
	h := http.Header{}
	switch provider {
	case "github":
		h.Set("X-GitHub-Event", "push")
	case "gitlab":
		h.Set("X-Gitlab-Event", "Push Hook")
	case "gitea":
		h.Set("X-Gitea-Event", "push")
	default:
		return h
	}
	h.Set(SignPayload(provider, secret, body))
	return h
}
