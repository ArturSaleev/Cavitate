package connectruntime

import (
	"context"
	"encoding/json"
)

// AgentTool is a model-visible capability scoped to one project agent.
// Call rechecks the agent's current assignment before executing.
type AgentTool struct {
	Kind        string
	Label       string
	Name        string
	Description string
	Parameters  json.RawMessage
	Call        func(context.Context, json.RawMessage) (any, error)
}

type AgentToolProvider interface {
	AgentTools(ctx context.Context, projectID uint, agentID string) ([]AgentTool, error)
}
