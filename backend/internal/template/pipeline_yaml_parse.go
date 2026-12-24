package template

import (
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/kubedock/kubedock/internal/engine/dag"
	"gopkg.in/yaml.v3"
)

type ParsedPipeline struct {
	Version        string         `json:"version" yaml:"version"`
	Name           string         `json:"name,omitempty" yaml:"name"`
	App            string         `json:"app,omitempty" yaml:"app"`
	Triggers       any            `json:"triggers,omitempty" yaml:"triggers"`
	BuildClusterID int64          `json:"build_cluster_id,omitempty" yaml:"build_cluster_id"`
	Steps          []dag.StepDef  `json:"steps" yaml:"-"`
	Layers         map[string]int `json:"layers" yaml:"-"`
}

type pipelineYAMLStep struct {
	Key         string            `yaml:"key"`
	Name        string            `yaml:"name"`
	Type        dag.StepType      `yaml:"type"`
	DependsOn   []string          `yaml:"depends_on"`
	Config      map[string]string `yaml:"config"`
	Image       string            `yaml:"image"`
	Commands    yaml.Node         `yaml:"commands"`
	Environment yaml.Node         `yaml:"environment"`
	Dockerfile  string            `yaml:"dockerfile"`
	Context     string            `yaml:"context"`
}

func ParsePipelineYAML(raw string) (ParsedPipeline, error) {
	var doc struct {
		ParsedPipeline `yaml:",inline"`
		Steps          []pipelineYAMLStep `yaml:"steps"`
	}
	dec := yaml.NewDecoder(strings.NewReader(raw))
	dec.KnownFields(true)
	if err := dec.Decode(&doc); err != nil {
		return ParsedPipeline{}, fmt.Errorf("invalid pipeline YAML: %w", err)
	}
	var extra yaml.Node
	if err := dec.Decode(&extra); err != io.EOF {
		return ParsedPipeline{}, errors.New("expected a single YAML document")
	}
	out := doc.ParsedPipeline
	if out.Version != "v1" {
		return out, errors.New("pipeline version must be v1")
	}
	if out.BuildClusterID < 0 {
		return out, errors.New("build_cluster_id must be nonnegative")
	}
	out.Steps = make([]dag.StepDef, 0, len(doc.Steps))
	for _, step := range doc.Steps {
		config := step.Config
		if config == nil {
			config = map[string]string{}
		}
		for key, value := range map[string]string{"image": step.Image, "dockerfile": step.Dockerfile, "context": step.Context} {
			if value != "" {
				config[key] = value
			}
		}
		for key, node := range map[string]yaml.Node{"commands": step.Commands, "environment": step.Environment} {
			switch node.Kind {
			case 0:
			case yaml.ScalarNode:
				config[key] = node.Value
			default:
				data, err := yaml.Marshal(&node)
				if err != nil {
					return out, err
				}
				config[key] = strings.TrimSpace(string(data))
			}
		}
		if len(config) == 0 {
			config = nil
		}
		out.Steps = append(out.Steps, dag.StepDef{Key: step.Key, Name: step.Name, Type: step.Type, DependsOn: step.DependsOn, Config: config})
	}
	layers, err := dag.ComputeLayers(out.Steps)
	out.Layers = layers
	return out, err
}
