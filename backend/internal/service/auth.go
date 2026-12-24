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

	"github.com/jackc/pgx/v5"
	"golang.org/x/crypto/bcrypt"
)

const SessionTTL = 8 * time.Hour

type session struct {
	memberID int64
	username string
	expires  time.Time
}

// Never derive a signing key from the predictable demo encryption fallback.
type authState struct {
	providers  *providerAuthState
	demo       bool
	signingKey [32]byte
	hashes     map[string]string
	sessions   map[string]session
}

func newAuthState() authState {
	mode, configured := os.LookupEnv("KUBEDOCK_DEMO_AUTH")
	a := authState{providers: &providerAuthState{}, demo: !configured || strings.EqualFold(mode, "true"), sessions: make(map[string]session)}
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
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return s.LoginContext(ctx, username, password)
}

func (s *KubeDockService) LoginContext(ctx context.Context, username, password string) (TeamMember, string, error) {
	m, cookie, err := s.loginLocal(username, password)
	if errors.Is(err, ErrLocalUserPassword) && password != "" {
		return s.loginLDAP(ctx, username, password)
	}
	return m, cookie, err
}

func (s *KubeDockService) loginLocal(username, password string) (TeamMember, string, error) {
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
		u, err := s.lookupIAMPrincipalLocked(username)
		if err != nil {
			return TeamMember{}, "", ErrLocalUserStore
		}
		if u.ID != 0 && u.Status != "active" {
			return TeamMember{}, "", ErrLocalUserDisabled
		}
		if u.ID != 0 && u.SourceType != "local" {
			return TeamMember{}, "", ErrLocalUserPassword
		}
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
	return s.issueSessionLocked(m)
}

func (s *KubeDockService) issueSessionLocked(m TeamMember) (TeamMember, string, error) {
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
	cookie := s.auth.sign(id)
	hash := sessionHash(cookie)
	expires := now.Add(SessionTTL)
	if store := runtimeStore(s.store); store != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := store.SaveSession(ctx, hash, m.ID, m.Username, string(m.Role), expires); err != nil {
			log.Printf("[postgres] persist login session: %v", err)
			return TeamMember{}, "", ErrLocalUserStore
		}
	}
	s.auth.sessions[hash] = session{memberID: m.ID, username: m.Username, expires: expires}
	return m, cookie, nil
}

func (s *KubeDockService) Authenticate(cookie, demoUsername string) (TeamMember, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.auth.demo && demoUsername != "" {
		_, err := s.findLocalUserLocked(demoUsername)
		if errors.Is(err, pgx.ErrNoRows) {
			u, err := s.lookupIAMPrincipalLocked(demoUsername)
			if err != nil || (u.ID != 0 && (u.SourceType != "local" || u.Status != "active")) {
				return TeamMember{}, false
			}
			m, ok := s.activeLegacyMemberLocked(demoUsername)
			if ok && m.Username == demoUsername {
				return m, true
			}
		}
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
	m, active := s.activeMemberLocked(v.username)
	return m, active && m.ID == v.memberID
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
	if strings.HasPrefix(actor, iamSAActorPrefix) {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		return s.machineMemberLocked(ctx, actor)
	}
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
	m, legacy := s.activeLegacyMemberLocked(actor)
	username := actor
	if legacy {
		username = m.Username
	}
	iam, err := s.lookupIAMPrincipalLocked(username)
	if err != nil {
		return TeamMember{}, false
	}
	if iam.ID == 0 {
		return m, legacy
	}
	if legacy {
		return m, iam.Status == "active"
	}
	return TeamMember{ID: -iam.ID, Username: iam.Username, DisplayName: iam.DisplayName, Email: iam.Email, TeamID: iam.TeamID, Department: iam.Department, Status: iam.Status, Role: RoleViewer}, iam.Status == "active"
}

func (s *KubeDockService) lookupIAMPrincipalLocked(username string) (IAMUser, error) {
	var user IAMUser
	store, ok := s.store.(iamStore)
	if !ok {
		return user, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	err := store.IAMQueries().QueryRow(ctx, "SELECT "+iamUserJSON+" FROM iam_users WHERE username=$1", username).Scan(&user)
	if errors.Is(err, pgx.ErrNoRows) {
		err = nil
	}
	return user, err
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
	if !ok || app == nil {
		return false
	}
	for _, permission := range []string{"pipeline:run", "app:edit_meta", "resource:edit_compute", "pipeline:edit"} {
		if s.hasAppPermissionLocked(m, app, permission) {
			return true
		}
	}
	return false
}

func (s *KubeDockService) HasAppPermission(actor, code, permission string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.hasAppPermissionForActorLocked(actor, code, permission)
}

func (s *KubeDockService) hasAppPermissionForActorLocked(actor, code, permission string) bool {
	m, ok := s.activeMemberLocked(actor)
	app := s.apps[code]
	return ok && app != nil && s.hasAppPermissionLocked(m, app, permission)
}

func (s *KubeDockService) hasAppPermissionLocked(m TeamMember, app *AppSummary, permission string) bool {
	state, _ := s.evaluateIAMLocked(m.Username, permission, "project", app.ProjectCode, false)
	if state != "" {
		return state == Allow
	}
	return (ownsApp(m, app) || inProject(m, app.ProjectCode)) && s.hasPermissionLocked(m.Username, permission)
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
	state, _ := s.evaluateIAMLocked(m.Username, PermAppRead, "project", app.ProjectCode, false)
	if state != "" {
		return state == Allow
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
