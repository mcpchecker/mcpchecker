# Task Format

This document describes the task format used by mcpchecker to define evaluation tasks.

## Overview

Tasks define what an agent should do and how to verify it succeeded. Each task specifies:

- A prompt to give the agent
- Optional setup steps to run before the agent
- Verification steps to check the agent's work
- Optional cleanup steps to run after verification

mcpchecker supports two API versions:

- `mcpchecker/v1alpha2` - Declarative step-based format (recommended for new tasks)
- `mcpchecker/v1alpha1` - Legacy script-based format (still supported)

## Task Schema

A v1alpha2 task has the following structure:

```yaml
kind: Task
apiVersion: mcpchecker/v1alpha2
metadata:
  name: string        # Required. Unique task identifier.
  difficulty: string  # Optional. One of: easy, medium, hard.
  parallel: bool      # Optional. If true, task can run in parallel with other parallel tasks.
  runs: int           # Optional. Number of times to run this task (default: 1). Useful for consistency testing.

spec:
  assertions:         # Optional. Assertions evaluated against agent behavior.
  requires:           # Optional. Extension requirements.
    - extension: string

  limits:             # Optional. Timeout constraints for this task.
    timeout: string   #   Max duration for setup + agent + verify (e.g., '15m', '1h').
    cleanupTimeout: string  #   Max duration for cleanup phase (e.g., '5m').

  setup:              # Optional. Steps to run before the agent.
    - stepType: { ... }

  verify:             # Required. Steps to check task success.
    - stepType: { ... }

  cleanup:            # Optional. Steps to run after verification.
    - stepType: { ... }

  prompt:             # Required. What to tell the agent.
    inline: string    # Inline prompt text.
    # or
    file: string      # Path to prompt file.
```

### Task-level Assertions

Assertions can be defined in a task at `spec.assertions`. They are combined with the assertions from every eval task set that matches the task. The task-level assertion set is added once, even when the task matches multiple task sets. Each assertion set is evaluated independently, and all sets must pass for the task's assertions to pass. See [Use Assertions](../how-to/use-assertions.md) for assertion types and capability-aware skipping behavior.

```yaml
spec:
  assertions:
    toolsUsed:
      - server: kubernetes
        tool: pods_create
```

To validate tool-associated HTML UI resources, use
`spec.assertions.apps`. See [Evaluate MCP Apps](../how-to/mcp-apps.md) for the
assertion schema, a namespace example, and optional Apps host configuration.

### Step Format

Each step is a single-key map where the key is the step type and the value is the step configuration:

```yaml
- http:
    url: https://example.com
    expect:
      status: 200

- script:
    file: ./verify.sh
```

## Built-in Step Types

mcpchecker provides three built-in step types.

### http

Makes an HTTP request and optionally validates the response.

```yaml
- http:
    url: string               # Required. URL to request.
    method: string            # Optional. Default: GET.
    headers:                  # Optional. Request headers.
      Header-Name: value
    body:                     # Optional. Request body (one of):
      raw: string             #   Raw string body.
      json: { ... }           #   JSON object body.
    timeout: string           # Optional. Default: 5m. Duration format (e.g., 30s, 2m).
    expect:                   # Optional. Response validation.
      status: number          #   Expected status code.
      body:                   #   Body validation.
        match: regex          #     Regex pattern on raw body.
        fields:               #     JSON field assertions.
          - path: string      #       Dot notation path (e.g., data.user.name, items[0].id).
            equals: any       #       Expected value.
            type: string      #       Expected type: string, number, array, object, bool, null.
            match: regex      #       Regex for string values.
            exists: boolean   #       Field presence check.
```

**Example:**

```yaml
- http:
    url: http://localhost:8080/api/users
    method: GET
    headers:
      Authorization: Bearer token123
    expect:
      status: 200
      body:
        fields:
          - path: data.users
            type: array
          - path: data.users[0].email
            match: ".*@example\\.com"
```

### script

Runs a script file or inline script content.

