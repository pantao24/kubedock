package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"sort"
	"strings"
	"time"
)

// ChannelType identifies a supported webhook notification provider.
type ChannelType = string

const (
	ChannelFeishu   ChannelType = "feishu"
	ChannelDingTalk ChannelType = "dingtalk"
	ChannelWeCom    ChannelType = "wecom"
	ChannelSlack    ChannelType = "slack"
)

const (
	EventApprovalRequired = "approval_required"
	EventDeploySucceeded  = "deploy_succeeded"
	EventDeployFailed     = "deploy_failed"
	EventTest             = "test"
)

const (
	defaultHTTPTimeout    = 10 * time.Second
	maxResponseBodyBytes  = 64 * 1024
	maxErrorSnippetLength = 256
	placeholderMarker     = "••••"
	redactedToken         = "***"
)

// ErrPlaceholderWebhook indicates that a notification target still uses a masked/placeholder URL.
var ErrPlaceholderWebhook = errors.New("webhook URL is a masked placeholder")

// Target describes a configured notification webhook destination.
type Target struct {
	Name       string `json:"name"`
	Channel    string `json:"channel"`
	WebhookURL string `json:"webhook_url"`
}

// Message contains the structured event data to format and deliver to a notification channel.
type Message struct {
	EventType   string    `json:"event_type"` // approval_required | deploy_succeeded | deploy_failed | test
	Title       string    `json:"title"`
	AppCode     string    `json:"app_code"`
	Environment string    `json:"environment"`
	Status      string    `json:"status"`
	Actor       string    `json:"actor"`
	Summary     string    `json:"summary"`
	DetailURL   string    `json:"detail_url"`
	Timestamp   time.Time `json:"timestamp"`
}

// Notifier delivers structured notifications to external webhook providers.
type Notifier interface {
	Send(ctx context.Context, target Target, msg Message) error
}

// WebhookNotifier implements Notifier over HTTP webhooks for Feishu, DingTalk, WeCom, and Slack.
type WebhookNotifier struct {
	httpClient *http.Client
}

var _ Notifier = (*WebhookNotifier)(nil)

// NewWebhookNotifier creates a WebhookNotifier using httpClient, or a default 10s-timeout client when nil.
func NewWebhookNotifier(httpClient *http.Client) *WebhookNotifier {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: defaultHTTPTimeout}
	}
	client := *httpClient
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	if !strings.EqualFold(os.Getenv("KUBEDOCK_ALLOW_PRIVATE_WEBHOOKS"), "true") {
		tr, ok := client.Transport.(*http.Transport)
		if !ok {
			tr = http.DefaultTransport.(*http.Transport)
		}
		tr = tr.Clone()
		tr.Proxy = nil
		tr.DialTLS = nil
		tr.DialTLSContext = nil
		tr.DialContext = dialPublic
		client.Transport = tr
	}
	return &WebhookNotifier{httpClient: &client}
}

// IsPlaceholderWebhook reports whether rawURL is a masked/placeholder webhook URL
// (containing "••••") so callers can decide whether to simulate delivery rather than send live.
func IsPlaceholderWebhook(rawURL string) bool {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return false
	}
	if strings.Contains(trimmed, placeholderMarker) {
		return true
	}
	if unescaped, err := url.PathUnescape(trimmed); err == nil && strings.Contains(unescaped, placeholderMarker) {
		return true
	}
	if unescaped, err := url.QueryUnescape(trimmed); err == nil && strings.Contains(unescaped, placeholderMarker) {
		return true
	}
	return false
}

// SanitizeWebhookURL removes credentials, query parameter values, fragments, and secret path tokens
// from a webhook URL so it can be safely included in logs and error messages.
func SanitizeWebhookURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "<invalid-webhook-url>"
	}

	var b strings.Builder
	b.WriteString(strings.ToLower(u.Scheme))
	b.WriteString("://")
	b.WriteString(u.Host)
	b.WriteString(sanitizeWebhookPath(u.Path))

	if u.RawQuery != "" {
		query, qErr := url.ParseQuery(u.RawQuery)
		if qErr != nil || len(query) == 0 {
			b.WriteString("?")
			b.WriteString(redactedToken)
		} else {
			keys := make([]string, 0, len(query))
			for k := range query {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			b.WriteString("?")
			for i, k := range keys {
				if i > 0 {
					b.WriteString("&")
				}
				b.WriteString(url.QueryEscape(k))
				b.WriteString("=")
				b.WriteString(redactedToken)
			}
		}
	}

	return b.String()
}

