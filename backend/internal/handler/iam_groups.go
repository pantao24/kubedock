package handler

import (
	"net/http"

	"github.com/kubedock/kubedock/internal/service"
)

func (s *Server) registerIAMGroupRoutes(register func(string, bool, func(http.ResponseWriter, *http.Request, service.TeamMember))) {
	const groups = "/api/v1/iam/groups"
	register("GET "+groups, true, func(w http.ResponseWriter, r *http.Request, _ service.TeamMember) {
		out, err := s.svc.ListIAMGroups(r.Context())
		writeIAM(w, 200, map[string]any{"groups": out}, err)
	})
	save := func(w http.ResponseWriter, r *http.Request, actor service.TeamMember) {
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
		var input service.IAMGroupInput
		if !readRBACBody(w, r, &input) {
			return
		}
		out, err := s.svc.SaveIAMGroup(r.Context(), id, input, actor)
		writeIAM(w, status, out, err)
	}
	register("POST "+groups, true, save)
	register("PUT "+groups+"/{id}", true, save)
	register("GET "+groups+"/{id}", true, func(w http.ResponseWriter, r *http.Request, _ service.TeamMember) {
		if id, ok := rbacID(w, r, "id"); ok {
			out, err := s.svc.GetIAMGroup(r.Context(), id)
			writeIAM(w, 200, out, err)
		}
	})
	register("DELETE "+groups+"/{id}", true, func(w http.ResponseWriter, r *http.Request, actor service.TeamMember) {
		if id, ok := rbacID(w, r, "id"); ok {
			writeIAM(w, 204, nil, s.svc.DeleteIAMGroup(r.Context(), id, actor))
		}
	})
	register("GET "+groups+"/{id}/members", true, func(w http.ResponseWriter, r *http.Request, _ service.TeamMember) {
		if id, ok := rbacID(w, r, "id"); ok {
			out, err := s.svc.ListIAMGroupMembers(r.Context(), id)
			writeIAM(w, 200, map[string]any{"members": out}, err)
		}
	})
	register("POST "+groups+"/{id}/members", true, func(w http.ResponseWriter, r *http.Request, actor service.TeamMember) {
		id, ok := rbacID(w, r, "id")
		if !ok {
			return
		}
		var input struct {
			UserIDs []int64 `json:"user_ids"`
		}
		if !readRBACBody(w, r, &input) {
			return
		}
		writeIAM(w, 204, nil, s.svc.AddIAMGroupMembers(r.Context(), id, input.UserIDs, actor))
	})
	register("DELETE "+groups+"/{id}/members/{userId}", true, func(w http.ResponseWriter, r *http.Request, actor service.TeamMember) {
		id, ok := rbacID(w, r, "id")
		if !ok {
			return
		}
		if userID, ok := rbacID(w, r, "userId"); ok {
			writeIAM(w, 204, nil, s.svc.RemoveIAMGroupMember(r.Context(), id, userID, actor))
		}
	})
}
