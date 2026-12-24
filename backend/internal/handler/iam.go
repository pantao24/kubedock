package handler

import (
	"errors"
	"net/http"

	"github.com/kubedock/kubedock/internal/service"
)

func (s *Server) registerIAMRoutes(mux *http.ServeMux) {
	const root = "/api/v1/iam"
	register := func(pattern string, admin bool, next func(http.ResponseWriter, *http.Request, service.TeamMember)) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			actor, ok := s.svc.Authenticate(cookieValue(r), r.Header.Get("X-KubeDock-User"))
			if !ok {
				writeError(w, 401, "请先登录有效的在职账号")
				return
			}
			if admin && !s.svc.CanManageIAM(r.Context(), actor) {
				s.svc.AuditRouteAccess(actor, pattern, false)
				writeError(w, 403, "权限不足，无法访问此资源")
				return
			}
			w.Header().Set("Cache-Control", "no-store")
			next(w, r, actor)
		})
	}
	s.registerIAMGroupRoutes(register)
	register("GET "+root+"/permission-catalog", false, func(w http.ResponseWriter, r *http.Request, _ service.TeamMember) {
		writeJSON(w, 200, map[string]any{"domains": service.IAMPermissionCatalog()})
	})
	register("GET "+root+"/users", true, func(w http.ResponseWriter, r *http.Request, _ service.TeamMember) {
		users, err := s.svc.ListIAMUsers(r.Context())
		writeIAM(w, 200, map[string]any{"users": users}, err)
	})
	saveUser := func(w http.ResponseWriter, r *http.Request, actor service.TeamMember) {
		var input service.IAMUserInput
		if !readRBACBody(w, r, &input) {
			return
		}
		username := r.PathValue("username")
		user, err := s.svc.SaveIAMUser(r.Context(), username, actor.Username, input)
		status := 200
		if username == "" {
			status = 201
		}
		writeIAM(w, status, user, err)
	}
	register("POST "+root+"/users", true, saveUser)
	register("PUT "+root+"/users/{username}", true, saveUser)
	register("GET "+root+"/users/{username}/effective-permissions", true, func(w http.ResponseWriter, r *http.Request, _ service.TeamMember) {
		scopes, err := s.svc.IAMEffectivePermissions(r.Context(), r.PathValue("username"))
		writeIAM(w, 200, map[string]any{"scopes": scopes}, err)
	})
	register("GET "+root+"/bindings", true, func(w http.ResponseWriter, r *http.Request, _ service.TeamMember) {
		f := r.URL.Query()
		bindings, err := s.svc.ListIAMBindings(r.Context(), service.IAMBindingFilter{
			SubjectID: f.Get("subject_id"), RoleID: f.Get("role_id"), ScopeType: f.Get("scope_type"), ScopeRef: f.Get("scope_ref"),
		})
		writeIAM(w, 200, map[string]any{"bindings": bindings}, err)
	})
	register("POST "+root+"/bindings", true, func(w http.ResponseWriter, r *http.Request, actor service.TeamMember) {
		var input service.IAMBinding
		if !readRBACBody(w, r, &input) {
			return
		}
		b, err := s.svc.CreateIAMBinding(r.Context(), input, actor.Username)
		writeIAM(w, 201, b, err)
	})
	register("DELETE "+root+"/bindings/{id}", true, func(w http.ResponseWriter, r *http.Request, _ service.TeamMember) {
		if id, ok := rbacID(w, r, "id"); ok {
			writeIAM(w, 204, nil, s.svc.DeleteIAMBinding(r.Context(), id))
		}
	})
	register("GET "+root+"/identity-sources", true, func(w http.ResponseWriter, r *http.Request, _ service.TeamMember) {
		src, err := s.svc.ListIAMSources(r.Context())
		writeIAM(w, 200, map[string]any{"identity_sources": src}, err)
	})
	saveSource := func(w http.ResponseWriter, r *http.Request, _ service.TeamMember) {
		var id int64
		status := 201
		if r.Method == http.MethodPut {
			var ok bool
			id, ok = rbacID(w, r, "id")
			if !ok {
				return
			}
			status = 200
		}
		var input service.IAMSourceInput
		if !readRBACBody(w, r, &input) {
			return
		}
		src, err := s.svc.SaveIAMSource(r.Context(), id, input)
		writeIAM(w, status, src, err)
	}
	register("POST "+root+"/identity-sources", true, saveSource)
	register("PUT "+root+"/identity-sources/{id}", true, saveSource)
	register("DELETE "+root+"/identity-sources/{id}", true, func(w http.ResponseWriter, r *http.Request, _ service.TeamMember) {
		if id, ok := rbacID(w, r, "id"); ok {
			writeIAM(w, 204, nil, s.svc.DeleteIAMSource(r.Context(), id))
		}
	})
	register("POST "+root+"/identity-sources/{id}/test", true, func(w http.ResponseWriter, r *http.Request, _ service.TeamMember) {
		if id, ok := rbacID(w, r, "id"); ok {
			writeIAM(w, 200, map[string]bool{"ok": true}, s.svc.TestIAMSource(r.Context(), id))
		}
	})
	register("POST "+root+"/identity-sources/{id}/sync", true, func(w http.ResponseWriter, r *http.Request, actor service.TeamMember) {
		id, ok := rbacID(w, r, "id")
		if !ok {
			return
		}
		var input service.IAMSyncInput
		if !readRBACBody(w, r, &input) {
			return
		}
		diff, err := s.svc.SyncIAMSource(r.Context(), id, input, actor.Username)
		writeIAM(w, 200, diff, err)
	})
	register("GET "+root+"/identity-sources/{id}/logs", true, func(w http.ResponseWriter, r *http.Request, _ service.TeamMember) {
		if id, ok := rbacID(w, r, "id"); ok {
			logs, err := s.svc.ListIAMSyncLogs(r.Context(), id)
			writeIAM(w, 200, map[string]any{"logs": logs}, err)
		}
	})
}

func writeIAM(w http.ResponseWriter, status int, result any, err error) {
	if err == nil {
		if status == 204 {
			w.WriteHeader(status)
		} else {
			writeJSON(w, status, result)
		}
		return
	}
	switch {
	case errors.Is(err, service.ErrIAMNotFound):
		status = 404
	case errors.Is(err, service.ErrIAMConflict):
		status = 409
	case errors.Is(err, service.ErrIAMInvalid), errors.Is(err, service.ErrIAMSyncRecords):
		status = 400
	case errors.Is(err, service.ErrIAMUnavailable):
		status = 503
	case errors.Is(err, service.ErrIAMProbe):
		status = 502
	default:
		writeError(w, 500, "IAM operation failed")
		return
	}
	writeError(w, status, err.Error())
}
