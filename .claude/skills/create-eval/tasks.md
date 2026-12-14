# Task configuration

Write new tasks with `kind: Task` and `apiVersion: mcpchecker/v1alpha2`.
Put the prompt and phases under `spec`. The prompt takes exactly one of
`inline` or `file`. Each of `setup`, `verify`, and `cleanup` is an
ordered list of typed steps. Use `script` for shell commands, `http` for
HTTP checks, and `llmJudge` only for verification.

```yaml
kind: Task
apiVersion: mcpchecker/v1alpha2
metadata:
  name: find-handbook
  difficulty: easy
spec:
  prompt:
    file: prompt.md
  verify:
    - script:
        file: verify.sh
```

Paths in script and prompt references are relative to the task file.
Script files run directly and need a shebang such as `#!/bin/sh`.
Use setup and cleanup when the evaluation needs fixtures. Verify the
outcome with a deterministic check when possible. Add tool-use assertions
under `spec.assertions` when the task must exercise a particular tool.

See [Write Tasks](../../../docs/how-to/write-tasks.md) and the
[Task Format Reference](../../../docs/reference/task-format.md) for
step types, template variables, and legacy v1alpha1 configuration.
