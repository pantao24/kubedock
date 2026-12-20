package registry

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/go-containerregistry/pkg/name"
	ociregistry "github.com/google/go-containerregistry/pkg/registry"
	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/mutate"
	"github.com/google/go-containerregistry/pkg/v1/random"
	"github.com/google/go-containerregistry/pkg/v1/remote"
)

func startTestOCIRegistry(t *testing.T) (*httptest.Server, string) {
	t.Helper()
	silentLog := log.New(io.Discard, "", 0)
	handler := ociregistry.New(ociregistry.Logger(silentLog))
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	host := strings.TrimPrefix(srv.URL, "http://")
	return srv, host
}

func pushSyntheticImage(t *testing.T, host, repo, tag string, created time.Time, osName, arch string) v1.Image {
	t.Helper()
	img, err := random.Image(1024, 2)
	if err != nil {
		t.Fatalf("random.Image: %v", err)
	}
	cfgFile, err := img.ConfigFile()
	if err != nil {
		t.Fatalf("img.ConfigFile: %v", err)
	}
	cfgFile = cfgFile.DeepCopy()
	cfgFile.Created = v1.Time{Time: created.UTC()}
	cfgFile.OS = osName
	cfgFile.Architecture = arch
	img, err = mutate.ConfigFile(img, cfgFile)
	if err != nil {
		t.Fatalf("mutate.ConfigFile: %v", err)
	}

	ref, err := name.ParseReference(host+"/"+repo+":"+tag, name.Insecure)
	if err != nil {
		t.Fatalf("name.ParseReference: %v", err)
	}
	if err := remote.Write(ref, img); err != nil {
		t.Fatalf("remote.Write(%s): %v", ref.Name(), err)
	}
	return img
}

