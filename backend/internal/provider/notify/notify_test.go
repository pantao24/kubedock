package notify

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestNewWebhookNotifierDefaultTimeout(t *testing.T) {
	n := NewWebhookNotifier(nil)
	if n.httpClient == nil {
		t.Fatal("expected non-nil default httpClient")
	}
	if n.httpClient.Timeout != 10*time.Second {
		t.Fatalf("expected default timeout 10s, got %v", n.httpClient.Timeout)
	}
}

func TestWebhookNotifierFeishu(t *testing.T) {
	fixedTime := time.Date(2026, 4, 10, 12, 30, 0, 0, time.UTC)

	tests := []struct {
		name             string
		eventType        string
		detailURL        string
		expectedTemplate string
		expectActionBtn  bool
	}{
		{
			name:             "approval_required with detail url",
			eventType:        EventApprovalRequired,
			detailURL:        "https://kubedock.example.com/releases/rel-101",
			expectedTemplate: "orange",
			expectActionBtn:  true,
		},
		{
			name:             "deploy_succeeded without detail url",
			eventType:        EventDeploySucceeded,
			detailURL:        "",
			expectedTemplate: "green",
			expectActionBtn:  false,
		},
		{
			name:             "deploy_failed with detail url",
			eventType:        EventDeployFailed,
			detailURL:        "https://kubedock.example.com/releases/rel-102",
			expectedTemplate: "red",
			expectActionBtn:  true,
		},
		{
			name:             "test event",
			eventType:        EventTest,
			detailURL:        "",
			expectedTemplate: "blue",
			expectActionBtn:  false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var gotMethod, gotContentType, gotUserAgent string
			var gotBody []byte

			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				gotMethod = r.Method
				gotContentType = r.Header.Get("Content-Type")
				gotUserAgent = r.Header.Get("User-Agent")
				var err error
				gotBody, err = io.ReadAll(r.Body)
				if err != nil {
					t.Errorf("read request body: %v", err)
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"code":0,"msg":"success"}`))
			}))
			defer srv.Close()

			t.Setenv("KUBEDOCK_ALLOW_PRIVATE_WEBHOOKS", "true")
			notifier := NewWebhookNotifier(srv.Client())
			err := notifier.Send(context.Background(), Target{
				Name:       "ops-feishu",
				Channel:    ChannelFeishu,
				WebhookURL: srv.URL + "/open-apis/bot/v2/hook/secret-feishu-token",
			}, Message{
				EventType:   tc.eventType,
				Title:       "Release Alert",
				AppCode:     "orders-api",
				Environment: "prod",
				Status:      "running",
				Actor:       "alice",
				Summary:     "v1.4.2 rollout",
				DetailURL:   tc.detailURL,
				Timestamp:   fixedTime,
			})
			if err != nil {
				t.Fatalf("Send failed: %v", err)
			}

			if gotMethod != http.MethodPost {
				t.Fatalf("expected POST, got %q", gotMethod)
			}
			if gotContentType != "application/json" {
				t.Fatalf("expected Content-Type application/json, got %q", gotContentType)
			}
			if !strings.HasPrefix(gotUserAgent, "KubeDock-Notifier/") {
				t.Fatalf("expected KubeDock-Notifier User-Agent, got %q", gotUserAgent)
			}

			var payload map[string]any
			if err := json.Unmarshal(gotBody, &payload); err != nil {
				t.Fatalf("unmarshal payload: %v", err)
			}
			if payload["msg_type"] != "interactive" {
				t.Fatalf("expected msg_type interactive, got %v", payload["msg_type"])
			}

			card := payload["card"].(map[string]any)
			header := card["header"].(map[string]any)
			if header["template"] != tc.expectedTemplate {
				t.Fatalf("expected header.template %q, got %v", tc.expectedTemplate, header["template"])
			}
			title := header["title"].(map[string]any)
			if title["tag"] != "plain_text" || title["content"] != "Release Alert" {
				t.Fatalf("unexpected header.title: %+v", title)
			}

			elements := card["elements"].([]any)
			md := elements[0].(map[string]any)
			if md["tag"] != "markdown" {
				t.Fatalf("expected first element tag markdown, got %v", md["tag"])
			}
			content := md["content"].(string)
			for _, want := range []string{"orders-api", "prod", "running", "alice", "v1.4.2 rollout", "2026-04-10T12:30:00Z"} {
				if !strings.Contains(content, want) {
					t.Errorf("expected markdown content to contain %q, got:\n%s", want, content)
				}
			}

			if tc.expectActionBtn {
				if len(elements) != 2 {
					t.Fatalf("expected 2 elements with action button, got %d", len(elements))
				}
				actionEl := elements[1].(map[string]any)
				if actionEl["tag"] != "action" {
					t.Fatalf("expected second element tag action, got %v", actionEl["tag"])
				}
				actions := actionEl["actions"].([]any)
				btn := actions[0].(map[string]any)
				if btn["tag"] != "button" || btn["url"] != tc.detailURL {
					t.Fatalf("unexpected action button: %+v", btn)
				}
			} else if len(elements) != 1 {
				t.Fatalf("expected 1 element without DetailURL, got %d", len(elements))
			}
		})
	}
}

func TestWebhookNotifierDingTalk(t *testing.T) {
	fixedTime := time.Date(2026, 4, 10, 12, 30, 0, 0, time.UTC)
	var gotContentType string
	var gotBody []byte

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotContentType = r.Header.Get("Content-Type")
		gotBody, _ = io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"errcode":0,"errmsg":"ok"}`))
	}))
	defer srv.Close()

	t.Setenv("KUBEDOCK_ALLOW_PRIVATE_WEBHOOKS", "true")
	notifier := NewWebhookNotifier(srv.Client())
	err := notifier.Send(context.Background(), Target{
		Name:       "ops-dingtalk",
		Channel:    ChannelDingTalk,
		WebhookURL: srv.URL + "/robot/send?access_token=dingtalk-secret-token",
	}, Message{
		EventType:   EventDeploySucceeded,
		Title:       "Production Deploy OK",
		AppCode:     "payments-svc",
		Environment: "prod",
		Status:      "succeeded",
		Actor:       "bob",
		Summary:     "Deployed tag v2.1.0",
		DetailURL:   "https://kubedock.example.com/releases/42",
		Timestamp:   fixedTime,
	})
	if err != nil {
		t.Fatalf("Send failed: %v", err)
	}
	if gotContentType != "application/json" {
		t.Fatalf("expected application/json, got %q", gotContentType)
	}

	var payload struct {
		MsgType  string `json:"msgtype"`
		Markdown struct {
			Title string `json:"title"`
			Text  string `json:"text"`
		} `json:"markdown"`
	}
	if err := json.Unmarshal(gotBody, &payload); err != nil {
		t.Fatalf("unmarshal payload: %v", err)
	}
	if payload.MsgType != "markdown" {
		t.Fatalf("expected msgtype markdown, got %q", payload.MsgType)
	}
	if payload.Markdown.Title != "Production Deploy OK" {
		t.Fatalf("expected markdown.title 'Production Deploy OK', got %q", payload.Markdown.Title)
	}
	for _, want := range []string{"Production Deploy OK", "payments-svc", "prod", "succeeded", "bob", "Deployed tag v2.1.0", "https://kubedock.example.com/releases/42"} {
		if !strings.Contains(payload.Markdown.Text, want) {
			t.Errorf("expected markdown.text to contain %q, got:\n%s", want, payload.Markdown.Text)
		}
	}
}

