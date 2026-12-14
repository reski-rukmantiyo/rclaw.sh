package mcp

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	mcpgo "github.com/mark3labs/mcp-go/mcp"
	mcpserver "github.com/mark3labs/mcp-go/server"
	"github.com/nextlevelbuilder/goclaw/internal/tools"
)

// A tool call that times out must not leave a pool-backed server unusable
// for the rest of the agent run (cron/heartbeat runs have no human retry).
func TestPoolBridgeTool_CallAfterTimeoutReconnects(t *testing.T) {
	srv := mcpserver.NewMCPServer("test", "1.0.0")
	srv.AddTool(mcpgo.NewTool("slow"), func(ctx context.Context, _ mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
		select {
		case <-time.After(5 * time.Second):
		case <-ctx.Done():
		}
		return mcpgo.NewToolResultText("slow done"), nil
	})
	srv.AddTool(mcpgo.NewTool("echo"), func(context.Context, mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
		return mcpgo.NewToolResultText("echo ok"), nil
	})
	ts := mcpserver.NewTestStreamableHTTPServer(srv)
	defer ts.Close()

	pool := NewPool(DefaultPoolConfig())
	defer pool.Stop()
	reg := tools.NewRegistry()
	m := NewManager(reg)
	m.pool = pool

	ctx := context.Background()
	if err := m.connectViaPool(ctx, uuid.New(), "svc", "streamable-http", "", nil, nil, ts.URL+"/mcp", nil, "", 1, uuid.New(), nil); err != nil {
		t.Fatalf("connectViaPool: %v", err)
	}

	slow, ok := reg.Get("mcp_svc__slow")
	if !ok {
		t.Fatal("slow tool not registered")
	}
	echo, ok := reg.Get("mcp_svc__echo")
	if !ok {
		t.Fatal("echo tool not registered")
	}

	if res := slow.Execute(ctx, nil); !strings.Contains(res.ForLLM, "timeout") {
		t.Fatalf("slow call: want timeout, got %q", res.ForLLM)
	}

	res := echo.Execute(ctx, nil)
	if !strings.Contains(res.ForLLM, "echo ok") {
		t.Fatalf("call after timeout: want %q, got %q", "echo ok", res.ForLLM)
	}
}