func TestOCIProvider_EndToEnd(t *testing.T) {
	srv, host := startTestOCIRegistry(t)
	ctx := context.Background()
	provider := NewOCIProvider()

	t1 := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 12, 19, 12, 30, 0, 0, time.UTC)

	imgV1 := pushSyntheticImage(t, host, "acme/demo-api", "v1.0.0", t1, "linux", "amd64")
	imgV2 := pushSyntheticImage(t, host, "acme/demo-api", "v1.1.0", t2, "linux", "arm64")
	pushSyntheticImage(t, host, "other/worker", "latest", t1, "linux", "amd64")

	// Also push a multi-arch image index.
	idx, err := random.Index(512, 1, 2)
	if err != nil {
		t.Fatalf("random.Index: %v", err)
	}
	idxRef, err := name.ParseReference(host+"/acme/demo-api:multiarch", name.Insecure)
	if err != nil {
		t.Fatalf("parse index ref: %v", err)
	}
	if err := remote.WriteIndex(idxRef, idx); err != nil {
		t.Fatalf("remote.WriteIndex: %v", err)
	}

	cfg := Config{
		Vendor:   VendorGeneric,
		Endpoint: srv.URL,
		Insecure: true,
	}

	t.Run("TestConnection", func(t *testing.T) {
		res, err := provider.TestConnection(ctx, cfg)
		if err != nil {
			t.Fatalf("TestConnection unexpected error: %v", err)
		}
		if !res.OK {
			t.Fatalf("expected OK=true, got false: %+v", res)
		}
		if res.LatencyMS < 0 {
			t.Fatalf("expected non-negative latency, got %d", res.LatencyMS)
		}
		if res.APIVersion == "" {
			t.Fatalf("expected non-empty APIVersion")
		}
		if len(res.Details) == 0 {
			t.Fatalf("expected connection details")
		}
	})

	t.Run("ListRepositories", func(t *testing.T) {
		all, err := provider.ListRepositories(ctx, cfg, "")
		if err != nil {
			t.Fatalf("ListRepositories(all) error: %v", err)
		}
		if len(all) != 2 {
			t.Fatalf("expected 2 repos, got %d: %+v", len(all), all)
		}

		filtered, err := provider.ListRepositories(ctx, cfg, "acme")
		if err != nil {
			t.Fatalf("ListRepositories(acme) error: %v", err)
		}
		if len(filtered) != 1 || filtered[0].Name != "acme/demo-api" {
			t.Fatalf("expected [acme/demo-api], got %+v", filtered)
		}
		if filtered[0].FullName != host+"/acme/demo-api" {
			t.Fatalf("unexpected FullName: %s", filtered[0].FullName)
		}
	})

	t.Run("ListTags", func(t *testing.T) {
		tags, err := provider.ListTags(ctx, cfg, "acme/demo-api", 10)
		if err != nil {
			t.Fatalf("ListTags error: %v", err)
		}
		if len(tags) != 3 {
			t.Fatalf("expected 3 tags, got %d: %+v", len(tags), tags)
		}

		v2Digest, err := imgV2.Digest()
		if err != nil {
			t.Fatalf("imgV2.Digest: %v", err)
		}
		v1Digest, err := imgV1.Digest()
		if err != nil {
			t.Fatalf("imgV1.Digest: %v", err)
		}

		byTag := make(map[string]TagInfo, len(tags))
		for _, item := range tags {
			byTag[item.Tag] = item
			if !strings.HasPrefix(item.Digest, "sha256:") {
				t.Errorf("tag %s expected sha256 digest, got %q", item.Tag, item.Digest)
			}
			if item.SizeBytes <= 0 {
				t.Errorf("tag %s expected positive SizeBytes, got %d", item.Tag, item.SizeBytes)
			}
		}

		if byTag["v1.1.0"].Digest != v2Digest.String() {
			t.Errorf("v1.1.0 digest mismatch: got %s want %s", byTag["v1.1.0"].Digest, v2Digest.String())
		}
		if byTag["v1.0.0"].Digest != v1Digest.String() {
			t.Errorf("v1.0.0 digest mismatch: got %s want %s", byTag["v1.0.0"].Digest, v1Digest.String())
		}
		if byTag["v1.1.0"].CreatedAt == nil || !byTag["v1.1.0"].CreatedAt.Equal(t2) {
			t.Errorf("v1.1.0 CreatedAt mismatch: got %v want %v", byTag["v1.1.0"].CreatedAt, t2)
		}
		if len(byTag["v1.1.0"].Platforms) != 1 || byTag["v1.1.0"].Platforms[0] != "linux/arm64" {
			t.Errorf("v1.1.0 Platforms mismatch: got %v", byTag["v1.1.0"].Platforms)
		}

		// Verify newest CreatedAt comes before older CreatedAt.
		var idxV2, idxV1 int
		for i, item := range tags {
			if item.Tag == "v1.1.0" {
				idxV2 = i
			}
			if item.Tag == "v1.0.0" {
				idxV1 = i
			}
		}
		if idxV2 > idxV1 {
			t.Errorf("expected v1.1.0 (newer) before v1.0.0, got order: %+v", tags)
		}

		// Verify limit parameter works.
		limited, err := provider.ListTags(ctx, cfg, host+"/acme/demo-api", 2)
		if err != nil {
			t.Fatalf("ListTags(limit=2) error: %v", err)
		}
		if len(limited) != 2 {
			t.Fatalf("expected 2 tags with limit=2, got %d", len(limited))
		}
	})

	t.Run("InspectImage", func(t *testing.T) {
		info, err := provider.InspectImage(ctx, cfg, "acme/demo-api:v1.0.0")
		if err != nil {
			t.Fatalf("InspectImage(single) error: %v", err)
		}
		v1Digest, _ := imgV1.Digest()
		if info.Tag != "v1.0.0" {
			t.Errorf("expected tag v1.0.0, got %s", info.Tag)
		}
		if info.Digest != v1Digest.String() {
			t.Errorf("expected digest %s, got %s", v1Digest.String(), info.Digest)
		}
		if info.SizeBytes <= 0 {
			t.Errorf("expected positive size, got %d", info.SizeBytes)
		}
		if info.CreatedAt == nil || !info.CreatedAt.Equal(t1) {
			t.Errorf("expected CreatedAt %v, got %v", t1, info.CreatedAt)
		}
		if len(info.Platforms) != 1 || info.Platforms[0] != "linux/amd64" {
			t.Errorf("expected [linux/amd64], got %v", info.Platforms)
		}

		// Inspect multi-arch image index by fully qualified reference.
		idxInfo, err := provider.InspectImage(ctx, cfg, host+"/acme/demo-api:multiarch")
		if err != nil {
			t.Fatalf("InspectImage(index) error: %v", err)
		}
		idxDigest, _ := idx.Digest()
		if idxInfo.Digest != idxDigest.String() {
			t.Errorf("index digest mismatch: got %s want %s", idxInfo.Digest, idxDigest.String())
		}
		if idxInfo.SizeBytes <= 0 {
			t.Errorf("expected positive index size, got %d", idxInfo.SizeBytes)
		}
	})
}

