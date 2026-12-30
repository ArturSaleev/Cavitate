package prohttp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/ArturSaleev/Cavitate/connectruntime"
	"github.com/ArturSaleev/Cavitate/internal/models"
)

func TestAgentRunToolSummaryOmitsOutput(t *testing.T) {
	mcp := connectruntime.AgentTool{Kind: "mcp", Call: func(context.Context, json.RawMessage) (any, error) {
		return json.RawMessage(`{"content":[{"type":"text","text":"synthetic private output"}]}`), nil
	}}
	step := models.AgentRunStep{Kind: "mcp"}
	result := executeAgentTool(t.Context(), mcp, true, `{"input":"synthetic private argument"}`, &step)
	if !strings.Contains(result, "synthetic private output") || step.Status != "completed" ||
		step.ResultItems == nil || *step.ResultItems != 1 {
		t.Fatalf("unexpected MCP step: %+v", step)
	}
	trace, err := json.Marshal(step)
	if err != nil || strings.Contains(string(trace), "synthetic private") {
		t.Fatalf("unexpected trace: %s (%v)", trace, err)
	}

	cli := connectruntime.AgentTool{Kind: "cli", Name: "cli_execute", Call: func(context.Context, json.RawMessage) (any, error) {
		return json.RawMessage(`{"isError":true,"structuredContent":{"exit_code":4}}`), nil
	}}
	step = models.AgentRunStep{Kind: "cli"}
	executeAgentTool(t.Context(), cli, true, `{}`, &step)
	if step.Status != "failed" || step.ExitCode == nil || *step.ExitCode != 4 {
		t.Fatalf("unexpected CLI step: %+v", step)
	}
}
