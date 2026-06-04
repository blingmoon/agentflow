package workflow

import "testing"

func TestParseDefinitionYAML(t *testing.T) {
	body := []byte(`
id: research_flow
name: Research Flow
nodes:
  - id: search
    run:
      command: echo
      args: ["{{ workflow.query }}"]
  - id: review
    wait_event: true
`)
	def, err := ParseDefinition(body, "flow.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if def.ID != "research_flow" || len(def.Nodes) != 2 {
		t.Fatalf("unexpected definition: %#v", def)
	}
}

func TestRenderTemplate(t *testing.T) {
	got, err := RenderTemplate("hello {{ workflow.query }}", `{"query":"agentflow"}`)
	if err != nil {
		t.Fatal(err)
	}
	if got != "hello agentflow" {
		t.Fatalf("rendered %q", got)
	}
}

func TestValidateRejectsMixedNodeModes(t *testing.T) {
	_, err := ParseDefinition([]byte(`
id: bad
nodes:
  - id: n1
    wait_event: true
    run:
      command: echo
`), "bad.yaml")
	if err == nil {
		t.Fatal("expected validation error")
	}
}
