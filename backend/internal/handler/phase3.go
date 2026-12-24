package handler

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/kubedock/kubedock/internal/db"
	"github.com/kubedock/kubedock/internal/service"
	"github.com/kubedock/kubedock/internal/template"
)

func (s *Server) registerPhase3() {
	s.mux.HandleFunc("POST /api/v1/auth/login", s.handleAccountLogin)
	s.route("POST /api/v1/pipelines/parse-yaml", s.handleParsePipelineYAML)
	s.accountRoute("GET /api/v1/audit-logs/export", s.handleAuditExport)
	s.accountRoute("GET /api/v1/users", s.handleLocalAccounts)
	s.accountRoute("POST /api/v1/users", s.handleLocalAccounts)
	s.accountRoute("PUT /api/v1/users/{username}", s.handleLocalAccounts)
	s.accountRoute("POST /api/v1/auth/change-password", s.handleChangePassword)
}

func (s *Server) handleAccountLogin(w http.ResponseWriter, r *http.Request) {
	var q struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&q) != nil {
		writeError(w, 400, "invalid login")
		return
	}
	m, token, err := s.svc.LoginWithStatus(q.Username, q.Password)
	if errors.Is(err, service.ErrLocalUserDisabled) || errors.Is(err, service.ErrLocalUserStore) {
		writeAccountError(w, err)
		return
	}
	if err == nil {
		s.svc.Logout(cookieValue(r))
		s.sessionCookie(w, r, token, int(service.SessionTTL.Seconds()))
	}
	s.authResponse(w, m, err == nil)
}

func (s *Server) accountRoute(pattern string, next func(http.ResponseWriter, *http.Request, service.TeamMember)) {
	s.mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		m, ok := s.svc.Authenticate(cookieValue(r), r.Header.Get("X-KubeDock-User"))
		if !ok {
			writeError(w, 401, "authentication required")
			return
		}
		next(w, r, m)
	})
}

func writeAccountError(w http.ResponseWriter, err error) {
	var pgErr *pgconn.PgError
	switch {
	case errors.Is(err, service.ErrLocalUserDisabled), errors.Is(err, service.ErrLocalUserForbidden):
		writeError(w, 403, err.Error())
	case errors.Is(err, service.ErrLocalUserPassword):
		writeError(w, 401, err.Error())
	case errors.Is(err, service.ErrLocalUserStore):
		writeError(w, 503, err.Error())
	case errors.Is(err, pgx.ErrNoRows):
		writeError(w, 404, "local account not found")
	case errors.Is(err, db.ErrLastLocalAdmin), errors.Is(err, db.ErrLocalUserChanged):
		writeError(w, 409, err.Error())
	case errors.As(err, &pgErr):
		if pgErr.Code == "23505" {
			writeError(w, 409, "username already exists")
			return
		}
		writeError(w, 500, "local account operation failed")
	default:
		writeError(w, 400, err.Error())
	}
}

func (s *Server) handleLocalAccounts(w http.ResponseWriter, r *http.Request, m service.TeamMember) {
	if r.Method == http.MethodGet {
		users, err := s.svc.ListLocalAccounts(r.Context(), m.Username)
		if err != nil {
			writeAccountError(w, err)
			return
		}
		writeJSON(w, 200, users)
		return
	}
	var input service.LocalUserInput
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&input) != nil {
		writeError(w, 400, "invalid account payload")
		return
	}
	create := r.Method == http.MethodPost
	user, err := s.svc.SaveLocalAccount(r.Context(), r.PathValue("username"), input, m.Username, create)
	if err != nil {
		writeAccountError(w, err)
		return
	}
	status := 200
	if create {
		status = 201
	}
	writeJSON(w, status, user)
}

func (s *Server) handleChangePassword(w http.ResponseWriter, r *http.Request, m service.TeamMember) {
	var q struct {
		Old string `json:"old_password"`
		New string `json:"new_password"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&q) != nil {
		writeError(w, 400, "invalid password payload")
		return
	}
	if err := s.svc.ChangeLocalPassword(r.Context(), m.Username, q.Old, q.New); err != nil {
		writeAccountError(w, err)
		return
	}
	s.sessionCookie(w, r, "", -1)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleParsePipelineYAML(w http.ResponseWriter, r *http.Request) {
	var q struct {
		YAML string `json:"yaml"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&q) != nil {
		writeError(w, 400, "invalid pipeline payload")
		return
	}
	parsed, err := template.ParsePipelineYAML(q.YAML)
	status := 200
	validationErrors := []string{}
	if err == nil {
		err = s.svc.CheckPipelineStepTypes(parsed.Steps)
	}
	if err != nil {
		status = 422
		validationErrors = append(validationErrors, err.Error())
	}
	writeJSON(w, status, struct {
		template.ParsedPipeline
		Errors []string `json:"errors"`
	}{parsed, validationErrors})
}

func (s *Server) handleAuditExport(w http.ResponseWriter, r *http.Request, m service.TeamMember) {
	if m.Role != service.RolePlatformAdmin && !s.svc.HasPermission(m.Username, service.PermAuditRead) {
		writeError(w, 403, "audit read permission required")
		return
	}
	q := r.URL.Query()
	format := q.Get("format")
	if format == "" {
		format = "json"
	}
	switch format {
	case "json":
		w.Header().Set("Content-Type", "application/json")
	case "csv":
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	default:
		writeError(w, 400, "format must be csv or json")
		return
	}
	w.Header().Set("Content-Disposition", `attachment; filename="audit-logs.`+format+`"`)
	w.Header().Set("Cache-Control", "no-store")
	_ = service.WriteAuditExport(w, s.svc.ListAuditLogs(), service.AuditExportFilter{Actor: q.Get("actor"), Action: q.Get("action"), Status: q.Get("status")}, format)
}
