package cd

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	"sigs.k8s.io/yaml"
)

const maskedEnvPlaceholder = "***"

// SemanticChange represents a structured, human-readable pre-deploy diff item
// extracted by comparing live and candidate Kubernetes manifests.
type SemanticChange struct {
	Field    string `json:"field"`
	Category string `json:"category"`
	Key      string `json:"key,omitempty"`
	OldValue string `json:"old_value"`
	NewValue string `json:"new_value"`
	Severity string `json:"severity"` // "info" | "warning" | "high"
	Masked   bool   `json:"masked,omitempty"`
	Summary  string `json:"summary"`
}

type parsedManifestSnapshot struct {
	image         string
	replicas      *int32
	cpuRequest    string
	cpuLimit      string
	memoryRequest string
	memoryLimit   string
	strategy      string
	ingressHost   string
	ingressTLS    bool
	envs          map[string]parsedEnvEntry
}

type parsedEnvEntry struct {
	value    string
	isSecret bool
}

// ComputeSemanticDiff parses two multi-document Kubernetes YAML strings (live vs preview)
// and produces structured, human-readable semantic changes covering image, replicas,
// CPU/memory requests & limits, environment variables (with sensitive value masking),
// Ingress host, and deployment strategy.
func ComputeSemanticDiff(oldYAML, newYAML string) []SemanticChange {
	oldSnap := parseManifestSnapshot(oldYAML)
	newSnap := parseManifestSnapshot(newYAML)

	changes := make([]SemanticChange, 0)

	// 1. Image change
	if oldSnap.image != newSnap.image && (oldSnap.image != "" || newSnap.image != "") {
		changes = append(changes, SemanticChange{
			Field:    "image",
			Category: "image",
			OldValue: oldSnap.image,
			NewValue: newSnap.image,
			Severity: "high",
			Summary:  fmt.Sprintf("镜像变更：%s → %s", displayEmpty(oldSnap.image), displayEmpty(newSnap.image)),
		})
	}

	// 2. Replicas change
	oldRep, newRep := formatReplicas(oldSnap.replicas), formatReplicas(newSnap.replicas)
	if oldRep != newRep {
		sev := "info"
		if oldSnap.replicas != nil && newSnap.replicas != nil && *newSnap.replicas < *oldSnap.replicas {
			sev = "warning"
		}
		changes = append(changes, SemanticChange{
			Field:    "replicas",
			Category: "scaling",
			OldValue: oldRep,
			NewValue: newRep,
			Severity: sev,
			Summary:  fmt.Sprintf("副本数变更：%s → %s", displayEmpty(oldRep), displayEmpty(newRep)),
		})
	}

	// 3. Strategy change
	if oldSnap.strategy != newSnap.strategy && (oldSnap.strategy != "" || newSnap.strategy != "") {
		changes = append(changes, SemanticChange{
			Field:    "strategy",
			Category: "strategy",
			OldValue: oldSnap.strategy,
			NewValue: newSnap.strategy,
			Severity: "warning",
			Summary:  fmt.Sprintf("发布策略变更：%s → %s", displayEmpty(oldSnap.strategy), displayEmpty(newSnap.strategy)),
		})
	}

	// 4. Compute resources (cpu/memory request & limit)
	resourceSpecs := []struct {
		field string
		label string
		oldV  string
		newV  string
	}{
		{"cpu_request", "CPU Request", oldSnap.cpuRequest, newSnap.cpuRequest},
		{"cpu_limit", "CPU Limit", oldSnap.cpuLimit, newSnap.cpuLimit},
		{"memory_request", "Memory Request", oldSnap.memoryRequest, newSnap.memoryRequest},
		{"memory_limit", "Memory Limit", oldSnap.memoryLimit, newSnap.memoryLimit},
	}
	for _, item := range resourceSpecs {
		if item.oldV != item.newV && (item.oldV != "" || item.newV != "") {
			changes = append(changes, SemanticChange{
				Field:    item.field,
				Category: "resources",
				OldValue: item.oldV,
				NewValue: item.newV,
				Severity: "warning",
				Summary:  fmt.Sprintf("%s 变更：%s → %s", item.label, displayEmpty(item.oldV), displayEmpty(item.newV)),
			})
		}
	}

	// 5. Environment variables (added / removed / changed with sensitive masking)
	allKeysMap := make(map[string]struct{}, len(oldSnap.envs)+len(newSnap.envs))
	for k := range oldSnap.envs {
		allKeysMap[k] = struct{}{}
	}
	for k := range newSnap.envs {
		allKeysMap[k] = struct{}{}
	}
	allKeys := make([]string, 0, len(allKeysMap))
	for k := range allKeysMap {
		allKeys = append(allKeys, k)
	}
	sort.Strings(allKeys)

	for _, k := range allKeys {
		oldEnv, hadOld := oldSnap.envs[k]
		newEnv, hasNew := newSnap.envs[k]
		sensitive := isSensitiveEnvKey(k) || (hadOld && oldEnv.isSecret) || (hasNew && newEnv.isSecret)

		switch {
		case !hadOld && hasNew:
			newVal := newEnv.value
			if sensitive {
				newVal = maskedEnvPlaceholder
			}
			summary := fmt.Sprintf("新增环境变量 %s=%s", k, newVal)
			if sensitive {
				summary = fmt.Sprintf("新增敏感环境变量 %s（值已脱敏）", k)
			}
			changes = append(changes, SemanticChange{
				Field:    "env_added",
				Category: "env",
				Key:      k,
				OldValue: "",
				NewValue: newVal,
				Severity: "info",
				Masked:   sensitive,
				Summary:  summary,
			})
		case hadOld && !hasNew:
			oldVal := oldEnv.value
			if sensitive {
				oldVal = maskedEnvPlaceholder
			}
			summary := fmt.Sprintf("移除环境变量 %s（原值：%s）", k, oldVal)
			if sensitive {
				summary = fmt.Sprintf("移除敏感环境变量 %s（值已脱敏）", k)
			}
			changes = append(changes, SemanticChange{
				Field:    "env_removed",
				Category: "env",
				Key:      k,
				OldValue: oldVal,
				NewValue: "",
				Severity: "warning",
				Masked:   sensitive,
				Summary:  summary,
			})
		case hadOld && hasNew:
			if oldEnv.value == newEnv.value && oldEnv.isSecret == newEnv.isSecret {
				continue
			}
			oldVal, newVal := oldEnv.value, newEnv.value
			if sensitive {
				oldVal = maskedEnvPlaceholder
				newVal = maskedEnvPlaceholder
			}
			summary := fmt.Sprintf("环境变量 %s 变更：%s → %s", k, displayEmpty(oldVal), displayEmpty(newVal))
			if sensitive {
				summary = fmt.Sprintf("敏感环境变量 %s 发生变更（值已脱敏）", k)
			}
			changes = append(changes, SemanticChange{
				Field:    "env_changed",
				Category: "env",
				Key:      k,
				OldValue: oldVal,
				NewValue: newVal,
				Severity: "warning",
				Masked:   sensitive,
				Summary:  summary,
			})
		}
	}

	// 6. Ingress host change
	if oldSnap.ingressHost != newSnap.ingressHost {
		summary := fmt.Sprintf("Ingress 域名变更：%s → %s", displayEmpty(oldSnap.ingressHost), displayEmpty(newSnap.ingressHost))
		switch {
		case oldSnap.ingressHost == "":
			summary = fmt.Sprintf("启用 Ingress 域名：%s", newSnap.ingressHost)
		case newSnap.ingressHost == "":
			summary = fmt.Sprintf("关闭 Ingress 域名（原域名：%s）", oldSnap.ingressHost)
		}
		changes = append(changes, SemanticChange{
			Field:    "ingress_host",
			Category: "ingress",
			OldValue: oldSnap.ingressHost,
			NewValue: newSnap.ingressHost,
			Severity: "warning",
			Summary:  summary,
		})
	}

	return changes
}

