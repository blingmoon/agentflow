# agentflow examples

These files are intended for local CLI and MCP smoke tests.

## Hello flow

```sh
agentflow workflow load examples/hello_flow.yaml
agentflow instance create --workflow hello_flow --context examples/hello_context.json
agentflow instance status <workflow_instance_id>
agentflow instance logs <workflow_instance_id>
```

## Review flow

```sh
agentflow workflow load examples/review_flow.yaml
agentflow instance create --workflow review_flow --context examples/review_context.json
agentflow instance status <workflow_instance_id>
agentflow instance event <workflow_instance_id> --node review --event examples/review_event.json
agentflow instance status <workflow_instance_id>
agentflow instance logs <workflow_instance_id>
```

## Branch flow

This flow uses DAG dependencies and conditional branches. Sending `branch_approved_event.json` makes the `publish` node run and the `revise` node skip.

```sh
agentflow workflow load examples/branch_flow.yaml
agentflow instance create --workflow review_branch_flow --context examples/branch_context.json
agentflow instance status <workflow_instance_id>
agentflow instance event <workflow_instance_id> --node review --event examples/branch_approved_event.json
agentflow instance status <workflow_instance_id>
agentflow instance logs <workflow_instance_id>
```

When using Codex MCP tools, pass these absolute paths:

- `/Users/zhouliang/github.com/blingmoon/agentflow/examples/hello_flow.yaml`
- `/Users/zhouliang/github.com/blingmoon/agentflow/examples/hello_context.json`
- `/Users/zhouliang/github.com/blingmoon/agentflow/examples/review_flow.yaml`
- `/Users/zhouliang/github.com/blingmoon/agentflow/examples/review_context.json`
- `/Users/zhouliang/github.com/blingmoon/agentflow/examples/review_event.json`
- `/Users/zhouliang/github.com/blingmoon/agentflow/examples/branch_flow.yaml`
- `/Users/zhouliang/github.com/blingmoon/agentflow/examples/branch_context.json`
- `/Users/zhouliang/github.com/blingmoon/agentflow/examples/branch_approved_event.json`
