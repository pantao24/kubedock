package service

import (
	"errors"
	"net/url"
	"strings"

	"github.com/kubedock/kubedock/internal/engine/ci"
)

type gitSecret struct {
	Token         string `json:"token,omitempty"`
	SSHPrivateKey string `json:"ssh_private_key,omitempty"`
	KnownHosts    string `json:"known_hosts,omitempty"`
}

func (s *KubeDockService) gitAuthLocked(id int64, repository string) (ci.GitAuth, error) {
	repo, err := url.Parse(repository)
	if strings.HasPrefix(repository, "git@") {
		host, path, _ := strings.Cut(strings.TrimPrefix(repository, "git@"), ":")
		repo, err = url.Parse("ssh://git@" + host + "/" + path)
	}
	for _, credential := range s.gitCreds {
		if credential.ID != id {
			continue
		}
		secret := s.gitSecrets[id]
		auth := ci.GitAuth{Username: credential.Username, Token: secret.Token, SSHPrivateKey: secret.SSHPrivateKey, KnownHosts: secret.KnownHosts}
		if auth.Empty() {
			return ci.GitAuth{}, errors.New("Git 凭据没有可用密钥，请重新添加")
		}
		base, baseErr := url.Parse(credential.BaseURL)
		if err != nil || baseErr != nil || repo.Hostname() == "" || !strings.EqualFold(base.Hostname(), repo.Hostname()) {
			return ci.GitAuth{}, errors.New("Git 仓库与凭据的主机不一致")
		}
		if auth.Token != "" && (repo.Scheme != "https" || !strings.EqualFold(base.Host, repo.Host)) {
			return ci.GitAuth{}, errors.New("Git Token 需要使用与凭据匹配的 HTTPS 仓库地址")
		}
		if auth.SSHPrivateKey != "" && repo.Scheme != "ssh" {
			return ci.GitAuth{}, errors.New("Git SSH 私钥需要使用 SSH 仓库地址")
		}
		return auth, nil
	}
	return ci.GitAuth{}, errors.New("应用绑定的 Git 凭据不存在")
}