func TestWebhookNotifierWeCom(t *testing.T) {
	fixedTime := time.Date(2026, 4, 10, 12, 30, 0, 0, time.UTC)
	var gotContentType string
	var gotBody []byte

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotContentType = r.Header.Get("Content-Type")
		gotBody, _ = io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"errcode":0,"errmsg":"ok"}`))
	}))
	defer srv.Close()

	t.Setenv("KUBEDOCK_ALLOW_PRIVATE_WEBHOOKS", "true")
	notifier := NewWebhookNotifier(srv.Client())
	err := notifier.Send(context.Background(), Target{
		Name:       "ops-wecom",
		Channel:    ChannelWeCom,
		WebhookURL: srv.URL + "/cgi-bin/webhook/send?key=wecom-secret-key",
	}, Message{
		EventType:   EventDeployFailed,
		Title:       "Staging Deploy Failed",
		AppCode:     "web-portal",
		Environment: "staging",
		Status:      "failed",
		Actor:       "carol",
		Summary:     "CrashLoopBackOff on pod web-portal-7b9d",
		DetailURL:   "https://kubedock.example.com/releases/88",
		Timestamp:   fixedTime,
	})
	if err != nil {
		t.Fatalf("Send failed: %v", err)
	}
	if gotContentType != "application/json" {
		t.Fatalf("expected application/json, got %q", gotContentType)
	}

	var payload struct {
		MsgType  string `json:"msgtype"`
		Markdown struct {
			Content string `json:"content"`
		} `json:"markdown"`
	}
	if err := json.Unmarshal(gotBody, &payload); err != nil {
		t.Fatalf("unmarshal payload: %v", err)
	}
	if payload.MsgType != "markdown" {
		t.Fatalf("expected msgtype markdown, got %q", payload.MsgType)
	}
	for _, want := range []string{"Staging Deploy Failed", "web-portal", "staging", "failed", "carol", "CrashLoopBackOff", "https://kubedock.example.com/releases/88"} {
		if !strings.Contains(payload.Markdown.Content, want) {
			t.Errorf("expected markdown.content to contain %q, got:\n%s", want, payload.Markdown.Content)
		}
	}
}

func TestWebhookNotifierSlack(t *testing.T) {
	fixedTime := time.Date(2026, 4, 10, 12, 30, 0, 0, time.UTC)
	var gotContentType string
	var gotBody []byte

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotContentType = r.Header.Get("Content-Type")
		gotBody, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()

	t.Setenv("KUBEDOCK_ALLOW_PRIVATE_WEBHOOKS", "true")
	notifier := NewWebhookNotifier(srv.Client())
	err := notifier.Send(context.Background(), Target{
		Name:       "ops-slack",
		Channel:    ChannelSlack,
		WebhookURL: srv.URL + "/services/T00000000/B00000000/SLACKSECRETTOKEN123",
	}, Message{
		EventType:   EventApprovalRequired,
		Title:       "Prod Approval Needed",
		AppCode:     "checkout-api",
		Environment: "prod",
		Status:      "pending_approval",
		Actor:       "dave",
		Summary:     "Needs SRE sign-off",
		DetailURL:   "https://kubedock.example.com/releases/99",
		Timestamp:   fixedTime,
	})
	if err != nil {
		t.Fatalf("Send failed: %v", err)
	}
	if gotContentType != "application/json" {
		t.Fatalf("expected application/json, got %q", gotContentType)
	}

	var payload struct {
		Text   string `json:"text"`
		Blocks []struct {
			Type string `json:"type"`
			Text struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"text"`
		} `json:"blocks"`
	}
	if err := json.Unmarshal(gotBody, &payload); err != nil {
		t.Fatalf("unmarshal payload: %v", err)
	}
	if !strings.Contains(payload.Text, "Prod Approval Needed") {
		t.Fatalf("expected fallback text to contain title, got %q", payload.Text)
	}
	if len(payload.Blocks) == 0 {
		t.Fatal("expected at least one Slack block")
	}
	section := payload.Blocks[0]
	if section.Type != "section" || section.Text.Type != "mrkdwn" {
		t.Fatalf("expected section mrkdwn block, got %+v", section)
	}
	for _, want := range []string{"Prod Approval Needed", "checkout-api", "prod", "pending_approval", "dave", "Needs SRE sign-off", "<https://kubedock.example.com/releases/99|View Details>"} {
		if !strings.Contains(section.Text.Text, want) {
			t.Errorf("expected Slack section text to contain %q, got:\n%s", want, section.Text.Text)
		}
	}
}