func parseManifestSnapshot(rawYAML string) parsedManifestSnapshot {
	snap := parsedManifestSnapshot{
		envs: make(map[string]parsedEnvEntry),
	}
	if strings.TrimSpace(rawYAML) == "" {
		return snap
	}

	configMaps := make(map[string]map[string]string)
	var deployments []*appsv1.Deployment

	for _, doc := range splitYAMLDocuments(rawYAML) {
		var meta struct {
			Kind string `json:"kind"`
		}
		if err := yaml.Unmarshal([]byte(doc), &meta); err != nil || meta.Kind == "" {
			continue
		}
		switch meta.Kind {
		case "ConfigMap":
			var cm corev1.ConfigMap
			if err := yaml.Unmarshal([]byte(doc), &cm); err == nil {
				if cm.Data != nil {
					configMaps[cm.Name] = cm.Data
				}
			}
		case "Deployment":
			var dep appsv1.Deployment
			if err := yaml.Unmarshal([]byte(doc), &dep); err == nil {
				deployments = append(deployments, &dep)
			}
		case "Ingress":
			var ing networkingv1.Ingress
			if err := yaml.Unmarshal([]byte(doc), &ing); err == nil {
				if len(ing.Spec.Rules) > 0 && strings.TrimSpace(ing.Spec.Rules[0].Host) != "" {
					snap.ingressHost = strings.TrimSpace(ing.Spec.Rules[0].Host)
				}
				if len(ing.Spec.TLS) > 0 {
					snap.ingressTLS = true
				}
			}
		}
	}

	if len(deployments) > 0 {
		dep := deployments[0]
		if dep.Spec.Replicas != nil {
			r := *dep.Spec.Replicas
			snap.replicas = &r
		}
		if s := strings.TrimSpace(dep.Annotations["kubedock.io/strategy"]); s != "" {
			snap.strategy = s
		} else if dep.Spec.Strategy.Type != "" {
			snap.strategy = string(dep.Spec.Strategy.Type)
		}

		if len(dep.Spec.Template.Spec.Containers) > 0 {
			c := dep.Spec.Template.Spec.Containers[0]
			snap.image = strings.TrimSpace(c.Image)
			if q, ok := c.Resources.Requests[corev1.ResourceCPU]; ok {
				snap.cpuRequest = q.String()
			}
			if q, ok := c.Resources.Limits[corev1.ResourceCPU]; ok {
				snap.cpuLimit = q.String()
			}
			if q, ok := c.Resources.Requests[corev1.ResourceMemory]; ok {
				snap.memoryRequest = q.String()
			}
			if q, ok := c.Resources.Limits[corev1.ResourceMemory]; ok {
				snap.memoryLimit = q.String()
			}

			for _, ev := range c.Env {
				key := strings.TrimSpace(ev.Name)
				if key == "" {
					continue
				}
				entry := parsedEnvEntry{value: ev.Value}
				if ev.ValueFrom != nil {
					if ev.ValueFrom.SecretKeyRef != nil {
						entry.isSecret = true
						entry.value = fmt.Sprintf("secret:%s/%s", ev.ValueFrom.SecretKeyRef.Name, ev.ValueFrom.SecretKeyRef.Key)
					} else if ev.ValueFrom.ConfigMapKeyRef != nil {
						if cmData, ok := configMaps[ev.ValueFrom.ConfigMapKeyRef.Name]; ok {
							entry.value = cmData[ev.ValueFrom.ConfigMapKeyRef.Key]
						}
					}
				}
				snap.envs[key] = entry
			}
		}
	}

	// Include any ConfigMap data keys not explicitly listed in container env (defensive fallback).
	for _, data := range configMaps {
		for k, v := range data {
			if _, exists := snap.envs[k]; !exists {
				snap.envs[k] = parsedEnvEntry{value: v}
			}
		}
	}

	return snap
}

