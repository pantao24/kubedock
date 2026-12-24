package registry

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/go-containerregistry/pkg/authn"
	"github.com/google/go-containerregistry/pkg/name"
	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/remote"
	"github.com/google/go-containerregistry/pkg/v1/remote/transport"
)

const (
	VendorGHCR       = "ghcr"
	VendorHarbor     = "harbor"
	VendorDockerHub  = "dockerhub"
	VendorAliyunACR  = "aliyun_acr"
	VendorTencentTCR = "tencent_tcr"
	VendorGeneric    = "generic"

	defaultTagLimit    = 15
	defaultConcurrency = 4
	defaultHTTPTimeout = 20 * time.Second
)

// ErrCatalogUnsupported indicates that the target registry restricts or disables
// the OCI V2 /v2/_catalog endpoint (common on cloud registries like GHCR, Docker Hub, ACR, TCR).
var ErrCatalogUnsupported = errors.New("registry catalog endpoint unsupported or restricted")

// Config describes connection and authentication parameters for an OCI V2 container registry.
type Config struct {
	Vendor    string `json:"vendor"`
	Endpoint  string `json:"endpoint"`
	Namespace string `json:"namespace"`
	Username  string `json:"username"`
	Password  string `json:"password,omitempty"`
	Insecure  bool   `json:"insecure"`
}

// RepoItem represents a repository discovered in a registry.
type RepoItem struct {
	Name     string `json:"name"`
	FullName string `json:"full_name"`
	Vendor   string `json:"vendor"`
}

// TagInfo holds OCI manifest and config metadata for a container image tag.
type TagInfo struct {
	Tag       string     `json:"tag"`
	FullImage string     `json:"full_image"`
	Digest    string     `json:"digest"`
	MediaType string     `json:"media_type"`
	SizeBytes int64      `json:"size_bytes"`
	Platforms []string   `json:"platforms"`
	CreatedAt *time.Time `json:"created_at,omitempty"`
}

// TestConnectionResult reports the outcome of an OCI V2 /v2/ connectivity and auth probe.
type TestConnectionResult struct {
	OK         bool     `json:"ok"`
	LatencyMS  int64    `json:"latency_ms"`
	APIVersion string   `json:"api_version"`
	Message    string   `json:"message"`
	Details    []string `json:"details"`
}

// Provider defines the vendor-agnostic OCI registry operations used by KubeDock.
type Provider interface {
	TestConnection(ctx context.Context, cfg Config) (*TestConnectionResult, error)
	ListRepositories(ctx context.Context, cfg Config, namespace string) ([]RepoItem, error)
	ListTags(ctx context.Context, cfg Config, repository string, limit int) ([]TagInfo, error)
	InspectImage(ctx context.Context, cfg Config, imageRef string) (*TagInfo, error)
	DockerConfigJSON(cfg Config) ([]byte, error)
}

// OCIProvider implements Provider against standard OCI Distribution V2 registries
// using go-containerregistry, with vendor-specific catalog adapters where available.
type OCIProvider struct {
	// BaseTransport optionally overrides the underlying HTTP RoundTripper.
	BaseTransport http.RoundTripper
	// Concurrency bounds concurrent tag inspections in ListTags (default 4).
	Concurrency int
	// Timeout sets the default per-request timeout when ctx has no deadline (default 20s).
	Timeout time.Duration
}

// NewOCIProvider creates a new OCIProvider with default transport, timeout, and concurrency settings.
func NewOCIProvider() *OCIProvider {
	return &OCIProvider{
		Concurrency: defaultConcurrency,
		Timeout:     defaultHTTPTimeout,
	}
}

var _ Provider = (*OCIProvider)(nil)

type parsedEndpoint struct {
	vendor        string
	host          string
	scheme        string
	plainHTTP     bool
	insecureTLS   bool
	dockerConfigK string
}

func normalizeVendor(vendor string) string {
	v := strings.ToLower(strings.TrimSpace(vendor))
	switch v {
	case VendorGHCR, VendorHarbor, VendorDockerHub, VendorAliyunACR, VendorTencentTCR, VendorGeneric:
		return v
	case "":
		return VendorGeneric
	default:
		return v
	}
}

func isDockerHubHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	return h == "docker.io" || h == "index.docker.io" || h == "registry-1.docker.io" || h == "hub.docker.com"
}

func parseEndpoint(cfg Config) (parsedEndpoint, error) {
	vendor := normalizeVendor(cfg.Vendor)
	raw := strings.TrimSpace(cfg.Endpoint)

	if raw == "" {
		switch vendor {
		case VendorDockerHub:
			raw = "https://index.docker.io"
		case VendorGHCR:
			raw = "https://ghcr.io"
		default:
			return parsedEndpoint{}, errors.New("registry endpoint is required")
		}
	}

	explicit := strings.Contains(raw, "://")
	if !explicit {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.HasSuffix(u.Host, ":") || strings.Contains(u.Host, "%") {
		return parsedEndpoint{}, errors.New("invalid registry endpoint: expected host[:port] with optional http(s) scheme")
	}
	if port := u.Port(); port != "" {
		n, err := strconv.ParseUint(port, 10, 16)
		if err != nil || n == 0 {
			return parsedEndpoint{}, errors.New("invalid registry port")
		}
	}
	host := strings.ToLower(u.Host)
	scheme := u.Scheme
	if !explicit {
		scheme = ""
	}
	if scheme == "http" && !cfg.Insecure && !isLocalHost(host) {
		return parsedEndpoint{}, errors.New("insecure HTTP registry requires explicit opt-in")
	}
	if strings.EqualFold(host, "hub.docker.com") || strings.EqualFold(host, "docker.io") {
		host = "index.docker.io"
	}

	plainHTTP := false
	insecureTLS := false
	switch scheme {
	case "http":
		plainHTTP = true
	case "https":
		insecureTLS = cfg.Insecure
	default:
		if cfg.Insecure || isLocalHost(host) {
			plainHTTP = true
			scheme = "http"
			insecureTLS = cfg.Insecure
		} else {
			scheme = "https"
		}
	}

	dockerKey := host
	if isDockerHubHost(host) {
		dockerKey = "https://index.docker.io/v1/"
	}

	return parsedEndpoint{
		vendor:        vendor,
		host:          host,
		scheme:        scheme,
		plainHTTP:     plainHTTP,
		insecureTLS:   insecureTLS,
		dockerConfigK: dockerKey,
	}, nil
}

func isLocalHost(host string) bool {
	h := strings.ToLower(host)
	return h == "host.internal" || strings.HasPrefix(h, "host.internal:") ||
		h == "host.docker.internal" || strings.HasPrefix(h, "host.docker.internal:") ||
		h == "localhost" ||
		strings.HasPrefix(h, "localhost:") ||
		h == "127.0.0.1" ||
		strings.HasPrefix(h, "127.0.0.1:") ||
		h == "[::1]" ||
		strings.HasPrefix(h, "[::1]:")
}

func (p *OCIProvider) nameOptions(ep parsedEndpoint) []name.Option {
	if ep.plainHTTP {
		return []name.Option{name.Insecure}
	}
	return nil
}

func (p *OCIProvider) authenticator(cfg Config) authn.Authenticator {
	if cfg.Username != "" || cfg.Password != "" {
		return &authn.Basic{
			Username: cfg.Username,
			Password: cfg.Password,
		}
	}
	return authn.Anonymous
}

func ValidateEndpoint(cfg Config) error {
	_, err := parseEndpoint(cfg)
	return err
}

type registryTransport struct {
	base http.RoundTripper
	ep   parsedEndpoint
}

func (t registryTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	// go-containerregistry may try HTTP for private addresses independently of cfg.Insecure.
	if r.URL.Scheme != "https" && !(t.ep.plainHTTP && r.URL.Host == t.ep.host) {
		return nil, errors.New("registry transport refused insecure request")
	}
	if r.Header.Get("Authorization") != "" && r.URL.Host != t.ep.host && !(isDockerHubHost(t.ep.host) && r.URL.Host == "auth.docker.io") {
		return nil, errors.New("registry credential host mismatch")
	}
	return t.base.RoundTrip(r)
}

func (p *OCIProvider) roundTripper(ep parsedEndpoint) http.RoundTripper {
	return registryTransport{base: p.baseTransport(ep), ep: ep}
}
func (p *OCIProvider) baseTransport(ep parsedEndpoint) http.RoundTripper {
	if p.BaseTransport != nil {
		return p.BaseTransport
	}
	if base, ok := http.DefaultTransport.(*http.Transport); ok {
		cloned := base.Clone()
		if ep.insecureTLS {
			if cloned.TLSClientConfig == nil {
				cloned.TLSClientConfig = &tls.Config{}
			}
			cloned.TLSClientConfig.InsecureSkipVerify = true //nolint:gosec // Explicitly requested by user via Config.Insecure
		}
		return cloned
	}
	return http.DefaultTransport
}

func (p *OCIProvider) withDefaultTimeout(ctx context.Context) (context.Context, context.CancelFunc) {
	if _, hasDeadline := ctx.Deadline(); hasDeadline {
		return ctx, func() {}
	}
	timeout := p.Timeout
	if timeout <= 0 {
		timeout = defaultHTTPTimeout
	}
	return context.WithTimeout(ctx, timeout)
}

func (p *OCIProvider) remoteOptions(ctx context.Context, cfg Config, ep parsedEndpoint) []remote.Option {
	return []remote.Option{
		remote.WithContext(ctx),
		remote.WithAuth(p.authenticator(cfg)),
		remote.WithTransport(p.roundTripper(ep)),
	}
}

func (p *OCIProvider) concurrency() int {
	if p.Concurrency > 0 {
		return p.Concurrency
	}
	return defaultConcurrency
}

func sanitizeError(err error, cfg Config) error {
	if err == nil {
		return nil
	}
	msg := RedactCredentials(err.Error(), cfg)
	if msg != err.Error() {
		return errors.New(msg)
	}
	return err
}

// TestConnection performs a real OCI V2 /v2/ ping and auth negotiation against the registry.
func (p *OCIProvider) TestConnection(ctx context.Context, cfg Config) (*TestConnectionResult, error) {
	start := time.Now()

	ep, err := parseEndpoint(cfg)
	if err != nil {
		return &TestConnectionResult{
			OK:      false,
			Message: fmt.Sprintf("Invalid registry configuration: %v", err),
		}, err
	}

	ctx, cancel := p.withDefaultTimeout(ctx)
	defer cancel()

	reg, err := name.NewRegistry(ep.host, p.nameOptions(ep)...)
	if err != nil {
		safeErr := sanitizeError(err, cfg)
		return &TestConnectionResult{
			OK:        false,
			LatencyMS: time.Since(start).Milliseconds(),
			Message:   fmt.Sprintf("Invalid registry host: %v", safeErr),
		}, safeErr
	}

	auth := p.authenticator(cfg)
	baseRT := p.roundTripper(ep)

	authMode := "anonymous"
	if cfg.Username != "" || cfg.Password != "" {
		authMode = "authenticated"
	}

	details := []string{
		fmt.Sprintf("endpoint=%s://%s", ep.scheme, ep.host),
		fmt.Sprintf("vendor=%s", ep.vendor),
		fmt.Sprintf("auth=%s", authMode),
	}

	authedRT, err := transport.NewWithContext(ctx, reg, auth, baseRT, nil)
	if err != nil {
		safeErr := sanitizeError(err, cfg)
		details = append(details, fmt.Sprintf("handshake_error=%v", safeErr))
		return &TestConnectionResult{
			OK:        false,
			LatencyMS: time.Since(start).Milliseconds(),
			Message:   fmt.Sprintf("OCI V2 handshake failed: %v", safeErr),
			Details:   details,
		}, safeErr
	}

	v2URL := fmt.Sprintf("%s://%s/v2/", reg.Scheme(), reg.RegistryStr())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, v2URL, nil)
	if err != nil {
		safeErr := sanitizeError(err, cfg)
		return &TestConnectionResult{
			OK:        false,
			LatencyMS: time.Since(start).Milliseconds(),
			Message:   fmt.Sprintf("Failed to build /v2/ request: %v", safeErr),
			Details:   details,
		}, safeErr
	}

	resp, err := (&http.Client{Transport: authedRT}).Do(req)
	if err != nil {
		safeErr := sanitizeError(err, cfg)
		details = append(details, fmt.Sprintf("ping_error=%v", safeErr))
		return &TestConnectionResult{
			OK:        false,
			LatencyMS: time.Since(start).Milliseconds(),
			Message:   fmt.Sprintf("OCI V2 ping failed: %v", safeErr),
			Details:   details,
		}, safeErr
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))

	latency := time.Since(start).Milliseconds()
	apiVersion := strings.TrimSpace(resp.Header.Get("Docker-Distribution-Api-Version"))
	if apiVersion != "" {
		details = append(details, fmt.Sprintf("api_version=%s", apiVersion))
	}
	details = append(details, fmt.Sprintf("http_status=%d", resp.StatusCode))

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		statusErr := fmt.Errorf("registry /v2/ returned HTTP %d", resp.StatusCode)
		return &TestConnectionResult{
			OK:         false,
			LatencyMS:  latency,
			APIVersion: apiVersion,
			Message:    fmt.Sprintf("Authentication or access rejected (HTTP %d)", resp.StatusCode),
			Details:    details,
		}, statusErr
	}

	if apiVersion == "" {
		apiVersion = "registry/2.0"
	}

	return &TestConnectionResult{
		OK:         true,
		LatencyMS:  latency,
		APIVersion: apiVersion,
		Message:    fmt.Sprintf("Connected to %s (%s) in %dms", ep.host, apiVersion, latency),
		Details:    details,
	}, nil
}

