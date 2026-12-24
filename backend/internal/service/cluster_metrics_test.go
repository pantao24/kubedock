package service

import (
	"context"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/kubedock/kubedock/internal/db"
	"sigs.k8s.io/yaml"
)

func TestClusterMetricHistoryPostgres(t *testing.T) {
	dsn := os.Getenv("KUBEDOCK_TEST_DSN")
	if dsn == "" {
		t.Skip("KUBEDOCK_TEST_DSN unset")
	}
	ctx := t.Context()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	open := func() *db.PostgresStore {
		store, err := db.NewPostgresStore(ctx, dsn)
		if err != nil {
			t.Fatal(err)
		}
		if err := store.Migrate(ctx); err != nil {
			store.Close()
			t.Fatal(err)
		}
		return store
	}
	store := open()
	defer store.Close()
	id := time.Now().UnixNano()
	t.Cleanup(func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		cleanup, err := pgx.Connect(cleanupCtx, dsn)
		if err == nil {
			defer cleanup.Close(cleanupCtx)
			_, err = cleanup.Exec(cleanupCtx, "DELETE FROM cluster_metric_samples WHERE cluster_id=$1", id)
		}
		if err != nil {
			t.Error(err)
		}
	})
	now := time.Now().UTC().Truncate(time.Microsecond)
	_, err = conn.Exec(ctx, "INSERT INTO cluster_metric_samples VALUES ($1,$2,'{}')", id, now.Add(-25*time.Hour))
	if err != nil {
		t.Fatal(err)
	}

	first := ClusterMetricPoint{Timestamp: now.Add(-time.Minute), CPUUsagePct: 42, MemoryUsagePct: 37, MetricsAvailable: true}
	svc := &KubeDockService{store: store}
	var writers sync.WaitGroup
	for range 4 {
		writers.Go(func() { svc.clusterMetricHistory(ctx, id, &first) })
	}
	writers.Wait()
	tooSoon := ClusterMetricPoint{Timestamp: first.Timestamp.Add(29 * time.Second)}
	second := ClusterMetricPoint{Timestamp: first.Timestamp.Add(30 * time.Second)}
	svc.clusterMetricHistory(ctx, id, &tooSoon)
	svc.clusterMetricHistory(ctx, id, &second)

	var count int
	if err := conn.QueryRow(ctx, "SELECT count(*) FROM cluster_metric_samples WHERE cluster_id=$1", id).Scan(&count); err != nil || count != 2 {
		t.Fatalf("expected exactly two rows after throttle and cleanup, got %d (%v)", count, err)
	}
	store.Close()
	reopened := open()
	defer reopened.Close()
	restarted := &KubeDockService{store: reopened}
	got := restarted.clusterMetricHistory(ctx, id, nil)
	if len(got) != 2 || !got[0].Timestamp.Equal(first.Timestamp) || got[0].CPUUsagePct != 42 || got[0].MemoryUsagePct != 37 || !got[0].MetricsAvailable || !got[1].Timestamp.Equal(second.Timestamp) {
		t.Fatalf("restarted history: %+v", got)
	}
}

func TestClusterMetricHistoryMemory(t *testing.T) {
	svc := &KubeDockService{}
	now := time.Now()
	for i := range 121 {
		svc.clusterMetricHistory(t.Context(), 1, &ClusterMetricPoint{Timestamp: now.Add(time.Duration(i-121) * 30 * time.Second)})
	}
	recent := svc.clusterMetricHistory(t.Context(), 1, &ClusterMetricPoint{Timestamp: now.Add(-time.Second)})
	if len(recent) != 120 || !recent[0].Timestamp.Equal(now.Add(-time.Hour)) || !recent[119].Timestamp.Equal(now.Add(-30*time.Second)) {
		t.Fatalf("unexpected memory history length or time range: %d", len(recent))
	}
}

func TestHelmMetricsReadOnly(t *testing.T) {
	helm, err := exec.LookPath("helm")
	if err != nil {
		t.Skip("helm unavailable")
	}
	raw, err := exec.CommandContext(t.Context(), helm, "template", "metrics-test", "../../../deploy/helm/kubedock", "--set", "rbac.create=true", "--set", "postgresql.password=render-test", "--show-only", "templates/rbac.yaml").CombinedOutput()
	if err != nil {
		t.Fatalf("helm template: %v: %s", err, raw)
	}
	count := 0
	for doc := range strings.SplitSeq(string(raw), "\n---\n") {
		var role struct {
			Kind  string
			Rules []struct {
				APIGroups []string `json:"apiGroups"`
				Resources []string
				Verbs     []string
			}
		}
		if err := yaml.Unmarshal([]byte(doc), &role); err != nil {
			t.Fatal(err)
		}
		if role.Kind != "ClusterRole" {
			continue
		}
		for _, rule := range role.Rules {
			if slices.Contains(rule.APIGroups, "metrics.k8s.io") {
				count++
				slices.Sort(rule.Resources)
				slices.Sort(rule.Verbs)
				if !slices.Equal(rule.APIGroups, []string{"metrics.k8s.io"}) || !slices.Equal(rule.Resources, []string{"nodes", "pods"}) || !slices.Equal(rule.Verbs, []string{"get", "list"}) {
					t.Fatalf("metrics rule: %+v", rule)
				}
			}
		}
	}
	if count != 1 {
		t.Fatalf("rendered metrics rules: %d", count)
	}
}
