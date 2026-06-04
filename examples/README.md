# agentflow examples

These files are intended for local CLI and MCP smoke tests.

## Hello flow

```sh
agentflow workflow load examples/hello_flow.yaml
agentflow run create --workflow hello_flow --context examples/hello_context.json
agentflow run status <run_id>
agentflow run logs <run_id>
```

## Review flow

```sh
agentflow workflow load examples/review_flow.yaml
agentflow run create --workflow review_flow --context examples/review_context.json
agentflow run status <run_id>
agentflow run event <run_id> --node review --event examples/review_event.json
agentflow run status <run_id>
agentflow run logs <run_id>
```

When using Codex MCP tools, pass these absolute paths:

- `/Users/zhouliang/github.com/blingmoon/agentflow/examples/hello_flow.yaml`
- `/Users/zhouliang/github.com/blingmoon/agentflow/examples/hello_context.json`
- `/Users/zhouliang/github.com/blingmoon/agentflow/examples/review_flow.yaml`
- `/Users/zhouliang/github.com/blingmoon/agentflow/examples/review_context.json`
- `/Users/zhouliang/github.com/blingmoon/agentflow/examples/review_event.json`

