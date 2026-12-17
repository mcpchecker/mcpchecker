package mcpclient

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"slices"
	"sync"
	"time"

	"github.com/mcpchecker/mcpchecker/pkg/mcpapps"
	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type Client struct {
	*mcp.ClientSession
	cfg      *ServerConfig
	appsHost bool

	reconnectMu    sync.Mutex
	needsReconnect bool
}

func Connect(ctx context.Context, cfg *ServerConfig) (*Client, error) {
	if err := cfg.Resolve(); err != nil {
		return nil, err
	}
	var transport mcp.Transport
	if cfg.IsHttp() {
		httpClient, err := NewHTTPClient(cfg)
		if err != nil {
			return nil, err
		}

		transport = &mcp.StreamableClientTransport{
			Endpoint:   cfg.URL,
			HTTPClient: httpClient,
		}
	} else {
		cmd := exec.Command(cfg.Command, cfg.Args...)
		cmd.Env = buildEnv(cfg.Env)
		transport = &mcp.CommandTransport{Command: cmd}
	}

	// TODO: revisit the client options, we probably want to leverage many
	opts := &mcp.ClientOptions{}
	if mcpapps.HostEnabled(ctx) {
		opts.Capabilities = mcpapps.Capabilities()
	}
	client := mcp.NewClient(&mcp.Implementation{
		Name:    "mcpchecker-client",
		Version: "0.0.0",
	}, opts)

	cs, err := client.Connect(ctx, transport, nil)
	if err != nil {
		return nil, err
	}

	return &Client{
		ClientSession: cs,
		cfg:           cfg,
		appsHost:      mcpapps.HostEnabled(ctx),
	}, nil
}

func (c *Client) GetAllowedTools(ctx context.Context) ([]*mcp.Tool, error) {
	allowed := []*mcp.Tool{}
	for t, err := range c.Tools(ctx, &mcp.ListToolsParams{}) {
		if err != nil {
			return nil, err
		}

		if c.appsHost && !mcpapps.ModelVisible(t) {
			continue
		}
		if c.cfg.EnableAllTools || slices.Contains(c.cfg.AlwaysAllow, t.Name) {
			allowed = append(allowed, t)
		}
	}

	return allowed, nil
}

// DiscoverAllowedTools lists the tools for the evaluation summary before tasks
// start. Its errors are safe to include in evaluation output.
func (c *Client) DiscoverAllowedTools(ctx context.Context) ([]*mcp.Tool, error) {
	init := c.InitializeResult()
	if init == nil || init.Capabilities == nil {
		return nil, errors.New("server did not provide capabilities")
	}
	if init.Capabilities.Tools == nil {
		return nil, nil
	}
	tools, err := c.GetAllowedTools(ctx)
	if err == nil {
		return tools, nil
	}
	// The SDK also uses this JSON-RPC error to mark rejected transport writes.
	const transportRejectedCode = -32005
	var rpcErr *jsonrpc.Error
	if ctx.Err() == nil && errors.As(err, &rpcErr) &&
		(rpcErr.Code != transportRejectedCode || rpcErr.Message != "rejected by transport") {
		return nil, fmt.Errorf("tools/list returned MCP error %d", rpcErr.Code)
	}
	// An interrupted response body can leave the entire session unusable.
	c.needsReconnect = true
	return nil, safeConnectionError(ctx, err)
}

func safeConnectionError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	var netErr net.Error
	if errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &netErr) && netErr.Timeout()) {
		return context.DeadlineExceeded
	}
	if errors.Is(err, context.Canceled) {
		return context.Canceled
	}
	return errors.New("MCP connection failed")
}

// PrepareForTask replaces a session whose initial discovery failed at the
// transport. Parallel task workers share the first successful replacement.
func (c *Client) PrepareForTask(ctx context.Context) error {
	c.reconnectMu.Lock()
	defer c.reconnectMu.Unlock()
	if !c.needsReconnect {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	_ = c.ClientSession.Close()
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	fresh, err := Connect(ctx, c.cfg)
	if err != nil {
		return safeConnectionError(ctx, err)
	}
	c.ClientSession = fresh.ClientSession
	c.needsReconnect = false
	return nil
}

func (c *Client) GetConfig() *ServerConfig {
	return c.cfg
}

func buildEnv(env map[string]string) []string {
	full := os.Environ()
	for k, v := range env {
		full = append(full, fmt.Sprintf("%s=%s", k, v))
	}

	return full
}