// ListRepositories discovers repositories in the target registry.
// Harbor uses its REST API with graceful fallback to OCI /v2/_catalog;
// generic/local registries use OCI /v2/_catalog;
// cloud registries that restrict /v2/_catalog return ErrCatalogUnsupported with clear guidance.
func (p *OCIProvider) ListRepositories(ctx context.Context, cfg Config, namespace string) ([]RepoItem, error) {
	ep, err := parseEndpoint(cfg)
	if err != nil {
		return nil, err
	}

	ctx, cancel := p.withDefaultTimeout(ctx)
	defer cancel()

	ns := strings.Trim(strings.TrimSpace(namespace), "/")
	if ns == "" {
		ns = strings.Trim(strings.TrimSpace(cfg.Namespace), "/")
	}

	if ep.vendor == VendorHarbor && ns != "" {
		items, harborErr := p.listHarborRepositories(ctx, cfg, ep, ns)
		if harborErr == nil {
			return items, nil
		}
		// Gracefully fall back to standard OCI /v2/_catalog below.
	}

	reg, err := name.NewRegistry(ep.host, p.nameOptions(ep)...)
	if err != nil {
		return nil, sanitizeError(err, cfg)
	}

	repos, err := remote.Catalog(ctx, reg, p.remoteOptions(ctx, cfg, ep)...)
	if err != nil {
		safeErr := sanitizeError(err, cfg)
		if isCloudCatalogRestrictedVendor(ep.vendor) {
			return nil, fmt.Errorf(
				"%w: vendor %q (%s) restricts OCI /v2/_catalog (%v); specify repository directly (e.g. %s/<repo>) to list tags or inspect images via OCI V2",
				ErrCatalogUnsupported,
				ep.vendor,
				ep.host,
				safeErr,
				namespaceHint(ns),
			)
		}
		return nil, fmt.Errorf("list catalog from %s: %w", ep.host, safeErr)
	}

	items := make([]RepoItem, 0, len(repos))
	for _, repo := range repos {
		repo = strings.Trim(repo, "/")
		if repo == "" {
			continue
		}
		if ns != "" && repo != ns && !strings.HasPrefix(repo, ns+"/") {
			continue
		}
		items = append(items, RepoItem{
			Name:     repo,
			FullName: fmt.Sprintf("%s/%s", ep.host, repo),
			Vendor:   ep.vendor,
		})
	}

	sort.Slice(items, func(i, j int) bool {
		return items[i].Name < items[j].Name
	})

	return items, nil
}

