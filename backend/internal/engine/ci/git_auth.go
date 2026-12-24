package ci

import (
	"encoding/base64"
	"net/url"
	"strings"
)

type GitAuth struct {
	Username, Token, SSHPrivateKey, KnownHosts string
}

func (a GitAuth) Empty() bool { return a.Token == "" && a.SSHPrivateKey == "" }

func (a GitAuth) Redact(message string) string {
	for _, secret := range []string{a.Token, a.SSHPrivateKey} {
		if secret == "" {
			continue
		}
		for _, form := range []string{secret, url.QueryEscape(secret), url.PathEscape(secret), base64.StdEncoding.EncodeToString([]byte(secret))} {
			message = strings.ReplaceAll(message, form, "***")
		}
	}
	if a.SSHPrivateKey != "" {
		for _, line := range strings.Split(a.SSHPrivateKey, "\n") {
			if line = strings.TrimSpace(line); line != "" {
				message = strings.ReplaceAll(message, line, "***")
			}
		}
	}
	return message
}

const gitAuthScript = `if [ -f /git-auth/token ]; then
  export GIT_ASKPASS=/git-auth/askpass
  export LC_ALL=C
else
  export GIT_SSH_COMMAND='ssh -i /git-auth/id -o IdentitiesOnly=yes -o BatchMode=yes -o StrictHostKeyChecking=yes -o UserKnownHostsFile=/git-auth/known_hosts'
fi
`

const gitAskPass = `#!/bin/sh
case "$1" in
  Username*) cat /git-auth/username ;;
  Password*) cat /git-auth/token ;;
  *) exit 1 ;;
esac
`

func (a GitAuth) secretData() map[string][]byte {
	if a.Token != "" {
		username := a.Username
		if username == "" {
			username = "oauth2"
		}
		return map[string][]byte{"username": []byte(username), "token": []byte(a.Token), "askpass": []byte(gitAskPass)}
	}
	return map[string][]byte{"id": []byte(a.SSHPrivateKey), "known_hosts": []byte(a.KnownHosts)}
}
