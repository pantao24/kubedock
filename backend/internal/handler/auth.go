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
	m, token, ok := s.svc.Login(q.Username, q.Password)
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
	m, ok := s.svc.Authenticate(cookieValue(r), r.Header.Get("X-KubeDock-User"))
	s.authResponse(w, m, ok)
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
		m, ok := s.svc.Authenticate(cookieValue(r), r.Header.Get("X-KubeDock-User"))
		if !ok {
			writeError(w, 401, "请先登录有效的在职账号")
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
	m, ok := s.svc.Authenticate(cookieValue(r), r.Header.Get("X-KubeDock-User"))
	if !ok || m.ID != principal(r).ID || !s.authorized(m, r.Pattern, r) {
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
	if m.Role == service.RolePlatformAdmin && resource != "clusters" && resource != "roles" && resource != "rbac" {
		return true
	}
	switch resource {
	case "clusters":
		switch {
		case strings.HasPrefix(path, "clusters/{id}/grants"):
			return s.svc.HasPermission(m.Username, service.PermClusterAdmin) || s.svc.HasPermission(m.Username, service.PermOrgManage)
		case path == "clusters" && !read, path == "clusters/{id}", path == "clusters/{id}/test":
			return s.svc.HasPermission(m.Username, service.PermClusterAdmin)
		default:
			// Console handlers pass the authenticated username to the namespace policy.
			return path == "clusters" && read || strings.HasPrefix(path, "clusters/{id}/")
		}
	case "roles", "rbac":
		return read || s.svc.HasPermission(m.Username, service.PermOrgManage)
	case "registries", "git-credentials", "notifications":
		return s.svc.DemoAuthEnabled() && read && !strings.Contains(path, "/")
	case "audit-logs":
		return m.ProjectScope == "*" && s.svc.HasPermission(m.Username, service.PermAuditRead)
	case "apps":
		code := r.PathValue("code")
		if code == "" {
			return read && s.svc.HasPermission(m.Username, service.PermAppRead) || !read && s.svc.HasPermission(m.Username, service.PermAppCreate)
		}
		if strings.HasSuffix(path, "/ownership") {
			return m.Role == service.RoleAppOwner
		} // Service checks ownership or orphan claim.
		if !read && (strings.HasSuffix(path, "/strategy") || strings.HasSuffix(path, "/pipeline") || strings.HasSuffix(path, "/dockerfile")) && m.Role != service.RoleAppOwner {
			return false
		}
		return s.svc.CanAccessApp(m, code, !read && !strings.HasSuffix(path, "/preview-yaml"))
	case "runs":
		if r.PathValue("id") == "" {
			return read
		}
		id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
		run, err := s.svc.GetRun(id)
		return err == nil && s.svc.CanAccessApp(m, run.AppCode, !read && !strings.HasSuffix(path, "/approve"))
	case "releases":
		if !read {
			return strings.HasSuffix(path, "/rollback")
		} // Service checks owner, environment and audits denied attempts.
		if r.PathValue("id") == "" {
			return true
		}
		id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
		rel, err := s.svc.GetRelease(id)
		return err == nil && s.svc.CanAccessApp(m, rel.AppCode, false)
	case "swimlanes":
		return read || m.Role == service.RoleAppOwner || m.Role == service.RoleDeveloper
	case "templates", "pipelines":
		return true // Stateless render / validation.
	case "approvals":
		return read || m.Role == service.RoleAppOwner
	case "members":
		if !read && (path == "members" || path == "members/{id}/role") {
			return s.svc.HasPermission(m.Username, service.PermOrgManage)
		}
		return read || path == "members/handover" && m.Role == service.RoleAppOwner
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
