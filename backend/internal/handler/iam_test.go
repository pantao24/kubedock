package handler

import (
	"encoding/json"
	"testing"

	"github.com/kubedock/kubedock/internal/engine/cd"
	"github.com/kubedock/kubedock/internal/engine/ci"
	"github.com/kubedock/kubedock/internal/realtime"
	"github.com/kubedock/kubedock/internal/service"
)

func TestIAMRoutes(t *testing.T) {
	t.Setenv("KUBEDOCK_DEMO_AUTH", "true")
	hub := realtime.NewHub()
	srv := NewServer(service.NewKubeDockService(ci.NewMockRunner(), cd.NewMockDeployer(), hub), hub)
	for _, tt := range []struct {
		method, path, actor, body string
		status                    int
	}{
		{"GET", "iam/permission-catalog", "", "", 401},
		{"GET", "iam/permission-catalog", "xiaoming", "", 200},
		{"GET", "iam/users", "xiaoming", "", 403},
		{"GET", "iam/users", "zhangwei", "", 503},
		{"POST", "iam/users", "zhangwei", "{", 400},
		{"POST", "iam/identity-sources/0/test", "zhangwei", "", 400},
		{"GET", "iam/identity-sources/1/logs", "xiaoming", "", 403},
		{"DELETE", "iam/bindings/1", "xiaoming", "", 403},
		{"GET", "iam/users/zhangwei/effective-permissions", "xiaoming", "", 403},
	} {
		res := authRequest(srv, tt.method, tt.path, tt.body, tt.actor, nil)
		if res.Code != tt.status {
			t.Fatalf("%s %s: got %d want %d (%s)", tt.method, tt.path, res.Code, tt.status, res.Body)
		}
		if tt.path == "iam/permission-catalog" && res.Code == 200 {
			var payload struct {
				Domains []service.IAMCatalogDomain `json:"domains"`
			}
			if err := json.Unmarshal(res.Body.Bytes(), &payload); err != nil || len(payload.Domains) == 0 {
				t.Fatalf("invalid catalog: %s", res.Body)
			}
		}
	}
}