func isCloudCatalogRestrictedVendor(vendor string) bool {
	switch vendor {
	case VendorGHCR, VendorDockerHub, VendorAliyunACR, VendorTencentTCR:
		return true
	default:
		return false
	}
}

func namespaceHint(ns string) string {
	if ns != "" {
		return ns
	}
	return "<namespace>"
}

type harborRepoPayload struct {
	Name string `json:"name"`
}

func (p *OCIProvider) listHarborRepositories(ctx context.Context, cfg Config, ep parsedEndpoint, project string) ([]RepoItem, error) {
	client := &http.Client{Transport: p.roundTripper(ep)}
	const pageSize = 100
	const maxPages = 10

	var items []RepoItem
	for page := 1; page <= maxPages; page++ {
		apiURL := fmt.Sprintf(
			"%s://%s/api/v2.0/projects/%s/repositories?page=%d&page_size=%d",
			ep.scheme,
			ep.host,
			url.PathEscape(project),
			page,
			pageSize,
		)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
		if err != nil {
			return nil, sanitizeError(err, cfg)
		}
		req.Header.Set("Accept", "application/json")
		if cfg.Username != "" || cfg.Password != "" {
			req.SetBasicAuth(cfg.Username, cfg.Password)
		}

		resp, err := client.Do(req)
		if err != nil {
			return nil, sanitizeError(err, cfg)
		}

		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		resp.Body.Close()
		if readErr != nil {
			return nil, sanitizeError(readErr, cfg)
		}
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("harbor API returned HTTP %d", resp.StatusCode)
		}

		var batch []harborRepoPayload
		if err := json.Unmarshal(body, &batch); err != nil {
			return nil, fmt.Errorf("decode harbor repositories: %w", err)
		}

		for _, r := range batch {
			repoName := strings.Trim(strings.TrimSpace(r.Name), "/")
			if repoName == "" {
				continue
			}
			items = append(items, RepoItem{
				Name:     repoName,
				FullName: fmt.Sprintf("%s/%s", ep.host, repoName),
				Vendor:   VendorHarbor,
			})
		}

		if len(batch) < pageSize {
			break
		}
	}

	sort.Slice(items, func(i, j int) bool {
		return items[i].Name < items[j].Name
	})

	return items, nil
}

