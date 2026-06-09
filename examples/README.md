# agentflow examples

These files are intended for local CLI, dashboard, and MCP smoke tests. They are deliberately executable with `sh` and `echo`, so you can verify persistence, waits, events, branches, and logs without installing extra tools.

The commands below use checked-in JSON files for repeatable examples. For ad hoc runs, you can pass JSON directly, for example `--context '{"topic":"x"}'` or `--event '{"approved":true}'`.

## Research brief flow

A simple durable pipeline for an agent that collects notes, summarizes them, and archives the result.

```mermaid
flowchart TD
  collect_notes["collect_notes: collect source notes"]
  summarize["summarize: produce brief"]
  archive["archive: save final brief"]
  collect_notes --> summarize --> archive
```

```sh
agentflow workflow load examples/research_brief_flow.yaml
agentflow instance create --workflow research_brief_flow --context-file examples/research_brief_context.json
agentflow instance status <workflow_instance_id>
agentflow instance logs <workflow_instance_id>
```

## Human review flow

A resumable workflow that runs until a human or external agent sends an approval event.

```mermaid
flowchart TD
  draft["draft: prepare change"]
  review["review: wait_event"]
  apply_feedback["apply_feedback: continue after event"]
  draft --> review --> apply_feedback
```

```sh
agentflow workflow load examples/human_review_flow.yaml
agentflow instance create --workflow human_review_flow --context-file examples/human_review_context.json
agentflow instance status <workflow_instance_id>
agentflow instance event <workflow_instance_id> --node review --event-file examples/human_review_event.json
agentflow instance status <workflow_instance_id>
agentflow instance logs <workflow_instance_id>
```

## Release gate flow

This flow uses DAG dependencies and conditional branches. Sending `release_gate_approved_event.json` makes the `deploy` node run and the `rollback_note` node skip.

```mermaid
flowchart TD
  smoke_tests["smoke_tests: run checks"]
  approval["approval: wait_event"]
  deploy["deploy: if approved"]
  rollback_note["rollback_note: if not approved"]
  smoke_tests --> approval
  approval --> deploy
  approval --> rollback_note
```

```sh
agentflow workflow load examples/release_gate_flow.yaml
agentflow instance create --workflow release_gate_flow --context-file examples/release_gate_context.json
agentflow instance status <workflow_instance_id>
agentflow instance event <workflow_instance_id> --node approval --event-file examples/release_gate_approved_event.json
agentflow instance status <workflow_instance_id>
agentflow instance logs <workflow_instance_id>
```

When using Codex MCP tools from this repository, use the same example paths shown above.
