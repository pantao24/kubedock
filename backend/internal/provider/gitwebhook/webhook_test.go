package gitwebhook

import (
	"net/http"
	"strings"
	"testing"
)

func TestParseVerifyProviders(t *testing.T) {
	for _, tc := range []struct{ provider, event, ref string }{
		{"github", "push", "refs/heads/main"}, {"gitlab", "Push Hook", "refs/heads/feat/abc"}, {"gitea", "push", "refs/heads/main"},
	} {
		body := []byte(`{"ref":"` + tc.ref + `","after":"abc123","head_commit":{"id":"abc123","message":"change"},"repository":{"html_url":"https://example/repo"},"pusher":{"name":"dev"}}`)
		h := http.Header{}
		eventHeader := map[string]string{"github": "X-GitHub-Event", "gitlab": "X-Gitlab-Event", "gitea": "X-Gitea-Event"}[tc.provider]
		h.Set(eventHeader, tc.event)
		n, v := SignPayload(tc.provider, "secret", body)
		h.Set(n, v)
		e, err := ParseAndVerify(tc.provider, h, body, "secret")
		if err != nil {
			t.Fatalf("%s: %v", tc.provider, err)
		}
		if e.Branch != strings.TrimPrefix(tc.ref, "refs/heads/") || e.Commit != "abc123" || e.Pusher != "dev" {
			t.Fatalf("unexpected event: %+v", e)
		}
		h.Set(n, "wrong")
		if _, err = ParseAndVerify(tc.provider, h, body, "secret"); err == nil {
			t.Fatal("accepted bad signature")
		}
		if _, err = ParseAndVerify(tc.provider, http.Header{}, body, ""); err == nil {
			t.Fatal("accepted missing secret")
		}
	}
}
func TestPingAndDeleted(t *testing.T) {
	body := []byte(`{"zen":"ok"}`)
	h := http.Header{}
	h.Set("X-GitHub-Event", "ping")
	n, v := SignPayload("github", "s", body)
	h.Set(n, v)
	e, err := ParseAndVerify("github", h, body, "s")
	if err != nil || !e.IsPing {
		t.Fatalf("ping: %+v %v", e, err)
	}
	body = []byte(`{"ref":"refs/heads/main","deleted":true}`)
	h.Set("X-GitHub-Event", "push")
	n, v = SignPayload("github", "s", body)
	h.Set(n, v)
	e, err = ParseAndVerify("github", h, body, "s")
	if err != nil || !e.IsDeleted {
		t.Fatalf("deleted: %+v %v", e, err)
	}
}