// ListTags lists OCI tags for a repository and concurrently inspects up to limit (default 15) tags
// to populate Digest, MediaType, SizeBytes, Platforms, and CreatedAt.
func (p *OCIProvider) ListTags(ctx context.Context, cfg Config, repository string, limit int) ([]TagInfo, error) {
	ctx, cancel := p.withDefaultTimeout(ctx)
	defer cancel()

	repoRef, ep, err := p.resolveRepository(cfg, repository)
	if err != nil {
		return nil, err
	}

	if limit <= 0 {
		limit = defaultTagLimit
	}

	opts := p.remoteOptions(ctx, cfg, ep)
	tags, err := remote.List(repoRef, opts...)
	if err != nil {
		return nil, fmt.Errorf("list tags for %s: %w", repoRef.Name(), sanitizeError(err, cfg))
	}

	if len(tags) == 0 {
		return []TagInfo{}, nil
	}

	// Sort raw tags deterministically before capping to limit so the most recent-looking tags
	// (e.g. "latest", higher semver/date strings) are inspected first.
	sortRawTags(tags)
	if len(tags) > limit {
		tags = tags[:limit]
	}

	results := make([]TagInfo, len(tags))
	sem := make(chan struct{}, p.concurrency())
	var wg sync.WaitGroup

	for i, tag := range tags {
		wg.Add(1)
		go func(idx int, tagName string) {
			defer wg.Done()

			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				results[idx] = TagInfo{
					Tag:       tagName,
					FullImage: fmt.Sprintf("%s:%s", repoRef.Name(), tagName),
				}
				return
			}

			tagRef := repoRef.Tag(tagName)
			info, inspectErr := p.inspectReference(ctx, tagRef, tagName, opts)
			if inspectErr != nil {
				// Fallback to lightweight metadata so one broken/exotic tag doesn't fail the whole list.
				fallback := TagInfo{
					Tag:       tagName,
					FullImage: tagRef.Name(),
				}
				if headDesc, headErr := remote.Head(tagRef, opts...); headErr == nil && headDesc != nil {
					fallback.Digest = headDesc.Digest.String()
					fallback.MediaType = string(headDesc.MediaType)
					fallback.SizeBytes = headDesc.Size
				}
				results[idx] = fallback
				return
			}
			results[idx] = *info
		}(i, tag)
	}

	wg.Wait()

	// Sort newest CreatedAt first; fall back to reverse lexicographical tag order.
	sort.Slice(results, func(i, j int) bool {
		ci, cj := results[i].CreatedAt, results[j].CreatedAt
		switch {
		case ci != nil && cj != nil:
			if !ci.Equal(*cj) {
				return ci.After(*cj)
			}
		case ci != nil && cj == nil:
			return true
		case ci == nil && cj != nil:
			return false
		}
		return results[i].Tag > results[j].Tag
	})

	return results, nil
}

