package service

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"golang.org/x/crypto/bcrypt"
)

const SessionTTL = 8 * time.Hour

type session struct {
	memberID int64
	username string
	expires  time.Time
}

// Sessions are process-local. Restarting invalidates every outstanding cookie.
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
	m, token, err := s.LoginWithStatus(username, password)
	return m, token, err == nil
}

func (s *KubeDockService) LoginWithStatus(username, password string) (TeamMember, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var m TeamMember
	u, err := s.findLocalUserLocked(username)
	switch {
	case err == nil:
		if u.Disabled {
			return TeamMember{}, "", ErrLocalUserDisabled
		}
		if !matchesPassword(u.PasswordHash, password) {
			return TeamMember{}, "", ErrLocalUserPassword
		}
		m = s.localMemberLocked(u)
	case errors.Is(err, pgx.ErrNoRows):
		if !s.auth.demo && !matchesPassword(s.auth.hashes[username], password) {
			return TeamMember{}, "", ErrLocalUserPassword
		}
		var ok bool
		m, ok = s.activeLegacyMemberLocked(username)
		if !ok || m.Username != username {
			return TeamMember{}, "", ErrLocalUserPassword
		}
	default:
		return TeamMember{}, "", ErrLocalUserStore
	}
	now := time.Now()
	for id, v := range s.auth.sessions {
		if !now.Before(v.expires) {
			delete(s.auth.sessions, id)
		}
	}
	if len(s.auth.sessions) >= 10000 {
		return TeamMember{}, "", ErrLocalUserPassword
	}
	id := rand.Text()
	s.auth.sessions[id] = session{memberID: m.ID, username: m.Username, expires: now.Add(SessionTTL)}
	return m, s.auth.sign(id), nil
}

func (s *KubeDockService) Authenticate(cookie, demoUsername string) (TeamMember, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.auth.demo && demoUsername != "" {
		_, err := s.findLocalUserLocked(demoUsername)
		if errors.Is(err, pgx.ErrNoRows) {
			m, ok := s.activeLegacyMemberLocked(demoUsername)
			if ok && m.Username == demoUsername {
				return m, true
			}
		}
	}
	id, _, ok := strings.Cut(cookie, ".")
	v, found := s.auth.sessions[id]
	if !ok || !found || !time.Now().Before(v.expires) || !hmac.Equal([]byte(cookie), []byte(s.auth.sign(id))) {
		return TeamMember{}, false
	}
	m, active := s.activeMemberLocked(v.username)
	return m, active && m.ID == v.memberID
}

func (s *KubeDockService) Logout(cookie string) {
	id, _, ok := strings.Cut(cookie, ".")
	if ok && hmac.Equal([]byte(cookie), []byte(s.auth.sign(id))) {
		s.mu.Lock()
		delete(s.auth.sessions, id)
		s.mu.Unlock()
	}
}

func (s *KubeDockService) revokeSessionsLocked(memberID int64) {
	for id, v := range s.auth.sessions {
		if v.memberID == memberID {
			delete(s.auth.sessions, id)
		}
	}
}

func (s *KubeDockService) activeMemberLocked(actor string) (TeamMember, bool) {
	actor = strings.TrimSpace(actor)
	if actor == "" {
		return TeamMember{}, false
	}
	u, err := s.findLocalUserLocked(actor)
	if err == nil {
		return s.localMemberLocked(u), !u.Disabled
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return TeamMember{}, false
	}
	return s.activeLegacyMemberLocked(actor)
}

func (s *KubeDockService) activeLegacyMemberLocked(actor string) (TeamMember, bool) {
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
