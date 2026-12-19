.PHONY: dev backend frontend test vet clean

backend:
	cd backend && go run ./cmd/server

frontend:
	cd frontend && pnpm dev

dev:
	@echo "Starting KubeDock backend (:8080) and frontend (:3000)..."
	@(cd backend && go run ./cmd/server) & \
	BACKEND_PID=$$!; \
	trap "kill $$BACKEND_PID 2>/dev/null" EXIT INT TERM; \
	cd frontend && pnpm dev

test:
	cd backend && go test -v -race ./...

vet:
	cd backend && go vet ./...
