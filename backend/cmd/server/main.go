package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/kubedock/kubedock/internal/db"
	"github.com/kubedock/kubedock/internal/engine/cd"
	"github.com/kubedock/kubedock/internal/engine/ci"
	"github.com/kubedock/kubedock/internal/handler"
	"github.com/kubedock/kubedock/internal/realtime"
	"github.com/kubedock/kubedock/internal/service"
)

const defaultDevPostgresDSN = "postgres://kubedock:kubedock_dev_password@localhost:5432/kubedock?sslmode=disable"

func main() {
	addr := os.Getenv("KUBEDOCK_ADDR")
	if addr == "" {
		addr = ":8080"
	}

	hub := realtime.NewHub()
	ciRunner := ci.NewMockRunner()
	cdDeployer := cd.NewMockDeployer()
	svc := service.NewKubeDockService(ciRunner, cdDeployer, hub)

	if err := svc.ValidateSecurityConfig(); err != nil {
		log.Fatal(err)
	}
	if svc.DemoAuthEnabled() {
		log.Print("[security] demo login and identity headers enabled. Use only in a trusted local environment")
	}
	// 1. Auto-connect PostgreSQL if DATABASE_URL or local dev Postgres is reachable
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" && os.Getenv("KUBEDOCK_DISABLE_DB") != "1" {
		dsn = defaultDevPostgresDSN
	}
	if dsn != "" && os.Getenv("KUBEDOCK_DISABLE_DB") != "1" {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		store, err := db.NewPostgresStore(ctx, dsn)
		if err != nil {
			if !svc.DemoAuthEnabled() {
				log.Fatal("[postgres] connection failed in strict mode")
			}
			log.Printf("[postgres] unavailable (%v) — falling back to in-memory mode", err)
		} else {
			if mErr := svc.AttachStore(ctx, store, db.SanitizeDSN(dsn)); mErr != nil {
				store.Close()
				log.Fatalf("[postgres] cannot load state: %v", mErr)
			} else {
				defer store.Close()
				log.Printf("[postgres] CONNECTED & migrated (%s)", db.SanitizeDSN(dsn))
			}
		}
		cancel()
	}

	// 2. Auto-connect local Kubernetes cluster via kubeconfig (e.g., OrbStack / kind / minikube)
	if os.Getenv("KUBEDOCK_DISABLE_K8S") != "1" {
		kubePath := os.Getenv("KUBECONFIG")
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		ver, nodes, err := cd.TestClusterConnection(ctx, kubePath)
		cancel()
		if err != nil {
			log.Printf("[k8s] no active cluster detected (%v) — using MockDeployer", err)
		} else {
			k8sDeployer, dErr := cd.NewK8sDeployerFromKubeconfig(kubePath)
			if dErr != nil {
				log.Printf("[k8s] deployer init warning (%v) — using MockDeployer", dErr)
			} else {
				svc.AttachK8sDeployer(k8sDeployer, ver, nodes)
				log.Printf("[k8s] CONNECTED real cluster via client-go (%s, %d node(s))", ver, nodes)
			}
			ciNamespace := os.Getenv("KUBEDOCK_CI_NAMESPACE")
			if ciNamespace == "" {
				ciNamespace = "kubedock-ci"
			}
			k8sCI, ciErr := ci.NewK8sJobRunnerFromKubeconfig(kubePath, ciNamespace)
			if ciErr != nil {
				log.Printf("[k8s-ci] job runner init warning (%v) — CI will stay in mock mode", ciErr)
			} else {
				svc.AttachK8sCIRunner(k8sCI)
				log.Printf("[k8s-ci] READY real K8s Job CI runner (namespace=%s)", ciNamespace)
			}
		}
	}

	ctx, stop := context.WithTimeout(context.Background(), 15*time.Second)
	if err := svc.ReconcileExecutingChanges(ctx); err != nil {
		log.Print("[changes] unfinished requests require reconciliation")
	}
	stop()
	go svc.MonitorCanaries(context.Background())
	srv := handler.NewServer(svc, hub)
	st := svc.RuntimeStatus()
	log.Printf("KubeDock backend listening on http://localhost%s (mode=%s, postgres=%v, k8s=%v, oci=%v)",
		addr, st.Mode, st.PostgresConnected, st.K8sConnected, st.OCIRegistryReady)

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	syncDone := make(chan struct{})
	go func() {
		defer close(syncDone)
		svc.StartIAMSyncScheduler(ctx, 0)
	}()
	gcDone := make(chan struct{})
	go func() {
		defer close(gcDone)
		svc.StartSwimlaneGC(ctx, 0)
	}()
	server := &http.Server{Addr: addr, Handler: srv}
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		<-ctx.Done()
		shutdownCtx, stop := context.WithTimeout(context.Background(), 15*time.Second)
		defer stop()
		if err := server.Shutdown(shutdownCtx); err != nil {
			log.Printf("server shutdown: %v", err)
		}
	}()
	err := server.ListenAndServe()
	cancel()
	<-stopped
	<-gcDone
	<-syncDone
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatalf("server error: %v", err)
	}
}
