package eval

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mcpchecker/mcpchecker/pkg/mcpapps"
	"github.com/mcpchecker/mcpchecker/pkg/mcpclient"
	"github.com/mcpchecker/mcpchecker/pkg/mcpproxy"
	"github.com/mcpchecker/mcpchecker/pkg/task"
	"github.com/mcpchecker/mcpchecker/pkg/util"
	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func coverageHandler(server *mcp.Server) http.Handler {
	return mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
}

func serveCoverageFixture(t *testing.T, handler http.Handler) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return server
}

func coverageContext(t *testing.T, ctx context.Context, config *mcpclient.MCPConfig) context.Context {
	t.Helper()
	manager, err := mcpclient.NewManager(ctx, config)
	require.NoError(t, err)
	t.Cleanup(func() {
		closeCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = manager.Close(closeCtx)
	})
	return mcpclient.ManagerToContext(ctx, manager)
}

func addCoverageTool(server *mcp.Server, name string, meta mcp.Meta) {
	server.AddTool(&mcp.Tool{Name: name, Meta: meta, Description: name, InputSchema: map[string]any{"type": "object"}},
		func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "ok"}}}, nil
		})
}

func TestToolCoverageUsesAllowedToolsFromSummary(t *testing.T) {
	server := mcp.NewServer(&mcp.Implementation{Name: "server", Version: "1"}, &mcp.ServerOptions{PageSize: 1})
	addCoverageTool(server, "allowed", nil)
	addCoverageTool(server, "excluded", nil)
	addCoverageTool(server, "ui-only", mcp.Meta{"ui/visibility": []string{"app"}})
	var pages atomic.Int32
	server.AddReceivingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			if method == "tools/list" {
				pages.Add(1)
			}
			return next(ctx, method, req)
		}
	})
	upstream := serveCoverageFixture(t, coverageHandler(server))
	config := &mcpclient.MCPConfig{MCPServers: map[string]*mcpclient.ServerConfig{
		"server":   {URL: upstream.URL, AlwaysAllow: []string{"allowed", "ui-only"}},
		"disabled": {Disabled: true},
	}}
	ctx := coverageContext(t, mcpapps.WithHost(t.Context()), config)
	servers, discoveryErrors := discoverServerTools(ctx, config, summaryToolDiscoveryTimeout)
	coverage := aggregateToolCoverage(servers, discoveryErrors, nil)
	require.EqualValues(t, 3, pages.Load())
	require.Len(t, servers, 1)
	assert.Equal(t, []ToolSummary{{Name: "allowed", Description: "allowed", InputSchema: map[string]any{"type": "object"}}}, servers[0].Tools)
	assert.Equal(t, []ServerToolCoverage{{ServerName: "server", DiscoveryOK: true, Tools: []ToolCoverage{
		{Name: "allowed"},
	}}}, coverage)
}

func TestDiscoverServerCapabilities(t *testing.T) {
	for _, missing := range []bool{false, true} {
		name := "empty"
		if missing {
			name = "missing"
		}
		t.Run(name, func(t *testing.T) {
			server := mcp.NewServer(&mcp.Implementation{Name: name, Version: "1"}, nil)
			if missing {
				server.AddReceivingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
					return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
						result, err := next(ctx, method, req)
						if res, ok := result.(*mcp.DiscoverResult); ok {
							res.Capabilities = nil
						}
						return result, err
					}
				})
			}
			upstream := serveCoverageFixture(t, coverageHandler(server))
			config := &mcpclient.MCPConfig{MCPServers: map[string]*mcpclient.ServerConfig{name: {URL: upstream.URL}}}
			ctx := coverageContext(t, t.Context(), config)
			servers, discoveryErrors := discoverServerTools(ctx, config, summaryToolDiscoveryTimeout)
			got := aggregateToolCoverage(servers, discoveryErrors, nil)
			require.Len(t, got, 1)
			assert.Equal(t, []ToolCoverage{}, got[0].Tools)
			assert.Equal(t, !missing, got[0].DiscoveryOK)
			if missing {
				assert.Equal(t, "server did not provide capabilities", got[0].DiscoveryError)
				manager, _ := mcpclient.ManagerFromContext(ctx)
				_, err := mcpproxy.NewServerManager(ctx, manager)
				require.ErrorContains(t, err, "capabilities")
			} else {
				assert.Empty(t, got[0].DiscoveryError)
			}
		})
	}
}

