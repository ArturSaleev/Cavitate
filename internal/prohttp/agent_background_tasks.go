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

type backgroundAgentTaskKey struct{}

const backgroundAgentTaskTimeout = 30 * time.Minute

func (s modelConnections) enqueueAgentTask(ctx context.Context, projectID uint, ownerID, targetID, task string, chatIDs ...string) (models.AgentDelegation, error) {
	entry := models.AgentDelegation{ID: uuid.NewString(), ProjectID: projectID, AgentID: ownerID, TargetID: targetID, Task: strings.TrimSpace(task), Background: true, Status: "queued"}
	if len(chatIDs) > 0 {
		entry.OriginChatID = chatIDs[0]
	}
	if entry.Task == "" || len(entry.Task) > 16<<10 {
		return entry, errors.New("delegation task must be between 1 byte and 16 KiB")
	}
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var workspace models.AgentWorkspace
		if err := lockAgentWorkspace(tx, projectID, &workspace); err != nil {
			return err
		}
		state, err := readAgentState(workspace)
		if err != nil {
			return err
		}
		var count int64
		if err := tx.Model(&models.AgentDelegation{}).Where("project_id = ? AND background = ? AND status IN ?", projectID, true, []string{"queued", "running"}).Count(&count).Error; err != nil {
			return err
		}
		if count >= 20 {
			return errors.New("project background task queue is full")
		}
		for _, agent := range state.Agents {
			if agent.ID == targetID && agent.ParentID == ownerID && agent.Settings.APIConnection != "" && agent.Settings.APIModel != "" {
				entry.TargetName = agent.Name
				return tx.Create(&entry).Error
			}
		}
		return errors.New("select a direct subagent with a configured connection and model")
	})
	return entry, err
}

func (s modelConnections) agentTaskCreate(w http.ResponseWriter, r *http.Request) {
	project, agent, ok := s.requestedAgent(w, r)
	if !ok {
		return
	}
	var input struct {
		AgentID string `json:"agent_id"`
		Task    string `json:"task"`
	}
	if !readBoundedModelJSON(w, r, &input, 20<<10) {
		return
	}
	entry, err := s.enqueueAgentTask(r.Context(), project.ID, agent.ID, input.AgentID, input.Task)
	if err != nil {
		modelError(w, 409, err.Error())
		return
	}
	proauth.WriteJSON(w, 202, entry)
}
func (s modelConnections) scopedAgentTask(r *http.Request, projectID uint, ownerID, id string) (models.AgentDelegation, error) {
	var entry models.AgentDelegation
	err := s.db.WithContext(r.Context()).Take(&entry, "id = ? AND project_id = ? AND agent_id = ? AND background = ?", id, projectID, ownerID, true).Error
	return entry, err
}
func (s modelConnections) agentTaskGet(w http.ResponseWriter, r *http.Request) {
	project, agent, ok := s.requestedAgent(w, r)
	if !ok {
		return
	}
	entry, err := s.scopedAgentTask(r, project.ID, agent.ID, r.PathValue("taskID"))
	if err != nil {
		modelError(w, 404, "background task not found")
		return
	}
	proauth.WriteJSON(w, 200, entry)
}
func (s modelConnections) cancelAgentTask(ctx context.Context, projectID uint, ownerID, id string) error {
	result := s.db.WithContext(ctx).Model(&models.AgentDelegation{}).Where("id = ? AND project_id = ? AND agent_id = ? AND background = ? AND status IN ?", id, projectID, ownerID, true, []string{"queued", "running"}).Updates(map[string]any{"status": "canceled", "error": "canceled"})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return errors.New("task is not active or was not found")
	}
	return nil
}
func (s modelConnections) agentTaskCancel(w http.ResponseWriter, r *http.Request) {
	project, agent, ok := s.requestedAgent(w, r)
	if !ok {
		return
	}
	if err := s.cancelAgentTask(r.Context(), project.ID, agent.ID, r.PathValue("taskID")); err != nil {
		modelError(w, 409, "task is not active or was not found")
		return
	}
	proauth.WriteJSON(w, 200, map[string]bool{"ok": true})
}

