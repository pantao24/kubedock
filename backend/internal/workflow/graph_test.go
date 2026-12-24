package workflow

import (
	"strings"
	"testing"
)

func TestValidateGraphValidAndInvalidCases(t *testing.T) {
	valid := Graph{
		Nodes: []Node{
			{Key: "start", Type: NodeStart, Name: "发起"},
			{Key: "gw", Type: NodeGateway, Name: "环境分流"},
			{Key: "approve_prod", Type: NodeApproval, Name: "生产双审", Approval: &ApprovalConfig{Mode: "all"}},
			{Key: "approve_dev", Type: NodeApproval, Name: "开发单审", Approval: &ApprovalConfig{Mode: "any"}},
			{Key: "freeze", Type: NodeFreezeGate, Name: "封网门禁", FreezeGate: &FreezeGateConfig{EnvironmentExpr: "{{form.env}}"}},
			{Key: "run", Type: NodeScriptTask, Name: "巡检脚本", ScriptTask: &ScriptTaskConfig{ScriptCode: "check-pod-health"}},
			{Key: "notify", Type: NodeServiceTask, Name: "通知", ServiceTask: &ServiceTaskConfig{Action: ActionNotify}},
		},
		Edges: []Edge{
			{From: "start", To: "gw"},
			{From: "gw", To: "approve_prod", Condition: `form.env == "prod" && form.tier in ["P0", "P1"]`},
			{From: "gw", To: "approve_dev", IsDefault: true},
			{From: "approve_prod", To: "freeze"},
			{From: "approve_dev", To: "freeze"},
			{From: "freeze", To: "run"},
			{From: "run", To: "notify"},
		},
	}
	res := ValidateGraph(valid)
	if !res.Valid {
		t.Fatalf("expected valid graph, got errors: %v", res.Errors)
	}
	if res.ReachableCount != len(valid.Nodes) || len(res.TopologicalOrder) != len(valid.Nodes) {
		t.Fatalf("unexpected graph metadata: %+v", res)
	}

	// Cycle detection
	cyclic := Graph{
		Nodes: []Node{
			{Key: "start", Type: NodeStart, Name: "发起"},
			{Key: "a", Type: NodeApproval, Name: "A"},
			{Key: "b", Type: NodeApproval, Name: "B"},
		},
		Edges: []Edge{
			{From: "start", To: "a"},
			{From: "a", To: "b"},
			{From: "b", To: "a"},
		},
	}
	if r := ValidateGraph(cyclic); r.Valid || !strings.Contains(strings.Join(r.Errors, ";"), "环路") {
		t.Fatalf("expected cycle error, got: %+v", r)
	}

	// Unreachable island node
	island := Graph{
		Nodes: []Node{
			{Key: "start", Type: NodeStart, Name: "发起"},
			{Key: "notify", Type: NodeServiceTask, Name: "通知", ServiceTask: &ServiceTaskConfig{Action: ActionNotify}},
			{Key: "orphan", Type: NodeApproval, Name: "孤立审批"},
		},
		Edges: []Edge{
			{From: "start", To: "notify"},
		},
	}
	if r := ValidateGraph(island); r.Valid || !strings.Contains(strings.Join(r.Errors, ";"), "孤立节点") {
		t.Fatalf("expected unreachable error, got: %+v", r)
	}

	// Gateway missing default edge
	noDefault := Graph{
		Nodes: []Node{
			{Key: "start", Type: NodeStart, Name: "发起"},
			{Key: "gw", Type: NodeGateway, Name: "网关"},
			{Key: "a", Type: NodeApproval, Name: "A"},
		},
		Edges: []Edge{
			{From: "start", To: "gw"},
			{From: "gw", To: "a", Condition: `form.env == "prod"`},
		},
	}
	if r := ValidateGraph(noDefault); r.Valid || !strings.Contains(strings.Join(r.Errors, ";"), "默认分支") {
		t.Fatalf("expected missing default error, got: %+v", r)
	}

	// Gateway invalid expression syntax
	badExpr := Graph{
		Nodes: []Node{
			{Key: "start", Type: NodeStart, Name: "发起"},
			{Key: "gw", Type: NodeGateway, Name: "网关"},
			{Key: "a", Type: NodeApproval, Name: "A"},
			{Key: "b", Type: NodeApproval, Name: "B"},
		},
		Edges: []Edge{
			{From: "start", To: "gw"},
			{From: "gw", To: "a", Condition: `form.env = "prod"`},
			{From: "gw", To: "b", IsDefault: true},
		},
	}
	if r := ValidateGraph(badExpr); r.Valid || !strings.Contains(strings.Join(r.Errors, ";"), "条件表达式") {
		t.Fatalf("expected bad expression error, got: %+v", r)
	}
}

