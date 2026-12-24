package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/kubedock/kubedock/internal/service"
)

const sessionName = "kubedock_session"

type principalKey struct{}

func principal(r *http.Request) service.TeamMember {
	return r.Context().Value(principalKey{}).(service.TeamMember)
}

func cookieValue(r *http.Request) string {
	if c, err := r.Cookie(sessionName); err == nil {
		return c.Value
	}
	return ""
}

func (s *Server) sessionCookie(w http.ResponseWriter, r *http.Request, value string, age int) {
	secure := r.TLS != nil || (!s.svc.DemoAuthEnabled() && os.Getenv("KUBEDOCK_COOKIE_SECURE") != "false")
	http.SetCookie(w, &http.Cookie{Name: sessionName, Value: value, Path: "/", MaxAge: age, HttpOnly: true, Secure: secure, SameSite: http.SameSiteLaxMode})
}

func (s *Server) authResponse(w http.ResponseWriter, m service.TeamMember, ok bool) {
	data := map[string]any{"demo_auth_enabled": s.svc.DemoAuthEnabled()}
	if !ok {
		data["error"] = "登录已失效，或账号、密码及在职状态不符合要求"
		writeJSON(w, 401, data)
		return
	}
	data["user"] = m
	writeJSON(w, 200, data)
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var q struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&q) != nil {
		writeError(w, 400, "invalid login")
		return
	}
	m, token, err := s.svc.LoginContext(r.Context(), q.Username, q.Password)
	ok := err == nil
	if ok {
		s.svc.Logout(cookieValue(r))
		s.sessionCookie(w, r, token, int(service.SessionTTL.Seconds()))
	}
	s.authResponse(w, m, ok)
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	s.svc.Logout(cookieValue(r))
	s.sessionCookie(w, r, "", -1)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	m, ok := s.requestPrincipal(w, r)
	if ok {
		s.authResponse(w, m, true)
	}
}

func allowedOrigins(demo bool) map[string]bool {
	raw, ok := os.LookupEnv("KUBEDOCK_ALLOWED_ORIGINS")
	if !ok && demo {
		raw = "http://localhost:3000,http://127.0.0.1:3000"
	}
	out := map[string]bool{}
	for _, o := range strings.Split(raw, ",") {
		o = strings.TrimSpace(o)
		if strings.HasPrefix(o, "https://") || strings.HasPrefix(o, "http://") {
			out[o] = true
		}
	}
	return out
}

// Register protected routes through this wrapper so authorization always uses
// the matched pattern and decoded path values, including escaped URL segments.
func (s *Server) route(pattern string, next http.HandlerFunc) {
	s.mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		m, ok := s.requestPrincipal(w, r)
		if !ok {
			return
		}
		if !s.authorized(m, pattern, r) {
			s.svc.AuditRouteAccess(m, pattern, false)
			writeError(w, 403, "权限不足，无法访问此资源")
			return
		}
		switch pattern {
		case "GET /api/v1/roles", "GET /api/v1/clusters/{id}/grants", "POST /api/v1/clusters", "DELETE /api/v1/clusters/{id}", "POST /api/v1/clusters/{id}/test":
			s.svc.AuditRouteAccess(m, pattern, true)
		}
		next(w, r.WithContext(context.WithValue(r.Context(), principalKey{}, m)))
	})
}

func (s *Server) streamAuthorized(r *http.Request) bool {
	m, bearer, ok := s.svc.ResolveSession(r.Context(), cookieValue(r), r.Header.Get("X-KubeDock-User"), bearerHeader(r))
	if !ok || m.Username != principal(r).Username || (bearer.ScopeType != "" && !s.machineScopeAllows(r, bearer)) || !s.authorized(m, r.Pattern, r) {
		return false
	}
	if strings.HasSuffix(r.Pattern, "/logs/stream") {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		return err == nil && s.svc.AuthorizeClusterAction(id, r.PathValue("namespace"), "logs", m.Username) == nil
	}
	return true
}

