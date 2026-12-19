package main

import (
	"log"
	"net/http"
	"os"

	"github.com/kubedock/kubedock/internal/engine/cd"
	"github.com/kubedock/kubedock/internal/engine/ci"
	"github.com/kubedock/kubedock/internal/handler"
	"github.com/kubedock/kubedock/internal/realtime"
	"github.com/kubedock/kubedock/internal/service"
)

func main() {
	addr := os.Getenv("KUBEDOCK_ADDR")
	if addr == "" {
		addr = ":8080"
	}

	hub := realtime.NewHub()
	ciRunner := ci.NewMockRunner()
	cdDeployer := cd.NewMockDeployer()
	svc := service.NewKubeDockService(ciRunner, cdDeployer, hub)
	srv := handler.NewServer(svc, hub)

	log.Printf("KubeDock backend listening on http://localhost%s (mode=local-mock)", addr)
	if err := http.ListenAndServe(addr, srv); err != nil {
		log.Fatalf("server error: %v", err)
	}
}
