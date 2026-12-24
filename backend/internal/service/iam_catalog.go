package service

import "strings"

type IAMCatalogAction struct {
	Code             string `json:"code"`
	Resource         string `json:"resource"`
	Action           string `json:"action"`
	Name             string `json:"name"`
	RiskLevel        string `json:"risk_level"`
	SupportsApproval bool   `json:"supports_approval"`
	ExecutorKind     string `json:"executor_kind"`
	HasExecutor      bool   `json:"has_executor"`
	Description      string `json:"description"`
}

type IAMCatalogResource struct {
	Resource string             `json:"resource"`
	Actions  []IAMCatalogAction `json:"actions"`
}

type IAMCatalogDomain struct {
	Domain    string               `json:"domain"`
	Name      string               `json:"name"`
	Resources []IAMCatalogResource `json:"resources"`
}

func IAMPermissionCatalog() []IAMCatalogDomain {
	domains := []IAMCatalogDomain{}
	groups := map[string]int{}
	resources := map[[2]string]int{}
	for _, p := range PermissionCatalog() {
		d, ok := groups[p.Group]
		if !ok {
			d = len(domains)
			groups[p.Group] = d
			domains = append(domains, IAMCatalogDomain{Domain: p.Group, Name: p.GroupLabel})
		}
		resource, action, _ := strings.Cut(p.Code, ":")
		key := [2]string{p.Group, resource}
		r, ok := resources[key]
		if !ok {
			r = len(domains[d].Resources)
			resources[key] = r
			domains[d].Resources = append(domains[d].Resources, IAMCatalogResource{Resource: resource})
		}
		domains[d].Resources[r].Actions = append(domains[d].Resources[r].Actions, iamCatalogAction(p, resource, action))
	}
	return domains
}

func iamCatalogAction(p PermissionDefinition, resource, action string) IAMCatalogAction {
	risk := "medium"
	switch action {
	case "read", "logs", "test":
		risk = "low"
	case "delete", "delete_pod", "secret_rotate", "exec", "deploy", "rollback", "yaml_apply", "drift_sync",
		"define", "assign", "approve", "freeze", "manage", "scale":
		risk = "high"
	}
	// The change-request engine currently dispatches approved scale operations.
	executor := ""
	if p.Code == "resource:scale" {
		executor = "k8s_scale"
	}
	return IAMCatalogAction{Code: p.Code, Resource: resource, Action: action, Name: p.Label,
		RiskLevel: risk, SupportsApproval: p.SupportsApprove, ExecutorKind: executor, HasExecutor: executor != "", Description: p.Description}
}
