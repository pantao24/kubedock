package service

import (
	"fmt"
	"github.com/kubedock/kubedock/internal/engine/dag"
	"github.com/kubedock/kubedock/internal/template"
	"os"
	"strings"

	"github.com/kubedock/kubedock/internal/engine/ci"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
)

func (s *KubeDockService) buildRunnerLocked(id int64) (ci.StepRunner, error) {
	if id == 0 {
		return s.k8sCIRunner, nil
	}
	// Cluster registration and snapshot restoration both validate uploaded
	// kubeconfigs before populating these maps.
	raw := s.clusterSecrets[id]
	if raw == "" || s.clusterDeployers[id] == nil {
		return nil, fmt.Errorf("build cluster %d has no connected kubeconfig", id)
	}
	config, err := clientcmd.Load([]byte(raw))
	if err != nil {
		return nil, fmt.Errorf("invalid kubeconfig for build cluster %d", id)
	}
	selected := config.Contexts[config.CurrentContext]
	if selected == nil {
		return nil, fmt.Errorf("build cluster %d has no current context", id)
	}
	cluster, auth := config.Clusters[selected.Cluster], config.AuthInfos[selected.AuthInfo]
	if cluster == nil || auth == nil {
		return nil, fmt.Errorf("build cluster %d has no server or credentials", id)
	}
	client, err := kubernetes.NewForConfig(&rest.Config{
		Host: cluster.Server, BearerToken: auth.Token,
		TLSClientConfig: rest.TLSClientConfig{CAData: cluster.CertificateAuthorityData, CertData: auth.ClientCertificateData, KeyData: auth.ClientKeyData, ServerName: cluster.TLSServerName},
	})
	if err != nil {
		return nil, fmt.Errorf("cannot initialize build cluster %d", id)
	}
	return ci.NewK8sJobRunnerFromClient(client, os.Getenv("KUBEDOCK_CI_NAMESPACE"), 0, false), nil
}

func (s *KubeDockService) validateBuildClusterLocked(id int64, actor string) error {
	member, ok := s.activeMemberLocked(actor)
	if !ok || member.Role != RolePlatformAdmin {
		return ErrLocalUserForbidden
	}
	if id == 0 {
		return nil
	}
	_, err := s.buildRunnerLocked(id)
	return err
}

func renderBuildPipeline(code string, steps []dag.StepDef, id int64) string {
	raw := template.RenderPipelineYAML(code, steps)
	if id == 0 {
		return raw
	}
	return strings.Replace(raw, "version: v1\n", fmt.Sprintf("version: v1\nbuild_cluster_id: %d\n", id), 1)
}

func (s *KubeDockService) CheckPipelineStepTypes(steps []dag.StepDef) error {
	return validateStepTypes(steps)
}
