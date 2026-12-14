---
name: create-eval
description: Create or update mcpchecker evaluations, tasks, and agent configurations.
---

# Create an MCP evaluation

Start from the nearest checked-in evaluation. Keep its agent, server
configuration, and task layout unless the request calls for a change.

1. Write a [v1alpha2 task](tasks.md) with a prompt and an independent check
   of the outcome. Put shared tool assertions in the eval and task-specific
   assertions in the task.
2. Point the [MCP configuration](mcpConfig.md) at the server under test.
3. Select an [agent](agent.md). Use an inline built-in agent for a simple
   evaluation or a file reference when sharing agent settings across evals.
4. Connect the files in the [eval configuration](eval.md).

## Minimal example

This example assumes a disposable catalog server at
`http://localhost:8080/mcp` with a read-only `search_catalog` tool and a
fixture entry titled `Example Handbook`. The agent's answer and the tool
call are checked separately.

**eval.yaml**

```yaml
kind: Eval
apiVersion: mcpchecker/v1alpha2
metadata:
  name: catalog-search
config:
  agent:
    type: builtin.claude-code
  mcpConfigFile: mcp-config.yaml
  taskSets:
    - path: tasks/find-handbook.yaml
```

**mcp-config.yaml**

```yaml
mcpServers:
  catalog:
    type: http
    url: http://localhost:8080/mcp
    alwaysAllow:
      - search_catalog
```

**tasks/find-handbook.yaml**

```yaml
kind: Task
apiVersion: mcpchecker/v1alpha2
metadata:
  name: find-handbook
  difficulty: easy
spec:
  prompt:
    inline: Find the handbook in the catalog and reply with only its exact title.
  verify:
    - script:
        env:
          AGENT_OUTPUT: "{agent.output}"
        inline: |
          #!/bin/sh
          # Command substitution removes trailing newlines.
          answer=$(printf '%s' "$AGENT_OUTPUT")
          [ "$answer" = 'Example Handbook' ]
  assertions:
    requirePresent: true
    toolsUsed:
      - server: catalog
        tool: search_catalog
```

## Running the evaluation

Install and configure the chosen agent and start the server fixture first.
From the directory with the eval file, run:

```bash
mcpchecker check eval.yaml
```

Inspect the task's verification output and the tool assertions in
`mcpchecker-catalog-search-out.json`.
