package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/kubedock/kubedock/internal/db"
)

type ldapDial func(context.Context, string, string) (net.Conn, error)

type providerAuthState struct {
	mu        sync.Mutex
	states    map[string]oidcState
	metadata  map[string]cachedOIDC
	transport http.RoundTripper
	ldapDial  ldapDial
}

type oidcState struct {
	sourceID          int64
	binding, verifier string
	version           time.Time
	expires           time.Time
}
type oidcMetadata struct {
	Issuer        string `json:"issuer"`
	Authorization string `json:"authorization_endpoint"`
	Token         string `json:"token_endpoint"`
	UserInfo      string `json:"userinfo_endpoint"`
}
type cachedOIDC struct {
	metadata oidcMetadata
	expires  time.Time
}
type LoginProvider struct {
	ID           int64  `json:"id"`
	Name         string `json:"name"`
	AuthorizeURL string `json:"authorize_url"`
}
type LoginProviders struct {
	LocalEnabled bool            `json:"local_enabled"`
	DemoEnabled  bool            `json:"demo_auth_enabled"`
	LDAPEnabled  bool            `json:"ldap_enabled"`
	OIDC         []LoginProvider `json:"oidc_providers"`
}

func (s *KubeDockService) LoginProviders(ctx context.Context) (LoginProviders, error) {
	result := LoginProviders{LocalEnabled: true, DemoEnabled: s.DemoAuthEnabled(), OIDC: []LoginProvider{}}
	sources, err := s.ListIAMSources(ctx)
	if errors.Is(err, ErrIAMUnavailable) {
		return result, nil
	}
	if err != nil {
		return result, err
	}
	for _, source := range sources {
		if !source.Enabled || !source.Configured {
			continue
		}
		switch source.SourceType {
		case "ldap":
			result.LDAPEnabled = true
		case "oidc":
			result.OIDC = append(result.OIDC, LoginProvider{source.ID, source.Name, fmt.Sprintf("/api/v1/auth/oidc/%d/authorize", source.ID)})
		}
	}
	return result, nil
}

func LDAPBindAuthenticate(cfg IAMSourceConfig, username, password string) error {
	return ldapBindAuthenticate(context.Background(), cfg, username, password, nil)
}

func ldapBindAuthenticate(ctx context.Context, cfg IAMSourceConfig, username, password string, dial ldapDial) error {
	if username == "" || password == "" || strings.Count(cfg.UserDNTemplate, "%s") != 1 {
		return ErrIAMInvalid
	}
	var escaped strings.Builder
	for i, b := range []byte(username) {
		if b == 0 || strings.ContainsRune(",+\"\\<>;=", rune(b)) || (i == 0 && b == '#') || ((i == 0 || i == len(username)-1) && b == ' ') {
			fmt.Fprintf(&escaped, "\\%02x", b)
		} else {
			escaped.WriteByte(b)
		}
	}
	cfg.BindDN = strings.Replace(cfg.UserDNTemplate, "%s", escaped.String(), 1)
	cfg.Password = password
	return bindIAMLDAP(ctx, cfg, dial)
}