func sanitizeWebhookPath(p string) string {
	if p == "" || p == "/" {
		return p
	}
	switch {
	case strings.HasPrefix(p, "/open-apis/bot/v2/hook/"):
		return "/open-apis/bot/v2/hook/" + redactedToken
	case strings.HasPrefix(p, "/services/"):
		return "/services/" + redactedToken
	case p == "/robot/send" || p == "/cgi-bin/webhook/send":
		return p
	default:
		return "/" + redactedToken
	}
}

// Send formats msg for target.Channel and POSTs it to target.WebhookURL.
func (w *WebhookNotifier) Send(ctx context.Context, target Target, msg Message) error {
	channel := strings.ToLower(strings.TrimSpace(target.Channel))
	if !isSupportedChannel(channel) {
		return fmt.Errorf("unsupported notification channel %q", target.Channel)
	}

	rawURL := strings.TrimSpace(target.WebhookURL)
	if rawURL == "" {
		return errors.New("webhook URL is required")
	}
	if IsPlaceholderWebhook(rawURL) {
		if name := strings.TrimSpace(target.Name); name != "" {
			return fmt.Errorf("%w for target %q: configure a real webhook URL", ErrPlaceholderWebhook, name)
		}
		return fmt.Errorf("%w: configure a real webhook URL", ErrPlaceholderWebhook)
	}

	parsedURL, err := url.Parse(rawURL)
	if err != nil || parsedURL.Hostname() == "" || parsedURL.User != nil || (strings.ToLower(parsedURL.Scheme) != "http" && strings.ToLower(parsedURL.Scheme) != "https") {
		return errors.New("invalid webhook URL: must use http:// or https:// with a valid host")
	}

	safeURL := SanitizeWebhookURL(rawURL)

	payload, err := buildPayload(channel, msg)
	if err != nil {
		return fmt.Errorf("build %s payload: %w", channel, err)
	}

	if ctx == nil {
		ctx = context.Background()
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, rawURL, bytes.NewReader(payload))
	if err != nil {
		return fmt.Errorf("create %s webhook request for %s: %w", channel, safeURL, sanitizeError(err, rawURL, safeURL))
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "KubeDock-Notifier/1.0")

	client := w.httpClient
	if client == nil {
		client = NewWebhookNotifier(nil).httpClient
	}

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("send %s webhook to %s: %w", channel, safeURL, sanitizeError(err, rawURL, safeURL))
	}
	defer resp.Body.Close()

	body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxResponseBodyBytes))
	if readErr != nil {
		return fmt.Errorf("read %s webhook response from %s: %w", channel, safeURL, readErr)
	}

	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		snippet := formatErrorSnippet(body, rawURL, safeURL)
		if snippet != "" {
			return fmt.Errorf("%s webhook %s returned HTTP %d: %s", channel, safeURL, resp.StatusCode, snippet)
		}
		return fmt.Errorf("%s webhook %s returned HTTP %d", channel, safeURL, resp.StatusCode)
	}

	if err := checkProviderResponse(channel, body, rawURL, safeURL); err != nil {
		return err
	}

	return nil
}

func isSupportedChannel(channel string) bool {
	switch channel {
	case ChannelFeishu, ChannelDingTalk, ChannelWeCom, ChannelSlack:
		return true
	default:
		return false
	}
}

func sanitizeError(err error, rawURL, safeURL string) error {
	if err == nil {
		return nil
	}
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		inner := sanitizeError(urlErr.Err, rawURL, safeURL)
		return &url.Error{
			Op:  urlErr.Op,
			URL: safeURL,
			Err: inner,
		}
	}
	msg := err.Error()
	if rawURL != "" && strings.Contains(msg, rawURL) {
		return errors.New(strings.ReplaceAll(msg, rawURL, safeURL))
	}
	return err
}

func formatErrorSnippet(body []byte, rawURL, safeURL string) string {
	s := strings.TrimSpace(string(body))
	if s == "" {
		return ""
	}
	if rawURL != "" {
		s = strings.ReplaceAll(s, rawURL, safeURL)
	}
	if len(s) > maxErrorSnippetLength {
		s = s[:maxErrorSnippetLength] + "..."
	}
	return s
}

