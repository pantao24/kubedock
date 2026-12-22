package handler

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/kubedock/kubedock/internal/service"
)

func (s *Server) registerRBAC() {
	s.route("GET /api/v1/rbac/catalog", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"permissions": service.PermissionCatalog()})
	})
	s.route("GET /api/v1/roles", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"roles": s.svc.ListRoles()})
	})
	s.route("POST /api/v1/roles", s.createRole)
	s.route("PUT /api/v1/roles/{code}", s.updateRole)
	s.route("DELETE /api/v1/roles/{code}", s.deleteRole)
	s.route("PUT /api/v1/members/{id}/role", s.updateMemberRole)
	s.route("GET /api/v1/clusters/{id}/permissions", s.clusterPermissions)
	s.route("GET /api/v1/clusters/{id}/grants", s.clusterGrants)
	s.route("POST /api/v1/clusters/{id}/grants", s.createClusterGrant)
	s.route("DELETE /api/v1/clusters/{id}/grants/{grantId}", s.revokeClusterGrant)
}

func rbacID(w http.ResponseWriter, r *http.Request, key string) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue(key), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "无效的资源 ID")
		return 0, false
	}
	return id, true
}

func readRBACBody(w http.ResponseWriter, r *http.Request, req any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(req); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式无效")
		return false
	}
	return true
}

func (s *Server) createRole(w http.ResponseWriter, r *http.Request) {
	var req service.CreateRoleRequest
	if !readRBACBody(w, r, &req) {
		return
	}
	role, err := s.svc.CreateRole(req, principal(r).Username)
	if err != nil {
		writeClusterErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, role)
}

func (s *Server) updateRole(w http.ResponseWriter, r *http.Request) {
	var req service.UpdateRoleRequest
	if !readRBACBody(w, r, &req) {
		return
	}
	role, err := s.svc.UpdateRole(r.PathValue("code"), req, principal(r).Username)
	if err != nil {
		writeClusterErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, role)
}

func (s *Server) deleteRole(w http.ResponseWriter, r *http.Request) {
	if err := s.svc.DeleteRole(r.PathValue("code"), principal(r).Username); err != nil {
		writeClusterErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) updateMemberRole(w http.ResponseWriter, r *http.Request) {
	id, ok := rbacID(w, r, "id")
	if !ok {
		return
	}
	var req struct {
		RoleCode string `json:"role_code"`
	}
	if !readRBACBody(w, r, &req) {
		return
	}
	m, err := s.svc.UpdateMemberRole(id, req.RoleCode, principal(r).Username)
	if err != nil {
		writeClusterErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, m)
}

func (s *Server) clusterPermissions(w http.ResponseWriter, r *http.Request) {
	id, ok := rbacID(w, r, "id")
	if !ok {
		return
	}
	p, err := s.svc.ResolveClusterPermissions(id, principal(r).Username)
	if err != nil {
		writeClusterErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) clusterGrants(w http.ResponseWriter, r *http.Request) {
	id, ok := rbacID(w, r, "id")
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"grants": s.svc.ListClusterGrants(id)})
}

func (s *Server) createClusterGrant(w http.ResponseWriter, r *http.Request) {
	id, ok := rbacID(w, r, "id")
	if !ok {
		return
	}
	var req service.CreateClusterGrantRequest
	if !readRBACBody(w, r, &req) {
		return
	}
	req.ClusterID = id
	grant, err := s.svc.CreateClusterGrant(req, principal(r).Username)
	if err != nil {
		writeClusterErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, grant)
}

func (s *Server) revokeClusterGrant(w http.ResponseWriter, r *http.Request) {
	id, ok := rbacID(w, r, "id")
	if !ok {
		return
	}
	grantID, ok := rbacID(w, r, "grantId")
	if !ok {
		return
	}
	if err := s.svc.RevokeGrantInCluster(id, grantID, principal(r).Username); err != nil {
		writeClusterErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
