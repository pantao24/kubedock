package service

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/kubedock/kubedock/internal/db"
	"golang.org/x/crypto/bcrypt"
)

var (
	ErrLocalUserStore     = errors.New("local accounts require PostgreSQL")
	ErrLocalUserDisabled  = errors.New("local account is disabled")
	ErrLocalUserPassword  = errors.New("invalid password")
	ErrLocalUserForbidden = errors.New("platform administrator required")
	localUsername         = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$")
)

type LocalUserInput struct {
	Username    string  `json:"username"`
	DisplayName *string `json:"display_name"`
	Email       *string `json:"email"`
	Role        *string `json:"role"`
	Password    *string `json:"password"`
	Disabled    *bool   `json:"disabled"`
}

func (s *KubeDockService) findLocalUserLocked(username string) (db.LocalUser, error) {
	store, ok := s.store.(db.LocalUserStore)
	if !ok {
		return db.LocalUser{}, pgx.ErrNoRows
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	return store.FindLocalUser(ctx, username)
}

func (s *KubeDockService) localMemberLocked(u db.LocalUser) TeamMember {
	m := TeamMember{ProjectScope: "", CreatedAt: u.CreatedAt}
	for _, existing := range s.members {
		if existing.Username == u.Username {
			m = existing
			break
		}
	}
	m.ID, m.Username, m.DisplayName, m.Email, m.Role = -u.ID, u.Username, u.DisplayName, u.Email, Role(u.Role)
	if m.Role == RolePlatformAdmin {
		m.ProjectScope = "*"
	}
	m.Status = "active"
	if u.Disabled {
		m.Status = "departed"
	}
	return m
}

func (s *KubeDockService) ListLocalAccounts(ctx context.Context, actor string) ([]db.LocalUser, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	m, ok := s.activeMemberLocked(actor)
	if !ok || m.Role != RolePlatformAdmin {
		return nil, ErrLocalUserForbidden
	}
	store, ok := s.store.(db.LocalUserStore)
	if !ok {
		return nil, ErrLocalUserStore
	}
	return store.ListLocalUsers(ctx)
}

func hashLocalPassword(password string) (string, error) {
	if !utf8.ValidString(password) || utf8.RuneCountInString(password) < 8 || len(password) > 72 {
		return "", errors.New("password must have at least 8 characters and at most 72 bytes")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	return string(hash), err
}

func (s *KubeDockService) SaveLocalAccount(ctx context.Context, username string, input LocalUserInput, actor string, create bool) (db.LocalUser, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, ok := s.activeMemberLocked(actor)
	if !ok || m.Role != RolePlatformAdmin {
		return db.LocalUser{}, ErrLocalUserForbidden
	}
	store, ok := s.store.(db.LocalUserStore)
	if !ok {
		return db.LocalUser{}, ErrLocalUserStore
	}
	if create {
		username = input.Username
	}
	if !localUsername.MatchString(username) {
		return db.LocalUser{}, errors.New("invalid username")
	}
	var before db.LocalUser
	if !create {
		var err error
		before, err = store.FindLocalUser(ctx, username)
		if err != nil {
			return db.LocalUser{}, err
		}
	}
	after := before
	if create {
		after.Username, after.DisplayName, after.Role = username, username, string(RoleViewer)
		if input.Password == nil {
			return db.LocalUser{}, errors.New("password is required")
		}
	}
	if input.DisplayName != nil {
		after.DisplayName = strings.TrimSpace(*input.DisplayName)
		if after.DisplayName == "" {
			return db.LocalUser{}, errors.New("display_name cannot be empty")
		}
	}
	if input.Email != nil {
		after.Email = strings.TrimSpace(*input.Email)
	}
	if input.Role != nil {
		after.Role = *input.Role
	}
	if s.roleLocked(after.Role) == nil {
		return db.LocalUser{}, errors.New("unknown role")
	}
	if input.Disabled != nil {
		after.Disabled = *input.Disabled
	}
	if input.Password != nil {
		hash, err := hashLocalPassword(*input.Password)
		if err != nil {
			return db.LocalUser{}, err
		}
		after.PasswordHash = hash
	}

	var saved db.LocalUser
	var err error
	action := "update_local_user"
	if create {
		action = "create_local_user"
		saved, err = store.InsertLocalUser(ctx, after)
	} else {
		saved, err = store.UpdateLocalUser(ctx, before, after)
	}
	if err != nil {
		return db.LocalUser{}, err
	}
	if input.Password != nil || saved.Disabled {
		s.revokeSessionsLocked(-saved.ID)
	}
	s.recordAuditLocked(m.Username, m.Role, action, "user/"+username, "allowed", "")
	saved.PasswordHash = ""
	return saved, nil
}

func (s *KubeDockService) ChangeLocalPassword(ctx context.Context, actor, oldPassword, newPassword string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	store, ok := s.store.(db.LocalUserStore)
	if !ok {
		return ErrLocalUserStore
	}
	u, err := store.FindLocalUser(ctx, actor)
	if errors.Is(err, pgx.ErrNoRows) {
		// Upgrade a legacy credential on its first successful self-service change.
		m, active := s.activeMemberLocked(actor)
		if !active || m.Username != actor || !matchesPassword(s.auth.hashes[actor], oldPassword) {
			return ErrLocalUserPassword
		}
		hash, err := hashLocalPassword(newPassword)
		if err != nil {
			return err
		}
		_, err = store.InsertLocalUser(ctx, db.LocalUser{Username: actor, DisplayName: m.DisplayName, Email: m.Email, Role: string(m.Role), PasswordHash: hash})
		if err != nil {
			return err
		}
		s.revokeSessionsLocked(m.ID)
		s.recordAuditLocked(actor, m.Role, "change_password", "user/"+actor, "allowed", "")
		return nil
	}
	if err != nil {
		return err
	}
	if u.Disabled {
		return ErrLocalUserDisabled
	}
	if !matchesPassword(u.PasswordHash, oldPassword) {
		return ErrLocalUserPassword
	}
	hash, err := hashLocalPassword(newPassword)
	if err != nil {
		return err
	}
	next := u
	next.PasswordHash = hash
	if _, err = store.UpdateLocalUser(ctx, u, next); err != nil {
		return err
	}
	s.revokeSessionsLocked(-u.ID)
	s.recordAuditLocked(actor, Role(u.Role), "change_password", "user/"+actor, "allowed", "")
	return nil
}

func matchesPassword(hash, password string) bool {
	return password != "" && len(password) <= 72 && bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}
