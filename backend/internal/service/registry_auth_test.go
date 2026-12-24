package service

import (
	"bytes"
	"testing"
)

func TestBoundRegistryPullSecretUsesCurrentCredentials(t *testing.T) {
	svc := NewKubeDockService(nil, nil, nil)
	item, err := svc.AddRegistry("private", "generic", "https://ghcr.io", "org", "robot", "original-token")
	if err != nil {
		t.Fatal(err)
	}
	app := &AppSummary{RegistryID: item.ID}
	const image = "ghcr.io/org/image:build"
	before, err := svc.registryPullSecretLocked(app, image, "k8s_live")
	if err != nil || before == nil || !bytes.Contains(before.DockerConfig, []byte("original-token")) {
		t.Fatal("missing registry credentials", err)
	}
	unrelated, err := svc.registryPullSecretLocked(app, "harbor.example.org/org/image:v1", "k8s_live")
	if err != nil || unrelated != nil {
		t.Fatal("attached registry credentials to an unrelated host", err)
	}
	if _, err := svc.RotateRegistryCredentials(item.ID, "robot", "rotated-token"); err != nil {
		t.Fatal(err)
	}
	after, err := svc.registryPullSecretLocked(app, image, "k8s_live")
	if err != nil || after == nil || before.Name != after.Name || !bytes.Contains(after.DockerConfig, []byte("rotated-token")) {
		t.Fatal("rotation did not refresh existing credential binding", err)
	}
}