func checkProviderResponse(channel string, body []byte, rawURL, safeURL string) error {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		return nil
	}

	switch channel {
	case ChannelFeishu:
		if trimmed[0] != '{' {
			return nil
		}
		var resp struct {
			Code          int    `json:"code"`
			Msg           string `json:"msg"`
			StatusCode    int    `json:"StatusCode"`
			StatusMessage string `json:"StatusMessage"`
		}
		if err := json.Unmarshal(trimmed, &resp); err != nil {
			return nil
		}
		if resp.Code != 0 {
			return fmt.Errorf("feishu webhook %s error (code %d): %s", safeURL, resp.Code, scrubString(resp.Msg, rawURL, safeURL))
		}
		if resp.StatusCode != 0 {
			return fmt.Errorf("feishu webhook %s error (status code %d): %s", safeURL, resp.StatusCode, scrubString(resp.StatusMessage, rawURL, safeURL))
		}
		return nil

	case ChannelDingTalk, ChannelWeCom:
		if trimmed[0] != '{' {
			return nil
		}
		var resp struct {
			ErrCode int    `json:"errcode"`
			ErrMsg  string `json:"errmsg"`
		}
		if err := json.Unmarshal(trimmed, &resp); err != nil {
			return nil
		}
		if resp.ErrCode != 0 {
			return fmt.Errorf("%s webhook %s error (errcode %d): %s", channel, safeURL, resp.ErrCode, scrubString(resp.ErrMsg, rawURL, safeURL))
		}
		return nil

	case ChannelSlack:
		if trimmed[0] != '{' {
			return nil
		}
		var resp struct {
			OK    *bool  `json:"ok"`
			Error string `json:"error"`
		}
		if err := json.Unmarshal(trimmed, &resp); err != nil {
			return nil
		}
		if resp.OK != nil && !*resp.OK {
			return fmt.Errorf("slack webhook %s error: %s", safeURL, scrubString(resp.Error, rawURL, safeURL))
		}
		return nil
	}

	return nil
}

func scrubString(s, rawURL, safeURL string) string {
	s = strings.TrimSpace(s)
	if rawURL != "" && strings.Contains(s, rawURL) {
		s = strings.ReplaceAll(s, rawURL, safeURL)
	}
	return s
}

func buildPayload(channel string, msg Message) ([]byte, error) {
	normalized := normalizeMessage(msg)
	switch channel {
	case ChannelFeishu:
		return json.Marshal(buildFeishuPayload(normalized))
	case ChannelDingTalk:
		return json.Marshal(buildDingTalkPayload(normalized))
	case ChannelWeCom:
		return json.Marshal(buildWeComPayload(normalized))
	case ChannelSlack:
		return json.Marshal(buildSlackPayload(normalized))
	default:
		return nil, fmt.Errorf("unsupported channel %q", channel)
	}
}

func normalizeMessage(msg Message) Message {
	msg.EventType = strings.ToLower(strings.TrimSpace(msg.EventType))
	msg.Title = strings.TrimSpace(msg.Title)
	msg.AppCode = strings.TrimSpace(msg.AppCode)
	msg.Environment = strings.TrimSpace(msg.Environment)
	msg.Status = strings.TrimSpace(msg.Status)
	msg.Actor = strings.TrimSpace(msg.Actor)
	msg.Summary = strings.TrimSpace(msg.Summary)
	msg.DetailURL = strings.TrimSpace(msg.DetailURL)

	if msg.Title == "" {
		switch msg.EventType {
		case EventApprovalRequired:
			msg.Title = "Approval Required"
		case EventDeploySucceeded:
			msg.Title = "Deployment Succeeded"
		case EventDeployFailed:
			msg.Title = "Deployment Failed"
		case EventTest:
			msg.Title = "KubeDock Test Notification"
		default:
			msg.Title = "KubeDock Notification"
		}
	}
	if msg.Timestamp.IsZero() {
		msg.Timestamp = time.Now().UTC()
	} else {
		msg.Timestamp = msg.Timestamp.UTC()
	}
	return msg
}