func TestEvaluateConditionSafeOperators(t *testing.T) {
	vars := map[string]any{
		"form": map[string]any{
			"env":       "prod",
			"replicas":  float64(8),
			"tier":      "P0",
			"reason":    "emergency hotfix for payment",
			"tags":      []any{"pci", "core"},
			"emergency": false,
		},
		"steps": map[string]any{
			"precheck": map[string]any{
				"exit_code": 0,
				"status":    "ok",
			},
		},
	}

	cases := []struct {
		expr string
		want bool
	}{
		{`form.env == "prod"`, true},
		{`form.env == 'dev'`, false},
		{`form.env != "dev"`, true},
		{`form.replicas > 5`, true},
		{`form.replicas >= 8`, true},
		{`form.replicas < 8`, false},
		{`form.replicas <= 8`, true},
		{`form.tier in ["P0", "P1"]`, true},
		{`form.tier in ['P2', 'P3']`, false},
		{`form.reason contains "payment"`, true},
		{`form.tags contains "pci"`, true},
		{`form.tags contains "batch"`, false},
		{`form.env == "prod" && form.replicas > 5 && steps.precheck.exit_code == 0`, true},
		{`(form.env == "dev" || form.tier == "P0") && !form.emergency`, true},
		{`form.missing == null`, true},
		{`form.missing != null`, false},
	}
	for _, tc := range cases {
		got, err := EvaluateCondition(tc.expr, vars)
		if err != nil {
			t.Fatalf("EvaluateCondition(%q) error: %v", tc.expr, err)
		}
		if got != tc.want {
			t.Fatalf("EvaluateCondition(%q) = %v, want %v", tc.expr, got, tc.want)
		}
	}

	// Ensure unsafe/malformed inputs are cleanly rejected
	for _, bad := range []string{
		"",
		`$(whoami)`,
		`form.env == "unclosed`,
		`form.env == "prod" &&`,
		`(form.env == "prod"`,
	} {
		if _, err := EvaluateCondition(bad, vars); err == nil {
			t.Fatalf("expected error for malformed expression %q", bad)
		}
	}
}

func TestRenderTemplateAndValidateForm(t *testing.T) {
	vars := map[string]any{
		"form": map[string]any{
			"env":      "prod",
			"app_code": "order-api",
			"ttl":      4,
		},
		"steps": map[string]any{
			"check": map[string]any{
				"exit_code": 0,
			},
		},
	}
	rendered := RenderTemplate("Deploy {{form.app_code}} to {{ form.env }} (exit={{steps.check.exit_code}}, missing={{form.none}})", vars)
	if rendered != "Deploy order-api to prod (exit=0, missing=)" {
		t.Fatalf("unexpected rendered template: %q", rendered)
	}
	params := RenderParams(map[string]any{
		"ttl":   "{{form.ttl}}",
		"title": "App {{form.app_code}}",
	}, vars)
	if params["ttl"] != 4 || params["title"] != "App order-api" {
		t.Fatalf("unexpected rendered params: %+v", params)
	}

	schema := []FormField{
		{Key: "env", Label: "环境", Type: "select", Required: true, Options: []string{"dev", "prod"}},
		{Key: "ttl_hours", Label: "时长", Type: "number", Default: 4},
		{Key: "db_pass", Label: "密码", Type: "secret", Secret: true},
	}
	norm, secrets, err := ValidateForm(schema, map[string]any{"env": "prod", "db_pass": "s3cr3t"})
	if err != nil {
		t.Fatalf("ValidateForm failed: %v", err)
	}
	if norm["ttl_hours"] != float64(4) || len(secrets) != 1 || secrets[0] != "db_pass" {
		t.Fatalf("unexpected form result: norm=%+v secrets=%v", norm, secrets)
	}
	if _, _, err := ValidateForm(schema, map[string]any{"env": "invalid"}); err == nil {
		t.Fatal("expected invalid select option error")
	}
}