func TestOCIProvider_BasicAuth(t *testing.T) {
	silentLog := log.New(io.Discard, "", 0)
	base := ociregistry.New(ociregistry.Logger(silentLog))

	const validUser = "deployer"
	const validPass = "super-secret-token-999"

	authedHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok := r.BasicAuth()
		if !ok || user != validUser || pass != validPass {
			w.Header().Set("WWW-Authenticate", `Basic realm="kubedock-test"`)
			w.Header().Set("Docker-Distribution-Api-Version", "registry/2.0")
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		base.ServeHTTP(w, r)
	})

	srv := httptest.NewServer(authedHandler)
	t.Cleanup(srv.Close)

	provider := NewOCIProvider()
	ctx := context.Background()

	// Valid credentials succeed.
	res, err := provider.TestConnection(ctx, Config{
		Vendor:   VendorGeneric,
		Endpoint: srv.URL,
		Username: validUser,
		Password: validPass,
		Insecure: true,
	})
	if err != nil {
		t.Fatalf("expected valid auth to succeed, got err: %v", err)
	}
	if !res.OK {
		t.Fatalf("expected OK=true, got %+v", res)
	}

	// Wrong credentials fail and never leak password.
	badPass := "wrong-secret-password-xyz"
	res, err = provider.TestConnection(ctx, Config{
		Vendor:   VendorGeneric,
		Endpoint: srv.URL,
		Username: validUser,
		Password: badPass,
		Insecure: true,
	})
	if err == nil {
		t.Fatalf("expected error on invalid credentials")
	}
	if res == nil || res.OK {
		t.Fatalf("expected OK=false result, got %+v", res)
	}
	if strings.Contains(err.Error(), badPass) || strings.Contains(res.Message, badPass) {
		t.Fatalf("password leaked in error or message")
	}
	for _, d := range res.Details {
		if strings.Contains(d, badPass) {
			t.Fatalf("password leaked in details: %s", d)
		}
	}
}

func TestOCIProvider_HarborAndCloudCatalog(t *testing.T) {
	ctx := context.Background()
	provider := NewOCIProvider()

	t.Run("HarborRESTAPI", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/api/v2.0/projects/platform/repositories" {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`[{"name":"platform/gateway"},{"name":"platform/billing"}]`))
				return
			}
			w.WriteHeader(http.StatusNotFound)
		}))
		t.Cleanup(srv.Close)

		repos, err := provider.ListRepositories(ctx, Config{
			Vendor:    VendorHarbor,
			Endpoint:  srv.URL,
			Namespace: "platform",
			Username:  "admin",
			Password:  "secret",
		}, "")
		if err != nil {
			t.Fatalf("Harbor ListRepositories error: %v", err)
		}
		if len(repos) != 2 || repos[0].Name != "platform/billing" || repos[1].Name != "platform/gateway" {
			t.Fatalf("unexpected Harbor repos: %+v", repos)
		}
		if repos[0].Vendor != VendorHarbor {
			t.Fatalf("expected vendor harbor, got %s", repos[0].Vendor)
		}
	})

	t.Run("HarborFallbackToCatalog", func(t *testing.T) {
		srv, host := startTestOCIRegistry(t)
		pushSyntheticImage(t, host, "platform/api", "v1", time.Now(), "linux", "amd64")

		repos, err := provider.ListRepositories(ctx, Config{
			Vendor:    VendorHarbor,
			Endpoint:  srv.URL,
			Namespace: "platform",
		}, "")
		if err != nil {
			t.Fatalf("Harbor fallback ListRepositories error: %v", err)
		}
		if len(repos) != 1 || repos[0].Name != "platform/api" {
			t.Fatalf("expected fallback repo [platform/api], got %+v", repos)
		}
	})

	t.Run("CloudCatalogRestrictedButListTagsWorks", func(t *testing.T) {
		silentLog := log.New(io.Discard, "", 0)
		base := ociregistry.New(ociregistry.Logger(silentLog))

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/v2/_catalog" {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte(`{"errors":[{"code":"DENIED","message":"catalog disabled"}]}`))
				return
			}
			base.ServeHTTP(w, r)
		}))
		t.Cleanup(srv.Close)
		host := strings.TrimPrefix(srv.URL, "http://")

		pushSyntheticImage(t, host, "acme/web", "v2.0.0", time.Now(), "linux", "amd64")

		cfg := Config{
			Vendor:    VendorGHCR,
			Endpoint:  srv.URL,
			Namespace: "acme",
			Insecure:  true,
		}

		_, err := provider.ListRepositories(ctx, cfg, "acme")
		if !errors.Is(err, ErrCatalogUnsupported) {
			t.Fatalf("expected ErrCatalogUnsupported, got: %v", err)
		}

		tags, err := provider.ListTags(ctx, cfg, "web", 5)
		if err != nil {
			t.Fatalf("expected ListTags to work when catalog is restricted, got: %v", err)
		}
		if len(tags) != 1 || tags[0].Tag != "v2.0.0" {
			t.Fatalf("unexpected tags: %+v", tags)
		}
	})
}

