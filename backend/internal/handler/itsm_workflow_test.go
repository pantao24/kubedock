package handler

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/kubedock/kubedock/internal/engine/cd"
	"github.com/kubedock/kubedock/internal/engine/ci"
	"github.com/kubedock/kubedock/internal/realtime"
	"github.com/kubedock/kubedock/internal/service"
)

func TestITSMWorkflowRESTAPIContract(t *testing.T) {
	t.Setenv("KUBEDOCK_DEMO_AUTH", "true")
	hub := realtime.NewHub()
	svc := service.NewKubeDockService(ci.NewMockRunner(), cd.NewMockDeployer(), hub)
	srv := NewServer(svc, hub)

	req := func(want int, actor, method, path, body string) string {
		t.Helper()
		w := authRequest(srv, method, path, body, actor, nil)
		if w.Code != want {
			t.Fatalf("%s %s (actor=%s): got %d want %d, body=%s", method, path, actor, w.Code, want, w.Body.String())
		}
		return w.Body.String()
	}

	const admin = "zhangwei"
	const dev = "xiaoming"

	// 1. Auth & RBAC enforcement
	req(401, "", "GET", "itsm/workflows", "")
	req(401, "", "GET", "itsm/scripts", "")
	req(403, dev, "POST", "itsm/scripts", `{"code":"dev-bad","name":"x","language":"shell","content":"echo 1"}`)
	req(403, dev, "POST", "itsm/freeze-windows", `{"name":"x","start_at":"2026-12-25T00:00:00Z","end_at":"2026-12-26T00:00:00Z"}`)

	// 2. Ops Scripts: list built-in -> publish v1 & v2 -> list versions -> dry-run
	scriptsBody := req(200, admin, "GET", "itsm/scripts", "")
	if !strings.Contains(scriptsBody, "check-pod-health") || !strings.Contains(scriptsBody, "db-migration-precheck") {
		t.Fatalf("missing built-in scripts: %s", scriptsBody)
	}
	req(201, admin, "POST", "itsm/scripts", `{"code":"cache-warmup","name":"缓存预热","language":"shell","content":"echo warming $OPS_PARAM_TARGET","params_schema":[{"key":"target","label":"目标","type":"text","required":true}]}`)
	req(201, admin, "POST", "itsm/scripts", `{"code":"cache-warmup","name":"缓存预热 v2","language":"shell","content":"echo warming v2 $OPS_PARAM_TARGET","params_schema":[{"key":"target","label":"目标","type":"text","required":true}]}`)
	versBody := req(200, dev, "GET", "itsm/scripts/cache-warmup/versions", "")
	if !strings.Contains(versBody, `"version":2`) || !strings.Contains(versBody, `"version":1`) {
		t.Fatalf("expected versions 1 and 2: %s", versBody)
	}
	dryRunBody := req(200, dev, "POST", "itsm/scripts/cache-warmup/dry-run", `{"params":{"target":"redis-prod"}}`)
	if !strings.Contains(dryRunBody, "[dry-run/sandbox-mock]") || !strings.Contains(dryRunBody, `"exit_code":0`) {
		t.Fatalf("unexpected dry-run output: %s", dryRunBody)
	}

	// 3. Workflow Definitions: list built-in -> validate graph -> publish v1 -> list versions
	wfsBody := req(200, dev, "GET", "itsm/workflows", "")
	for _, code := range []string{"wf-prod-release", "wf-k8s-prod-change", "wf-ops-script-auto", "wf-temp-access", "wf-general-ops"} {
		if !strings.Contains(wfsBody, code) {
			t.Fatalf("missing built-in workflow %s in %s", code, wfsBody)
		}
	}
	badVal := req(200, dev, "POST", "itsm/workflows/validate", `{"nodes":[{"key":"start","type":"start","name":"S"},{"key":"gw","type":"gateway","name":"GW"},{"key":"a","type":"approval","name":"A"}],"edges":[{"from":"start","to":"gw"},{"from":"gw","to":"a","condition":"form.env == \"prod\""}]}`)
	if !strings.Contains(badVal, `"valid":false`) {
		t.Fatalf("expected invalid graph missing default edge: %s", badVal)
	}
	req(201, admin, "POST", "itsm/workflows", `{"code":"wf-custom-ops","name":"自定义审批流","category":"general","graph":{"nodes":[{"key":"start","type":"start","name":"发起"},{"key":"app","type":"approval","name":"审批","approval":{"mode":"any","approvers":["limin"]}},{"key":"ntf","type":"service_task","name":"通知","service_task":{"action":"notify"}}],"edges":[{"from":"start","to":"app"},{"from":"app","to":"ntf"}]}}`)
	wfVers := req(200, dev, "GET", "itsm/workflows/wf-custom-ops/versions", "")
	if !strings.Contains(wfVers, `"version":1`) {
		t.Fatalf("expected workflow version 1: %s", wfVers)
	}

	// 4. Trigger Bindings: list -> create -> update -> resolve -> delete
	tbList := req(200, dev, "GET", "itsm/trigger-bindings", "")
	if !strings.Contains(tbList, "app_release") {
		t.Fatalf("missing built-in trigger bindings: %s", tbList)
	}
	var createdTB service.TriggerBinding
	tbBody := req(201, admin, "POST", "itsm/trigger-bindings", `{"trigger_event":"custom_ops","name":"自定义事件绑定","priority":5,"match_conditions":{"env":"staging"},"definition_code":"wf-custom-ops"}`)
	if err := json.Unmarshal([]byte(tbBody), &createdTB); err != nil || createdTB.ID == 0 {
		t.Fatalf("decode created trigger binding failed: %s %v", tbBody, err)
	}
	req(200, admin, "PUT", fmt.Sprintf("itsm/trigger-bindings/%d", createdTB.ID), `{"trigger_event":"custom_ops","name":"自定义事件绑定-更新","priority":1,"match_conditions":{"env":"staging"},"definition_code":"wf-custom-ops"}`)
	resolveBody := req(200, dev, "POST", "itsm/trigger-bindings/resolve", `{"trigger_event":"custom_ops","context":{"env":"staging"}}`)
	if !strings.Contains(resolveBody, `"matched":true`) || !strings.Contains(resolveBody, "wf-custom-ops") {
		t.Fatalf("unexpected trigger resolve: %s", resolveBody)
	}
	req(204, admin, "DELETE", fmt.Sprintf("itsm/trigger-bindings/%d", createdTB.ID), "")

	// 5. Workflow Instances: start -> get -> comment -> transfer -> approve -> list
	now := time.Now().UTC()
	plannedStart := now.Add(30 * time.Minute).Format(time.RFC3339)
	plannedEnd := now.Add(90 * time.Minute).Format(time.RFC3339)
	var inst service.WorkflowInstanceDetail
	instBody := req(201, dev, "POST", "itsm/instances", fmt.Sprintf(`{"definition_code":"wf-custom-ops","title":"API工单测试","environment":"prod","planned_start_at":"%s","planned_end_at":"%s"}`, plannedStart, plannedEnd))
	if err := json.Unmarshal([]byte(instBody), &inst); err != nil || inst.ID == 0 {
		t.Fatalf("decode instance failed: %s %v", instBody, err)
	}
	req(200, dev, "GET", fmt.Sprintf("itsm/instances/%d", inst.ID), "")
	req(200, dev, "POST", fmt.Sprintf("itsm/instances/%d/comment", inst.ID), `{"content":"已补充变更方案"}`)
	req(200, "limin", "POST", fmt.Sprintf("itsm/instances/%d/transfer", inst.ID), `{"target_user":"wangfang","comment":"请代审"}`)
	approvedBody := req(200, "wangfang", "POST", fmt.Sprintf("itsm/instances/%d/approve", inst.ID), `{"comment":"同意"}`)
	if !strings.Contains(approvedBody, `"status":"succeeded"`) {
		t.Fatalf("expected succeeded after approval: %s", approvedBody)
	}
	listBody := req(200, dev, "GET", "itsm/instances?scope=created_by_me", "")
	if !strings.Contains(listBody, inst.TicketNo) {
		t.Fatalf("expected ticket %s in list: %s", inst.TicketNo, listBody)
	}

	// Reject + Withdraw paths
	var instReject service.WorkflowInstanceDetail
	_ = json.Unmarshal([]byte(req(201, dev, "POST", "itsm/instances", `{"definition_code":"wf-custom-ops","title":"将被驳回"}`)), &instReject)
	rejBody := req(200, "limin", "POST", fmt.Sprintf("itsm/instances/%d/reject", instReject.ID), `{"comment":"风险较高"}`)
	if !strings.Contains(rejBody, `"status":"rejected"`) {
		t.Fatalf("expected rejected: %s", rejBody)
	}

	var instWithdraw service.WorkflowInstanceDetail
	_ = json.Unmarshal([]byte(req(201, dev, "POST", "itsm/instances", `{"definition_code":"wf-custom-ops","title":"将被撤回"}`)), &instWithdraw)
	wdBody := req(200, dev, "POST", fmt.Sprintf("itsm/instances/%d/withdraw", instWithdraw.ID), `{"reason":"取消"}`)
	if !strings.Contains(wdBody, `"status":"withdrawn"`) {
		t.Fatalf("expected withdrawn: %s", wdBody)
	}

	// 6. Freeze Windows CRUD + Change Calendar Aggregation
	var fw service.TimedFreezeWindow
	fwStart := now.Add(-15 * time.Minute).Format(time.RFC3339)
	fwEnd := now.Add(2 * time.Hour).Format(time.RFC3339)
	fwBody := req(201, admin, "POST", "itsm/freeze-windows", fmt.Sprintf(`{"name":"元旦封网","reason":"节假日封网","environments":["prod"],"start_at":"%s","end_at":"%s"}`, fwStart, fwEnd))
	if err := json.Unmarshal([]byte(fwBody), &fw); err != nil || fw.ID == 0 {
		t.Fatalf("decode freeze window failed: %s %v", fwBody, err)
	}
	req(200, dev, "GET", "itsm/freeze-windows", "")
	req(200, admin, "PUT", fmt.Sprintf("itsm/freeze-windows/%d", fw.ID), fmt.Sprintf(`{"name":"元旦封网-更新","reason":"节假日封网","environments":["prod"],"start_at":"%s","end_at":"%s","enabled":true}`, fwStart, fwEnd))

	calStart := now.Add(-24 * time.Hour).Format(time.RFC3339)
	calEnd := now.Add(48 * time.Hour).Format(time.RFC3339)
	var cal service.ChangeCalendarResponse
	calBody := req(200, dev, "GET", fmt.Sprintf("itsm/calendar?start=%s&end=%s", calStart, calEnd), "")
	if err := json.Unmarshal([]byte(calBody), &cal); err != nil {
		t.Fatalf("decode calendar failed: %s %v", calBody, err)
	}
	if cal.Summary.FreezeWindowCount < 1 || cal.Summary.PlannedWorkflowCount < 1 {
		t.Fatalf("expected freeze windows and planned workflows in calendar: %+v", cal.Summary)
	}

	req(204, admin, "DELETE", fmt.Sprintf("itsm/freeze-windows/%d", fw.ID), "")
}