func TestDiscoveryTransportErrorDoesNotExposeURL(t *testing.T) {
	server := mcp.NewServer(&mcp.Implementation{Name: "server", Version: "1"}, nil)
	addCoverageTool(server, "tool", nil)
	upstream := serveCoverageFixture(t, coverageHandler(server))
	config := &mcpclient.MCPConfig{MCPServers: map[string]*mcpclient.ServerConfig{
		"server": {URL: upstream.URL + "/?token=example-secret"},
	}}
	ctx := coverageContext(t, t.Context(), config)
	upstream.Close() // The next request fails with a transport error containing the URL.
	servers, discoveryErrors := discoverServerTools(ctx, config, summaryToolDiscoveryTimeout)
	coverage := aggregateToolCoverage(servers, discoveryErrors, nil)
	require.Len(t, coverage, 1)
	require.False(t, coverage[0].DiscoveryOK)
	require.Equal(t, "MCP connection failed", coverage[0].DiscoveryError)
	data, err := json.Marshal(EvalOutput{Summary: &EvalSummary{MCPServers: servers}, ToolCoverage: coverage})
	require.NoError(t, err)
	assert.NotContains(t, string(data), "example-secret")
}

func TestDiscoveryRPCErrorPreservesSessionForTaskSetup(t *testing.T) {
	server := mcp.NewServer(&mcp.Implementation{Name: "server", Version: "1"}, nil)
	addCoverageTool(server, "echo", nil)
	var rejected atomic.Bool
	server.AddReceivingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			if method == "tools/list" && rejected.CompareAndSwap(false, true) {
				return nil, &jsonrpc.Error{Code: -32603, Message: "internal server details"}
			}
			return next(ctx, method, req)
		}
	})
	upstream := serveCoverageFixture(t, coverageHandler(server))
	config := &mcpclient.MCPConfig{MCPServers: map[string]*mcpclient.ServerConfig{
		"server": {URL: upstream.URL, EnableAllTools: true},
	}}
	ctx := coverageContext(t, setupTestContext(), config)
	manager, _ := mcpclient.ManagerFromContext(ctx)
	client, ok := manager.Get("server")
	require.True(t, ok)
	session := client.ClientSession

	servers, discoveryErrors := discoverServerTools(ctx, config, summaryToolDiscoveryTimeout)
	coverage := aggregateToolCoverage(servers, discoveryErrors, nil)
	require.Len(t, coverage, 1)
	assert.False(t, coverage[0].DiscoveryOK)
	assert.Equal(t, "tools/list returned MCP error -32603", coverage[0].DiscoveryError)

	tc := taskConfig{spec: &task.TaskConfig{Spec: &task.TaskSpec{Prompt: &util.Step{Inline: "echo"}}}}
	_, _, cleanup, err := (&evalRunner{}).setupTaskResources(ctx, tc, &EvalResult{})
	require.NoError(t, err)
	defer cleanup(ctx)
	assert.Same(t, session, client.ClientSession)
}

