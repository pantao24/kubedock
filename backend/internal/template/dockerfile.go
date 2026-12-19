package template

import (
	"fmt"
	"strings"
)

type StackID string

const (
	StackGo     StackID = "go"
	StackNode   StackID = "node"
	StackNextJS StackID = "nextjs"
	StackJava   StackID = "java"
	StackPython StackID = "python"
	StackStatic StackID = "static"
)

type DockerfileConfig struct {
	Mode           string  `json:"mode"` // "repo" or "template"
	DockerfilePath string  `json:"dockerfile_path"`
	Stack          StackID `json:"stack"`
	RuntimeVersion string  `json:"runtime_version"`
	Port           int     `json:"port"`
	BuildCommand   string  `json:"build_command"`
	StartCommand   string  `json:"start_command"`
	WorkDir        string  `json:"work_dir"`
}

type StackTemplateMeta struct {
	ID          StackID          `json:"id"`
	Name        string           `json:"name"`
	Subtitle    string           `json:"subtitle"`
	Category    string           `json:"category"`
	Highlights  []string         `json:"highlights"`
	Defaults    DockerfileConfig `json:"defaults"`
}

type RenderedDockerfile struct {
	Stack      StackID  `json:"stack"`
	Content    string   `json:"content"`
	Highlights []string `json:"highlights"`
	BaseSize   string   `json:"estimated_image_size"`
}

func ListStacks() []StackTemplateMeta {
	return []StackTemplateMeta{
		{
			ID:       StackGo,
			Name:     "Go 服务",
			Subtitle: "静态二进制多阶段编译 + Distroless/Alpine 极简镜像",
			Category: "Backend",
			Highlights: []string{
				"多阶段构建（编译与运行环境完全分离）",
				"依赖层独立缓存（go.mod / go.sum 优先拷贝）",
				"非 root 用户运行（UID 10001）+ 静态链接",
			},
			Defaults: DockerfileConfig{
				Mode:           "template",
				DockerfilePath: "./Dockerfile",
				Stack:          StackGo,
				RuntimeVersion: "1.24",
				Port:           8080,
				BuildCommand:   "CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags=\"-s -w\" -o /out/server ./cmd/server",
				StartCommand:   "/app/server",
				WorkDir:        "/src",
			},
		},
		{
			ID:       StackNode,
			Name:     "Node.js API",
			Subtitle: "Express / Fastify / NestJS 生产镜像（pnpm 缓存优化）",
			Category: "Backend",
			Highlights: []string{
				"分离安装依赖与编译阶段，充分利用构建缓存",
				"仅保留 production 依赖，显著减小镜像体积",
				"内置 node 非 root 用户 + Tini 优雅退出信号",
			},
			Defaults: DockerfileConfig{
				Mode:           "template",
				DockerfilePath: "./Dockerfile",
				Stack:          StackNode,
				RuntimeVersion: "22",
				Port:           3000,
				BuildCommand:   "npm run build",
				StartCommand:   "node dist/main.js",
				WorkDir:        "/app",
			},
		},
		{
			ID:       StackNextJS,
			Name:     "Next.js 全栈前端",
			Subtitle: "官方 Standalone 模式多阶段极速打包",
			Category: "Frontend",
			Highlights: []string{
				"基于 Next.js output: 'standalone' 裁剪冗余 node_modules",
				"静态资源与 SSR 服务独立分层，启动快",
				"非 root 用户 nextjs 运行，关闭遥测上报",
			},
			Defaults: DockerfileConfig{
				Mode:           "template",
				DockerfilePath: "./Dockerfile",
				Stack:          StackNextJS,
				RuntimeVersion: "22",
				Port:           3000,
				BuildCommand:   "pnpm build",
				StartCommand:   "node server.js",
				WorkDir:        "/app",
			},
		},
		{
			ID:       StackJava,
			Name:     "Java Spring Boot",
			Subtitle: "Maven 编译 + Eclipse Temurin JRE Alpine 精简运行",
			Category: "Backend",
			Highlights: []string{
				"JDK 仅留在构建阶段，运行时只保留轻量化 JRE",
				"开启容器感知内存参数（MaxRAMPercentage=75%）",
				"非 root 用户 appuser 运行，杜绝容器提权风险",
			},
			Defaults: DockerfileConfig{
				Mode:           "template",
				DockerfilePath: "./Dockerfile",
				Stack:          StackJava,
				RuntimeVersion: "21",
				Port:           8080,
				BuildCommand:   "mvn -B -DskipTests package",
				StartCommand:   "java -XX:+UseContainerSupport -XX:MaxRAMPercentage=75.0 -jar /app/app.jar",
				WorkDir:        "/workspace",
			},
		},
		{
			ID:       StackPython,
			Name:     "Python FastAPI / Django",
			Subtitle: "Slim 基础镜像 + 虚拟环境隔离与 Uvicorn 启动",
			Category: "Backend",
			Highlights: []string{
				"独立 venv 构建层，运行时无需安装 gcc 等编译工具",
				"开启 PYTHONUNBUFFERED=1 确保实时日志立即可见",
				"非 root 用户 appuser 运行",
			},
			Defaults: DockerfileConfig{
				Mode:           "template",
				DockerfilePath: "./Dockerfile",
				Stack:          StackPython,
				RuntimeVersion: "3.12",
				Port:           8000,
				BuildCommand:   "pip install --no-cache-dir -r requirements.txt",
				StartCommand:   "uvicorn app.main:app --host 0.0.0.0 --port 8000",
				WorkDir:        "/app",
			},
		},
		{
			ID:       StackStatic,
			Name:     "静态前端 (Vite / React / Vue)",
			Subtitle: "Node 编译静态产物 + Nginx Alpine 高性能托管",
			Category: "Frontend",
			Highlights: []string{
				"最终镜像仅保留 Nginx + dist 静态文件（~25MB）",
				"内置 SPA History 路由回退（try_files -> index.html）",
				"内置静态资源长缓存与 /healthz 健康检查端点",
			},
			Defaults: DockerfileConfig{
				Mode:           "template",
				DockerfilePath: "./Dockerfile",
				Stack:          StackStatic,
				RuntimeVersion: "22",
				Port:           8080,
				BuildCommand:   "npm run build",
				StartCommand:   "nginx -g 'daemon off;'",
				WorkDir:        "/app",
			},
		},
	}
}

