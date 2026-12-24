package service

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestGitSSHCredentialSnapshot(t *testing.T) {
	t.Setenv("KUBEDOCK_SECRET_KEY", "test-only-git-ssh-key-at-least-32-bytes")
	s := newTestService()
	seed, err := s.marshalStateLocked()
	if err != nil {
		t.Fatal(err)
	}
	st := &snapshotStore{raw: seed, writes: make(chan []byte, 1), resume: make(chan struct{})}
	close(st.resume)
	if err = s.AttachStore(t.Context(), st, ""); err != nil {
		t.Fatal(err)
	}
	const key = "-----BEGIN OPENSSH PRIVATE KEY-----\nprivate-test-key\n-----END OPENSSH PRIVATE KEY-----\n"
	const known = "git.example.com ssh-ed25519 pinned"
	item, err := s.AddGitCredentialWithSSH("SSH", "gitea", "https://git.example.com", "git", "", key, known)
	if err != nil {
		t.Fatal(err)
	}
	live, err := json.Marshal(item)
	if err != nil || bytes.Contains(live, []byte("private-test-key")) {
		t.Fatal("credential response leaked key material")
	}
	raw := <-st.writes
	if bytes.Contains(raw, []byte("private-test-key")) {
		t.Fatal("snapshot leaked key material")
	}
	restored := newTestService()
	if err = restored.AttachStore(t.Context(), &snapshotStore{raw: raw}, ""); err != nil {
		t.Fatal(err)
	}
	auth, err := restored.gitAuthLocked(item.ID, "git@git.example.com:team/repo.git")
	if err != nil || auth.SSHPrivateKey != key || auth.KnownHosts != known {
		t.Fatal("SSH credential was not restored", err)
	}
}