```yaml
- script:
    file: string            # Path to script file (relative to task directory).
    # or
    inline: string          # Inline script content.

    env:                    # Optional. Extra environment variables for the script.
      NAME: value           #   Values can use template variables (see below).
    timeout: string         # Optional. Default: 5m. Duration format.
    continueOnError: bool   # Optional. Default: false. If true, step failure does not stop execution.
```

A `file` step runs the script file directly. Start the file with a shebang
such as `#!/bin/sh` or `#!/usr/bin/env python3` to select the interpreter.
An `inline` step with a shebang also runs directly. Without one, inline
content runs through the shell selected by `$SHELL` or the bash fallback.

**Example with file:**

```yaml
- script:
    file: ./verify.sh
    timeout: 2m
```

**Example with inline script:**

```yaml
- script:
    inline: |
      #!/usr/bin/env python3
      import subprocess
      result = subprocess.run(["kubectl", "get", "pod", "nginx"], capture_output=True)
      exit(0 if result.returncode == 0 else 1)
```

### llmJudge

Uses an LLM to evaluate the agent's response. Only valid in the verify phase. Requires an LLM judge to be configured in the eval.yaml.

```yaml
- llmJudge:
    contains: string   # Semantic containment check.
    # or
    exact: string      # Semantic equivalence check.
```

One of `contains` or `exact` must be specified, but not both.

- `contains` - Passes if the agent's response semantically contains the expected information.
- `exact` - Passes if the agent's response is semantically equivalent to the expected answer.

**Example:**

```yaml
- llmJudge:
    contains: "The pod is running in the default namespace"
```

## Template Variables

Some step fields accept `{source.field}` template variables, which are resolved when the step runs. This section covers the variables that give a step the agent's response:

| Variable | Value |
|----------|-------|
| `{agent.output}` | The agent's final response |
| `{agent.prompt}` | The prompt the agent was given |

The `agent` variables are only available in the `verify` phase. Only verify steps are given the agent's response, so a `setup` or `cleanup` step that uses them fails with an error.

Fields that accept template variables:

| Step | Fields |
|------|--------|
| `script` | `env` values (not `file` or `inline`) |
| `http` | `url`, `method`, `headers` values |
| `llmJudge` | `contains`, `exact` |

These fields also accept `{env.NAME}`, `{random.id}` and `{random.port}`, and, except in `http`, `{steps.<type>.<key>}`. `${NAME}` is shorthand for `{env.NAME}`.

The value is substituted as-is, with no quoting or escaping. In a script, pass it through `env` and read it from the environment variable rather than templating it into the script text. Quote the value in YAML, because an unquoted `{` starts a YAML mapping:

```yaml
verify:
  - script:
      env:
        AGENT_OUTPUT: "{agent.output}"
      inline: |
        #!/usr/bin/env bash
        grep -qw "42" <<< "$AGENT_OUTPUT"
```

In these fields, braces are always treated as template syntax and cannot be escaped: a literal `{`, `}` or `${...}` will fail or be expanded by mcpchecker. In a script, put such text in the script body or read it from a file; `http` and `llmJudge` fields have no workaround.

## Using Extensions

Extensions provide domain-specific operations (e.g., Kubernetes resource management). To use an extension:

1. Declare the extension requirement in the task
2. Configure the extension in eval.yaml
3. Use extension operations as steps

### Declaring Extension Requirements

In your task file, declare which extensions the task needs:

```yaml
spec:
  requires:
    - extension: kubernetes
```

If you want to rename the extension, for example to avoid naming conflicts or to make it easier to type, you can set an alias:

```yaml
spec:
  requires:
    - extension: kubernetes
      as: k8s
```

Throughout the rest of the task, you can now refer to the kubernetes extension with `k8s` instead of `kubernetes`.

### Configuring Extensions in eval.yaml

Extensions are configured in the eval.yaml under `config.extensions`:

```yaml
kind: Eval
metadata:
  name: my-eval
config:
  extensions:
    kubernetes:                          # Extension alias (matches spec.requires)
      package: https://github.com/mcpchecker/kubernetes-extension@v0.0.1
      config:                            # Optional. Extension-specific configuration.
        kubeconfig: ~/.kube/config
      env:                               # Optional. Environment variables for the extension.
        KUBECONFIG: /path/to/config
```

