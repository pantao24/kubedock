package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/kubedock/kubedock/internal/db"
	"github.com/kubedock/kubedock/internal/provider/notify"
	core "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func installWaveTwoPolicy(s *KubeDockService, kind string, notify bool) {
	action, _ := changeAction(kind)
	p := s.policies[1].clone()
	p.ID = 100
	p.Action = action
	p.NotifyEnabled = notify
	p.ExplicitApprovers = []string{"limin"}
	s.policies = append(s.policies, p)
}

func TestWaveTwoResourceWrites(t *testing.T) {
	var store *db.PostgresStore
	if dsn := os.Getenv("KUBEDOCK_TEST_DSN"); dsn != "" {
		var err error
		store, err = db.NewPostgresStore(t.Context(), dsn)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(store.Close)
		if err = store.Migrate(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	for _, kind := range []string{"prod_edit_compute", "prod_edit_env", "prod_configmap_write"} {
		t.Run(kind, func(t *testing.T) {
			s, k, q := scaleFixture(t)
			if store != nil {
				s.changes, s.store = store, store
			}
			installWaveTwoPolicy(s, kind, false)
			q.Kind, q.TargetReplicas = kind, nil
			deps := k.AppsV1().Deployments(q.Namespace)
			dep, err := deps.Get(t.Context(), q.ResourceName, metav1.GetOptions{})
			if err != nil {
				t.Fatal(err)
			}
			q.Container = dep.Spec.Template.Spec.Containers[0].Name
			q.CPURequest, q.CPULimit = "100m", "250m"
			q.EnvVars = []core.EnvVar{{Name: "TOKEN", Value: "sensitive-token-value"}}
			if kind == "prod_configmap_write" {
				q.ResourceName, q.ResourceKind, q.Container = "test-config", "ConfigMap", ""
				q.Data = map[string]string{"key": "secret-config-value"}
			}
			result, err := s.CreateChangeRequest(t.Context(), q, "zhangwei")
			if err != nil {
				t.Fatal(err)
			}
			result = voteScale(t, s, result.ID, "limin")
			if result.Status != "succeeded" {
				t.Fatal(result.Status, result.Message)
			}
			encoded, _ := json.Marshal(result)
			if strings.Contains(string(encoded), "sensitive-token-value") || strings.Contains(string(encoded), "secret-config-value") {
				t.Fatal("values leaked")
			}
			if kind == "prod_configmap_write" {
				cm, err := k.CoreV1().ConfigMaps(q.Namespace).Get(t.Context(), q.ResourceName, metav1.GetOptions{})
				if err != nil || cm.Data["key"] != "secret-config-value" || cm.Annotations["kubedock.io/last-operator"] != "zhangwei" {
					t.Fatal(cm, err)
				}
			} else {
				dep, err := deps.Get(t.Context(), q.ResourceName, metav1.GetOptions{})
				if err != nil || dep.Annotations["kubedock.io/last-operator"] != "zhangwei" {
					t.Fatal(dep, err)
				}
				c := dep.Spec.Template.Spec.Containers[0]
				if kind == "prod_edit_compute" && (c.Resources.Requests.Cpu().MilliValue() != 100 || c.Resources.Limits.Cpu().MilliValue() != 250) {
					t.Fatal(c.Resources)
				}
				if kind == "prod_edit_env" && (len(c.Env) != 1 || c.Env[0].Value != "sensitive-token-value") {
					t.Fatal("environment patch failed")
				}
			}
			found := false
			for _, entry := range s.ListAuditLogs() {
				if entry.Action == kind && entry.Status == "succeeded" {
					found = true
				}
			}
			if !found {
				t.Fatal("missing execution audit")
			}
			if store != nil {
				deadline := time.NewTimer(2 * time.Second)
				defer deadline.Stop()
				for {
					rows, err := store.ListAuditLogs(t.Context(), 100)
					if err != nil {
						t.Fatal(err)
					}
					found := false
					for _, entry := range rows {
						if entry.Action == kind && entry.Status == "succeeded" && entry.Resource == fmt.Sprintf("change/%d", result.ID) {
							found = true
							break
						}
					}
					if found {
						break
					}
					select {
					case <-deadline.C:
						t.Fatal("missing persisted audit")
					case <-time.After(20 * time.Millisecond):
					}
				}
			}
		})
	}
}

type changeNotifierStub struct {
	messages chan notify.Message
	release  chan struct{}
}

func (n changeNotifierStub) Send(ctx context.Context, _ notify.Target, msg notify.Message) error {
	select {
	case n.messages <- msg:
	case <-ctx.Done():
		return ctx.Err()
	}
	select {
	case <-n.release:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func TestWaveTwoExecApprovalWindow(t *testing.T) {
	s, k, q := scaleFixture(t)
	q.Kind, q.ResourceKind, q.ResourceName, q.TargetReplicas = "prod_exec", "Pod", "test-pod", nil
	q.Container = "app"
	installWaveTwoPolicy(s, q.Kind, true)
	// An explicit second approver provides independent review for a namespace-level request.
	s.policies[len(s.policies)-1].ExplicitApprovers = []string{"limin"}
	n := changeNotifierStub{make(chan notify.Message, 8), make(chan struct{})}
	defer close(n.release)
	s.notifier = n
	s.notifications = []NotificationChannel{{ID: 88, Name: "stub", Enabled: true, Events: []string{"approval_required"}}}
	s.notifySecrets[88] = "https://notify.example.org/hooks/approval"
	_, err := k.CoreV1().Pods(q.Namespace).Create(t.Context(), &core.Pod{ObjectMeta: metav1.ObjectMeta{Name: q.ResourceName, UID: "pod-1"}, Spec: core.PodSpec{Containers: []core.Container{{Name: q.Container}}}}, metav1.CreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	issue := func() (*ClusterExecTicketResponse, error) {
		return s.IssueClusterPodExecTicket(q.ClusterID, q.Namespace, q.ResourceName, q.Container, "auto", "zhangwei")
	}
	var required *ApprovalRequiredError
	if _, err = issue(); !errors.As(err, &required) {
		t.Fatalf("expected approval_required, got %v", err)
	}
	c, err := s.CreateChangeRequest(t.Context(), q, "zhangwei")
	if err != nil {
		t.Fatal(err)
	}
	c = voteScale(t, s, c.ID, "limin")
	if c.Status != "succeeded" || time.Until(c.ExecUntil) < 29*time.Minute {
		t.Fatal(c.Status, c.Message, c.ExecUntil)
	}
	ticket, err := issue()
	if err != nil {
		t.Fatal(err)
	}
	if ticket.ExecUntil == nil || !ticket.ExecUntil.Equal(c.ExecUntil) {
		t.Fatalf("expected approval expiry %v in ticket response, got %v", c.ExecUntil, ticket.ExecUntil)
	}
	if _, _, err = s.ConsumeClusterPodExecTicket(ticket.Ticket, q.ClusterID, q.Namespace, q.ResourceName); err != nil {
		t.Fatal(err)
	}
	if err = s.changes.MutateChange(t.Context(), c.ID, 0, nil, func(raw []byte) (string, []byte, error) {
		var stored ChangeRequest
		if err := json.Unmarshal(raw, &stored); err != nil {
			return "", nil, err
		}
		stored.ExecUntil = time.Now().Add(-time.Second)
		data, err := json.Marshal(stored)
		return stored.Status, data, err
	}); err != nil {
		t.Fatal(err)
	}
	if _, err = issue(); !errors.As(err, &required) {
		t.Fatalf("expected expired grant to be denied, got %v", err)
	}
	seen := map[string]bool{}
	for range 3 {
		select {
		case msg := <-n.messages:
			seen[msg.EventType] = true
			if !strings.Contains(msg.Summary, fmt.Sprintf("#%d", c.ID)) || !strings.Contains(msg.Summary, q.ResourceName) || msg.Actor != "zhangwei" {
				t.Fatal(msg)
			}
		case <-time.After(time.Second):
			t.Fatal("notification missing")
		}
	}
	for _, e := range []string{"approval_required", "approval_approved", "approval_execution_succeeded"} {
		if !seen[e] {
			t.Fatal(seen)
		}
	}
}

func TestWaveTwoFreezeRetryAndReconciliation(t *testing.T) {
	s, k, q := scaleFixture(t)
	q.Kind, q.ResourceKind, q.ResourceName, q.TargetReplicas = "prod_configmap_write", "ConfigMap", "approved-config", nil
	q.Data = map[string]string{"feature": "enabled"}
	installWaveTwoPolicy(s, q.Kind, false)
	c, err := s.CreateChangeRequest(t.Context(), q, "zhangwei")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.SetFreezeWindow("zhangwei", true, "test"); err != nil {
		t.Fatal(err)
	}
	if result := voteScale(t, s, c.ID, "limin"); result.Status != "blocked_freeze" {
		t.Fatal(result.Status, result.Message)
	}
	for _, action := range k.Actions() {
		if action.GetResource().Resource == "configmaps" && action.GetVerb() == "create" {
			t.Fatal("wrote ConfigMap during freeze")
		}
	}
	if _, err = s.SetFreezeWindow("zhangwei", false, ""); err != nil {
		t.Fatal(err)
	}
	if result, err := s.RetryChangeRequest(t.Context(), c.ID, "zhangwei"); err != nil || result.Status != "succeeded" {
		t.Fatal(result, err)
	}
	// Simulate a crash after the Kubernetes write and before the terminal DB transition.
	if err = s.changes.MutateChange(t.Context(), c.ID, 0, nil, func(raw []byte) (string, []byte, error) {
		var stored ChangeRequest
		if err := json.Unmarshal(raw, &stored); err != nil {
			return "", nil, err
		}
		stored.Status = "executing"
		data, err := json.Marshal(stored)
		return stored.Status, data, err
	}); err != nil {
		t.Fatal(err)
	}
	k.ClearActions()
	if err = s.ReconcileExecutingChanges(t.Context()); err != nil {
		t.Fatal(err)
	}
	rows, err := s.ListChangeRequests(t.Context(), "succeeded", "zhangwei")
	if err != nil || len(rows) != 1 || rows[0].ID != c.ID {
		t.Fatal(rows, err)
	}
	for _, action := range k.Actions() {
		if action.GetVerb() != "get" {
			t.Fatal("reconciliation replayed the write", action)
		}
	}
}
