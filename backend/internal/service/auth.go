package service

import (
	"context"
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
	"github.com/kubedock/kubedock/internal/db"
	"golang.org/x/crypto/bcrypt"
)

const SessionTTL = 8 * time.Hour

type session struct {
	memberID int64
	username string
	iamID    int64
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
	s.mu.Lock()
	defer s.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	u, hash, err := s.lookupIAMLocked(ctx, username)
	if err != nil {
		return TeamMember{}, "", false
	}
	if u.ID != 0 && u.Status != "active" {
		s.revokeIAMMemoryLocked(username)
		_ = revokeIAMSessions(ctx, s.store.(iamStore).IAMQueries(), u.ID)
		return TeamMember{}, "", false
	}
	if u.ID != 0 && u.SourceType != "local" {
		return TeamMember{}, "", false
	}
	storedHash := hash
	if hash != "" || !s.auth.demo {
		if hash == "" {
			hash = s.auth.hashes[username]
		}
		if password == "" || len(password) > 72 || bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil {
			return TeamMember{}, "", false
		}
	}
	m, ok := s.iamPrincipalLocked(username, u)
	if !ok {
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
	expires := now.Add(SessionTTL)
	if u.ID != 0 {
		store := s.store.(iamStore)
		err := store.IAMTransaction(ctx, func(q db.IAMQueries) error {
			tag, err := q.Exec(ctx, "UPDATE iam_users SET last_login_at=now() WHERE id=$1 AND status='active' AND password_hash=$2", u.ID, storedHash)
			if err != nil {
				return err
			}
			if tag.RowsAffected() != 1 {
				return ErrIAMConflict
			}
			if _, err = q.Exec(ctx, "DELETE FROM auth_sessions WHERE expires_at <= now()"); err != nil {
				return err
			}
			_, err = q.Exec(ctx, "INSERT INTO auth_sessions(id,iam_user_id,expires_at) VALUES($1,$2,$3)", id, u.ID, expires)
			return err
		})
		if err != nil {
			return TeamMember{}, "", false
		}
	}
	s.auth.sessions[id] = session{memberID: m.ID, username: username, iamID: u.ID, expires: expires}
	return m, s.auth.sign(id), true
}

func (s *KubeDockService) Authenticate(cookie, demoUsername string) (TeamMember, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if s.auth.demo && demoUsername != "" {
		u, hash, err := s.lookupIAMLocked(ctx, demoUsername)
		if err != nil || hash != "" || (u.ID != 0 && u.SourceType != "local") {
			return TeamMember{}, false
		}
		return s.iamPrincipalLocked(demoUsername, u)
	}
	id, _, ok := strings.Cut(cookie, ".")
	v, found := s.auth.sessions[id]
	if !ok || !found || !time.Now().Before(v.expires) || !hmac.Equal([]byte(cookie), []byte(s.auth.sign(id))) {
		return TeamMember{}, false
	}
	u, _, err := s.lookupIAMLocked(ctx, v.username)
	if err != nil {
		return TeamMember{}, false
	}
	if v.iamID != 0 {
		var valid bool
		store, ok := s.store.(iamStore)
		if !ok || u.ID != v.iamID || store.IAMQueries().QueryRow(ctx, "SELECT EXISTS(SELECT FROM auth_sessions WHERE id=$1 AND iam_user_id=$2 AND expires_at>now())", id, u.ID).Scan(&valid) != nil || !valid {
			return TeamMember{}, false
		}
	}
	m, ok := s.iamPrincipalLocked(v.username, u)
	return m, ok && m.ID == v.memberID
}

func (s *KubeDockService) lookupIAMLocked(ctx context.Context, username string) (IAMUser, string, error) {
	var u IAMUser
	var hash string
	store, ok := s.store.(iamStore)
	if !ok {
		return u, hash, nil
	}
	err := store.IAMQueries().QueryRow(ctx, "SELECT "+iamUserJSON+",password_hash FROM iam_users WHERE username=$1", username).Scan(&u, &hash)
	if errors.Is(err, pgx.ErrNoRows) {
		err = nil
	}
	return u, hash, err
}

func (s *KubeDockService) iamPrincipalLocked(username string, u IAMUser) (TeamMember, bool) {
	if u.ID != 0 && u.Status != "active" {
		return TeamMember{}, false
	}
	for _, member := range s.members {
		if member.Username == username {
			m, ok := s.activeMemberLocked(username)
			return m, ok && m.Username == username
		}
	}
	if u.ID != 0 {
		return TeamMember{ID: -u.ID, Username: u.Username, DisplayName: u.DisplayName, Email: u.Email, TeamID: u.TeamID, Department: u.Department, Status: u.Status, Role: RoleViewer}, true
	}
	return TeamMember{}, false
}

func (s *KubeDockService) Logout(cookie string) {
	id, _, ok := strings.Cut(cookie, ".")
	if ok && hmac.Equal([]byte(cookie), []byte(s.auth.sign(id))) {
		s.mu.Lock()
		delete(s.auth.sessions, id)
		if store, ok := s.store.(iamStore); ok {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			_, _ = store.IAMQueries().Exec(ctx, "DELETE FROM auth_sessions WHERE id=$1", id)
		}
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
