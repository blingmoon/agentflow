package workflow

import (
	"strings"
	"testing"
)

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

func TestParseDefinitionDAGNeedsAndCondition(t *testing.T) {
	def, err := ParseDefinition([]byte(`
id: branch_flow
nodes:
  - id: draft
    run:
      command: echo
  - id: review
    needs: [draft]
    wait_event: true
  - id: publish
    needs: [review]
    if: events.review.approved == true
    run:
      command: echo
  - id: revise
    needs: [review]
    if: events.review.approved != true
    run:
      command: echo
`), "branch.yaml")
	if err != nil {
		t.Fatal(err)
	}
	deps := Dependencies(*def)
	if got := strings.Join(deps["publish"], ","); got != "review" {
		t.Fatalf("unexpected publish dependencies: %q", got)
	}
}

func TestDependenciesAreExplicitOnly(t *testing.T) {
	def, err := ParseDefinition([]byte(`
id: independent_flow
nodes:
  - id: a
    run:
      command: echo
  - id: b
    run:
      command: echo
  - id: c
    needs: [a]
    run:
      command: echo
`), "independent.yaml")
	if err != nil {
		t.Fatal(err)
	}
	deps := Dependencies(*def)
	if len(deps["a"]) != 0 {
		t.Fatalf("a should be a root node, got %#v", deps["a"])
	}
	if len(deps["b"]) != 0 {
		t.Fatalf("b should not depend on a by declaration order, got %#v", deps["b"])
	}
	if got := strings.Join(deps["c"], ","); got != "a" {
		t.Fatalf("unexpected c dependencies: %q", got)
	}
}

func TestParseDefinitionRejectsUnknownNeed(t *testing.T) {
	_, err := ParseDefinition([]byte(`
id: bad
nodes:
  - id: n1
    needs: [missing]
    run:
      command: echo
`), "bad.yaml")
	if err == nil || !strings.Contains(err.Error(), "needs unknown node") {
		t.Fatalf("expected unknown need error, got %v", err)
	}
}

func TestParseDefinitionRejectsCycle(t *testing.T) {
	_, err := ParseDefinition([]byte(`
id: bad
nodes:
  - id: a
    needs: [b]
    run:
      command: echo
  - id: b
    needs: [a]
    run:
      command: echo
`), "bad.yaml")
	if err == nil || !strings.Contains(err.Error(), "cycle") {
		t.Fatalf("expected cycle error, got %v", err)
	}
}

func TestEvaluateCondition(t *testing.T) {
	ok, err := EvaluateCondition(`events.review.approved == true`, `{"events":{"review":{"approved":true}}}`)
	if err != nil {
		t.Fatal(err)
	}
	if !ok {
		t.Fatal("expected condition to be true")
	}
	ok, err = EvaluateCondition(`workflow.events.review.approved != true`, `{"events":{"review":{"approved":false}}}`)
	if err != nil {
		t.Fatal(err)
	}
	if !ok {
		t.Fatal("expected negated condition to be true")
	}
}