The `package` field can be:
- A GitHub package reference (e.g., `https://github.com/org/repo@v1.0.0`)
- A relative or absolute path to a local binary (for development)

An entry in the `config` and `env` fields can also reference to environment variables:

```yaml
    kubernetes:
      package: https://github.com/mcpchecker/kubernetes-extension@v0.0.1
      config:
        kubeconfig: "{env.KUBECONFIG}"
      env:
        KUBECONFIG: "{env.KUBECONFIG}"
```

### Using Extension Operations

Extension operations use the syntax `extension.operation`:

```yaml
setup:
  - kubernetes.create: # or k8s.create if you used an alias
      apiVersion: v1
      kind: Namespace
      metadata:
        name: test-namespace

verify:
  - kubernetes.wait:
      apiVersion: v1
      kind: Pod
      metadata:
        name: my-pod
        namespace: test-namespace
      condition: Ready
      timeout: 120s

cleanup:
  - kubernetes.delete:
      apiVersion: v1
      kind: Namespace
      metadata:
        name: test-namespace
      ignoreNotFound: true
```

The arguments passed to each operation depend on the extension. Extensions define their operations and parameter schemas in their manifest. See the extension's documentation for available operations.

## Parallel Execution

Tasks can be marked for parallel execution using the `parallel` metadata field:

```yaml
kind: Task
apiVersion: mcpchecker/v1alpha2
metadata:
  name: create-nginx-pod
  difficulty: easy
  parallel: true  # This task can run in parallel with other parallel tasks

spec:
  # ...
```

When running mcpchecker with `--parallel N` (where N > 1):
1. Sequential tasks (without `parallel: true`) run first, one at a time
2. Parallel tasks run together as a batch, with up to N concurrent workers

Mark a task as parallel when it is independent and doesn't share state with other tasks. Keep the default (`parallel: false`) for tasks that must run in order or depend on each other.

## Multi-Run Execution

Tasks can specify the number of times they should run using the `runs` metadata field. This is useful for consistency testing to measure how reliably an agent can complete a task.

```yaml
kind: Task
apiVersion: mcpchecker/v1alpha2
metadata:
  name: fix-crashloop
  difficulty: medium
  parallel: true
  runs: 4  # Run this task 4 times
```

Each run executes the full task lifecycle independently: setup → agent → verify → cleanup. Results include per-run pass/fail status and an aggregated pass rate.

### Priority

The number of runs is determined by:
1. CLI `-n/--runs` flag (if explicitly set) - overrides task-level runs
2. Task metadata `runs` field - used when CLI is not specified
3. Default: 1 run

```bash
# Use task-level runs (4 runs for fix-crashloop)
mcpchecker check eval.yaml

# Override to run each task 10 times
mcpchecker check eval.yaml --runs 10
```

## Task Timeouts

Tasks can have timeout limits to prevent indefinite execution (e.g., when an agent gets stuck in a loop).

### Task-level timeout

Set `spec.limits.timeout` to limit the combined duration of setup, agent, and verify phases:

```yaml
spec:
  limits:
    timeout: "15m"
    cleanupTimeout: "5m"
```

- **timeout** -- Maximum time for setup + agent + verify. When exceeded, the task is cancelled and marked as failed with a timeout error.
- **cleanupTimeout** -- Maximum time for the cleanup phase. Cleanup always runs, even after a timeout, using its own independent timeout.

If neither is set, there is no timeout (backward-compatible).

### Eval-level defaults

Set default limits for all tasks in the eval config:

```yaml
kind: Eval
metadata:
  name: my-eval
config:
  defaultTaskLimits:
    timeout: "30m"
    cleanupTimeout: "5m"
  # ...
```

Individual tasks can override these defaults via `spec.limits`.

### CLI overrides

The `check` command provides four timeout flags:

| Flag | Effect |
|------|--------|
| `--default-task-timeout` | Overrides `defaultTaskLimits.timeout` for tasks that don't specify their own |
| `--task-timeout` | Hard override -- applies to ALL tasks regardless of their `spec.limits` |
| `--default-cleanup-timeout` | Same pattern for cleanup timeouts |
| `--cleanup-timeout` | Hard override for ALL cleanup timeouts |

