package service

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/asn1"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/kubedock/kubedock/internal/db"
)

var ErrIAMProbe = errors.New("identity source probe failed")
var ErrIAMSyncRecords = errors.New("identity source requires mock_records or a complete OA/SCIM response")

type IAMIdentitySource struct {
	ID                 int64           `json:"id"`
	Name               string          `json:"name"`
	SourceType         string          `json:"source_type"`
	Enabled            bool            `json:"enabled"`
	Configured         bool            `json:"configured"`
	SyncCron           string          `json:"sync_cron"`
	AutoDisableMissing bool            `json:"auto_disable_missing"`
	LastSyncAt         *time.Time      `json:"last_sync_at"`
	LastSyncStatus     string          `json:"last_sync_status"`
	LastSyncSummary    json.RawMessage `json:"last_sync_summary"`
	CreatedAt          time.Time       `json:"created_at"`
	UpdatedAt          time.Time       `json:"updated_at"`
}

type IAMSourceInput struct {
	Name               string           `json:"name"`
	SourceType         string           `json:"source_type"`
	Enabled            *bool            `json:"enabled"`
	Config             *IAMSourceConfig `json:"config"`
	SyncCron           string           `json:"sync_cron"`
	AutoDisableMissing bool             `json:"auto_disable_missing"`
}

type IAMSourceConfig struct {
	IssuerURL      string   `json:"issuer_url,omitempty"`
	RedirectURI    string   `json:"redirect_uri,omitempty"`
	Scopes         []string `json:"scopes,omitempty"`
	Host           string   `json:"host,omitempty"`
	Port           string   `json:"port,omitempty"`
	UseTLS         bool     `json:"use_tls,omitempty"`
	BaseDN         string   `json:"base_dn,omitempty"`
	UserFilter     string   `json:"user_filter,omitempty"`
	UserDNTemplate string   `json:"user_dn_template,omitempty"`
	Provider       string   `json:"provider,omitempty"`
	SyncURL        string   `json:"sync_url,omitempty"`
	URL            string   `json:"url,omitempty"`
	BindDN         string   `json:"bind_dn,omitempty"`
	Password       string   `json:"password,omitempty"`
	Token          string   `json:"token,omitempty"`
	ClientID       string   `json:"client_id,omitempty"`
	ClientSecret   string   `json:"client_secret,omitempty"`
}

const iamSourceJSON = "(to_jsonb(iam_identity_sources) - 'config_encrypted') || jsonb_build_object('configured', config_encrypted <> '')"

func (s *KubeDockService) ListIAMSources(ctx context.Context) ([]IAMIdentitySource, error) {
	store, err := s.iamStore(ctx)
	if err != nil {
		return nil, err
	}
	return iamList[IAMIdentitySource](ctx, store.IAMQueries(), "SELECT "+iamSourceJSON+" FROM iam_identity_sources ORDER BY id")
}

func (s *KubeDockService) SaveIAMSource(ctx context.Context, id int64, in IAMSourceInput) (IAMIdentitySource, error) {
	var result IAMIdentitySource
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		return result, ErrIAMInvalid
	}
	if id == 0 || in.SourceType != "" {
		switch in.SourceType {
		case "local", "ldap", "oa_sync", "oidc":
		default:
			return result, ErrIAMInvalid
		}
	}
	var encrypted *string
	if in.Config != nil {
		config, err := s.sealIAMConfig(in.Config)
		if err != nil {
			return result, err
		}
		encrypted = &config
	}
	store, err := s.iamStore(ctx)
	if err != nil {
		return result, err
	}
	if id == 0 {
		err = store.IAMQueries().QueryRow(ctx, `INSERT INTO iam_identity_sources(name,source_type,enabled,config_encrypted,sync_cron,auto_disable_missing)
   VALUES($1,$2,coalesce($3,true),coalesce($4,''),$5,$6) RETURNING `+iamSourceJSON,
			in.Name, in.SourceType, in.Enabled, encrypted, in.SyncCron, in.AutoDisableMissing).Scan(&result)
	} else {
		err = store.IAMQueries().QueryRow(ctx, `UPDATE iam_identity_sources SET name=$2, enabled=coalesce($3,enabled),
   config_encrypted=coalesce($4,config_encrypted),sync_cron=$5,auto_disable_missing=$6,updated_at=clock_timestamp()
   WHERE id=$1 AND ($7='' OR source_type=$7) RETURNING `+iamSourceJSON,
			id, in.Name, in.Enabled, encrypted, in.SyncCron, in.AutoDisableMissing, in.SourceType).Scan(&result)
	}
	return result, iamError(err)
}

