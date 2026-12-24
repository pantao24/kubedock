package service

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log"
	"os"
	"slices"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
)

const SessionTTL = 8 * time.Hour

type session struct {
	memberID int64
	expires  time.Time
}

// Never derive a signing key from the predictable demo encryption fallback.
type authState struct {
	demo       bool
	signingKey [32]byte
	hashes     map[string]string
	sessions   map[string]session
}

func newAuthState() authState {
	mode, configured := os.LookupEnv("KUBEDOCK_DEMO_AUTH")
	a := authState{demo: !configured || strings.EqualFold(mode, "true"), sessions: make(map[string]session)}
	rand.Read(a.signingKey[:])
	if !a.demo {
		if err := json.Unmarshal([]byte(os.Getenv("KUBEDOCK_PASSWORD_HASHES")), &a.hashes); err != nil {
			a.hashes = nil
		}
	}
	return a
}

func (s *KubeDockService) DemoAuthEnabled() bool { return s.auth.demo }

func (s *KubeDockService) ValidateSecurityConfig() error {
	if s.auth.demo {
		return nil
	}
	if len(os.Getenv("KUBEDOCK_SECRET_KEY")) < 32 {
		return errors.New("strict mode requires KUBEDOCK_SECRET_KEY of at least 32 bytes")
	}
	if len(s.auth.hashes) == 0 {
		return errors.New("strict mode requires KUBEDOCK_PASSWORD_HASHES (JSON username to bcrypt hash)")
	}
	for _, hash := range s.auth.hashes {
		if _, err := bcrypt.Cost([]byte(hash)); err != nil {
			return errors.New("invalid bcrypt hash in KUBEDOCK_PASSWORD_HASHES")
		}
	}
	return nil
}

func (a *authState) sign(id string) string {
	mac := hmac.New(sha256.New, a.signingKey[:])
	mac.Write([]byte(id))
	return id + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func (s *KubeDockService) Login(username, password string) (TeamMember, string, bool) {
	if !s.auth.demo && (password == "" || len(password) > 72 || bcrypt.CompareHashAndPassword([]byte(s.auth.hashes[username]), []byte(password)) != nil) {
		return TeamMember{}, "", false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	m, ok := s.activeMemberLocked(username)
	if !ok || m.Username != username {
		return TeamMember{}, "", false
	}
	now := time.Now()
	for id, v := range s.auth.sessions {
		if !now.Before(v.expires) {
			delete(s.auth.sessions, id)
		}
	}
	if len(s.auth.sessions) >= 10000 {
		return TeamMember{}, "", false
	}
	id := rand.Text()
	cookie := s.auth.sign(id)
	hash := sessionHash(cookie)
	expires := now.Add(SessionTTL)
	if store := runtimeStore(s.store); store != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := store.SaveSession(ctx, hash, m.ID, m.Username, string(m.Role), expires); err != nil {
			log.Printf("[postgres] persist login session: %v", err)
			return TeamMember{}, "", false
		}
	}
	s.auth.sessions[hash] = session{memberID: m.ID, expires: expires}
	return m, cookie, true
}

func (s *KubeDockService) Authenticate(cookie, demoUsername string) (TeamMember, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.auth.demo && demoUsername != "" {
		m, ok := s.activeMemberLocked(demoUsername)
		return m, ok && m.Username == demoUsername
	}
	hash := sessionHash(cookie)
	v, found := s.auth.sessions[hash]
	if !found || !time.Now().Before(v.expires) {
		return TeamMember{}, false
	}
	if store := runtimeStore(s.store); store != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		active, err := store.SessionActive(ctx, hash)
		if err != nil || !active {
			return TeamMember{}, false
		}
	}
	for _, m := range s.members {
		if m.ID == v.memberID && m.Status == "active" {
			return m, true
		}
	}
	return TeamMember{}, false
}

func sessionHash(cookie string) string {
	hash := sha256.Sum256([]byte(cookie))
	return base64.RawURLEncoding.EncodeToString(hash[:])
}

func (s *KubeDockService) Logout(cookie string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.deleteSessionLocked(sessionHash(cookie))
}

func (s *KubeDockService) deleteSessionLocked(hash string) {
	delete(s.auth.sessions, hash)
	if store := runtimeStore(s.store); store != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := store.DeleteSession(ctx, hash); err != nil {
			log.Printf("[postgres] revoke session: %v", err)
		}
	}
}

func (s *KubeDockService) revokeSessionsLocked(memberID int64) {
	for hash, v := range s.auth.sessions {
		if v.memberID == memberID {
			s.deleteSessionLocked(hash)
		}
	}
}

func (s *KubeDockService) activeMemberLocked(actor string) (TeamMember, bool) {
	actor = strings.TrimSpace(actor)
	var member TeamMember
	found := false
	for _, m := range s.members {
		if actor != "" && (m.Username == actor || m.DisplayName == actor) {
			if found || m.Status != "active" {
				return TeamMember{}, false
			}
			member, found = m, true
		}
	}
	return member, found
}

func (s *KubeDockService) resolveActorLocked(actor string) (string, Role) {
	if m, ok := s.activeMemberLocked(actor); ok {
		return m.DisplayName, m.Role
	}
	return actor, RoleViewer
}

func ownsApp(m TeamMember, app *AppSummary) bool {
	return m.ProjectScope == "*" || (app != nil &&
		(m.DisplayName == app.PrimaryOwner || m.DisplayName == app.BackupOwner || slices.Contains(app.Owners, m.DisplayName)))
}

func inProject(m TeamMember, code string) bool {
	return m.ProjectScope == "*" || m.ProjectScope == code
}

func (s *KubeDockService) canWriteAppLocked(actor, code string) bool {
	m, ok := s.activeMemberLocked(actor)
	app := s.apps[code]
	return ok && app != nil && (ownsApp(m, app) || inProject(m, app.ProjectCode)) && (s.hasPermissionLocked(actor, "pipeline:run") || s.hasPermissionLocked(actor, "app:edit_meta") || s.hasPermissionLocked(actor, "resource:edit_compute") || s.hasPermissionLocked(actor, "pipeline:edit"))
}

func (s *KubeDockService) CanAccessApp(m TeamMember, code string, write bool) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	app := s.apps[code]
	if app == nil {
		return false
	}
	if write {
		return s.canWriteAppLocked(m.Username, code)
	}
	if !s.hasPermissionLocked(m.Username, PermAppRead) {
		return false
	}
	if ownsApp(m, app) || inProject(m, app.ProjectCode) {
		return true
	}
	if !s.hasPermissionLocked(m.Username, PermReleaseApprove) {
		return false
	}
	if slices.Contains(app.ApprovalPolicy.Approvers, m.DisplayName) {
		return true
	}
	if s.computeOrphanWarningLocked(app) != "" {
		for _, team := range s.teams {
			if team.ID == app.PrimaryTeamID && team.Lead == m.DisplayName {
				return true
			}
		}
	}
	return false
}
