# KubeDock

> 轻量级、纯 Kubernetes 原生一站式 CI/CD 开源平台：内置 DAG 并行流水线引擎、分步实时 SSE 日志，原生支持滚动 / 蓝绿 / 金丝雀发布与秒级回滚。

[English README](./README.md)

## 核心特性

- **CI + CD 全链路闭环**：代码拉取 → 并行测试与检查 → 无特权 Kaniko 镜像构建 → 不可变制品沉淀 → K8s 发布与秒级回滚。
- **纯 K8s 原生、零重型依赖**：不依赖 Jenkins、Tekton 或 ArgoCD；构建跑在临时 K8s Job/Pod 中，发布由 Go `client-go` 直接管控。
- **DAG 引擎 + 可视化流水线图**：支持表单与 `.pipeline.yaml` 两种配置方式，运行时自动绘制节点连线图并实时流式查看各步日志。
- **内置主流发布策略**：滚动发布、蓝绿发布（预览验收 + 毫秒切流与回滚）、金丝雀灰度发布（副本比例 / Ingress 权重）。
- **全兼容镜像仓库**：基于 OCI V2 标准协议兼容 Harbor、GHCR、Docker Hub、阿里云 ACR、腾讯云 TCR、AWS ECR 的推送与镜像列表拉取。

## 本地快速体验（Mock 模式，无需安装 K8s）

```bash
# 一键同时启动 Go 后端 (:8080) 与 Next.js 前端 (:3000)
make dev
```

浏览器打开 `http://localhost:3000`，即可体验触发完整 DAG 流水线、并行测试节点、实时日志流、生产审批卡点以及不同发布策略与一键回滚。

## 开源协议

[Apache-2.0](./LICENSE)