// A single worker keeps jobs bounded. The database is the queue and authority for
// cancellation; queued tasks survive restart, running tasks are never replayed.
func (s modelConnections) runAgentTasks(ctx context.Context) {
	s.db.WithContext(ctx).Model(&models.AgentDelegation{}).Where("background = ? AND status = ?", true, "running").Updates(map[string]any{"status": "failed", "error": "interrupted"})
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		if ctx.Err() != nil {
			return
		}
		var entry models.AgentDelegation
		err := s.db.WithContext(ctx).Where("background = ? AND status = ?", true, "queued").Order("created_at ASC").First(&entry).Error
		if err == nil {
			s.executeAgentTask(ctx, entry)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
func (s modelConnections) executeAgentTask(parent context.Context, entry models.AgentDelegation) {
	ctx, cancel := context.WithTimeout(context.WithValue(parent, backgroundAgentTaskKey{}, entry.ID), backgroundAgentTaskTimeout)
	defer cancel()
	done := make(chan struct{})
	defer close(done)
	go func(ctx context.Context) {
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ctx.Done():
				return
			case <-ticker.C:
				var current models.AgentDelegation
				if s.db.WithContext(ctx).Take(&current, "id = ?", entry.ID).Error != nil || (current.Status != "queued" && current.Status != "running") {
					cancel()
					return
				}
			}
		}
	}(ctx)
	// Acquire before changing status; cancellation while queued remains observable.
	leased, release, err := s.acquireProjectExecution(ctx, entry.ProjectID)
	if err != nil {
		s.finishAgentTask(entry, "failed", "", "interrupted", "")
		return
	}
	defer release()
	ctx = leased
	var workspace models.AgentWorkspace
	var target models.ProjectAgent
	if s.db.WithContext(ctx).Take(&workspace, "project_id = ?", entry.ProjectID).Error == nil {
		state, e := readAgentState(workspace)
		if e == nil {
			for _, agent := range state.Agents {
				if agent.ID == entry.TargetID && agent.ParentID == entry.AgentID {
					target = agent
				}
			}
		}
	}
	var project models.Project
	if s.db.WithContext(ctx).Take(&project, "id = ?", entry.ProjectID).Error != nil || project.IsPaused {
		s.finishAgentTask(entry, "failed", "", "project_unavailable", "")
		return
	}
	if target.ID == "" || target.Settings.APIConnection == "" || target.Settings.APIModel == "" {
		s.finishAgentTask(entry, "failed", "", "model_not_configured", "")
		return
	}
	changed := s.db.WithContext(ctx).Model(&models.AgentDelegation{}).Where("id = ? AND status = ?", entry.ID, "queued").Update("status", "running")
	if changed.Error != nil || changed.RowsAffected != 1 {
		return
	}
	request, _ := http.NewRequestWithContext(ctx, http.MethodPost, "http://localhost/", nil)
	var runID string
	result, callErr := s.callAgentText(request, entry.ProjectID, target, entry.Task, "delegation", &runID)
	status, summary := "completed", ""
	if callErr != nil {
		status, summary = "failed", safeAgentFailure(callErr)
	}
	if parent.Err() != nil {
		status, summary = "failed", "interrupted"
	}
	s.finishAgentTask(entry, status, result, summary, runID)
}
func (s modelConnections) finishAgentTask(entry models.AgentDelegation, status, result, summary, runID string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	s.db.WithContext(ctx).Model(&models.AgentDelegation{}).Where("id = ? AND status IN ?", entry.ID, []string{"queued", "running"}).Updates(map[string]any{"status": status, "result": result, "error": summary, "run_id": runID})
	if runID != "" {
		s.db.WithContext(ctx).Model(&models.AgentDelegation{}).Where("id = ? AND status = ?", entry.ID, "canceled").Update("run_id", runID)
	}
}
func safeAgentFailure(err error) string {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, context.Canceled):
		return "canceled"
	case strings.Contains(err.Error(), "select an API connection and model"):
		return "model_not_configured"
	default:
		return "request_failed"
	}
}
func (s modelConnections) backgroundTaskTools(input modelChatInput, startParameters json.RawMessage) []connectruntime.AgentTool {
	var tools []connectruntime.AgentTool
	for _, name := range []string{"start_subagent_task", "get_subagent_task", "cancel_subagent_task"} {
		parameters := startParameters
		if name != "start_subagent_task" {
			parameters = json.RawMessage(`{"type":"object","properties":{"task_id":{"type":"string"}},"required":["task_id"],"additionalProperties":false}`)
		}
		description := map[string]string{"start_subagent_task": "Queue a durable background task for a direct subagent. Returns immediately with a task ID. The task runs after the current project request releases its turn; do not wait or repeatedly poll within this request. Results are available in the delegation journal or a later request.", "get_subagent_task": "Get status and saved result of a previously queued task owned by this agent.", "cancel_subagent_task": "Cancel a queued or running task owned by this agent. Completed file changes are not rolled back."}[name]
		tools = append(tools, connectruntime.AgentTool{Kind: "delegation", Name: name, Label: name, Description: description, Parameters: parameters, Call: func(ctx context.Context, args json.RawMessage) (any, error) {
			var req struct {
				AgentID string `json:"agent_id"`
				Task    string `json:"task"`
				TaskID  string `json:"task_id"`
			}
			if len(args) > 20<<10 || json.Unmarshal(args, &req) != nil {
				return nil, errors.New("invalid task arguments")
			}
			if name == "start_subagent_task" {
				return s.enqueueAgentTask(ctx, input.ProjectID, input.AgentID, req.AgentID, req.Task, input.ChatID)
			}
			if name == "cancel_subagent_task" {
				err := s.cancelAgentTask(ctx, input.ProjectID, input.AgentID, req.TaskID)
				return map[string]bool{"ok": err == nil}, err
			}
			r, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://localhost/", nil)
			return s.scopedAgentTask(r, input.ProjectID, input.AgentID, req.TaskID)
		}})
	}
	return tools
}