func TestOCIProvider_DockerConfigJSON(t *testing.T) {
	provider := NewOCIProvider()

	t.Run("AuthenticatedRegistry", func(t *testing.T) {
		raw, err := provider.DockerConfigJSON(Config{
			Vendor:   VendorGHCR,
			Endpoint: "https://ghcr.io",
			Username: "octocat",
			Password: "ghp_testtoken123",
		})
		if err != nil {
			t.Fatalf("DockerConfigJSON error: %v", err)
		}

		var parsed struct {
			Auths map[string]struct {
				Username string `json:"username"`
				Password string `json:"password"`
				Auth     string `json:"auth"`
			} `json:"auths"`
		}
		if err := json.Unmarshal(raw, &parsed); err != nil {
			t.Fatalf("invalid json: %v", err)
		}

		entry, ok := parsed.Auths["ghcr.io"]
		if !ok {
			t.Fatalf("expected auths['ghcr.io'], got keys: %+v", parsed.Auths)
		}
		wantAuth := base64.StdEncoding.EncodeToString([]byte("octocat:ghp_testtoken123"))
		if entry.Auth != wantAuth {
			t.Errorf("auth mismatch: got %q want %q", entry.Auth, wantAuth)
		}
		if entry.Username != "octocat" || entry.Password != "ghp_testtoken123" {
			t.Errorf("unexpected credentials in docker config")
		}
	})

	t.Run("DockerHubKey", func(t *testing.T) {
		raw, err := provider.DockerConfigJSON(Config{
			Vendor:   VendorDockerHub,
			Endpoint: "https://index.docker.io",
			Username: "dockeruser",
			Password: "dckr_pat_abc",
		})
		if err != nil {
			t.Fatalf("DockerConfigJSON(dockerhub) error: %v", err)
		}

		var parsed struct {
			Auths map[string]map[string]string `json:"auths"`
		}
		if err := json.Unmarshal(raw, &parsed); err != nil {
			t.Fatalf("invalid json: %v", err)
		}
		if _, ok := parsed.Auths["https://index.docker.io/v1/"]; !ok {
			t.Fatalf("expected Docker Hub key https://index.docker.io/v1/, got: %+v", parsed.Auths)
		}
	})

	t.Run("AnonymousLocalRegistry", func(t *testing.T) {
		raw, err := provider.DockerConfigJSON(Config{
			Vendor:   VendorGeneric,
			Endpoint: "http://localhost:5001",
			Insecure: true,
		})
		if err != nil {
			t.Fatalf("DockerConfigJSON(local) error: %v", err)
		}

		var parsed struct {
			Auths map[string]map[string]string `json:"auths"`
		}
		if err := json.Unmarshal(raw, &parsed); err != nil {
			t.Fatalf("invalid json: %v", err)
		}
		entry, ok := parsed.Auths["localhost:5001"]
		if !ok {
			t.Fatalf("expected localhost:5001 auth entry, got %+v", parsed.Auths)
		}
		if len(entry) != 0 {
			t.Fatalf("expected empty auth entry for anonymous registry, got %+v", entry)
		}
	})
}

func TestRegistryHostBinding(t *testing.T) {
	p := NewOCIProvider()
	cfg := Config{Endpoint: "https://Registry.Example:5443", Username: "test", Password: "secret"}
	for _, ref := range []string{"other.example/team/app", "registry.example:1234/team/app", "localhost:5001/nginx", "https://registry.example:5443/x", "//other.example/app", "a/../other"} {
		if _, _, err := p.resolveRepository(cfg, ref); err == nil {
			t.Fatal("accepted repository", ref)
		}
		if _, _, err := p.resolveImageReference(cfg, ref+":latest"); err == nil {
			t.Fatal("accepted image", ref)
		}
	}
	for _, ref := range []string{"registry.example:5443/team/app", "library/nginx", "order-api"} {
		got, _, err := p.resolveRepository(cfg, ref)
		if err != nil || got.RegistryStr() != "registry.example:5443" {
			t.Fatal(ref, err)
		}
	}
	for _, raw := range []string{"http://localhost.example:5001", "http://localhost@evil.test", "https://example.test/path", "file://localhost", "localhost:99999"} {
		if _, err := parseEndpoint(Config{Endpoint: raw}); err == nil {
			t.Fatal("invalid endpoint", raw)
		}
	}
	ep, err := parseEndpoint(Config{Endpoint: "localhost:5001"})
	if err != nil || !ep.plainHTTP {
		t.Fatal(err)
	}
}
