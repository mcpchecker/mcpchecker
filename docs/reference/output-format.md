# Output Format

mcpchecker saves evaluation results to `mcpchecker-<eval-name>-out.json`. This file contains the resolved configuration summary and the full record of each task run, including pass/fail status, assertion results, and call history.

## Top-Level Structure

The output file is a JSON object with these top-level fields:

```json
{
  "summary": { ... },
  "results": [ ... ],
  "toolCoverage": [ ... ]
}
```

### Tool coverage

`toolCoverage` summarizes calls across all task runs against the allowed tools
in `summary.mcpServers[].tools`, discovered before tasks run. The field is
omitted when no MCP servers are configured. Calls to tools outside this
snapshot appear in the task's `callHistory` and are excluded from coverage.

```json
{
  "serverName": "kubernetes",
  "discoveryOk": true,
  "tools": [
    {"name": "get_pods", "called": true, "successCount": 2, "failureCount": 1},
    {"name": "delete_pod", "called": false, "successCount": 0, "failureCount": 0}
  ]
}
```

Failed calls count as attempts. Both request errors and MCP responses with
`isError: true` are recorded with `success: false` in the call history. A
failed discovery has `discoveryOk: false` and a `discoveryError`; a successful
discovery with no allowed tools has `discoveryOk: true` and an empty `tools`
array. Tool discovery has a 30-second timeout per server. A timeout is recorded
as a discovery failure.
Coverage does not measure individual tool parameters.

### Summary

The `summary` object captures the resolved configuration used for the evaluation run. This makes the output self-documenting — you can always tell which agent, model, judge, and MCP servers were used.

```json
{
  "summary": {
    "agent": {
      "type": "builtin.llm-agent",
      "name": "my-agent",
      "model": "openai:gpt-5",
      "path": "agents/my-agent.yaml",
      "command": "node agent.js"
    },
    "judge": {
      "type": "builtin.llm-agent",
      "name": "my-judge",
      "model": "claude-sonnet-4",
      "path": "agents/my-judge.yaml",
      "command": "node judge.js"
    },
    "mcpServers": [
      {
        "name": "kubernetes",
        "type": "http",
        "url": "http://localhost:8080/mcp"
      }
    ],
    "evals": {
      "names": ["create-pod", "list-pods", "delete-pod"],
      "taskSets": [
        {
          "glob": "../tasks/kubernetes/*.yaml",
          "labelSelector": { "suite": "kubernetes" }
        }
      ]
    },
    "timeout": {
      "defaultTask": "5m"
    },
    "parallelWorkers": 1,
    "runs": 1
  },
  "results": [ ... ]
}
```

### Results

The `results` array contains one entry per task run. Each entry has the following structure:

```json
{
  "taskName": "create-nginx-pod",
  "taskPath": "tasks/kubernetes/create-pod.yaml",
  "taskPassed": true,
  "allAssertionsPassed": true,
  "assertionResults": {
    "toolsUsed": { "passed": true },
    "minToolCalls": { "passed": true }
  },
  "callHistory": {
    "toolCalls": [
      {
        "serverName": "kubernetes",
        "toolName": "pods_create",
        "timestamp": "2025-01-15T10:30:00Z"
      }
    ]
  }
}
```

> **Legacy format:** Older output files (pre-summary) used a bare JSON array at the top level. All CLI commands (`view`, `summary`, `diff`, `verify`) auto-detect and support both formats. Support for the legacy format is deprecated and will be removed in a future release — re-run evaluations to generate output in the current format.

## Interpreting Results

**Pass** means the agent successfully completed the task using your MCP server. Your tools are discoverable, descriptions are clear, schemas work, and the implementation is correct.

**Fail** means something needs improvement. Common causes:
- Tool descriptions are unclear to the agent
- Tool schemas are too complex
- Missing functionality the agent expected
- Implementation bugs in the MCP server

## Viewing Results

Use the CLI to inspect results:

```bash
# Pretty-print results
mcpchecker result view mcpchecker-my-eval-out.json

# Show a compact summary
mcpchecker result summary mcpchecker-my-eval-out.json

# Compare two runs
mcpchecker result diff run1-out.json run2-out.json

# Verify results meet thresholds
mcpchecker result verify mcpchecker-my-eval-out.json
```

See the [CLI reference](cli/mcpchecker.md) for full details on each command.

## MCP Apps observations

The resolved agent's Apps configuration is saved in `summary.agent.apps`, including
an explicit `host: false`. The field is omitted when no Apps setting is configured
for the agent. Earlier results may store it at `summary.apps` instead. Apps
assertions activate collection independently of this setting.
`assertionResults.apps` uses the normal `passed`, `reason`, and
`details` fields. This category participates in existing assertion counts, result
verification, summaries, and JUnit failures.

Missing servers or model-visible tools appear in `skippedAssertions`, or in
`presenceFailures` when `requirePresent: true`. A present tool that was not called
fails the Apps assertion with `tool_not_invoked` in its reason; there is no
invocation observation in that case. When every Apps target in an assertion set
is filtered out, that set contributes no `assertionResults.apps` verdict. If all
sets are filtered out, the field is omitted and the presence records describe
the outcome.

`appObservations` records each matching invocation separately and is omitted
when empty:

```json
{
  "server": "kubernetes",
  "tool": "namespaces_list",
  "callId": "app-1",
  "uri": "ui://namespaces/view.html",
  "mimeType": "text/html;profile=mcp-app"
}
```

`code` reports failures such as `missing_ui_resource`, `ui_resource_read_failed`,
`invalid_ui_mime_type`, or `invalid_ui_resource_size`. Observations contain no
HTML or rendered DOM. A passing assertion establishes that the tool's associated
resource is retrievable, nonempty, and advertised as MCP Apps HTML; it does not
establish that the app renders correctly.

`callId` is generated by the collector for this task; it is not the MCP request
ID. `uri`, `mimeType`, `code`, and `detail` are omitted when empty. `mimeType` is
set only after MIME validation passes. Tool-call and read errors include `detail`
when a diagnostic is available: a single line truncated to at most 512 characters
with HTML response bodies omitted. The resource URI reflects the usable top-level
per-call result reference when supplied, otherwise the tool definition's reference.

Checker UI reads have `hostUiRead: true` and `appCallId` in resource history,
independently of `apps.host`. `appCallId` matches the observation's `callId`.
`mimeType` and `sizeBytes` describe the read response when available; empty MIME
types and zero byte sizes are omitted. Their `result` is null and errors use the
same bounded diagnostics. Read success records transport success; Apps validation
can still fail. The CLI reports their count as `uiReads`. They are excluded from
model token estimates and agent resource assertions/call order.
Existing result files without Apps fields remain supported. See
[Evaluate MCP Apps resources](../how-to/mcp-apps.md) for validation semantics.
