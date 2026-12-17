package eval

import (
	"context"
	"fmt"
	"maps"
	"os"
	"slices"
	"sort"
	"time"

	"github.com/mcpchecker/mcpchecker/pkg/mcpclient"
)

// ServerToolCoverage describes coverage against one server's discovery snapshot.
type ServerToolCoverage struct {
	ServerName     string         `json:"serverName"`
	DiscoveryError string         `json:"discoveryError,omitempty"`
	DiscoveryOK    bool           `json:"discoveryOk"`
	Tools          []ToolCoverage `json:"tools"`
}

// ToolCoverage counts completed recorded attempts, including failed calls.
type ToolCoverage struct {
	Name         string `json:"name"`
	Called       bool   `json:"called"`
	SuccessCount int    `json:"successCount"`
	FailureCount int    `json:"failureCount"`
}

const summaryToolDiscoveryTimeout = 30 * time.Second

// discoverServerTools builds the summary and tracks discovery failures separately.
func discoverServerTools(ctx context.Context, config *mcpclient.MCPConfig, timeout time.Duration) ([]MCPServerSummary, map[string]string) {
	if config == nil {
		return nil, nil
	}
	manager, _ := mcpclient.ManagerFromContext(ctx)
	servers := config.GetEnabledServers()
	var summaries []MCPServerSummary
	discoveryErrors := make(map[string]string)
	for _, name := range slices.Sorted(maps.Keys(servers)) {
		server := servers[name]
		summary := MCPServerSummary{Name: name, Type: "stdio", Command: server.Command, URL: sanitizeURL(server.URL)}
		if server.IsHttp() {
			summary.Type = "http"
		}
		var client *mcpclient.Client
		if manager != nil {
			client, _ = manager.Get(name)
		}
		if client == nil {
			discoveryErrors[name] = "MCP client unavailable"
		} else {
			discoveryCtx, cancel := context.WithTimeout(ctx, timeout)
			tools, err := client.DiscoverAllowedTools(discoveryCtx)
			cancel()
			if err != nil {
				discoveryErrors[name] = err.Error()
				fmt.Fprintf(os.Stderr, "Warning: tool discovery for MCP server %q: %s\n", name, err)
			} else {
				for _, tool := range tools {
					summary.Tools = append(summary.Tools, ToolSummary{Name: tool.Name, Description: tool.Description, InputSchema: tool.InputSchema})
				}
			}
		}
		summaries = append(summaries, summary)
	}
	return summaries, discoveryErrors
}

func aggregateToolCoverage(servers []MCPServerSummary, discoveryErrors map[string]string, results []*EvalResult) []ServerToolCoverage {
	if len(servers) == 0 {
		return nil
	}
	type key struct{ server, tool string }
	counts := make(map[key]ToolCoverage)
	for _, result := range results {
		if result == nil || result.CallHistory == nil {
			continue
		}
		for _, call := range result.CallHistory.ToolCalls {
			if call == nil {
				continue
			}
			k := key{call.ServerName, call.ToolName}
			count := counts[k]
			count.Called = true
			if !call.Success {
				count.FailureCount++
			} else {
				count.SuccessCount++
			}
			counts[k] = count
		}
	}
	coverage := make([]ServerToolCoverage, 0, len(servers))
	for _, server := range servers {
		discoveryError, failed := discoveryErrors[server.Name]
		entry := ServerToolCoverage{
			ServerName:     server.Name,
			DiscoveryOK:    !failed,
			DiscoveryError: discoveryError,
			Tools:          make([]ToolCoverage, 0, len(server.Tools)),
		}
		for _, tool := range server.Tools {
			count := counts[key{server.Name, tool.Name}]
			count.Name = tool.Name
			entry.Tools = append(entry.Tools, count)
		}
		sort.Slice(entry.Tools, func(i, j int) bool { return entry.Tools[i].Name < entry.Tools[j].Name })
		coverage = append(coverage, entry)
	}
	return coverage
}