func TestWebhookNotifierProviderErrors(t *testing.T) {
	const secretToken = "SUPER_SECRET_TOKEN_XYZ987"

	tests := []struct {
		name           string
		channel        string
		pathAndQuery   string
		responseStatus int
		responseBody   string
		wantSubstrings []string
	}{
		{
			name:           "dingtalk non-zero errcode",
			channel:        ChannelDingTalk,
			pathAndQuery:   "/robot/send?access_token=" + secretToken,
			responseStatus: http.StatusOK,
			responseBody:   `{"errcode": 310000, "errmsg": "keywords not in content"}`,
			wantSubstrings: []string{"310000", "keywords not in content", "access_token=***"},
		},
		{
			name:           "wecom non-zero errcode",
			channel:        ChannelWeCom,
			pathAndQuery:   "/cgi-bin/webhook/send?key=" + secretToken,
			responseStatus: http.StatusOK,
			responseBody:   `{"errcode": 93000, "errmsg": "invalid webhook url"}`,
			wantSubstrings: []string{"93000", "invalid webhook url", "key=***"},
		},
		{
			name:           "feishu non-zero code",
			channel:        ChannelFeishu,
			pathAndQuery:   "/open-apis/bot/v2/hook/" + secretToken,
			responseStatus: http.StatusOK,
			responseBody:   `{"code": 19024, "msg": "Key Words Not Found"}`,
			wantSubstrings: []string{"19024", "Key Words Not Found", "/open-apis/bot/v2/hook/***"},
		},
		{
			name:           "feishu legacy non-zero StatusCode",
			channel:        ChannelFeishu,
			pathAndQuery:   "/open-apis/bot/v2/hook/" + secretToken,
			responseStatus: http.StatusOK,
			responseBody:   `{"StatusCode": 19024, "StatusMessage": "Key Words Not Found"}`,
			wantSubstrings: []string{"19024", "Key Words Not Found"},
		},
		{
			name:           "slack json ok false",
			channel:        ChannelSlack,
			pathAndQuery:   "/services/T123/B456/" + secretToken,
			responseStatus: http.StatusOK,
			responseBody:   `{"ok": false, "error": "channel_not_found"}`,
			wantSubstrings: []string{"channel_not_found", "/services/***"},
		},
		{
			name:           "http 500 error",
			channel:        ChannelDingTalk,
			pathAndQuery:   "/robot/send?access_token=" + secretToken,
			responseStatus: http.StatusInternalServerError,
			responseBody:   `internal upstream failure`,
			wantSubstrings: []string{"HTTP 500", "internal upstream failure", "access_token=***"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.responseStatus)
				_, _ = w.Write([]byte(tc.responseBody))
			}))
			defer srv.Close()

			t.Setenv("KUBEDOCK_ALLOW_PRIVATE_WEBHOOKS", "true")
			notifier := NewWebhookNotifier(srv.Client())
			err := notifier.Send(context.Background(), Target{
				Name:       "test-target",
				Channel:    tc.channel,
				WebhookURL: srv.URL + tc.pathAndQuery,
			}, Message{
				EventType: EventTest,
				Title:     "Test",
			})
			if err == nil {
				t.Fatal("expected error, got nil")
			}
			errStr := err.Error()
			if strings.Contains(errStr, secretToken) {
				t.Fatalf("error leaked secret token: %s", errStr)
			}
			for _, sub := range tc.wantSubstrings {
				if !strings.Contains(errStr, sub) {
					t.Errorf("expected error %q to contain %q", errStr, sub)
				}
			}
		})
	}
}