// InspectImage fetches OCI manifest and config metadata for a single image reference (repo:tag or repo@digest).
func (p *OCIProvider) InspectImage(ctx context.Context, cfg Config, imageRef string) (*TagInfo, error) {
	ctx, cancel := p.withDefaultTimeout(ctx)
	defer cancel()

	ref, ep, err := p.resolveImageReference(cfg, imageRef)
	if err != nil {
		return nil, err
	}

	tagLabel := ref.Identifier()
	opts := p.remoteOptions(ctx, cfg, ep)

	info, err := p.inspectReference(ctx, ref, tagLabel, opts)
	if err != nil {
		return nil, fmt.Errorf("inspect image %s: %w", ref.Name(), sanitizeError(err, cfg))
	}
	return info, nil
}

func (p *OCIProvider) inspectReference(ctx context.Context, ref name.Reference, tagLabel string, opts []remote.Option) (*TagInfo, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	desc, err := remote.Get(ref, opts...)
	if err != nil {
		return nil, err
	}

	info := &TagInfo{
		Tag:       tagLabel,
		FullImage: ref.Name(),
		Digest:    desc.Digest.String(),
		MediaType: string(desc.MediaType),
		SizeBytes: desc.Size,
	}

	if desc.MediaType.IsIndex() {
		idx, err := desc.ImageIndex()
		if err == nil {
			if idxManifest, err := idx.IndexManifest(); err == nil && idxManifest != nil {
				platforms, primaryDigest := extractIndexPlatforms(idxManifest)
				info.Platforms = platforms

				if primaryDigest != nil {
					if childImg, err := idx.Image(*primaryDigest); err == nil {
						populateImageDetails(info, childImg)
					}
				}
				if info.SizeBytes == desc.Size {
					var total int64
					for _, m := range idxManifest.Manifests {
						total += m.Size
					}
					if total > 0 {
						info.SizeBytes = total
					}
				}
			}
		}
		return info, nil
	}

	if img, err := desc.Image(); err == nil {
		populateImageDetails(info, img)
	}

	if len(info.Platforms) == 0 && desc.Platform != nil {
		if plat := formatPlatform(desc.Platform); plat != "" {
			info.Platforms = []string{plat}
		}
	}

	return info, nil
}

