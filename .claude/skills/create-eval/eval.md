# Eval configuration

An eval selects an agent, MCP servers, and one or more task sets. Use
`config.agent` for both inline built-ins and file references. Each
`config.taskSets` entry selects tasks with either `path` or `glob`.
Relative paths are resolved from the eval file.

```yaml
kind: Eval
apiVersion: mcpchecker/v1alpha2
metadata:
  name: catalog-checks
config:
  agent:
    type: file
    path: agent.yaml
  mcpConfigFile: mcp-config.yaml
  taskSets:
    - glob: tasks/*.yaml
      assertions:
        maxToolCalls: 10
```

Task-set assertions apply to each matching task. They combine with
`spec.assertions` from that task. Put shared constraints such as a call
limit in the eval and required task-specific tools in the task. To make a
missing tool fail its assertion, set `requirePresent: true` in the
assertion set.

See [Configure Agents](../../../docs/how-to/configure-agents.md) and
[Use Assertions](../../../docs/how-to/use-assertions.md) for options
and examples.
