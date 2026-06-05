package workflow

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

type Definition struct {
	ID    string `json:"id" yaml:"id"`
	Name  string `json:"name" yaml:"name"`
	CWD   string `json:"cwd,omitempty" yaml:"cwd,omitempty"`
	Nodes []Node `json:"nodes" yaml:"nodes"`
}

type Node struct {
	ID        string     `json:"id" yaml:"id"`
	Name      string     `json:"name,omitempty" yaml:"name,omitempty"`
	CWD       string     `json:"cwd,omitempty" yaml:"cwd,omitempty"`
	Needs     []string   `json:"needs,omitempty" yaml:"needs,omitempty"`
	If        string     `json:"if,omitempty" yaml:"if,omitempty"`
	Run       *RunAction `json:"run,omitempty" yaml:"run,omitempty"`
	WaitEvent bool       `json:"wait_event,omitempty" yaml:"wait_event,omitempty"`
}

type RunAction struct {
	Command string   `json:"command" yaml:"command"`
	Args    []string `json:"args,omitempty" yaml:"args,omitempty"`
}

type LoadedDefinition struct {
	Definition Definition
	Source     string
	DefaultCWD string
	Body       []byte
}

func LoadDefinition(path string) (*LoadedDefinition, error) {
	body, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	def, err := ParseDefinition(body, path)
	if err != nil {
		return nil, err
	}
	source, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	defaultCWD := def.CWD
	if defaultCWD == "" {
		defaultCWD = filepath.Dir(source)
	}
	if !filepath.IsAbs(defaultCWD) {
		defaultCWD = filepath.Join(filepath.Dir(source), defaultCWD)
	}
	return &LoadedDefinition{
		Definition: *def,
		Source:     source,
		DefaultCWD: filepath.Clean(defaultCWD),
		Body:       body,
	}, nil
}

func ParseDefinition(body []byte, source string) (*Definition, error) {
	var def Definition
	ext := strings.ToLower(filepath.Ext(source))
	if ext == ".json" {
		if err := json.Unmarshal(body, &def); err != nil {
			return nil, err
		}
	} else {
		if err := yaml.Unmarshal(body, &def); err != nil {
			return nil, err
		}
	}
	if err := def.Validate(); err != nil {
		return nil, err
	}
	return &def, nil
}

func (d Definition) Validate() error {
	if strings.TrimSpace(d.ID) == "" {
		return errors.New("workflow id is required")
	}
	if len(d.Nodes) == 0 {
		return errors.New("workflow must contain at least one node")
	}
	seen := map[string]struct{}{}
	for _, node := range d.Nodes {
		if strings.TrimSpace(node.ID) == "" {
			return errors.New("node id is required")
		}
		if _, ok := seen[node.ID]; ok {
			return fmt.Errorf("duplicate node id %q", node.ID)
		}
		seen[node.ID] = struct{}{}
		if node.WaitEvent && node.Run != nil {
			return fmt.Errorf("node %q cannot define both run and wait_event", node.ID)
		}
		if !node.WaitEvent && node.Run == nil {
			return fmt.Errorf("node %q must define run or wait_event", node.ID)
		}
		if node.Run != nil && strings.TrimSpace(node.Run.Command) == "" {
			return fmt.Errorf("node %q run.command is required", node.ID)
		}
	}
	for _, node := range d.Nodes {
		for _, dep := range node.Needs {
			if _, ok := seen[dep]; !ok {
				return fmt.Errorf("node %q needs unknown node %q", node.ID, dep)
			}
			if dep == node.ID {
				return fmt.Errorf("node %q cannot depend on itself", node.ID)
			}
		}
	}
	if err := ValidateAcyclic(d); err != nil {
		return err
	}
	return nil
}