func TestDiscoveryTimeoutRecoversForTaskSetup(t *testing.T) {
	server := mcp.NewServer(&mcp.Implementation{Name: "fixture", Version: "1"}, nil)
	addCoverageTool(server, "echo", nil)
	handler := coverageHandler(server)
	var stalled atomic.Bool
	first := serveCoverageFixture(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Mcp-Method") == "tools/list" && stalled.CompareAndSwap(false, true) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			w.(http.Flusher).Flush()
			<-r.Context().Done() // Headers arrived but the response body missed the deadline.
			return
		}
		handler.ServeHTTP(w, r)
	}))
	second := serveCoverageFixture(t, handler)
	config := &mcpclient.MCPConfig{MCPServers: map[string]*mcpclient.ServerConfig{
		"a-stalled": {URL: first.URL, AlwaysAllow: []string{"echo"}},
		"b-healthy": {URL: second.URL, AlwaysAllow: []string{"echo"}},
	}}
	ctx, cancel := context.WithTimeout(setupTestContext(), 10*time.Second)
	defer cancel()
	ctx = coverageContext(t, ctx, config)
	servers, discoveryErrors := discoverServerTools(ctx, config, 200*time.Millisecond)
	got := aggregateToolCoverage(servers, discoveryErrors, nil)
	require.True(t, stalled.Load())
	require.Len(t, got, 2)
	assert.Equal(t, context.DeadlineExceeded.Error(), got[0].DiscoveryError)
	assert.False(t, got[0].DiscoveryOK)
	assert.Empty(t, got[0].Tools)
	assert.True(t, got[1].DiscoveryOK)
	assert.Equal(t, []ToolCoverage{{Name: "echo"}}, got[1].Tools)

	tc := taskConfig{spec: &task.TaskConfig{Spec: &task.TaskSpec{Prompt: &util.Step{Inline: "echo"}}}}
	_, proxies, cleanup, err := (&evalRunner{}).setupTaskResources(ctx, tc, &EvalResult{})
	require.NoError(t, err)
	defer cleanup(ctx)
	for _, proxy := range proxies.GetMcpServers() {
		cfg, err := proxy.GetConfig()
		require.NoError(t, err)
		agent, err := mcpclient.Connect(ctx, cfg)
		require.NoError(t, err)
		defer agent.Close()
		result, err := agent.CallTool(ctx, &mcp.CallToolParams{Name: "echo"})
		require.NoError(t, err)
		require.False(t, result.IsError)
		require.Equal(t, "ok", result.Content[0].(*mcp.TextContent).Text)
	}
}

func TestAggregateToolCoverage(t *testing.T) {
	call := func(server, name string, success bool) *mcpproxy.ToolCall {
		return &mcpproxy.ToolCall{CallRecord: mcpproxy.CallRecord{ServerName: server, Success: success}, ToolName: name}
	}
	servers := []MCPServerSummary{
		{Name: "a", Tools: []ToolSummary{{Name: "unused"}, {Name: "shared"}}},
		{Name: "b", Tools: []ToolSummary{{Name: "shared"}}},
		{Name: "empty"},
		{Name: "failed"},
	}
	results := []*EvalResult{
		{CallHistory: &mcpproxy.CallHistory{ToolCalls: []*mcpproxy.ToolCall{call("a", "shared", true), call("a", "shared", false), call("b", "shared", false), call("failed", "unknown", true)}}},
		{CallHistory: &mcpproxy.CallHistory{ToolCalls: []*mcpproxy.ToolCall{call("a", "shared", true), call("a", "new", true)}}},
		{CallHistory: nil},
	}
	got := aggregateToolCoverage(servers, map[string]string{"failed": "unavailable"}, results)
	require.Len(t, got, 4)
	assert.Equal(t, []ToolCoverage{{Name: "shared", Called: true, SuccessCount: 2, FailureCount: 1}, {Name: "unused"}}, got[0].Tools)
	assert.Equal(t, ToolCoverage{Name: "shared", Called: true, FailureCount: 1}, got[1].Tools[0])
	assert.Empty(t, got[2].Tools)
	assert.Equal(t, "unavailable", got[3].DiscoveryError)
	assert.Empty(t, got[3].Tools)

	data, err := json.Marshal(EvalOutput{Summary: &EvalSummary{}, Results: results, ToolCoverage: got})
	require.NoError(t, err)
	var output map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(data, &output))
	assert.Contains(t, output, "summary")
	assert.Contains(t, output, "results")
	assert.Contains(t, output, "toolCoverage")
}