func feishuHeaderTemplate(eventType string) string {
	switch eventType {
	case EventApprovalRequired:
		return "orange"
	case EventDeploySucceeded:
		return "green"
	case EventDeployFailed:
		return "red"
	case EventTest:
		return "blue"
	default:
		return "blue"
	}
}

type feishuPayload struct {
	MsgType string     `json:"msg_type"`
	Card    feishuCard `json:"card"`
}

type feishuCard struct {
	Config   feishuCardConfig `json:"config"`
	Header   feishuCardHeader `json:"header"`
	Elements []any            `json:"elements"`
}

type feishuCardConfig struct {
	WideScreenMode bool `json:"wide_screen_mode"`
}

type feishuCardHeader struct {
	Template string         `json:"template"`
	Title    feishuCardText `json:"title"`
}

type feishuCardText struct {
	Tag     string `json:"tag"`
	Content string `json:"content"`
}

type feishuMarkdownElement struct {
	Tag     string `json:"tag"`
	Content string `json:"content"`
}

type feishuActionElement struct {
	Tag     string               `json:"tag"`
	Actions []feishuButtonAction `json:"actions"`
}

type feishuButtonAction struct {
	Tag  string         `json:"tag"`
	Text feishuCardText `json:"text"`
	Type string         `json:"type"`
	URL  string         `json:"url"`
}

func buildFeishuPayload(msg Message) feishuPayload {
	var lines []string
	if msg.AppCode != "" {
		lines = append(lines, fmt.Sprintf("**App:** `%s`", msg.AppCode))
	}
	if msg.Environment != "" {
		lines = append(lines, fmt.Sprintf("**Environment:** `%s`", msg.Environment))
	}
	if msg.Status != "" {
		lines = append(lines, fmt.Sprintf("**Status:** %s", msg.Status))
	}
	if msg.Actor != "" {
		lines = append(lines, fmt.Sprintf("**Actor:** %s", msg.Actor))
	}
	if msg.Summary != "" {
		lines = append(lines, fmt.Sprintf("**Summary:** %s", msg.Summary))
	}
	lines = append(lines, fmt.Sprintf("**Time:** %s", msg.Timestamp.Format(time.RFC3339)))

	elements := []any{
		feishuMarkdownElement{
			Tag:     "markdown",
			Content: strings.Join(lines, "\n"),
		},
	}

	if msg.DetailURL != "" {
		elements = append(elements, feishuActionElement{
			Tag: "action",
			Actions: []feishuButtonAction{
				{
					Tag: "button",
					Text: feishuCardText{
						Tag:     "plain_text",
						Content: "View Details",
					},
					Type: "primary",
					URL:  msg.DetailURL,
				},
			},
		})
	}

	return feishuPayload{
		MsgType: "interactive",
		Card: feishuCard{
			Config: feishuCardConfig{WideScreenMode: true},
			Header: feishuCardHeader{
				Template: feishuHeaderTemplate(msg.EventType),
				Title: feishuCardText{
					Tag:     "plain_text",
					Content: msg.Title,
				},
			},
			Elements: elements,
		},
	}
}

type dingTalkPayload struct {
	MsgType  string           `json:"msgtype"`
	Markdown dingTalkMarkdown `json:"markdown"`
}

type dingTalkMarkdown struct {
	Title string `json:"title"`
	Text  string `json:"text"`
}

func buildDingTalkPayload(msg Message) dingTalkPayload {
	var lines []string
	lines = append(lines, fmt.Sprintf("### %s", msg.Title))
	if msg.AppCode != "" {
		lines = append(lines, fmt.Sprintf("- **App:** `%s`", msg.AppCode))
	}
	if msg.Environment != "" {
		lines = append(lines, fmt.Sprintf("- **Environment:** `%s`", msg.Environment))
	}
	if msg.Status != "" {
		lines = append(lines, fmt.Sprintf("- **Status:** %s", msg.Status))
	}
	if msg.Actor != "" {
		lines = append(lines, fmt.Sprintf("- **Actor:** %s", msg.Actor))
	}
	if msg.Summary != "" {
		lines = append(lines, fmt.Sprintf("- **Summary:** %s", msg.Summary))
	}
	lines = append(lines, fmt.Sprintf("- **Time:** %s", msg.Timestamp.Format(time.RFC3339)))
	if msg.DetailURL != "" {
		lines = append(lines, fmt.Sprintf("\n[View Details](%s)", msg.DetailURL))
	}

	return dingTalkPayload{
		MsgType: "markdown",
		Markdown: dingTalkMarkdown{
			Title: msg.Title,
			Text:  strings.Join(lines, "\n"),
		},
	}
}

