package cd

import (
	"context"
	"strings"
	"testing"
	"time"

	"k8s.io/client-go/kubernetes/fake"
)

func TestResolveExecShellCommandAllowlist(t *testing.T) {
	cases := []struct {
		input   string
		wantErr bool
	}{
		{"", false},
		{"auto", false},
		{"sh", false},
		{"/bin/sh", false},
		{"bash", false},
		{"/bin/bash", false},
		{"sh -c cat /etc/shadow", true},
		{"python3", true},
		{"zsh", true},
	}
	for _, tc := range cases {
		cmd, err := ResolveExecShellCommand(tc.input)
		if tc.wantErr {
			if err == nil {
				t.Fatalf("expected error for shell %q, got cmd=%v", tc.input, cmd)
			}
			continue
		}
		if err != nil || len(cmd) == 0 {
			t.Fatalf("expected valid command for %q, got cmd=%v err=%v", tc.input, cmd, err)
		}
	}
}

func TestExecPodGuardrails(t *testing.T) {
	d := NewK8sDeployerFromClient(fake.NewSimpleClientset(), time.Minute, true)

	for _, ns := range []string{"kube-system", "kube-public", "kube-node-lease"} {
		err := d.ExecPod(context.Background(), ExecPodOptions{
			Namespace: ns,
			PodName:   "coredns-0",
			Shell:     "auto",
		})
		if err == nil || !strings.Contains(err.Error(), "系统核心命名空间") {
			t.Fatalf("expected protected namespace rejection for %s, got %v", ns, err)
		}
	}

	err := d.ExecPod(context.Background(), ExecPodOptions{
		Namespace: "dev-trade",
		PodName:   "order-api-0",
		Shell:     "auto",
	})
	if err == nil || !strings.Contains(err.Error(), "REST") {
		t.Fatalf("expected missing REST config error on fake client, got %v", err)
	}
}

func TestTerminalSizeChannelNonBlockingAndClamp(t *testing.T) {
	q := NewTerminalSizeChannel()
	// Push more than buffer capacity without a reader; must never block and keep newest.
	for i := 0; i < 20; i++ {
		q.Push(uint16(80+i), uint16(24+i))
	}
	q.Push(999, 999)
	q.Close()

	var lastW, lastH uint16
	for {
		sz := q.Next()
		if sz == nil {
			break
		}
		lastW, lastH = sz.Width, sz.Height
	}
	if lastW != 500 || lastH != 200 {
		t.Fatalf("expected clamped final size 500x200, got %dx%d", lastW, lastH)
	}
}

func TestStreamPodLogs(t *testing.T) {
	d := NewK8sDeployerFromClient(fake.NewSimpleClientset(), time.Minute, true)
	if _, err := d.StreamPodLogs(t.Context(), "", "web", "", 10, false, false, false); err == nil {
		t.Fatal("accepted empty namespace")
	}
	stream, err := d.StreamPodLogs(t.Context(), "dev-trade", "web", "app", 10, false, false, false)
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	var b [128]byte
	if n, err := stream.Read(b[:]); err != nil || n == 0 {
		t.Fatal(n, err)
	}
}
