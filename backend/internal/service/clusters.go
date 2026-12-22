package service

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/kubedock/kubedock/internal/engine/cd"
)

const localCluster = "k8s-dev-cluster"

// Only the built-in development cluster can inherit the server's local context.
func (s *KubeDockService) clusterLocked(name string, required bool) (*cd.K8sDeployer, error) {
	for _, c := range s.clusters {
		if c.Name != name {
			continue
		}
		if d := s.clusterDeployers[c.ID]; d != nil {
			return d, nil
		}
		if c.ID == 1 && name == localCluster && s.k8sDeployer != nil {
			return s.k8sDeployer, nil
		}
		if !required && s.auth.demo && s.k8sDeployer == nil && len(s.clusterDeployers) == 0 && (c.ID == 1 || c.ID == 2) {
			return nil, nil
		}
		break
	}
	return nil, fmt.Errorf("集群 %q 未连接真实 K8s，请配置并测试目标集群的 kubeconfig", name)
}

func (s *KubeDockService) AddCluster(name, env, apiServer, kubeconfig string) (*ClusterConfig, error) {
	name, apiServer = strings.TrimSpace(name), strings.TrimRight(strings.TrimSpace(apiServer), "/")
	if name == "" {
		return nil, fmt.Errorf("集群名称不能为空")
	}
	if env == "" {
		env = "dev"
	}
	item := ClusterConfig{Name: name, Environment: env, Status: "unverified", AuthMasked: "未配置"}
	var d *cd.K8sDeployer
	if strings.TrimSpace(kubeconfig) != "" && kubeconfig != "demo-kubeconfig-content" {
		client, server, err := cd.NewUploadedCluster(kubeconfig)
		if err != nil {
			return nil, err
		}
		if apiServer != "" && apiServer != strings.TrimRight(server, "/") {
			return nil, fmt.Errorf("API Server 与 kubeconfig 当前上下文不一致")
		}
		item.APIServer = server
		item.AuthMasked = "kubeconfig (已加密)"
		d = client
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range s.clusters {
		if c.Name == name {
			return nil, fmt.Errorf("集群 %q 已存在", name)
		}
	}
	item.ID = s.nextClusterID
	s.nextClusterID++
	if d != nil {
		s.clusterDeployers[item.ID] = d
		s.clusterSecrets[item.ID] = kubeconfig
	}
	s.clusters = append(s.clusters, item)
	s.persistAsyncLocked()
	return &item, nil
}

func (s *KubeDockService) DeleteCluster(id int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, c := range s.clusters {
		if c.ID != id {
			continue
		}
		for _, app := range s.apps {
			for _, e := range app.Environments {
				if e.Cluster == c.Name {
					return fmt.Errorf("集群仍被环境 %s/%s 使用", app.Code, e.Code)
				}
			}
		}
		for _, l := range s.swimlanes {
			for _, svc := range l.Services {
				if svc.LiveK8s && svc.Cluster == c.Name {
					return fmt.Errorf("集群仍被泳道 %s 使用", l.Code)
				}
			}
		}
		s.clusterGrants = slices.DeleteFunc(s.clusterGrants, func(g ClusterNamespaceGrant) bool { return g.ClusterID == id })
		delete(s.clusterSecrets, id)
		delete(s.clusterDeployers, id)
		s.clusters = append(s.clusters[:i], s.clusters[i+1:]...)
		s.persistAsyncLocked()
		return nil
	}
	return fmt.Errorf("cluster %d not found", id)
}

func (s *KubeDockService) TestClusterLive(ctx context.Context, id int64) (*TestResult, error) {
	s.mu.RLock()
	var name string
	for _, c := range s.clusters {
		if c.ID == id {
			name = c.Name
			break
		}
	}
	d, err := s.clusterLocked(name, true)
	s.mu.RUnlock()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	start := time.Now()
	ver, nodes, err := d.Probe(ctx)
	result := &TestResult{OK: err == nil, CheckedAt: time.Now(), LatencyMS: int(time.Since(start).Milliseconds()), Message: fmt.Sprintf("已连接 %s (%s)，部署权限需另行确认", name, ver)}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.clusters {
		c := &s.clusters[i]
		if c.ID != id {
			continue
		}
		c.LastCheckedAt = result.CheckedAt
		c.K8sVersion, c.NodeCount, c.Status = ver, nodes, "connected"
		if err != nil {
			c.Status = "warning"
			result.Message = "连接失败，请检查 API Server、证书和网络"
		}
		s.persistAsyncLocked()
		return result, nil
	}
	return nil, fmt.Errorf("cluster %d not found", id)
}