func TestWebhookNotifierTransportErrorDoesNotLeakSecret(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	closedURL := srv.URL
	srv.Close()

	const pathSecret = "SECRET_PATH_999"
	const querySecret = "SECRET_QUERY_888"

	t.Setenv("KUBEDOCK_ALLOW_PRIVATE_WEBHOOKS", "true")
	notifier := NewWebhookNotifier(srv.Client())
	err := notifier.Send(context.Background(), Target{
		Name:       "closed-target",
		Channel:    ChannelDingTalk,
		WebhookURL: closedURL + "/robot/send?access_token=" + querySecret + "&sign=" + pathSecret,
	}, Message{EventType: EventTest})
	if err == nil {
		t.Fatal("expected transport error, got nil")
	}
	errStr := err.Error()
	if strings.Contains(errStr, querySecret) || strings.Contains(errStr, pathSecret) {
		t.Fatalf("transport error leaked webhook secret: %s", errStr)
	}
	if !strings.Contains(errStr, "access_token=***") {
		t.Fatalf("expected sanitized URL in transport error, got: %s", errStr)
	}
}

func TestWebhookNotifierValidation(t *testing.T) {
	notifier := NewWebhookNotifier(nil)

	t.Run("unsupported channel", func(t *testing.T) {
		err := notifier.Send(context.Background(), Target{
			Channel:    "email",
			WebhookURL: "https://example.com/hook",
		}, Message{EventType: EventTest})
		if err == nil || !strings.Contains(err.Error(), "unsupported notification channel") {
			t.Fatalf("expected unsupported channel error, got %v", err)
		}
	})

	t.Run("placeholder webhook rejected", func(t *testing.T) {
		err := notifier.Send(context.Background(), Target{
			Name:       "Seed Feishu",
			Channel:    ChannelFeishu,
			WebhookURL: "https://open.feishu.cn/open-apis/bot/v2/hook/••••••92ab",
		}, Message{EventType: EventTest})
		if !errors.Is(err, ErrPlaceholderWebhook) {
			t.Fatalf("expected ErrPlaceholderWebhook, got %v", err)
		}
	})

	t.Run("non-http scheme rejected without leaking secret", func(t *testing.T) {
		const secret = "MY_FTP_SECRET_123"
		err := notifier.Send(context.Background(), Target{
			Channel:    ChannelSlack,
			WebhookURL: "ftp://hooks.example.com/services/" + secret,
		}, Message{EventType: EventTest})
		if err == nil {
			t.Fatal("expected error for non-http scheme")
		}
		if strings.Contains(err.Error(), secret) {
			t.Fatalf("validation error leaked secret: %s", err.Error())
		}
	})

	t.Run("empty webhook URL rejected", func(t *testing.T) {
		err := notifier.Send(context.Background(), Target{
			Channel:    ChannelWeCom,
			WebhookURL: "   ",
		}, Message{EventType: EventTest})
		if err == nil {
			t.Fatal("expected error for empty webhook URL")
		}
	})
}