func splitYAMLDocuments(raw string) []string {
	lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	var docs []string
	var cur []string
	for _, line := range lines {
		if strings.TrimSpace(line) == "---" {
			if len(cur) > 0 {
				doc := strings.TrimSpace(strings.Join(cur, "\n"))
				if doc != "" {
					docs = append(docs, doc)
				}
				cur = nil
			}
			continue
		}
		cur = append(cur, line)
	}
	if len(cur) > 0 {
		doc := strings.TrimSpace(strings.Join(cur, "\n"))
		if doc != "" {
			docs = append(docs, doc)
		}
	}
	return docs
}

var sensitiveEnvTokens = []string{
	"SECRET",
	"PASSWORD",
	"PASSWD",
	"TOKEN",
	"API_KEY",
	"APIKEY",
	"PRIVATE_KEY",
	"DSN",
	"CREDENTIAL",
	"ACCESS_KEY",
	"SIGN_KEY",
	"AUTH_KEY",
	"JWT",
	"CERT_KEY",
}

func isSensitiveEnvKey(key string) bool {
	upper := strings.ToUpper(strings.TrimSpace(key))
	for _, tok := range sensitiveEnvTokens {
		if strings.Contains(upper, tok) {
			return true
		}
	}
	return false
}

func formatReplicas(r *int32) string {
	if r == nil {
		return ""
	}
	return strconv.FormatInt(int64(*r), 10)
}

func displayEmpty(s string) string {
	if strings.TrimSpace(s) == "" {
		return "(空)"
	}
	return s
}
