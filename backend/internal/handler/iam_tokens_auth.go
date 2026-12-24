package handler

import (
	"net/http"
	"slices"
	"strings"

	"github.com/kubedock/kubedock/internal/service"
)

func bearerHeader(r *http.Request) string {
	parts := strings.Fields(r.Header.Get("Authorization"))
	if len(parts) == 0 {
		return ""
	}
	if len(parts) == 2 && strings.EqualFold(parts[0], "Bearer") {
		return parts[1]
	}
	return "invalid"
}

func (s *Server) requestPrincipal(w http.ResponseWriter, r *http.Request) (service.TeamMember, bool) {
	m, bearer, ok := s.svc.ResolveSession(r.Context(), cookieValue(r), r.Header.Get("X-KubeDock-User"), bearerHeader(r))
	if !ok {
		if r.Pattern == "GET /api/v1/auth/me" {
			s.authResponse(w, m, false)
		} else {
			writeError(w, 401, "请先登录有效的在职账号")
		}
		return m, false
	}
	if bearer.Token.ID == 0 {
		return m, true
	}
	pattern := r.Pattern
	allowed := len(bearer.Token.Scopes) == 0 || slices.Contains(bearer.Token.Scopes, pattern)
	if bearer.ScopeType != "" {
		allowed = allowed && s.machineScopeAllows(r, bearer)
	}
	if err := s.svc.AuditBearer(r.Context(), m, bearer, pattern, allowed); err != nil {
		writeError(w, 503, "无法记录令牌审计")
		return m, false
	}
	if !allowed {
		writeError(w, 403, "令牌作用域不允许访问此资源")
	}
	return m, allowed
}

func (s *Server) machineScopeAllows(r *http.Request, bearer service.IAMBearer) bool {
	_, path, _ := strings.Cut(r.Pattern, " /api/v1/")
	if path == "auth/me" {
		return true
	}
	// Machine credentials cannot create or delegate credentials or modify IAM.
	switch {
	case strings.HasPrefix(path, "iam/"), strings.HasPrefix(path, "auth/"), strings.HasPrefix(path, "members"), strings.HasPrefix(path, "users"), strings.HasPrefix(path, "rbac"), strings.HasPrefix(path, "roles"):
		return false
	}
	switch bearer.ScopeType {
	case "global":
		return true
	case "project":
		if !strings.HasPrefix(path, "apps/{code}") || r.PathValue("code") == "" {
			return false
		}
		app, err := s.svc.GetApp(r.PathValue("code"))
		return err == nil && app.ProjectCode == bearer.ScopeRef
	case "cluster":
		return strings.HasPrefix(path, "clusters/{id}/") && r.PathValue("id") == bearer.ScopeRef
	case "namespace":
		cluster, ns, _ := strings.Cut(bearer.ScopeRef, "/")
		return strings.HasPrefix(path, "clusters/{id}/") && r.PathValue("id") == cluster && r.PathValue("namespace") == ns
	}
	return false
}