func populateImageDetails(info *TagInfo, img v1.Image) {
	if manifest, err := img.Manifest(); err == nil && manifest != nil {
		var total int64
		total += manifest.Config.Size
		for _, layer := range manifest.Layers {
			total += layer.Size
		}
		if total > 0 {
			info.SizeBytes = total
		}
	}

	if cfgFile, err := img.ConfigFile(); err == nil && cfgFile != nil {
		if !cfgFile.Created.Time.IsZero() {
			t := cfgFile.Created.Time.UTC()
			info.CreatedAt = &t
		}
		if len(info.Platforms) == 0 {
			if plat := formatPlatform(&v1.Platform{
				OS:           cfgFile.OS,
				Architecture: cfgFile.Architecture,
				Variant:      cfgFile.Variant,
			}); plat != "" {
				info.Platforms = []string{plat}
			}
		}
	}
}

func extractIndexPlatforms(idxManifest *v1.IndexManifest) ([]string, *v1.Hash) {
	seen := make(map[string]struct{})
	var platforms []string
	var preferred *v1.Hash
	var fallback *v1.Hash

	for i := range idxManifest.Manifests {
		m := idxManifest.Manifests[i]
		if m.Platform == nil {
			continue
		}
		plat := formatPlatform(m.Platform)
		if plat == "" {
			continue
		}
		if _, ok := seen[plat]; !ok {
			seen[plat] = struct{}{}
			platforms = append(platforms, plat)
		}
		if fallback == nil {
			h := m.Digest
			fallback = &h
		}
		if plat == "linux/amd64" && preferred == nil {
			h := m.Digest
			preferred = &h
		}
	}

	sort.Strings(platforms)
	if preferred != nil {
		return platforms, preferred
	}
	return platforms, fallback
}

func formatPlatform(p *v1.Platform) string {
	if p == nil {
		return ""
	}
	osName := strings.TrimSpace(p.OS)
	arch := strings.TrimSpace(p.Architecture)
	if osName == "" || arch == "" || strings.EqualFold(osName, "unknown") || strings.EqualFold(arch, "unknown") {
		return ""
	}
	if variant := strings.TrimSpace(p.Variant); variant != "" {
		return fmt.Sprintf("%s/%s/%s", osName, arch, variant)
	}
	return fmt.Sprintf("%s/%s", osName, arch)
}

func sortRawTags(tags []string) {
	sort.Slice(tags, func(i, j int) bool {
		if tags[i] == "latest" && tags[j] != "latest" {
			return true
		}
		if tags[j] == "latest" && tags[i] != "latest" {
			return false
		}
		return tags[i] > tags[j]
	})
}

func looksLikeRegistryHost(segment string) bool {
	return segment == "localhost" || strings.Contains(segment, ".") || strings.Contains(segment, ":")
}

func (p *OCIProvider) resolveRepository(cfg Config, repository string) (name.Repository, parsedEndpoint, error) {
	ep, err := parseEndpoint(cfg)
	if err != nil {
		return name.Repository{}, parsedEndpoint{}, err
	}
	repoPath := strings.TrimSpace(repository)
	if repoPath == "" || strings.HasPrefix(repoPath, "/") || strings.ContainsAny(repoPath, "@?#\\") || strings.Contains(repoPath, "//") {
		return name.Repository{}, parsedEndpoint{}, errors.New("invalid repository path")
	}
	first, rest, slash := strings.Cut(repoPath, "/")
	if slash && (looksLikeRegistryHost(first) || strings.EqualFold(first, ep.host)) {
		candidate, err := parseEndpoint(Config{Endpoint: first})
		if err != nil || candidate.host != ep.host {
			return name.Repository{}, parsedEndpoint{}, errors.New("repository host must match registry endpoint")
		}
		repoPath = rest
	} else if !slash {
		if ns := strings.Trim(strings.TrimSpace(cfg.Namespace), "/"); ns != "" {
			repoPath = ns + "/" + repoPath
		} else if isDockerHubHost(ep.host) {
			repoPath = "library/" + repoPath
		}
	}
	for _, segment := range strings.Split(repoPath, "/") {
		if segment == "" || segment == "." || segment == ".." {
			return name.Repository{}, parsedEndpoint{}, errors.New("invalid repository path")
		}
	}
	full := fmt.Sprintf("%s/%s", ep.host, repoPath)
	repoRef, err := name.NewRepository(full, p.nameOptions(ep)...)
	if err != nil {
		return name.Repository{}, parsedEndpoint{}, sanitizeError(err, cfg)
	}
	if repoRef.RegistryStr() != ep.host {
		return name.Repository{}, parsedEndpoint{}, errors.New("registry host mismatch")
	}
	return repoRef, ep, nil
}