func TestSanitizeWebhookURL(t *testing.T) {
	tests := []struct {
		name       string
		raw        string
		want       string
		mustNotSee []string
	}{
		{
			name:       "feishu hook secret path",
			raw:        "https://open.feishu.cn/open-apis/bot/v2/hook/2f1a8c90-secret-uuid",
			want:       "https://open.feishu.cn/open-apis/bot/v2/hook/***",
			mustNotSee: []string{"2f1a8c90", "secret-uuid"},
		},
		{
			name:       "dingtalk access_token and sign query",
			raw:        "https://oapi.dingtalk.com/robot/send?sign=signSecret99&access_token=tokSecret11",
			want:       "https://oapi.dingtalk.com/robot/send?access_token=***&sign=***",
			mustNotSee: []string{"signSecret99", "tokSecret11"},
		},
		{
			name:       "wecom key query",
			raw:        "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=wecom-secret-uuid",
			want:       "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=***",
			mustNotSee: []string{"wecom-secret-uuid"},
		},
		{
			name:       "slack services path tokens",
			raw:        "https://hooks.slack.com/services/T11111111/B22222222/SecretSlackTokenXYZ",
			want:       "https://hooks.slack.com/services/***",
			mustNotSee: []string{"T11111111", "B22222222", "SecretSlackTokenXYZ"},
		},
		{
			name:       "arbitrary url strips userinfo path query and fragment",
			raw:        "https://user:superpass@hooks.internal.local/custom/secret-part?token=abc123#fragSecret",
			want:       "https://hooks.internal.local/***?token=***",
			mustNotSee: []string{"user", "superpass", "secret-part", "abc123", "fragSecret"},
		},
		{
			name:       "invalid url does not echo raw secret",
			raw:        "not-a-valid-url-with-secret-token-999",
			want:       "<invalid-webhook-url>",
			mustNotSee: []string{"secret-token-999"},
		},
		{
			name: "empty url",
			raw:  "   ",
			want: "",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := SanitizeWebhookURL(tc.raw)
			if got != tc.want {
				t.Fatalf("SanitizeWebhookURL(%q) = %q, want %q", tc.raw, got, tc.want)
			}
			for _, secret := range tc.mustNotSee {
				if strings.Contains(got, secret) {
					t.Errorf("sanitized URL %q leaked %q", got, secret)
				}
			}
		})
	}
}

