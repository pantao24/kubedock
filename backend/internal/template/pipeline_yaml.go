package template

import (
	"fmt"
	"sort"
	"strings"

	"github.com/kubedock/kubedock/internal/engine/dag"
)

// RenderPipelineYAML renders a structured list of DAG steps into a clean .pipeline.yaml file.
func RenderPipelineYAML(appCode string, steps []dag.StepDef) string {
	var b strings.Builder
	b.WriteString("version: v1\n")
	if appCode != "" {
		fmt.Fprintf(&b, "app: %s\n", appCode)
	}
	b.WriteString("steps:\n")
	for _, s := range steps {
		fmt.Fprintf(&b, "  - key: %s\n", s.Key)
		fmt.Fprintf(&b, "    name: %q\n", s.Name)
		fmt.Fprintf(&b, "    type: %s\n", s.Type)
		if len(s.DependsOn) > 0 {
			b.WriteString("    depends_on:\n")
			for _, dep := range s.DependsOn {
				fmt.Fprintf(&b, "      - %s\n", dep)
			}
		}
		if len(s.Commands) > 0 {
			b.WriteString("    commands:\n")
			for _, command := range s.Commands {
				fmt.Fprintf(&b, "      - %q\n", command)
			}
		}
		if len(s.Config) > 0 {
			b.WriteString("    config:\n")
			keys := make([]string, 0, len(s.Config))
			for k := range s.Config {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				if strings.TrimSpace(s.Config[k]) != "" {
					fmt.Fprintf(&b, "      %s: %q\n", k, s.Config[k])
				}
			}
		}
	}
	return b.String()
}