func (p *OCIProvider) resolveImageReference(cfg Config, imageRef string) (name.Reference, parsedEndpoint, error) {
	rawRef := strings.TrimSpace(imageRef)
	if rawRef == "" {
		return nil, parsedEndpoint{}, errors.New("image reference is required")
	}

	// Split repository portion from tag/digest suffix while preserving port numbers in host:port.
	repoPart := rawRef
	suffix := ""
	if atIdx := strings.Index(rawRef, "@"); atIdx != -1 {
		repoPart = rawRef[:atIdx]
		suffix = rawRef[atIdx:]
	} else {
		lastSlash := strings.LastIndex(rawRef, "/")
		if colonIdx := strings.LastIndex(rawRef, ":"); colonIdx > lastSlash {
			repoPart = rawRef[:colonIdx]
			suffix = rawRef[colonIdx:]
		}
	}

	repoRef, ep, err := p.resolveRepository(cfg, repoPart)
	if err != nil {
		return nil, parsedEndpoint{}, err
	}

	fullRef := repoRef.Name() + suffix
	parsed, err := name.ParseReference(fullRef, p.nameOptions(ep)...)
	if err != nil {
		return nil, parsedEndpoint{}, sanitizeError(err, cfg)
	}
	if parsed.Context().RegistryStr() != ep.host {
		return nil, parsedEndpoint{}, errors.New("registry host mismatch")
	}
	return parsed, ep, nil
}

type dockerConfigPayload struct {
	Auths map[string]dockerAuthEntry `json:"auths"`
}

type dockerAuthEntry struct {
	Username string `json:"username,omitempty"`
	Password string `json:"password,omitempty"`
	Auth     string `json:"auth,omitempty"`
}

// DockerConfigJSON builds a valid Kubernetes .dockerconfigjson payload for Kaniko push
// and imagePullSecrets without logging credentials.
func (p *OCIProvider) DockerConfigJSON(cfg Config) ([]byte, error) {
	ep, err := parseEndpoint(cfg)
	if err != nil {
		return nil, err
	}

	entry := dockerAuthEntry{}
	if cfg.Username != "" || cfg.Password != "" {
		entry.Username = cfg.Username
		entry.Password = cfg.Password
		entry.Auth = base64.StdEncoding.EncodeToString([]byte(cfg.Username + ":" + cfg.Password))
	}

	payload := dockerConfigPayload{
		Auths: map[string]dockerAuthEntry{
			ep.dockerConfigK: entry,
		},
	}

	data, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("marshal dockerconfigjson: %w", err)
	}
	return data, nil
}

// ImageTransport validates the target host before returning its transport policy.
func ImageTransport(cfg Config, image string) (plainHTTP, skipTLS, matches bool, err error) {
	ep, err := parseEndpoint(cfg)
	if err != nil {
		return false, false, false, err
	}
	ref, err := name.ParseReference(image)
	if err != nil {
		return false, false, false, errors.New("invalid registry image reference")
	}
	return ep.plainHTTP, ep.insecureTLS, ep.host == ref.Context().RegistryStr(), nil
}

func CredentialRedactions(cfg Config) []string {
	if cfg.Password == "" {
		return nil
	}
	escaped, _ := json.Marshal(cfg.Password)
	return []string{base64.StdEncoding.EncodeToString([]byte(cfg.Username + ":" + cfg.Password)), url.QueryEscape(cfg.Password), string(escaped[1 : len(escaped)-1]), cfg.Password}
}

func RedactCredentials(message string, cfg Config) string {
	for _, secret := range CredentialRedactions(cfg) {
		message = strings.ReplaceAll(message, secret, "[REDACTED]")
	}
	return message
}
