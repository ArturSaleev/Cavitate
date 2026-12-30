package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/ArturSaleev/Cavitate/connectruntime"
	"github.com/ArturSaleev/Cavitate/internal/cli"
	"github.com/ArturSaleev/Cavitate/internal/models"
)

type agentToolScope struct {
	project  *models.Project
	settings models.AgentSettings
}

func (s *Server) loadAgentToolScope(ctx context.Context, projectID uint, agentID string) (agentToolScope, error) {
	project, err := s.store.GetProject(ctx, projectID)
	if err != nil || project == nil || project.IsPaused || project.IdentityVerification {
		return agentToolScope{}, errors.New("agent project is unavailable")
	}
	var row models.AgentWorkspace
	if err := s.store.DB().WithContext(ctx).Take(&row, "project_id = ?", projectID).Error; err != nil {
		return agentToolScope{}, errors.New("agent workspace is unavailable")
	}
	var state models.AgentWorkspaceState
	if err := json.Unmarshal([]byte(row.State), &state); err != nil {
		return agentToolScope{}, errors.New("could not read agent settings")
	}
	for _, agent := range state.Agents {
		if agent.ID == agentID {
			return agentToolScope{project, agent.Settings}, nil
		}
	}
	return agentToolScope{}, errors.New("agent is unavailable")
}

type agentCLIStore struct {
	project models.Project
	items   []models.CLI
}

func (s agentCLIStore) GetProject(_ context.Context, _ uint) (*models.Project, error) {
	return &s.project, nil
}

func (s agentCLIStore) ListProjectCLIs(_ context.Context, _ uint, _ bool) ([]models.CLI, error) {
	return s.items, nil
}

func (s *Server) agentCLI(ctx context.Context, scope agentToolScope) (agentCLIStore, error) {
	project := *scope.project
	project.CLIWorkdirMode = scope.settings.CLIWorkdirMode
	if project.CLIWorkdirMode == "" {
		project.CLIWorkdirMode = "restricted"
	}
	project.CLIAllowedDirectories = scope.settings.CLIAllowedDirectories
	project.RootPath = ""
	result := agentCLIStore{project: project}
	if len(scope.settings.CLIIDs) == 0 {
		return result, nil
	}
	err := s.store.DB().WithContext(ctx).
		Where("is_enabled = ? AND id IN ?", true, scope.settings.CLIIDs).
		Order("slug").Find(&result.items).Error
	return result, err
}

func (s *Server) AgentTools(ctx context.Context, projectID uint, agentID string) ([]connectruntime.AgentTool, error) {
	scope, err := s.loadAgentToolScope(ctx, projectID, agentID)
	if err != nil {
		return nil, err
	}
	tools, err := s.agentFileTools(ctx, scope, agentID)
	if err != nil {
		return nil, err
	}
	cliStore, err := s.agentCLI(ctx, scope)
	if err != nil {
		return nil, errors.New("could not load assigned CLI")
	}
	if len(cliStore.items) > 0 {
		for _, definition := range projectCLITools() {
			name := definition.Alias
			tools = append(tools, connectruntime.AgentTool{
				Kind: "cli", Label: name, Name: name, Description: definition.Origin.Description, Parameters: definition.Origin.InputSchema,
				Call: func(ctx context.Context, arguments json.RawMessage) (any, error) {
					return s.callAgentCLI(ctx, projectID, agentID, name, arguments)
				},
			})
		}
	}
	for _, server := range scope.project.Servers {
		if !server.IsEnabled || !slices.Contains(scope.settings.MCPIDs, server.ID) {
			continue
		}
		if normalizedTransport(server.Transport) == models.ServerTransportSTDIO {
			runner := s.registry.Runner(server.ID)
			if runner == nil || !runner.Running() {
				continue
			}
		}
		items, err := s.loadServerTools(ctx, server)
		if err != nil {
			return nil, fmt.Errorf("could not load tools for assigned MCP server %d", server.ID)
		}
		for _, item := range filterEnabledTools(server, items) {
			digest := sha256.Sum256([]byte(item.Name))
			tools = append(tools, connectruntime.AgentTool{
				Kind: "mcp", Label: server.Name + " / " + item.Name,
				Name:        fmt.Sprintf("mcp_%d_%x", server.ID, digest[:8]),
				Description: server.Name + " / " + item.Name + ": " + item.Description,
				Parameters:  ensureJSONSchema(item.InputSchema),
				Call: func(ctx context.Context, arguments json.RawMessage) (any, error) {
					return s.callAgentMCP(ctx, projectID, agentID, server.ID, item.Name, arguments)
				},
			})
		}
	}
	return tools, nil
}

func (s *Server) callAgentCLI(ctx context.Context, projectID uint, agentID, name string, arguments json.RawMessage) (any, error) {
	var args map[string]any
	if err := json.Unmarshal(arguments, &args); err != nil || args == nil {
		return nil, errors.New("CLI arguments must be an object")
	}
	scope, err := s.loadAgentToolScope(ctx, projectID, agentID)
	if err != nil {
		return nil, err
	}
	store, err := s.agentCLI(ctx, scope)
	if err != nil || len(store.items) == 0 {
		return nil, errors.New("agent has no available CLI")
	}
	return callCLIUsing(ctx, store, projectID, name, args, func(req cli.Request) (*cli.Result, error) {
		result, err := cli.Execute(ctx, store, projectID, req)
		s.logAudit(ctx, &projectID, nil, "agent_cli_execute", "agent:"+agentID, "")
		return result, err
	}), nil
}

func (s *Server) callAgentMCP(ctx context.Context, projectID uint, agentID string, serverID uint, name string, arguments json.RawMessage) (any, error) {
	var args map[string]any
	if err := json.Unmarshal(arguments, &args); err != nil || args == nil {
		return nil, errors.New("MCP arguments must be an object")
	}
	scope, err := s.loadAgentToolScope(ctx, projectID, agentID)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(scope.settings.MCPIDs, serverID) {
		return nil, errors.New("MCP server is no longer assigned to the agent")
	}
	for _, server := range scope.project.Servers {
		if server.ID != serverID || !server.IsEnabled {
			continue
		}
		if _, disabled := disabledToolSet(server)[name]; disabled {
			return nil, errors.New("MCP tool is disabled")
		}
		result, err := s.callServerMethod(ctx, server, "tools/call", toolCallParams{Name: name, Arguments: args})
		s.logAudit(ctx, &projectID, &serverID, "agent_mcp_call", "agent:"+agentID, "")
		if err != nil {
			return nil, errors.New("MCP call failed")
		}
		return result, nil
	}
	return nil, errors.New("MCP server is unavailable")
}