type weComPayload struct {
	MsgType  string        `json:"msgtype"`
	Markdown weComMarkdown `json:"markdown"`
}

type weComMarkdown struct {
	Content string `json:"content"`
}

func buildWeComPayload(msg Message) weComPayload {
	var lines []string
	lines = append(lines, fmt.Sprintf("### %s", msg.Title))
	if msg.AppCode != "" {
		lines = append(lines, fmt.Sprintf("> **App:** `%s`", msg.AppCode))
	}
	if msg.Environment != "" {
		lines = append(lines, fmt.Sprintf("> **Environment:** `%s`", msg.Environment))
	}
	if msg.Status != "" {
		lines = append(lines, fmt.Sprintf("> **Status:** %s", msg.Status))
	}
	if msg.Actor != "" {
		lines = append(lines, fmt.Sprintf("> **Actor:** %s", msg.Actor))
	}
	if msg.Summary != "" {
		lines = append(lines, fmt.Sprintf("> **Summary:** %s", msg.Summary))
	}
	lines = append(lines, fmt.Sprintf("> **Time:** %s", msg.Timestamp.Format(time.RFC3339)))
	if msg.DetailURL != "" {
		lines = append(lines, fmt.Sprintf("\n[View Details](%s)", msg.DetailURL))
	}

	return weComPayload{
		MsgType: "markdown",
		Markdown: weComMarkdown{
			Content: strings.Join(lines, "\n"),
		},
	}
}

type slackPayload struct {
	Text   string       `json:"text"`
	Blocks []slackBlock `json:"blocks"`
}

type slackBlock struct {
	Type string        `json:"type"`
	Text *slackTextObj `json:"text,omitempty"`
}

type slackTextObj struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

func buildSlackPayload(msg Message) slackPayload {
	fallback := msg.Title
	if msg.Summary != "" {
		fallback = fmt.Sprintf("%s: %s", msg.Title, msg.Summary)
	}

	var lines []string
	lines = append(lines, fmt.Sprintf("*%s*", msg.Title))
	if msg.AppCode != "" {
		lines = append(lines, fmt.Sprintf("*App:* `%s`", msg.AppCode))
	}
	if msg.Environment != "" {
		lines = append(lines, fmt.Sprintf("*Environment:* `%s`", msg.Environment))
	}
	if msg.Status != "" {
		lines = append(lines, fmt.Sprintf("*Status:* %s", msg.Status))
	}
	if msg.Actor != "" {
		lines = append(lines, fmt.Sprintf("*Actor:* %s", msg.Actor))
	}
	if msg.Summary != "" {
		lines = append(lines, fmt.Sprintf("*Summary:* %s", msg.Summary))
	}
	lines = append(lines, fmt.Sprintf("*Time:* %s", msg.Timestamp.Format(time.RFC3339)))
	if msg.DetailURL != "" {
		lines = append(lines, fmt.Sprintf("<%s|View Details>", msg.DetailURL))
	}

	return slackPayload{
		Text: fallback,
		Blocks: []slackBlock{
			{
				Type: "section",
				Text: &slackTextObj{
					Type: "mrkdwn",
					Text: strings.Join(lines, "\n"),
				},
			},
		},
	}
}

// Check the actual addresses used for dialing. Never resolve a validated name a
// second time, or delegate DNS resolution to an environment-controlled proxy.
func dialPublic(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil || len(ips) == 0 {
		return nil, errors.New("cannot resolve webhook host")
	}
	for _, ip := range ips {
		ip = ip.Unmap()
		if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.Zone() != "" || netip.MustParsePrefix("100.64.0.0/10").Contains(ip) || netip.MustParsePrefix("0.0.0.0/8").Contains(ip) || netip.MustParsePrefix("64:ff9b::/96").Contains(ip) {
			return nil, errors.New("private or non-public webhook address denied")
		}
	}
	var dialer net.Dialer
	for _, ip := range ips {
		conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		if err == nil {
			return conn, nil
		}
	}
	return nil, errors.New("cannot connect to webhook host")
}
