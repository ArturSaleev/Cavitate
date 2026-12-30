package prohttp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/ArturSaleev/Cavitate/connectruntime"
	"github.com/ArturSaleev/Cavitate/internal/models"
	"github.com/ArturSaleev/Cavitate/internal/proauth"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

const delegationTimeout = 90 * time.Second

func (s modelConnections) delegationTool(r *http.Request, input modelChatInput) (*connectruntime.AgentTool, error) {
	var row models.AgentWorkspace
	if err := s.db.WithContext(r.Context()).Take(&row, "project_id = ?", input.ProjectID).Error; err != nil {
		return nil, err
	}
	state, err := readAgentState(row)
	if err != nil {
		return nil, err
	}
	ids := []string{}
	targets := make(map[string]string)
	for _, agent := range state.Agents {
		if agent.ParentID == input.AgentID && agent.Settings.APIConnection != "" && agent.Settings.APIModel != "" {
			ids = append(ids, agent.ID)
			targets[agent.ID] = agent.Name
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	names, _ := json.Marshal(targets)
	schema, _ := json.Marshal(map[string]any{
		"type": "object", "required": []string{"agent_id", "task"}, "additionalProperties": false,
		"properties": map[string]any{
			"agent_id": map[string]any{"type": "string", "enum": ids, "description": "Subagent names by ID: " + string(names)},
			"task":     map[string]string{"type": "string", "description": "A self-contained task and only the context the subagent needs."},
		},
	})
	calls := 0
	return &connectruntime.AgentTool{
		Kind:        "delegation",
		Name:        "delegate_to_subagent",
		Description: "Ask a direct subagent to handle a focused task. Wait for its result and use it in your reply.",
		Parameters:  schema,
		Call: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			var req struct {
				AgentID string `json:"agent_id"`
				Task    string `json:"task"`
			}
			decoder := json.NewDecoder(strings.NewReader(string(arguments)))
			decoder.DisallowUnknownFields()
			if err := decoder.Decode(&req); err != nil {
				return nil, errors.New("invalid delegation arguments")
			}
			if _, allowed := targets[req.AgentID]; !allowed {
				return nil, errors.New("subagent is not available for this delegation")
			}
			task := strings.TrimSpace(req.Task)
			if task == "" || len(task) > 16<<10 {
				return nil, errors.New("delegation task must be between 1 byte and 16 KiB")
			}
			if calls >= 3 {
				return nil, errors.New("delegation limit reached")
			}
			calls++
			return s.delegateAgent(r.Clone(ctx), input.ProjectID, input.AgentID, req.AgentID, task)
		},
	}, nil
}

func (s modelConnections) delegateAgent(r *http.Request, projectID uint, ownerID, targetID, task string) (any, error) {
	entry := models.AgentDelegation{
		ID: uuid.NewString(), ProjectID: projectID, AgentID: ownerID, TargetID: targetID,
		Task: task, Status: "running",
	}
	var target models.ProjectAgent
	err := s.db.WithContext(r.Context()).Transaction(func(tx *gorm.DB) error {
		var row models.AgentWorkspace
		if err := tx.Take(&row, "project_id = ?", projectID).Error; err != nil {
			return err
		}
		state, err := readAgentState(row)
		if err != nil {
			return err
		}
		for _, agent := range state.Agents {
			if agent.ID == targetID && agent.ParentID == ownerID && agent.Settings.APIConnection != "" && agent.Settings.APIModel != "" {
				target = agent
				entry.TargetName = target.Name
				return tx.Create(&entry).Error
			}
		}
		return gorm.ErrRecordNotFound
	})
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, errors.New("subagent is no longer available")
	}
	if err != nil {
		return nil, errors.New("could not create delegation record")
	}

	ctx, cancel := context.WithTimeout(r.Context(), delegationTimeout)
	defer cancel()
	var childRunID string
	result, callErr := s.callAgentText(r.WithContext(ctx), projectID, target, task, "delegation", &childRunID)
	if step, ok := ctx.Value(delegationRunStepKey{}).(*models.AgentRunStep); ok {
		step.Name, step.RunID = target.Name, childRunID
	}
	output := map[string]string{"agent": target.Name, "result": result}
	if callErr == nil {
		body, _ := json.Marshal(output)
		if len(body) > 64<<10 {
			callErr = errors.New("subagent result exceeds the tool output limit")
		}
	}
	status, message := "completed", ""
	if callErr != nil {
		status, message = "failed", callErr.Error()
	}
	saveCtx, finish := context.WithTimeout(context.WithoutCancel(r.Context()), 5*time.Second)
	defer finish()
	updated := s.db.WithContext(saveCtx).Model(&models.AgentDelegation{}).Where("id = ?", entry.ID).
		Updates(map[string]any{"status": status, "result": result, "error": message, "run_id": childRunID})
	if updated.Error != nil || updated.RowsAffected != 1 {
		return nil, errors.New("could not save delegation result")
	}
	if callErr != nil {
		return nil, callErr
	}
	return output, nil
}

func (s modelConnections) agentDelegations(w http.ResponseWriter, r *http.Request) {
	project, agent, ok := s.requestedAgent(w, r)
	if !ok {
		return
	}
	rows := []models.AgentDelegation{}
	query := s.db.WithContext(r.Context()).Where("project_id = ? AND (agent_id = ? OR target_id = ?)", project.ID, agent.ID, agent.ID)
	if chatID := r.URL.Query().Get("chatID"); chatID != "" {
		query = query.Where("target_id = ? OR origin_chat_id = ? OR origin_chat_id = ? OR origin_chat_id IS NULL", agent.ID, chatID, "")
	}
	err := query.Order("created_at DESC").Limit(20).Find(&rows).Error
	if err != nil {
		modelError(w, 500, "could not load delegation history")
		return
	}
	for i := range rows {
		if !rows[i].Background && rows[i].Status == "running" && time.Since(rows[i].CreatedAt) > delegationTimeout+10*time.Second {
			rows[i].Status = "failed"
			rows[i].Error = "delegation was interrupted"
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	proauth.WriteJSON(w, 200, rows)
}