func (s *Server) authorized(m service.TeamMember, pattern string, r *http.Request) bool {
	_, path, _ := strings.Cut(pattern, "/api/v1/")
	resource, _, _ := strings.Cut(path, "/")
	read := r.Method == http.MethodGet || r.Method == http.MethodHead
	has := func(c string) bool { return s.svc.HasPermission(m.Username, c) }
	switch resource {
	case "approval-policies":
		return has("approval_policy:manage")
	case "change-requests":
		return true
	case "governance":
		return read || path == "governance/freeze" && has("freeze:manage")
	case "environments":
		return read || has("env_catalog:manage")
	case "teams", "projects":
		return read || has("org_team:manage")
	case "clusters":
		switch {
		case strings.HasPrefix(path, "clusters/{id}/grants"):
			return has("grant:manage")
		case path == "clusters":
			return read || has("cluster:add")
		case path == "clusters/{id}":
			return has("cluster:delete")
		case path == "clusters/{id}/test":
			return has("cluster:test")
		default:
			return strings.HasPrefix(path, "clusters/{id}/")
		}
	case "roles", "rbac":
		return read || has("role:define")
	case "registries", "git-credentials", "notifications":
		return has(map[string]string{"registries": "registry:manage", "git-credentials": "git_webhook:manage", "notifications": "notify:manage"}[resource]) || s.svc.DemoAuthEnabled() && read && !strings.Contains(path, "/")
	case "audit-logs":
		return m.ProjectScope == "*" && s.svc.HasPermission(m.Username, service.PermAuditRead)
	case "apps":
		code := r.PathValue("code")
		if code == "" {
			return read && s.svc.HasPermission(m.Username, service.PermAppRead) || !read && s.svc.HasPermission(m.Username, service.PermAppCreate)
		}
		appHas := func(permission string) bool { return s.svc.HasAppPermission(m.Username, code, permission) }
		if strings.HasSuffix(path, "/ownership") {
			return has("app:edit_meta")
		} // Service checks ownership or orphan claim.
		if !read && (strings.HasSuffix(path, "/strategy") || strings.HasSuffix(path, "/pipeline") || strings.HasSuffix(path, "/dockerfile")) && !appHas("pipeline:edit") {
			return false
		}
		if !s.svc.CanAccessApp(m, code, false) {
			return false
		}
		if strings.HasSuffix(path, "/runs") {
			return appHas("pipeline:run")
		}
		if strings.HasSuffix(path, "/logs") {
			tier := "nonprod"
			if r.PathValue("envCode") == "prod" {
				tier = "prod"
			}
			app, err := s.svc.GetApp(code)
			return err == nil && s.svc.EvaluateAppAction("resource:logs", tier, m.Username, *app).Decision == service.Allow
		}
		if strings.HasSuffix(path, "/rotate-secret") {
			return appHas("git_webhook:manage") || appHas("pipeline:edit")
		}
		if strings.HasSuffix(path, "/sync") || strings.HasSuffix(path, "/adopt") || strings.HasSuffix(path, "/deploy-live") || strings.HasSuffix(path, "/config") {
			return true
		}
		return read || strings.HasSuffix(path, "/preview-yaml") || s.svc.CanAccessApp(m, code, true)
	case "runs":
		if r.PathValue("id") == "" {
			return read
		}
		id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
		run, err := s.svc.GetRun(id)
		if !read && strings.HasSuffix(path, "/approve") {
			return err == nil && has("release:approve")
		}
		return err == nil && s.svc.CanAccessApp(m, run.AppCode, false) && (read || s.svc.HasAppPermission(m.Username, run.AppCode, service.PermPipelineRun))
	case "releases":
		if !read {
			return strings.HasSuffix(path, "/rollback") || strings.HasSuffix(path, "/canary/promote") || strings.HasSuffix(path, "/canary/abort")
		} // Service checks owner, environment and audits denied attempts.
		if r.PathValue("id") == "" {
			return true
		}
		id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
		rel, err := s.svc.GetRelease(id)
		return err == nil && s.svc.CanAccessApp(m, rel.AppCode, false)
	case "swimlanes":
		return read || has("swimlane:manage")
	case "templates", "pipelines":
		return true // Stateless render / validation.
	case "approvals":
		return read || has("release:approve")
	case "members":
		if path == "members/{id}/role" {
			return has("role:assign")
		}
		if path == "members/handover" {
			return has("org_team:manage") || has("app:edit_meta")
		}
		return read || has("member:manage")
	default:
		return read
	}
}

func visible[T any](s *Server, r *http.Request, items []T, code func(T) string) []T {
	m := principal(r)
	out := make([]T, 0, len(items))
	for _, item := range items {
		if s.svc.CanAccessApp(m, code(item), false) {
			out = append(out, item)
		}
	}
	return out
}
