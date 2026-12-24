package workflow

// NodeType enumerates supported workflow graph node types.
type NodeType string

const (
	NodeStart       NodeType = "start"
	NodeApproval    NodeType = "approval"
	NodeGateway     NodeType = "gateway"
	NodeFreezeGate  NodeType = "freeze_gate"
	NodeScriptTask  NodeType = "script_task"
	NodeServiceTask NodeType = "service_task"
	NodeEnd         NodeType = "end"
)

// ServiceTask action constants.
const (
	ActionIAMTempBinding = "iam_temp_binding"
	ActionHTTPWebhook    = "http_webhook"
	ActionNotify         = "notify"
	ActionK8sChange      = "k8s_change"
	ActionAppRelease     = "app_release"
)

// Failure policy constants for executable nodes.
const (
	FailurePolicyWaitRetry = "fail_and_wait_retry"
	FailurePolicyContinue  = "continue"
)

// FormField defines a dynamic form field in a workflow definition or ops script parameter schema.
type FormField struct {
	Key         string   `json:"key"`
	Label       string   `json:"label"`
	Type        string   `json:"type"` // text|number|select|textarea|boolean|app_select|cluster_select|env_select|role_select|secret
	Required    bool     `json:"required,omitempty"`
	Default     any      `json:"default,omitempty"`
	Options     []string `json:"options,omitempty"`
	Description string   `json:"description,omitempty"`
	Secret      bool     `json:"secret,omitempty"`
}

// NodePosition stores optional canvas coordinates for visual workflow editors.
type NodePosition struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// ApprovalConfig configures a Flowable UserTask-equivalent approval node.
type ApprovalConfig struct {
	Mode              string   `json:"mode,omitempty"`                // "any" (OR) | "all" (AND)
	Approvers         []string `json:"approvers,omitempty"`           // explicit usernames
	ApproverGroups    []string `json:"approver_groups,omitempty"`     // IAM group codes or IDs
	ApproverRoles     []string `json:"approver_roles,omitempty"`      // role codes
	ApproverSources   []string `json:"approver_sources,omitempty"`    // primary_owner|backup_owner|platform_admin|team_lead
	ForbidSelfApprove bool     `json:"forbid_self_approve,omitempty"` // forbid requester self-approval
	TimeoutHours      int      `json:"timeout_hours,omitempty"`
	Notify            bool     `json:"notify,omitempty"`
}

// FreezeGateConfig configures an environment change-freeze gate node.
type FreezeGateConfig struct {
	EnvironmentExpr        string `json:"environment_expr,omitempty"` // e.g. "{{form.env}}" or "prod"
	AllowEmergencyRollback bool   `json:"allow_emergency_rollback,omitempty"`
}

// ScriptTaskConfig configures an ops script execution node.
type ScriptTaskConfig struct {
	ScriptCode    string            `json:"script_code,omitempty"`
	ScriptVersion int               `json:"script_version,omitempty"` // 0 = latest version
	Language      string            `json:"language,omitempty"`       // shell|python (used for inline)
	Image         string            `json:"image,omitempty"`
	InlineContent string            `json:"inline_content,omitempty"`
	ClusterID     int64             `json:"cluster_id,omitempty"`
	Namespace     string            `json:"namespace,omitempty"`
	TimeoutSec    int               `json:"timeout_sec,omitempty"`
	Params        map[string]string `json:"params,omitempty"`
	FailurePolicy string            `json:"failure_policy,omitempty"` // fail_and_wait_retry|continue
}

// ServiceTaskConfig configures an automated platform action or webhook node.
type ServiceTaskConfig struct {
	Action        string         `json:"action"` // iam_temp_binding|http_webhook|notify|k8s_change|app_release
	Params        map[string]any `json:"params,omitempty"`
	FailurePolicy string         `json:"failure_policy,omitempty"` // fail_and_wait_retry|continue
}

// Node represents a single node in a workflow graph.
type Node struct {
	Key         string             `json:"key"`
	Type        NodeType           `json:"type"`
	Name        string             `json:"name"`
	Description string             `json:"description,omitempty"`
	Position    *NodePosition      `json:"position,omitempty"`
	Approval    *ApprovalConfig    `json:"approval,omitempty"`
	FreezeGate  *FreezeGateConfig  `json:"freeze_gate,omitempty"`
	ScriptTask  *ScriptTaskConfig  `json:"script_task,omitempty"`
	ServiceTask *ServiceTaskConfig `json:"service_task,omitempty"`
}

// Edge represents a directed transition between two workflow nodes.
type Edge struct {
	ID        string `json:"id,omitempty"`
	From      string `json:"from"`
	To        string `json:"to"`
	Label     string `json:"label,omitempty"`
	Condition string `json:"condition,omitempty"`
	IsDefault bool   `json:"is_default,omitempty"`
	Priority  int    `json:"priority,omitempty"`
}

// Graph defines the complete directed acyclic workflow topology.
type Graph struct {
	Nodes []Node `json:"nodes"`
	Edges []Edge `json:"edges"`
}

// ValidationResult describes the result of validating a workflow graph.
type ValidationResult struct {
	Valid            bool     `json:"valid"`
	Errors           []string `json:"errors,omitempty"`
	TopologicalOrder []string `json:"topological_order,omitempty"`
	ReachableCount   int      `json:"reachable_count"`
}