### Precedence

Timeouts are resolved in this order (highest priority first):

1. `--task-timeout` / `--cleanup-timeout` (CLI hard override)
2. `spec.limits.timeout` / `spec.limits.cleanupTimeout` (per-task)
3. `--default-task-timeout` / `--default-cleanup-timeout` (CLI default override)
4. `config.defaultTaskLimits.timeout` / `config.defaultTaskLimits.cleanupTimeout` (eval YAML)
5. No timeout

### Interaction with step-level timeouts

Individual `script` and `http` steps have their own timeouts (default: 5 minutes). Step timeouts nest inside the task timeout -- if the task timeout expires, all running steps are cancelled. Step timeouts remain useful for bounding individual operations within a larger task budget.

## Complete Example

Here is a complete v1alpha2 task that creates and verifies a Kubernetes pod:

```yaml
kind: Task
apiVersion: mcpchecker/v1alpha2
metadata:
  name: create-nginx-pod
  difficulty: easy

spec:
  requires:
    - extension: kubernetes

  setup:
    # Clean up any existing namespace first
    - kubernetes.delete:
        apiVersion: v1
        kind: Namespace
        metadata:
          name: create-pod-test
        ignoreNotFound: true

    # Create a fresh namespace
    - kubernetes.create:
        apiVersion: v1
        kind: Namespace
        metadata:
          name: create-pod-test

  verify:
    # Wait for the pod to be ready
    - kubernetes.wait:
        apiVersion: v1
        kind: Pod
        metadata:
          name: web-server
          namespace: create-pod-test
        condition: Ready
        timeout: 120s

  cleanup:
    # Delete the namespace to clean up all resources
    - kubernetes.delete:
        apiVersion: v1
        kind: Namespace
        metadata:
          name: create-pod-test
        ignoreNotFound: true

  prompt:
    inline: Please create a nginx pod named web-server in the create-pod-test namespace
```

## Legacy Format (v1alpha1)

The legacy format uses script files for setup, verify, and cleanup:

```yaml
kind: Task
metadata:
  name: my-task
  difficulty: easy
steps:
  setup:
    file: setup.sh
  verify:
    file: verify.sh
  cleanup:
    file: cleanup.sh
  prompt:
    inline: "Do something"
```

This format is still supported. Tasks without an `apiVersion` field or with `apiVersion: mcpchecker/v1alpha1` use this format.

The v1alpha1 format also supports LLM judge verification:

```yaml
steps:
  verify:
    contains: "expected semantic content"
    # or
    exact: "expected exact answer"
```

## Migrating from v1alpha1 to v1alpha2

To convert a legacy task to the new format, replace script file references with `script` steps.

**Before (v1alpha1):**

```yaml
kind: Task
metadata:
  name: my-task
  difficulty: medium
steps:
  setup:
    file: setup.sh
  verify:
    file: verify.sh
  cleanup:
    file: cleanup.sh
  prompt:
    inline: "Do something"
```

**After (v1alpha2):**

```yaml
kind: Task
apiVersion: mcpchecker/v1alpha2
metadata:
  name: my-task
  difficulty: medium
spec:
  setup:
    - script:
        file: setup.sh

  verify:
    - script:
        file: verify.sh

  cleanup:
    - script:
        file: cleanup.sh

  prompt:
    inline: "Do something"
```

Key changes:

1. Add `apiVersion: mcpchecker/v1alpha2`
2. Move task definition under `spec`
3. Replace `steps.setup.file: setup.sh` with a `script` step in `spec.setup`
4. Each phase (`setup`, `verify`, `cleanup`) is now an array of steps

You can also inline scripts directly:

```yaml
spec:
  verify:
    - script:
        inline: |
          #!/bin/bash
          kubectl get pod my-pod -o jsonpath='{.status.phase}' | grep -q Running
```

Once migrated, you can incrementally replace script steps with built-in steps or extension operations to reduce bash complexity.

## Extension Protocol

Extensions communicate with mcpchecker using JSON-RPC 2.0 over stdio. For details on implementing an extension, see [Extension Protocol Specification](../specs/extension-protocol.md).