func (s *KubeDockService) sealIAMConfig(cfg *IAMSourceConfig) (string, error) {
	if (cfg.Password != "" || cfg.Token != "" || cfg.ClientSecret != "") && len(os.Getenv("KUBEDOCK_SECRET_KEY")) < 32 {
		return "", fmt.Errorf("%w: identity source credentials require KUBEDOCK_SECRET_KEY of at least 32 bytes", ErrIAMInvalid)
	}
	aead, err := s.snapshotCipher()
	if err != nil {
		return "", err
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(aead.Seal(nil, nil, raw, []byte("kubedock/iam/identity-source/v1"))), nil
}

func (s *KubeDockService) openIAMConfig(ciphertext string) (IAMSourceConfig, error) {
	var cfg IAMSourceConfig
	if ciphertext == "" {
		return cfg, nil
	}
	aead, err := s.snapshotCipher()
	if err != nil {
		return cfg, err
	}
	sealed, err := base64.StdEncoding.DecodeString(ciphertext)
	if err != nil {
		return cfg, ErrIAMProbe
	}
	raw, err := aead.Open(nil, nil, sealed, []byte("kubedock/iam/identity-source/v1"))
	if err != nil {
		return cfg, ErrIAMProbe
	}
	err = json.Unmarshal(raw, &cfg)
	return cfg, err
}

func (s *KubeDockService) DeleteIAMSource(ctx context.Context, id int64) error {
	store, err := s.iamStore(ctx)
	if err != nil {
		return err
	}
	tag, err := store.IAMQueries().Exec(ctx, "DELETE FROM iam_identity_sources WHERE id=$1", id)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrIAMNotFound
	}
	return iamError(err)
}

func loadIAMSource(ctx context.Context, q db.IAMQueries, id int64, lock bool) (IAMIdentitySource, string, error) {
	stmt := "SELECT " + iamSourceJSON + ",config_encrypted FROM iam_identity_sources WHERE id=$1"
	if lock {
		stmt += " FOR UPDATE"
	}
	var src IAMIdentitySource
	var ciphertext string
	err := q.QueryRow(ctx, stmt, id).Scan(&src, &ciphertext)
	return src, ciphertext, iamError(err)
}

func (s *KubeDockService) TestIAMSource(ctx context.Context, id int64) error {
	store, err := s.iamStore(ctx)
	if err != nil {
		return err
	}
	src, encrypted, err := loadIAMSource(ctx, store.IAMQueries(), id, false)
	if err != nil {
		return err
	}
	cfg, err := s.openIAMConfig(encrypted)
	if err != nil {
		return err
	}
	switch src.SourceType {
	case "local":
		return nil
	case "ldap":
		return probeIAMLDAP(ctx, cfg)
	case "oa_sync":
		endpoint := cfg.SyncURL
		if endpoint == "" {
			endpoint = cfg.URL
		}
		_, err = fetchIAMHTTP(ctx, endpoint, cfg.Token)
	case "oidc":
		issuer, parseErr := url.Parse(oidcIssuer(cfg))
		if parseErr != nil || issuer.Scheme != "https" || issuer.RawQuery != "" || issuer.Fragment != "" {
			return ErrIAMInvalid
		}
		raw, fetchErr := fetchIAMHTTP(ctx, issuer.String()+"/.well-known/openid-configuration", "")
		if fetchErr != nil {
			return fetchErr
		}
		var meta struct {
			Issuer string `json:"issuer"`
			JWKS   string `json:"jwks_uri"`
		}
		if json.Unmarshal(raw, &meta) != nil || meta.Issuer != issuer.String() || meta.JWKS == "" {
			return fmt.Errorf("%w: invalid OIDC discovery document", ErrIAMProbe)
		}
	}
	return err
}