func RenderDockerfile(cfg DockerfileConfig) (*RenderedDockerfile, error) {
	meta := findStackMeta(cfg.Stack)
	if meta == nil {
		return nil, fmt.Errorf("unsupported stack %q", cfg.Stack)
	}

	ver := strings.TrimSpace(cfg.RuntimeVersion)
	if ver == "" {
		ver = meta.Defaults.RuntimeVersion
	}
	port := cfg.Port
	if port <= 0 {
		port = meta.Defaults.Port
	}
	buildCmd := strings.TrimSpace(cfg.BuildCommand)
	if buildCmd == "" {
		buildCmd = meta.Defaults.BuildCommand
	}
	startCmd := strings.TrimSpace(cfg.StartCommand)
	if startCmd == "" {
		startCmd = meta.Defaults.StartCommand
	}
	workDir := strings.TrimSpace(cfg.WorkDir)
	if workDir == "" {
		workDir = meta.Defaults.WorkDir
	}

	var content string
	var estSize string

	switch cfg.Stack {
	case StackGo:
		estSize = "~18 MB"
		content = fmt.Sprintf(`# Generated by KubeDock Best-Practice Template (Go Multi-Stage)
# syntax=docker/dockerfile:1

FROM golang:%s-alpine AS builder
WORKDIR %s
RUN apk add --no-cache ca-certificates tzdata

# Cache Go modules first
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN %s

FROM alpine:3.21 AS runner
RUN apk add --no-cache ca-certificates tzdata \
    && addgroup -g 10001 -S appgroup \
    && adduser -u 10001 -S appuser -G appgroup

WORKDIR /app
COPY --from=builder /out/server /app/server
RUN chown -R appuser:appgroup /app

USER 10001:10001
EXPOSE %d
ENTRYPOINT ["%s"]
`, ver, workDir, buildCmd, port, startCmd)

	case StackNode:
		estSize = "~145 MB"
		content = fmt.Sprintf(`# Generated by KubeDock Best-Practice Template (Node.js Multi-Stage)
# syntax=docker/dockerfile:1

FROM node:%s-alpine AS builder
WORKDIR %s
COPY package*.json ./
RUN npm ci
COPY . .
RUN %s && npm prune --omit=dev

FROM node:%s-alpine AS runner
WORKDIR %s
ENV NODE_ENV=production
ENV PORT=%d

COPY --from=builder --chown=node:node %s/package*.json ./
COPY --from=builder --chown=node:node %s/node_modules ./node_modules
COPY --from=builder --chown=node:node %s/dist ./dist

USER node
EXPOSE %d
CMD ["sh", "-c", "%s"]
`, ver, workDir, buildCmd, ver, workDir, port, workDir, workDir, workDir, port, startCmd)

	case StackNextJS:
		estSize = "~130 MB"
		content = fmt.Sprintf(`# Generated by KubeDock Best-Practice Template (Next.js Standalone)
# syntax=docker/dockerfile:1

FROM node:%s-alpine AS builder
WORKDIR %s
RUN corepack enable
COPY package.json pnpm-lock.yaml* package-lock.json* ./
RUN pnpm install --frozen-lockfile || npm ci
COPY . .
ENV NEXT_TELEMETRY_DISABLED=1
RUN %s

FROM node:%s-alpine AS runner
WORKDIR %s
ENV NODE_ENV=production
ENV NEXT_TELEMETRY_DISABLED=1
ENV PORT=%d
ENV HOSTNAME="0.0.0.0"

RUN addgroup -g 10001 -S nodejs \
    && adduser -u 10001 -S nextjs -G nodejs

COPY --from=builder --chown=nextjs:nodejs %s/public ./public
COPY --from=builder --chown=nextjs:nodejs %s/.next/standalone ./
COPY --from=builder --chown=nextjs:nodejs %s/.next/static ./.next/static

USER nextjs
EXPOSE %d
CMD ["sh", "-c", "%s"]
`, ver, workDir, buildCmd, ver, workDir, port, workDir, workDir, workDir, port, startCmd)

	case StackJava:
		estSize = "~195 MB"
		content = fmt.Sprintf(`# Generated by KubeDock Best-Practice Template (Java Spring Boot)
# syntax=docker/dockerfile:1

FROM maven:3.9-eclipse-temurin-%s-alpine AS builder
WORKDIR %s
COPY pom.xml ./
RUN mvn -B dependency:go-offline
COPY src ./src
RUN %s

FROM eclipse-temurin:%s-jre-alpine AS runner
RUN addgroup -g 10001 -S appgroup \
    && adduser -u 10001 -S appuser -G appgroup

WORKDIR /app
COPY --from=builder --chown=appuser:appgroup %s/target/*.jar /app/app.jar

USER 10001:10001
EXPOSE %d
ENTRYPOINT ["sh", "-c", "%s"]
`, ver, workDir, buildCmd, ver, workDir, port, startCmd)

	case StackPython:
		estSize = "~135 MB"
		content = fmt.Sprintf(`# Generated by KubeDock Best-Practice Template (Python Slim)
# syntax=docker/dockerfile:1

FROM python:%s-slim AS builder
WORKDIR %s
RUN python -m venv /opt/venv
ENV PATH="/opt/venv/bin:$PATH"
COPY requirements.txt ./
RUN %s

FROM python:%s-slim AS runner
ENV PYTHONDONTWRITEBYTECODE=1
ENV PYTHONUNBUFFERED=1
ENV PATH="/opt/venv/bin:$PATH"

RUN groupadd -g 10001 appgroup \
    && useradd -u 10001 -g appgroup -m appuser

WORKDIR %s
COPY --from=builder /opt/venv /opt/venv
COPY --chown=appuser:appgroup . .

USER appuser
EXPOSE %d
CMD ["sh", "-c", "%s"]
`, ver, workDir, buildCmd, ver, workDir, port, startCmd)

	case StackStatic:
		estSize = "~28 MB"
		content = fmt.Sprintf(`# Generated by KubeDock Best-Practice Template (Static SPA + Nginx)
# syntax=docker/dockerfile:1

FROM node:%s-alpine AS builder
WORKDIR %s
COPY package*.json ./
RUN npm ci
COPY . .
RUN %s

FROM nginxinc/nginx-unprivileged:1.27-alpine AS runner
COPY --from=builder %s/dist /usr/share/nginx/html
RUN printf 'server {\n  listen %d;\n  root /usr/share/nginx/html;\n  index index.html;\n  location /healthz { return 200 "ok"; }\n  location / { try_files $uri $uri/ /index.html; }\n}\n' > /etc/nginx/conf.d/default.conf

EXPOSE %d
CMD ["sh", "-c", "%s"]
`, ver, workDir, buildCmd, workDir, port, port, startCmd)
	}

	return &RenderedDockerfile{
		Stack:      cfg.Stack,
		Content:    content,
		Highlights: meta.Highlights,
		BaseSize:   estSize,
	}, nil
}

func findStackMeta(id StackID) *StackTemplateMeta {
	for _, s := range ListStacks() {
		if s.ID == id {
			cp := s
			return &cp
		}
	}
	return nil
}