func TestIsPlaceholderWebhook(t *testing.T) {
	tests := []struct {
		name string
		url  string
		want bool
	}{
		{
			name: "seeded feishu placeholder",
			url:  "https://open.feishu.cn/open-apis/bot/v2/hook/••••••92ab",
			want: true,
		},
		{
			name: "fully masked secret",
			url:  "••••••••",
			want: true,
		},
		{
			name: "four bullets exact marker",
			url:  "https://oapi.dingtalk.com/robot/send?access_token=••••",
			want: true,
		},
		{
			name: "url-encoded bullets",
			url:  "https://open.feishu.cn/open-apis/bot/v2/hook/%E2%80%A2%E2%80%A2%E2%80%A2%E2%80%A2",
			want: true,
		},
		{
			name: "live webhook url",
			url:  "https://open.feishu.cn/open-apis/bot/v2/hook/2f1a8c90-live-uuid",
			want: false,
		},
		{
			name: "empty url",
			url:  "",
			want: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := IsPlaceholderWebhook(tc.url); got != tc.want {
				t.Fatalf("IsPlaceholderWebhook(%q) = %v, want %v", tc.url, got, tc.want)
			}
		})
	}
}

func TestPrivateNetworksAndRedirects(t *testing.T) {
	t.Setenv("KUBEDOCK_ALLOW_PRIVATE_WEBHOOKS", "false")
	n := NewWebhookNotifier(nil)
	for _, host := range []string{"127.0.0.1", "localhost", "169.254.169.254", "10.10.10.10", "172.16.0.1", "192.168.1.1", "[::1]", "[::ffff:127.0.0.1]", "[fd00::1]", "[fe80::1]"} {
		err := n.Send(t.Context(), Target{Channel: ChannelSlack, WebhookURL: "http://" + host + "/services/secret"}, Message{})
		if err == nil || !strings.Contains(err.Error(), "non-public") || strings.Contains(err.Error(), "secret") {
			t.Fatal(host, err)
		}
	}
	t.Setenv("KUBEDOCK_ALLOW_PRIVATE_WEBHOOKS", "true")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/start" {
			t.Error("followed redirect")
			return
		}
		http.Redirect(w, r, "/stop", 307)
	}))
	defer srv.Close()
	if err := NewWebhookNotifier(nil).Send(t.Context(), Target{Channel: ChannelSlack, WebhookURL: srv.URL + "/start"}, Message{}); err == nil {
		t.Fatal("redirect accepted")
	}
}
