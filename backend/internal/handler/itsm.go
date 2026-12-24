package handler

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/kubedock/kubedock/internal/service"
)

func (s *Server) registerITSMRoutes(mux *http.ServeMux) {
	s.route("GET /api/v1/itsm/tickets", s.handleITSMTickets)
	s.route("GET /api/v1/dashboard/summary", s.handleDashboardSummary)
	mux.HandleFunc("POST /api/v1/itsm/tickets/{ticketId}/decide", s.handleITSMMutation)
	mux.HandleFunc("POST /api/v1/itsm/tickets/{ticketId}/retry", s.handleITSMMutation)
	for _, alias := range []struct{ pattern, path string }{
		{"GET /api/v1/itsm/policies", "/api/v1/approval-policies"},
		{"POST /api/v1/itsm/policies", "/api/v1/approval-policies"},
		{"PUT /api/v1/itsm/policies/{id}", "/api/v1/approval-policies/"},
		{"DELETE /api/v1/itsm/policies/{id}", "/api/v1/approval-policies/"},
		{"GET /api/v1/itsm/freeze", "/api/v1/governance/freeze"},
		{"PUT /api/v1/itsm/freeze", "/api/v1/governance/freeze"},
	} {
		mux.HandleFunc(alias.pattern, func(w http.ResponseWriter, r *http.Request) {
			req := r.Clone(r.Context())
			req.URL.Path = alias.path + r.PathValue("id")
			req.URL.RawPath = alias.path + strings.ReplaceAll(url.PathEscape(r.PathValue("id")), ".", "%2E")
			mux.ServeHTTP(w, req)
		})
	}
}

func (s *Server) handleITSMTickets(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	scope := q.Get("scope")
	switch scope {
	case "", "all", "pending_mine", "created_by_me":
	default:
		writeError(w, 400, "invalid ticket scope")
		return
	}
	result, err := s.svc.ListITSMTickets(r.Context(), principal(r), scope, q.Get("category"), q.Get("status"), q.Get("q"))
	if err != nil {
		writeError(w, 500, "could not load tickets")
		return
	}
	writeJSON(w, 200, result)
}

func (s *Server) handleITSMMutation(w http.ResponseWriter, r *http.Request) {
	m, ok := s.svc.Authenticate(cookieValue(r), r.Header.Get("X-KubeDock-User"))
	if !ok {
		writeError(w, 401, "请先登录有效的在职账号")
		return
	}
	category, id, _ := strings.Cut(r.PathValue("ticketId"), ":")
	retry := strings.HasSuffix(r.Pattern, "/retry")
	var q service.ChangeDecision
	if !retry {
		if !readRBACBody(w, r, &q) {
			return
		}
		if q.Decision != "approve" && q.Decision != "reject" {
			writeError(w, 400, "invalid decision")
			return
		}
	}
	var result any
	var err error
	switch category {
	case "rel":
		if retry {
			writeError(w, 400, "release approvals cannot be retried")
			return
		}
		if !s.svc.HasPermission(m.Username, service.PermReleaseApprove) {
			s.svc.AuditRouteAccess(m, r.Pattern, false)
			writeError(w, 403, "权限不足，无法访问此资源")
			return
		}
		result, err = s.svc.DecideITSMRelease(id, q, m.Username)
	case "chg":
		number, parseErr := strconv.ParseInt(id, 10, 64)
		if parseErr != nil || number <= 0 {
			writeError(w, 400, "invalid change ticket ID")
			return
		}
		if retry {
			result, err = s.svc.RetryITSMChange(r.Context(), number, m.Username)
		} else {
			result, err = s.svc.DecideChangeRequest(r.Context(), number, q, m.Username)
		}
	default:
		writeError(w, 400, "invalid ticket ID")
		return
	}
	if err != nil {
		writeClusterErr(w, err)
		return
	}
	writeJSON(w, 200, result)
}

func (s *Server) handleDashboardSummary(w http.ResponseWriter, r *http.Request) {
	data, err := s.svc.Dashboard(r.Context(), principal(r))
	if err != nil {
		writeError(w, 500, "could not load dashboard")
		return
	}
	writeJSON(w, 200, data)
}
