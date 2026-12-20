package service

import (
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/kubedock/kubedock/internal/engine/dag"
	"github.com/kubedock/kubedock/internal/provider/notify"
)

func setting(name, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(name)); value != "" {
		return value
	}
	return fallback
}
func publicURL(path string) string {
	return strings.TrimRight(setting("KUBEDOCK_PUBLIC_URL", "http://localhost:3000"), "/") + path
}
func registryHosts() (string, string, error) {
	local := setting("KUBEDOCK_LOCAL_REGISTRY_HOST", "localhost:5001")
	push := setting("KUBEDOCK_IN_CLUSTER_REGISTRY_HOST", "host.internal:5001")
	for _, host := range []string{local, push} {
		u, err := url.Parse("https://" + host)
		if err != nil || u.Hostname() == "" || u.Host != host || u.User != nil || strings.ContainsAny(host, "/?#@") {
			return "", "", fmt.Errorf("镜像仓库配置必须是 host[:port]")
		}
	}
	return local, push, nil
}

// Prevent promotion of a simulated tag, including one retained by an older snapshot.
func (s *KubeDockService) mockImageLocked(appCode, image string) bool {
	mock := false
	for _, a := range s.artifacts {
		if a.AppCode != appCode || a.FullImage != image {
			continue
		}
		if a.ExecutionMode == "k8s_live" || a.ExecutionMode == "k8s_kaniko" {
			return false
		}
		mock = mock || a.ExecutionMode == "mock"
	}
	return mock
}

func (s *KubeDockService) notifyRunEnd(run *PipelineRun, steps []dag.StepDef, image string) {
	event, title := notify.EventDeploySucceeded, "发布成功"
	if run.Status == "failed" {
		event, title = notify.EventDeployFailed, "发布失败"
	} else if run.Status != "succeeded" {
		return
	}
	var targets []string
	for _, step := range steps {
		if step.Type != dag.StepTypeK8sDeploy {
			continue
		}
		env := step.Config["env"]
		if env == "" {
			env = "dev"
		}
		targets = append(targets, env)
	}
	if len(targets) == 0 {
		return
	}
	s.dispatchNotificationsAsync(event, notify.Message{
		EventType: event, Title: fmt.Sprintf("【%s】%s %s", run.ExecutionMode, run.AppCode, title),
		AppCode: run.AppCode, Environment: strings.Join(targets, ", "), Status: run.Status, Actor: run.Initiator,
		Summary:   fmt.Sprintf("Run #%d（分支 %s，镜像 %s，模式 %s）%s", run.ID, run.Branch, image, run.ExecutionMode, title),
		DetailURL: publicURL(fmt.Sprintf("/runs/%d", run.ID)), Timestamp: time.Now(),
	})
}