func (s *KubeDockService) loginLDAP(ctx context.Context, username, password string) (TeamMember, string, error) {
	sources, err := s.ListIAMSources(ctx)
	if err != nil {
		return TeamMember{}, "", ErrLocalUserPassword
	}
	for _, source := range sources {
		if !source.Enabled || !source.Configured || source.SourceType != "ldap" {
			continue
		}
		src, cfg, err := s.providerConfig(ctx, source.ID, "ldap")
		if err != nil {
			continue
		}
		store, _ := s.iamStore(ctx)
		var collision bool
		err = store.IAMQueries().QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM iam_users WHERE username=$1 AND (source_id IS DISTINCT FROM $2 OR status<>'active'))`, username, src.ID).Scan(&collision)
		if err != nil || collision {
			continue
		}
		if ldapBindAuthenticate(ctx, cfg, username, password, s.auth.providers.ldapDial) == nil {
			return s.externalLogin(ctx, src, username, username, username, "")
		}
	}
	return TeamMember{}, "", ErrLocalUserPassword
}

func (s *KubeDockService) providerConfig(ctx context.Context, id int64, kind string) (IAMIdentitySource, IAMSourceConfig, error) {
	store, err := s.iamStore(ctx)
	if err != nil {
		return IAMIdentitySource{}, IAMSourceConfig{}, err
	}
	src, encrypted, err := loadIAMSource(ctx, store.IAMQueries(), id, false)
	if err != nil || src.SourceType != kind || !src.Enabled || encrypted == "" {
		return src, IAMSourceConfig{}, ErrIAMInvalid
	}
	cfg, err := s.openIAMConfig(encrypted)
	return src, cfg, err
}

func (s *KubeDockService) externalLogin(ctx context.Context, source IAMIdentitySource, subject, username, name, email string) (TeamMember, string, error) {
	if subject == "" || username == "" {
		return TeamMember{}, "", ErrLocalUserPassword
	}
	store, err := s.iamStore(ctx)
	if err != nil {
		return TeamMember{}, "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, v := range s.auth.sessions {
		if !time.Now().Before(v.expires) {
			delete(s.auth.sessions, id)
		}
	}
	if len(s.auth.sessions) >= 10000 {
		return TeamMember{}, "", ErrLocalUserPassword
	}
	var m TeamMember
	cookie := s.auth.sign(rand.Text())
	hash := sessionHash(cookie)
	expires := time.Now().Add(SessionTTL)
	err = store.IAMTransaction(ctx, func(q db.IAMQueries) error {
		current, _, err := loadIAMSource(ctx, q, source.ID, true)
		if err != nil || !current.Enabled || !current.UpdatedAt.Equal(source.UpdatedAt) {
			return ErrLocalUserPassword
		}
		var iam IAMUser
		err = q.QueryRow(ctx, `SELECT `+iamUserJSON+` FROM iam_users WHERE source_type=$1 AND external_id=$2 AND source_id=$3 FOR UPDATE`, source.SourceType, subject, source.ID).Scan(&iam)
		if errors.Is(err, pgx.ErrNoRows) && source.SourceType == "ldap" {
			err = q.QueryRow(ctx, `SELECT `+iamUserJSON+` FROM iam_users WHERE source_id=$1 AND username=$2 FOR UPDATE`, source.ID, username).Scan(&iam)
		}
		if errors.Is(err, pgx.ErrNoRows) {
			if _, localErr := s.findLocalUserLocked(username); !errors.Is(localErr, pgx.ErrNoRows) {
				return ErrLocalUserPassword
			}
			for _, legacy := range s.members {
				if legacy.Username == username {
					return ErrLocalUserPassword
				}
			}
			err = q.QueryRow(ctx, `INSERT INTO iam_users(username,display_name,email,source_type,source_id,external_id)
   VALUES($1,$2,$3,$4,$5,$6) RETURNING `+iamUserJSON, username, name, email, source.SourceType, source.ID, subject).Scan(&iam)
		}
		if err != nil || iam.Status != "active" {
			return ErrLocalUserPassword
		}
		m = TeamMember{ID: -iam.ID, Username: iam.Username, DisplayName: name, Email: email, Role: RoleViewer, Status: "active", TeamID: iam.TeamID, Department: iam.Department}
		if _, err = q.Exec(ctx, `UPDATE iam_users SET display_name=$2,email=$3,last_login_at=now(),updated_at=now() WHERE id=$1`, iam.ID, name, email); err != nil {
			return err
		}
		if _, err = q.Exec(ctx, `INSERT INTO auth_sessions(token_hash,user_id,username,role,expires_at,iam_user_id) VALUES($1,$2,$3,$4,$5,$6)`, hash, m.ID, m.Username, m.Role, expires, iam.ID); err != nil {
			return err
		}
		return iamTokenAudit(ctx, q, m, "iam.login."+source.SourceType, fmt.Sprint(source.ID), "succeeded", "")
	})
	if err != nil {
		return TeamMember{}, "", err
	}
	s.auth.sessions[hash] = session{memberID: m.ID, username: m.Username, expires: expires}
	return m, cookie, nil
}

func oidcIssuer(cfg IAMSourceConfig) string {
	if cfg.IssuerURL != "" {
		return strings.TrimRight(cfg.IssuerURL, "/")
	}
	return strings.TrimRight(cfg.URL, "/")
}

func secureOIDCURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" {
		return nil, ErrIAMInvalid
	}
	return u, nil
}

func (s *KubeDockService) oidcRequest(ctx context.Context, endpoint string, form url.Values, bearer string, out any) error {
	method := http.MethodGet
	var body io.Reader
	if form != nil {
		method = http.MethodPost
		body = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return ErrIAMProbe
	}
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	transport := s.auth.providers.transport
	if transport == nil {
		transport = iamPublicTransport()
	}
	client := http.Client{Transport: transport, Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return ErrIAMProbe
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return ErrIAMProbe
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, (1<<20)+1))
	if err != nil || len(raw) > 1<<20 || json.Unmarshal(raw, out) != nil {
		return ErrIAMProbe
	}
	return nil
}

func (s *KubeDockService) oidcDiscover(ctx context.Context, cfg IAMSourceConfig) (oidcMetadata, error) {
	issuer := oidcIssuer(cfg)
	origin, err := secureOIDCURL(issuer)
	if err != nil || origin.RawQuery != "" {
		return oidcMetadata{}, ErrIAMInvalid
	}
	state := s.auth.providers
	state.mu.Lock()
	cached := state.metadata[issuer]
	state.mu.Unlock()
	if time.Now().Before(cached.expires) {
		return cached.metadata, nil
	}
	var meta oidcMetadata
	if err = s.oidcRequest(ctx, issuer+"/.well-known/openid-configuration", nil, "", &meta); err != nil {
		return meta, err
	}
	if meta.Issuer != issuer {
		return meta, ErrIAMProbe
	}
	for _, raw := range []string{meta.Authorization, meta.Token, meta.UserInfo} {
		endpoint, err := secureOIDCURL(raw)
		if err != nil || !strings.EqualFold(endpoint.Host, origin.Host) {
			return meta, ErrIAMProbe
		}
	}
	state.mu.Lock()
	if len(state.metadata) >= 256 {
		clear(state.metadata)
	}
	if state.metadata == nil {
		state.metadata = make(map[string]cachedOIDC)
	}
	state.metadata[issuer] = cachedOIDC{meta, time.Now().Add(15 * time.Minute)}
	state.mu.Unlock()
	return meta, nil
}

func (s *KubeDockService) BeginOIDC(ctx context.Context, id int64) (location, binding string, err error) {
	src, cfg, err := s.providerConfig(ctx, id, "oidc")
	if err != nil {
		return "", "", err
	}
	if _, err = secureOIDCURL(cfg.RedirectURI); err != nil || cfg.ClientID == "" {
		return "", "", ErrIAMInvalid
	}
	meta, err := s.oidcDiscover(ctx, cfg)
	if err != nil {
		return "", "", err
	}
	state, binding := rand.Text(), rand.Text()
	// Two independent random strings keep the verifier over the PKCE minimum length.
	verifier := rand.Text() + rand.Text()
	challenge := sha256.Sum256([]byte(verifier))
	p := s.auth.providers
	p.mu.Lock()
	defer p.mu.Unlock()
	now := time.Now()
	for id, item := range p.states {
		if !now.Before(item.expires) {
			delete(p.states, id)
		}
	}
	if len(p.states) >= 10000 {
		return "", "", ErrIAMUnavailable
	}
	if p.states == nil {
		p.states = make(map[string]oidcState)
	}
	p.states[state] = oidcState{id, binding, verifier, src.UpdatedAt, now.Add(5 * time.Minute)}
	u, _ := url.Parse(meta.Authorization)
	q := u.Query()
	q.Set("response_type", "code")
	q.Set("client_id", cfg.ClientID)
	q.Set("redirect_uri", cfg.RedirectURI)
	scopes := cfg.Scopes
	if !slices.Contains(scopes, "openid") {
		scopes = append([]string{"openid"}, scopes...)
	}
	q.Set("scope", strings.Join(scopes, " "))
	q.Set("state", state)
	q.Set("code_challenge_method", "S256")
	q.Set("code_challenge", base64.RawURLEncoding.EncodeToString(challenge[:]))
	u.RawQuery = q.Encode()
	return u.String(), binding, nil
}

func (s *KubeDockService) CompleteOIDC(ctx context.Context, id int64, state, binding, code string) (TeamMember, string, error) {
	p := s.auth.providers
	p.mu.Lock()
	item, ok := p.states[state]
	ok = ok && item.sourceID == id && item.binding == binding && binding != "" && time.Now().Before(item.expires)
	if ok {
		delete(p.states, state)
	}
	p.mu.Unlock()
	if !ok || code == "" {
		return TeamMember{}, "", ErrLocalUserPassword
	}
	src, cfg, err := s.providerConfig(ctx, id, "oidc")
	if err != nil || !src.UpdatedAt.Equal(item.version) {
		return TeamMember{}, "", ErrLocalUserPassword
	}
	meta, err := s.oidcDiscover(ctx, cfg)
	if err != nil {
		return TeamMember{}, "", err
	}
	form := url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {cfg.RedirectURI}, "client_id": {cfg.ClientID}, "code_verifier": {item.verifier}}
	if cfg.ClientSecret != "" {
		form.Set("client_secret", cfg.ClientSecret)
	}
	var token struct {
		Access  string `json:"access_token"`
		IDToken string `json:"id_token"`
		Type    string `json:"token_type"`
	}
	if err = s.oidcRequest(ctx, meta.Token, form, "", &token); err != nil || token.Access == "" || !strings.EqualFold(token.Type, "Bearer") {
		return TeamMember{}, "", ErrIAMProbe
	}
	subject, err := oidcCodeFlowSubject(token.IDToken, meta.Issuer, cfg.ClientID)
	if err != nil {
		return TeamMember{}, "", err
	}
	var info struct {
		Subject string `json:"sub"`
		Name    string `json:"name"`
		Email   string `json:"email"`
	}
	if err = s.oidcRequest(ctx, meta.UserInfo, nil, token.Access, &info); err != nil || info.Subject != subject {
		return TeamMember{}, "", ErrIAMProbe
	}
	digest := sha256.Sum256([]byte(meta.Issuer + "\x00" + info.Subject))
	username := "oidc-" + hex.EncodeToString(digest[:16])
	if info.Name == "" {
		info.Name = username
	}
	return s.externalLogin(ctx, src, info.Subject, username, info.Name, info.Email)
}

// OIDC Core allows the authenticated token endpoint TLS connection to verify
// issuer provenance for an ID token received directly in the code flow.
func oidcCodeFlowSubject(raw, issuer, clientID string) (string, error) {
	parts := strings.Split(raw, ".")
	if len(parts) != 3 {
		return "", ErrIAMProbe
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return "", ErrIAMProbe
	}
	var claims struct {
		Issuer          string          `json:"iss"`
		Subject         string          `json:"sub"`
		Audience        json.RawMessage `json:"aud"`
		AuthorizedParty string          `json:"azp"`
		Expires         int64           `json:"exp"`
		IssuedAt        int64           `json:"iat"`
	}
	now := time.Now()
	if json.Unmarshal(payload, &claims) != nil || claims.Issuer != issuer || claims.Subject == "" || claims.Expires <= now.Unix() ||
		claims.IssuedAt <= 0 || claims.IssuedAt > now.Add(time.Minute).Unix() {
		return "", ErrIAMProbe
	}
	var audience []string
	var single string
	if json.Unmarshal(claims.Audience, &single) == nil {
		audience = []string{single}
	} else if json.Unmarshal(claims.Audience, &audience) != nil {
		return "", ErrIAMProbe
	}
	if !slices.Contains(audience, clientID) || (claims.AuthorizedParty != "" && claims.AuthorizedParty != clientID) || (len(audience) > 1 && claims.AuthorizedParty != clientID) {
		return "", ErrIAMProbe
	}
	return claims.Subject, nil
}
