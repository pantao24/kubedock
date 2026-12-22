package cd

import (
	"context"
	"encoding/json"
	"errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
	"net/url"
	"time"
)

// Uploaded configs are untrusted. Copy only embedded credentials from the selected
// context; never run a local credential plugin or resolve a path on the API host.
func NewUploadedCluster(raw string) (*K8sDeployer, string, error) {
	cfg, err := clientcmd.Load([]byte(raw))
	if err != nil {
		return nil, "", errors.New("无法解析 kubeconfig")
	}
	selected := cfg.Contexts[cfg.CurrentContext]
	if selected == nil {
		return nil, "", errors.New("kubeconfig 缺少有效的 current-context")
	}
	c, u := cfg.Clusters[selected.Cluster], cfg.AuthInfos[selected.AuthInfo]
	if c == nil || u == nil {
		return nil, "", errors.New("kubeconfig 缺少集群或用户")
	}
	endpoint, err := url.Parse(c.Server)
	if err != nil || endpoint.Scheme != "https" || endpoint.Hostname() == "" || endpoint.User != nil || endpoint.RawQuery != "" || endpoint.Fragment != "" || c.ProxyURL != "" || c.InsecureSkipTLSVerify {
		return nil, "", errors.New("kubeconfig 必须使用可校验证书的 HTTPS API Server，且不能通过代理")
	}
	if c.CertificateAuthority != "" || u.ClientCertificate != "" || u.ClientKey != "" || u.TokenFile != "" || u.Exec != nil || u.AuthProvider != nil || (u.Token == "" && (len(u.ClientCertificateData) == 0 || len(u.ClientKeyData) == 0)) {
		return nil, "", errors.New("仅支持内嵌 CA、客户端证书和密钥或 token，不能引用本地文件或凭据插件")
	}
	restCfg := &rest.Config{Host: c.Server, BearerToken: u.Token, Timeout: 30 * time.Second, TLSClientConfig: rest.TLSClientConfig{CAData: c.CertificateAuthorityData, CertData: u.ClientCertificateData, KeyData: u.ClientKeyData, ServerName: c.TLSServerName}}
	client, err := kubernetes.NewForConfig(restCfg)
	if err != nil {
		return nil, "", errors.New("kubeconfig 客户端或证书无效")
	}
	d := NewK8sDeployerFromClient(client, 3*time.Minute, false)
	d.restConfig = rest.CopyConfig(restCfg)
	return d, c.Server, nil
}

func (d *K8sDeployer) Probe(ctx context.Context) (string, int, error) {
	raw, err := d.client.Discovery().RESTClient().Get().AbsPath("/version").Do(ctx).Raw()
	if err != nil {
		return "", 0, err
	}
	var version struct {
		GitVersion string `json:"gitVersion"`
	}
	if json.Unmarshal(raw, &version) != nil || version.GitVersion == "" {
		return "", 0, errors.New("无效的 Kubernetes 版本信息")
	}
	count := 0
	if nodes, err := d.client.CoreV1().Nodes().List(ctx, metav1.ListOptions{}); err == nil {
		count = len(nodes.Items)
	}
	return version.GitVersion, count, nil
}