func (s *Server) registerIAMTokenRoutes() {
	route := func(pattern string, admin bool, next func(http.ResponseWriter, *http.Request, service.TeamMember)) {
		s.mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			actor, ok := s.requestPrincipal(w, r)
			if !ok {
				return
			}
			if bearerHeader(r) != "" || (admin && !s.svc.CanManageIAM(r.Context(), actor)) {
				s.svc.AuditRouteAccess(actor, pattern, false)
				writeError(w, 403, "权限不足")
				return
			}
			next(w, r, actor)
		})
	}
	const accounts = "/api/v1/iam/service-accounts"
	route("GET "+accounts, true, func(w http.ResponseWriter, r *http.Request, actor service.TeamMember) {
		out, err := s.svc.IAMServiceAccounts(r.Context(), actor)
		writeIAM(w, 200, map[string]any{"service_accounts": out}, err)
	})
	for _, method := range []string{"POST", "PUT", "DELETE"} {
		pattern := method + " " + accounts
		if method != "POST" {
			pattern += "/{id}"
		}
		route(pattern, true, func(w http.ResponseWriter, r *http.Request, actor service.TeamMember) {
			var id int64
			if method != "POST" {
				var ok bool
				if id, ok = rbacID(w, r, "id"); !ok {
					return
				}
			}
			if method == "DELETE" {
				_, err := s.svc.WriteIAMServiceAccount(r.Context(), actor, id, nil)
				writeIAM(w, 204, nil, err)
				return
			}
			var input service.IAMServiceAccount
			if !readRBACBody(w, r, &input) {
				return
			}
			out, err := s.svc.WriteIAMServiceAccount(r.Context(), actor, id, &input)
			status := 200
			if id == 0 {
				status = 201
			}
			writeIAM(w, status, out, err)
		})
	}
	for _, path := range []string{"/api/v1/iam/tokens", "/api/v1/auth/my-tokens"} {
		own := strings.HasSuffix(path, "my-tokens")
		route("GET "+path, !own, func(w http.ResponseWriter, r *http.Request, actor service.TeamMember) {
			out, err := s.svc.IAMTokens(r.Context(), actor, own)
			writeIAM(w, 200, map[string]any{"tokens": out}, err)
		})
		route("POST "+path, !own, func(w http.ResponseWriter, r *http.Request, actor service.TeamMember) {
			var input service.IAMToken
			if !readRBACBody(w, r, &input) {
				return
			}
			out, plain, err := s.svc.CreateIAMToken(r.Context(), actor, own, input)
			writeIAM(w, 201, struct {
				service.IAMToken
				Plain string `json:"plain_token"`
			}{out, plain}, err)
		})
		route("POST "+path+"/{id}/revoke", !own, func(w http.ResponseWriter, r *http.Request, actor service.TeamMember) {
			if id, ok := rbacID(w, r, "id"); ok {
				writeIAM(w, 204, nil, s.svc.RevokeIAMToken(r.Context(), actor, own, id))
			}
		})
	}
}

const oidcBindingName = "kubedock_oidc_binding"

func (s *Server) registerLoginProviders() {
	s.mux.HandleFunc("GET /api/v1/auth/providers", func(w http.ResponseWriter, r *http.Request) {
		result, err := s.svc.LoginProviders(r.Context())
		writeIAM(w, 200, result, err)
	})
	s.mux.HandleFunc("GET /api/v1/auth/oidc/{id}/authorize", func(w http.ResponseWriter, r *http.Request) {
		id, ok := rbacID(w, r, "id")
		if !ok {
			return
		}
		location, binding, err := s.svc.BeginOIDC(r.Context(), id)
		if err != nil {
			writeIAM(w, 200, nil, err)
			return
		}
		http.SetCookie(w, &http.Cookie{Name: oidcBindingName, Value: binding, Path: "/api/v1/auth/oidc/", MaxAge: 300, Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode})
		w.Header().Set("Referrer-Policy", "no-referrer")
		http.Redirect(w, r, location, http.StatusFound)
	})
	s.mux.HandleFunc("GET /api/v1/auth/oidc/{id}/callback", func(w http.ResponseWriter, r *http.Request) {
		id, ok := rbacID(w, r, "id")
		if !ok {
			return
		}
		binding, err := r.Cookie(oidcBindingName)
		if err != nil {
			writeError(w, 401, "OIDC 登录验证失败")
			return
		}
		_, cookie, err := s.svc.CompleteOIDC(r.Context(), id, r.URL.Query().Get("state"), binding.Value, r.URL.Query().Get("code"))
		if err != nil {
			writeError(w, 401, "OIDC 登录验证失败")
			return
		}
		s.svc.Logout(cookieValue(r))
		http.SetCookie(w, &http.Cookie{Name: oidcBindingName, Path: "/api/v1/auth/oidc/", MaxAge: -1, Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode})
		s.sessionCookie(w, r, cookie, int(service.SessionTTL.Seconds()))
		w.Header().Set("Referrer-Policy", "no-referrer")
		http.Redirect(w, r, "/", http.StatusFound)
	})
}