var iamReservedNetworks = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"), netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"), netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"), netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("2001:db8::/32"), netip.MustParsePrefix("2001::/23"),
	netip.MustParsePrefix("2002::/16"), netip.MustParsePrefix("64:ff9b::/96"),
	netip.MustParsePrefix("64:ff9b:1::/48"),
}

func iamPublicIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.Zone() != "" {
		return false
	}
	for _, prefix := range iamReservedNetworks {
		if prefix.Contains(ip) {
			return false
		}
	}
	return ip.Is4() || netip.MustParsePrefix("2000::/3").Contains(ip)
}

func fetchIAMHTTP(ctx context.Context, endpoint, token string) ([]byte, error) {
	u, err := url.Parse(endpoint)
	if err != nil || u.User != nil || u.Hostname() == "" || u.Fragment != "" || (u.Scheme != "https" && (u.Scheme != "http" || token != "")) {
		return nil, ErrIAMInvalid
	}
	transport := iamPublicTransport()
	client := http.Client{Transport: transport, Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, ErrIAMInvalid
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	req.Header.Set("Accept", "application/scim+json, application/json")
	res, err := client.Do(req)
	if err != nil {
		return nil, ErrIAMProbe
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return nil, fmt.Errorf("%w: HTTP %d", ErrIAMProbe, res.StatusCode)
	}
	const limit = 4 << 20
	raw, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || len(raw) > limit {
		return nil, ErrIAMProbe
	}
	return raw, nil
}

func probeIAMLDAP(ctx context.Context, cfg IAMSourceConfig) error {
	return bindIAMLDAP(ctx, cfg, nil)
}

func ldapEndpointURL(cfg IAMSourceConfig) string {
	if raw := strings.TrimSpace(cfg.URL); raw != "" {
		return raw
	}
	host := strings.TrimSpace(cfg.Host)
	if host == "" {
		return ""
	}
	if strings.Contains(host, "://") {
		return host
	}
	scheme := "ldap"
	port := strings.TrimSpace(cfg.Port)
	if cfg.UseTLS {
		scheme = "ldaps"
	}
	if port == "" {
		if cfg.UseTLS {
			port = "636"
		} else {
			port = "389"
		}
	}
	return scheme + "://" + net.JoinHostPort(host, port)
}

func bindIAMLDAP(ctx context.Context, cfg IAMSourceConfig, dial ldapDial) error {
	endpoint, err := url.Parse(ldapEndpointURL(cfg))
	if err != nil || endpoint.Hostname() == "" || endpoint.User != nil || endpoint.RawQuery != "" || endpoint.Fragment != "" ||
		(endpoint.Path != "" && endpoint.Path != "/") || (endpoint.Scheme != "ldap" && endpoint.Scheme != "ldaps") {
		return ErrIAMInvalid
	}
	if (cfg.BindDN == "") != (cfg.Password == "") || (endpoint.Scheme == "ldap" && cfg.Password != "" && dial == nil) {
		return fmt.Errorf("%w: credentialed LDAP Bind requires LDAPS and both Bind DN and password", ErrIAMInvalid)
	}
	port := endpoint.Port()
	if port == "" {
		port = "389"
		if endpoint.Scheme == "ldaps" {
			port = "636"
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	d := net.Dialer{}
	addr := net.JoinHostPort(endpoint.Hostname(), port)
	var conn net.Conn
	if dial != nil {
		conn, err = dial(ctx, "tcp", addr)
	} else if endpoint.Scheme == "ldaps" {
		dialer := tls.Dialer{NetDialer: &d, Config: &tls.Config{ServerName: endpoint.Hostname(), MinVersion: tls.VersionTLS12}}
		conn, err = dialer.DialContext(ctx, "tcp", addr)
	} else {
		conn, err = d.DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return fmt.Errorf("%w: LDAP connection failed", ErrIAMProbe)
	}
	defer conn.Close()
	deadline, _ := ctx.Deadline()
	_ = conn.SetDeadline(deadline)
	body, err := asn1.Marshal(struct {
		Version int
		Name    []byte
		Auth    asn1.RawValue
	}{
		3, []byte(cfg.BindDN), asn1.RawValue{Class: 2, Tag: 0, Bytes: []byte(cfg.Password)}})
	if err != nil {
		return ErrIAMProbe
	}
	var sequence asn1.RawValue
	if _, err = asn1.Unmarshal(body, &sequence); err != nil {
		return ErrIAMProbe
	}
	packet, err := asn1.Marshal(struct {
		ID int
		Op asn1.RawValue
	}{1, asn1.RawValue{Class: 1, Tag: 0, IsCompound: true, Bytes: sequence.Bytes}})
	if err != nil {
		return ErrIAMProbe
	}
	if _, err = io.Copy(conn, bytes.NewReader(packet)); err != nil {
		return ErrIAMProbe
	}
	// Read the definite-length BER frame without waiting for the server to close.
	var header [2]byte
	if _, err = io.ReadFull(conn, header[:]); err != nil || header[0] != 0x30 {
		return ErrIAMProbe
	}
	size := int(header[1])
	if size >= 128 {
		count := size & 127
		if count < 1 || count > 2 {
			return ErrIAMProbe
		}
		octets := make([]byte, count)
		if _, err = io.ReadFull(conn, octets); err != nil {
			return ErrIAMProbe
		}
		size = 0
		for _, octet := range octets {
			size = (size << 8) | int(octet)
		}
	}
	response := make([]byte, size)
	if _, err = io.ReadFull(conn, response); err != nil {
		return ErrIAMProbe
	}
	var id int
	rest, err := asn1.Unmarshal(response, &id)
	if err != nil || id != 1 {
		return ErrIAMProbe
	}
	var op asn1.RawValue
	if _, err = asn1.Unmarshal(rest, &op); err != nil || op.Class != 1 || op.Tag != 1 {
		return ErrIAMProbe
	}
	var code asn1.Enumerated
	if _, err = asn1.Unmarshal(op.Bytes, &code); err != nil {
		return ErrIAMProbe
	}
	if code != 0 {
		return fmt.Errorf("%w: LDAP Bind result %d", ErrIAMProbe, code)
	}
	return nil
}

type IAMSyncRecord struct {
	ExternalID  string `json:"external_id"`
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
	Email       string `json:"email"`
	Department  string `json:"department"`
	Status      string `json:"status"`
}

type IAMSyncInput struct {
	scheduled   *IAMIdentitySource
	DryRun      bool             `json:"dry_run"`
	MockRecords *[]IAMSyncRecord `json:"mock_records"`
}

type IAMSyncChange struct {
	Before *IAMSyncRecord `json:"before,omitempty"`
	After  IAMSyncRecord  `json:"after"`
}

type IAMSyncDiff struct {
	Added    []IAMSyncChange `json:"added"`
	Updated  []IAMSyncChange `json:"updated"`
	Disabled []IAMSyncChange `json:"disabled"`
}

type IAMSyncLog struct {
	ID            int64       `json:"id"`
	SourceID      int64       `json:"source_id"`
	Mode          string      `json:"mode"`
	AddedCount    int         `json:"added_count"`
	UpdatedCount  int         `json:"updated_count"`
	DisabledCount int         `json:"disabled_count"`
	Status        string      `json:"status"`
	Detail        IAMSyncDiff `json:"detail_json"`
	CreatedAt     time.Time   `json:"created_at"`
}

func (s *KubeDockService) ListIAMSyncLogs(ctx context.Context, id int64) ([]IAMSyncLog, error) {
	store, err := s.iamStore(ctx)
	if err != nil {
		return nil, err
	}
	q := store.IAMQueries()
	if _, _, err = loadIAMSource(ctx, q, id, false); err != nil {
		return nil, err
	}
	return iamList[IAMSyncLog](ctx, q, "SELECT to_jsonb(iam_sync_logs) FROM iam_sync_logs WHERE source_id=$1 ORDER BY id DESC LIMIT 100", id)
}

func (s *KubeDockService) SyncIAMSource(ctx context.Context, id int64, in IAMSyncInput, actor string) (_ IAMSyncDiff, resultErr error) {
	store, err := s.iamStore(ctx)
	if err != nil {
		return IAMSyncDiff{}, err
	}
	src, encrypted, err := loadIAMSource(ctx, store.IAMQueries(), id, false)
	if err != nil {
		return IAMSyncDiff{}, err
	}
	if src.SourceType == "local" || !src.Enabled {
		return IAMSyncDiff{}, ErrIAMInvalid
	}
	if !in.DryRun {
		defer func() {
			if resultErr != nil && !(in.scheduled != nil && errors.Is(resultErr, ErrIAMConflict)) {
				s.recordIAMSyncFailure(ctx, store, src, actor)
			}
		}()
	}
	var records []IAMSyncRecord
	if in.MockRecords != nil {
		records = *in.MockRecords
	} else {
		cfg, err := s.openIAMConfig(encrypted)
		if err != nil {
			return IAMSyncDiff{}, err
		}
		endpoint := cfg.SyncURL
		if endpoint == "" && src.SourceType == "oa_sync" {
			endpoint = cfg.URL
		}
		if endpoint == "" {
			return IAMSyncDiff{}, ErrIAMSyncRecords
		}
		raw, err := fetchIAMHTTP(ctx, endpoint, cfg.Token)
		if err != nil {
			return IAMSyncDiff{}, err
		}
		records, err = parseIAMRemoteRecords(raw)
		if err != nil {
			return IAMSyncDiff{}, err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var diff IAMSyncDiff
	err = store.IAMTransaction(ctx, func(q db.IAMQueries) error {
		current, _, err := loadIAMSource(ctx, q, id, true)
		if err != nil {
			return err
		}
		if !current.UpdatedAt.Equal(src.UpdatedAt) || !current.Enabled ||
			(in.scheduled != nil && (!current.UpdatedAt.Equal(in.scheduled.UpdatedAt) || !sameIAMSyncTime(current.LastSyncAt, in.scheduled.LastSyncAt))) {
			return ErrIAMConflict
		}
		users, err := iamList[iamSyncUser](ctx, q, "SELECT "+iamUserJSON+" || jsonb_build_object('source_id',source_id) FROM iam_users ORDER BY id")
		if err != nil {
			return err
		}
		diff, err = planIAMSync(current, users, records)
		if err != nil || in.DryRun {
			return err
		}
		if err = applyIAMSync(ctx, q, current, diff); err != nil {
			return err
		}
		counts := map[string]int{"added": len(diff.Added), "updated": len(diff.Updated), "disabled": len(diff.Disabled)}
		if _, err = q.Exec(ctx, `UPDATE iam_identity_sources SET last_sync_at=now(),last_sync_status='succeeded',last_sync_summary=$2 WHERE id=$1`, id, counts); err != nil {
			return err
		}
		if _, err = q.Exec(ctx, `INSERT INTO iam_sync_logs(source_id,mode,added_count,updated_count,disabled_count,status,detail_json)
   VALUES($1,'apply',$2,$3,$4,'succeeded',$5)`, id, counts["added"], counts["updated"], counts["disabled"], diff); err != nil {
			return err
		}
		_, err = q.Exec(ctx, `INSERT INTO audit_logs(actor,role,action,resource,status,detail)
   VALUES($1,'platform_admin','iam.source.sync',$2,'succeeded',$3)`, actor, strconv.FormatInt(id, 10),
			fmt.Sprintf("added=%d updated=%d disabled=%d", counts["added"], counts["updated"], counts["disabled"]))
		return err
	})
	if err == nil && !in.DryRun {
		for _, change := range append(append([]IAMSyncChange{}, diff.Updated...), diff.Disabled...) {
			if change.Before != nil && (change.After.Status != "active" || change.Before.Username != change.After.Username) {
				s.revokeIAMMemoryLocked(change.Before.Username)
			}
		}
	}
	return diff, iamError(err)
}

func (s *KubeDockService) recordIAMSyncFailure(ctx context.Context, store iamStore, source IAMIdentitySource, actor string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	_ = store.IAMTransaction(ctx, func(q db.IAMQueries) error {
		_, err := q.Exec(ctx, `INSERT INTO iam_sync_logs(source_id,mode,added_count,updated_count,disabled_count,status,detail_json)
		 VALUES($1,'apply',0,0,0,'failed','{"added":[],"updated":[],"disabled":[]}')`, source.ID)
		if err != nil {
			return err
		}
		_, err = q.Exec(ctx, `UPDATE iam_identity_sources SET last_sync_at=now(),last_sync_status='failed',last_sync_summary=NULL
		 WHERE id=$1 AND updated_at=$2`, source.ID, source.UpdatedAt)
		if err != nil {
			return err
		}
		_, err = q.Exec(ctx, `INSERT INTO audit_logs(actor,role,action,resource,status,detail)
		 VALUES($1,'platform_admin','iam.source.sync',$2,'failed','sync did not apply')`, actor, strconv.FormatInt(source.ID, 10))
		return err
	})
}

type iamSyncUser struct {
	IAMUser
	SourceID *int64 `json:"source_id"`
}

func planIAMSync(src IAMIdentitySource, users []iamSyncUser, records []IAMSyncRecord) (IAMSyncDiff, error) {
	diff := IAMSyncDiff{Added: []IAMSyncChange{}, Updated: []IAMSyncChange{}, Disabled: []IAMSyncChange{}}
	external := map[string]iamSyncUser{}
	usernames := map[string]iamSyncUser{}
	for _, u := range users {
		usernames[u.Username] = u
		if u.SourceType == src.SourceType && u.ExternalID != nil {
			external[*u.ExternalID] = u
		}
	}
	seen := map[string]bool{}
	names := map[string]bool{}
	for _, record := range records {
		if record.ExternalID == "" || record.Username == "" || len(record.Username) > 128 || strings.ContainsAny(record.Username, " /\\\t\r\n") ||
			seen[record.ExternalID] || names[record.Username] {
			return diff, ErrIAMInvalid
		}
		seen[record.ExternalID] = true
		names[record.Username] = true
		old, exists := external[record.ExternalID]
		if exists && (old.SourceID == nil || *old.SourceID != src.ID) {
			return diff, ErrIAMConflict
		}
		if existing, ok := usernames[record.Username]; ok && existing.ID != old.ID {
			return diff, ErrIAMConflict
		}
		if record.Status == "" {
			record.Status = "active"
		}
		if !validIAMStatus(record.Status) {
			return diff, ErrIAMInvalid
		}
		if record.DisplayName == "" {
			record.DisplayName = record.Username
		}
		if !exists {
			diff.Added = append(diff.Added, IAMSyncChange{After: record})
			continue
		}
		before := iamRecord(old.IAMUser)
		if before == record {
			continue
		}
		change := IAMSyncChange{Before: &before, After: record}
		if before.Status == "active" && record.Status != "active" {
			diff.Disabled = append(diff.Disabled, change)
		} else {
			diff.Updated = append(diff.Updated, change)
		}
	}
	if src.AutoDisableMissing {
		for _, u := range users {
			if u.SourceID == nil || *u.SourceID != src.ID || u.ExternalID == nil || seen[*u.ExternalID] || u.Status != "active" {
				continue
			}
			before := iamRecord(u.IAMUser)
			after := before
			after.Status = "disabled"
			diff.Disabled = append(diff.Disabled, IAMSyncChange{Before: &before, After: after})
		}
	}
	return diff, nil
}

func iamRecord(u IAMUser) IAMSyncRecord {
	return IAMSyncRecord{ExternalID: *u.ExternalID, Username: u.Username, DisplayName: u.DisplayName, Email: u.Email, Department: u.Department, Status: u.Status}
}

func applyIAMSync(ctx context.Context, q db.IAMQueries, src IAMIdentitySource, diff IAMSyncDiff) error {
	for _, change := range diff.Added {
		r := change.After
		if _, err := q.Exec(ctx, `INSERT INTO iam_users(username,display_name,email,department,status,source_type,source_id,external_id)
   VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, r.Username, r.DisplayName, r.Email, r.Department, r.Status, src.SourceType, src.ID, r.ExternalID); err != nil {
			return err
		}
	}
	for _, group := range [][]IAMSyncChange{diff.Updated, diff.Disabled} {
		for _, change := range group {
			r := change.After
			var id int64
			if err := q.QueryRow(ctx, `UPDATE iam_users SET username=$1,display_name=$2,email=$3,department=$4,status=$5,updated_at=now()
    WHERE source_id=$6 AND external_id=$7 RETURNING id`, r.Username, r.DisplayName, r.Email, r.Department, r.Status, src.ID, r.ExternalID).Scan(&id); err != nil {
				return err
			}
			if r.Status != "active" || change.Before.Username != r.Username {
				if err := revokeIAMSessions(ctx, q, id); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func parseIAMRemoteRecords(raw []byte) ([]IAMSyncRecord, error) {
	var records []IAMSyncRecord
	if json.Unmarshal(raw, &records) == nil && records != nil {
		return records, nil
	}
	var page struct {
		Total     *int `json:"totalResults"`
		Start     int  `json:"startIndex"`
		Resources []struct {
			ID          string `json:"id"`
			UserName    string `json:"userName"`
			DisplayName string `json:"displayName"`
			Active      *bool  `json:"active"`
			Emails      []struct {
				Value   string `json:"value"`
				Primary bool   `json:"primary"`
			} `json:"emails"`
			Enterprise struct {
				Department string `json:"department"`
			} `json:"urn:ietf:params:scim:schemas:extension:enterprise:2.0:User"`
		} `json:"Resources"`
	}
	if json.Unmarshal(raw, &page) != nil || page.Resources == nil || page.Total == nil || *page.Total != len(page.Resources) || page.Start > 1 {
		return nil, ErrIAMSyncRecords
	}
	for _, u := range page.Resources {
		r := IAMSyncRecord{ExternalID: u.ID, Username: u.UserName, DisplayName: u.DisplayName, Department: u.Enterprise.Department}
		if u.Active != nil && !*u.Active {
			r.Status = "disabled"
		}
		for _, email := range u.Emails {
			if r.Email == "" || email.Primary {
				r.Email = email.Value
			}
			if email.Primary {
				break
			}
		}
		records = append(records, r)
	}
	return records, nil
}

func iamPublicTransport() *http.Transport {
	return &http.Transport{
		DisableKeepAlives: true,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, ErrIAMProbe
			}
			ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
			if err != nil || len(ips) == 0 {
				return nil, ErrIAMProbe
			}
			for _, ip := range ips {
				if !iamPublicIP(ip) {
					return nil, ErrIAMProbe
				}
			}
			dialer := net.Dialer{Timeout: 4 * time.Second}
			for _, ip := range ips {
				conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
				if err == nil {
					return conn, nil
				}
			}
			return nil, ErrIAMProbe
		},
	}
}
