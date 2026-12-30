package prohttp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/ArturSaleev/Cavitate/internal/models"
	"github.com/ArturSaleev/Cavitate/internal/proauth"
	"github.com/ArturSaleev/Cavitate/internal/workflow"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const workflowRunTimeout = 2 * time.Minute

func (s modelConnections) registerWorkflowRoutes(mux *http.ServeMux, auth *proauth.Service, base string) {
	mux.HandleFunc("POST "+base+"/{workflowID}/telegram/{connection}", s.telegramWorkflow)
	for pattern, handler := range map[string]http.HandlerFunc{
		"GET " + base + "/actions":                   s.workflowActions,
		"GET " + base:                                s.workflows,
		"POST " + base:                               s.workflows,
		"PUT " + base + "/{workflowID}":              s.workflows,
		"DELETE " + base + "/{workflowID}":           s.workflows,
		"POST " + base + "/{workflowID}/runs":        s.runWorkflow,
		"GET " + base + "/{workflowID}/runs":         s.workflowRuns,
		"GET " + base + "/{workflowID}/runs/{runID}": s.workflowRuns,
	} {
		mux.HandleFunc(pattern, proauth.Middleware(auth, "pro:admin", handler))
	}
}

type workflowResponse struct {
	models.AgentWorkflow
	Definition json.RawMessage `json:"definition"`
}

func workflowView(row models.AgentWorkflow) workflowResponse {
	return workflowResponse{AgentWorkflow: row, Definition: json.RawMessage(row.Definition)}
}

func workflowError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		modelError(w, 404, "workflow or run not found")
	case errors.Is(err, errAgentConflict):
		modelError(w, 409, "workflow changed; reload before saving")
	default:
		modelError(w, 500, "could not access workflow data")
	}
}

func workflowAgents(db *gorm.DB, projectID uint, ownerID string) (map[string]models.ProjectAgent, map[string]bool, error) {
	var workspace models.AgentWorkspace
	if err := db.Take(&workspace, "project_id = ?", projectID).Error; err != nil {
		return nil, nil, err
	}
	state, err := readAgentState(workspace)
	if err != nil {
		return nil, nil, err
	}
	agents := make(map[string]models.ProjectAgent, len(state.Agents))
	for _, agent := range state.Agents {
		agents[agent.ID] = agent
	}
	if _, ok := agents[ownerID]; !ok {
		return nil, nil, gorm.ErrRecordNotFound
	}
	allowed := map[string]bool{ownerID: true}
	for _, agent := range state.Agents {
		for parent := agent.ParentID; parent != ""; parent = agents[parent].ParentID {
			if parent == ownerID {
				allowed[agent.ID] = true
				break
			}
		}
	}
	return agents, allowed, nil
}

func (s modelConnections) workflows(w http.ResponseWriter, r *http.Request) {
	project, agent, ok := s.requestedAgent(w, r)
	if !ok {
		return
	}
	db := s.db.WithContext(r.Context())
	scope := db.Where("project_id = ? AND agent_id = ?", project.ID, agent.ID)
	id := r.PathValue("workflowID")
	switch r.Method {
	case http.MethodGet:
		var rows []models.AgentWorkflow
		if err := scope.Order("updated_at DESC").Find(&rows).Error; err != nil {
			workflowError(w, err)
			return
		}
		views := make([]workflowResponse, 0, len(rows))
		for _, row := range rows {
			views = append(views, workflowView(row))
		}
		proauth.WriteJSON(w, 200, views)
	case http.MethodDelete:
		err := db.Transaction(func(tx *gorm.DB) error {
			result := tx.Where("id = ? AND project_id = ? AND agent_id = ?", id, project.ID, agent.ID).Delete(&models.AgentWorkflow{})
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return gorm.ErrRecordNotFound
			}
			return tx.Where("workflow_id = ? AND project_id = ? AND agent_id = ?", id, project.ID, agent.ID).Delete(&models.AgentWorkflowRun{}).Error
		})
		if err != nil {
			workflowError(w, err)
			return
		}
		proauth.WriteJSON(w, 200, map[string]bool{"deleted": true})
	default:
		var input struct {
			Definition workflow.Definition `json:"definition"`
			Version    uint64              `json:"version"`
		}
		if !readBoundedModelJSON(w, r, &input, 256<<10) {
			return
		}
		encoded, _ := json.Marshal(input.Definition)
		row := models.AgentWorkflow{ID: id, ProjectID: project.ID, AgentID: agent.ID, Definition: string(encoded), Version: input.Version + 1, UpdatedAt: time.Now().UTC()}
		var validationError error
		err := db.Transaction(func(tx *gorm.DB) error {
			_, allowed, err := workflowAgents(tx, project.ID, agent.ID)
			if err != nil {
				return err
			}
			validationError = input.Definition.Validate(allowed)
			if validationError != nil {
				return validationError
			}
			if connection := input.Definition.Telegram; connection != "" {
				if !telegramConnectionName.MatchString(connection) {
					var plugin models.WorkflowPluginConnection
					if err := tx.Take(&plugin, "id = ? AND project_id = ? AND agent_id = ? AND plugin = ?", connection, project.ID, agent.ID, "telegram").Error; err != nil {
						validationError = errors.New("select a Telegram connection assigned to this agent")
						return validationError
					}
				}
				var others []models.AgentWorkflow
				if err := tx.Where("project_id = ? AND agent_id = ? AND id <> ?", project.ID, agent.ID, id).Find(&others).Error; err != nil {
					return err
				}
				for _, other := range others {
					var definition workflow.Definition
					if json.Unmarshal([]byte(other.Definition), &definition) == nil && definition.Telegram == connection {
						validationError = errors.New("this Telegram connection is already used by another workflow")
						return validationError
					}
				}
			}
			if r.Method == http.MethodPost {
				row.ID, row.Version = uuid.NewString(), 1
				return tx.Create(&row).Error
			}
			result := tx.Model(&models.AgentWorkflow{}).
				Where("project_id = ? AND agent_id = ? AND id = ? AND version = ?", project.ID, agent.ID, id, input.Version).
				Updates(map[string]any{"definition": row.Definition, "version": row.Version, "updated_at": row.UpdatedAt})
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return errAgentConflict
			}
			return nil
		})
		if validationError != nil {
			modelError(w, 400, validationError.Error())
			return
		}
		if err != nil {
			workflowError(w, err)
			return
		}
		proauth.WriteJSON(w, 200, workflowView(row))
	}
}

func workflowRunView(run models.AgentWorkflowRun) models.AgentWorkflowRun {
	if run.Status == "running" && time.Since(run.CreatedAt) > workflowRunTimeout+10*time.Second {
		run.Status = "failed"
		run.Error = "workflow run was interrupted"
	}
	return run
}

func (s modelConnections) workflowRuns(w http.ResponseWriter, r *http.Request) {
	project, agent, ok := s.requestedAgent(w, r)
	if !ok {
		return
	}
	scope := s.db.WithContext(r.Context()).Where("workflow_id = ? AND project_id = ? AND agent_id = ?", r.PathValue("workflowID"), project.ID, agent.ID)
	if id := r.PathValue("runID"); id != "" {
		var row models.AgentWorkflowRun
		if err := scope.Where("id = ?", id).Take(&row).Error; err != nil {
			workflowError(w, err)
			return
		}
		proauth.WriteJSON(w, 200, workflowRunView(row))
		return
	}
	var rows []models.AgentWorkflowRun
	if err := scope.Select("id", "workflow_id", "status", "created_at").Order("created_at DESC").Limit(20).Find(&rows).Error; err != nil {
		workflowError(w, err)
		return
	}
	if rows == nil {
		rows = []models.AgentWorkflowRun{}
	}
	for index, row := range rows {
		rows[index] = workflowRunView(row)
	}
	proauth.WriteJSON(w, 200, rows)
}

func (s modelConnections) runWorkflow(w http.ResponseWriter, r *http.Request) {
	project, owner, ok := s.requestedAgent(w, r)
	if !ok {
		return
	}
	s.executeWorkflow(w, r, project, owner, "", "", nil)
}

func (s modelConnections) executeWorkflow(w http.ResponseWriter, r *http.Request, project models.Project, owner models.ProjectAgent, connection, eventID string, event json.RawMessage) {
	if project.IsPaused || project.IdentityVerification {
		s.markTelegramDelivery(r, "project_paused", 409, "", "")
		modelError(w, 409, "project is paused or requires migration")
		return
	}
	var input struct {
		Input json.RawMessage `json:"input"`
	}
	if event != nil {
		input.Input = event
	} else if !readBoundedModelJSON(w, r, &input, 64<<10) {
		return
	}
	if len(input.Input) == 0 {
		input.Input = json.RawMessage("{}")
	}
	s.executeWorkflowInput(w, r, project, owner, connection, eventID, event, input.Input)
}

func (s modelConnections) executeWorkflowInput(w http.ResponseWriter, r *http.Request, project models.Project, owner models.ProjectAgent, connection, eventID string, event json.RawMessage, value json.RawMessage) {
	input := struct{ Input json.RawMessage }{value}
	var row models.AgentWorkflow
	if err := s.db.WithContext(r.Context()).Take(&row, "id = ? AND project_id = ? AND agent_id = ?", r.PathValue("workflowID"), project.ID, owner.ID).Error; err != nil {
		workflowError(w, err)
		return
	}
	agents, allowed, err := workflowAgents(s.db.WithContext(r.Context()), project.ID, owner.ID)
	if err != nil {
		workflowError(w, err)
		return
	}
	var definition workflow.Definition
	if err := json.Unmarshal([]byte(row.Definition), &definition); err != nil {
		workflowError(w, err)
		return
	}
	if err := definition.Validate(allowed); err != nil {
		modelError(w, 400, err.Error())
		return
	}

	run := models.AgentWorkflowRun{ID: uuid.NewString(), WorkflowID: row.ID, ProjectID: project.ID, AgentID: owner.ID, Status: "running", Input: string(input.Input), Steps: "[]"}
	if eventID != "" && definition.Telegram != connection {
		modelError(w, 404, "Telegram trigger not configured")
		return
	}
	if eventID != "" {
		run.ID = uuid.NewSHA1(uuid.NameSpaceURL, []byte(row.ID+":"+connection+":"+eventID)).String()
	}
	created := false
	if err := s.db.WithContext(r.Context()).Transaction(func(tx *gorm.DB) error {
		var current models.AgentWorkflow
		if err := tx.Take(&current, "id = ? AND project_id = ? AND agent_id = ?", row.ID, project.ID, owner.ID).Error; err != nil {
			return err
		}
		if current.Version != row.Version {
			return errAgentConflict
		}
		result := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&run)
		created = result.RowsAffected == 1
		return result.Error
	}); err != nil {
		workflowError(w, err)
		return
	}
	if !created {
		s.markTelegramDelivery(r, "duplicate", 204, row.ID, run.ID)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	s.markTelegramDelivery(r, "workflow_started", 0, row.ID, run.ID)
	replySent := false
	parent := r.Context()
	if event != nil {
		parent = context.WithoutCancel(parent)
	}
	ctx, cancel := context.WithTimeout(parent, workflowRunTimeout)
	defer cancel()
	var steps []workflow.Step
	var agentRunID string
	output, runErr := definition.Run(ctx, allowed, input.Input, func(ctx context.Context, node workflow.Node, value json.RawMessage) (json.RawMessage, error) {
		if node.Kind == "plugin" {
			if automatic, _ := r.Context().Value(automaticChannelReplyKey{}).(bool); automatic && (node.Plugin == telegramSendAction || strings.HasPrefix(node.Plugin, telegramSendAction+":")) {
				return value, nil
			}
			result, err := s.runPluginAction(r.Clone(ctx), project.ID, owner.ID, node.Plugin, definition.Telegram, event, input.Input, value)
			if err == nil && (node.Plugin == telegramSendAction || strings.HasPrefix(node.Plugin, telegramSendAction+":")) {
				replySent = true
			}
			return result, err
		}
		target := owner
		if node.AgentID != "" {
			target = agents[node.AgentID]
		}
		return s.callWorkflowAgent(r.Clone(ctx), project.ID, target, node.Prompt, value, &agentRunID)
	}, func(step workflow.Step) error {
		step.RunID = agentRunID
		agentRunID = ""
		steps = append(steps, step)
		encoded, _ := json.Marshal(steps)
		run.Steps = string(encoded)
		result := s.db.WithContext(ctx).Model(&models.AgentWorkflowRun{}).Where("id = ?", run.ID).Update("steps", run.Steps)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return errors.New("workflow run was removed")
		}
		return nil
	})
	run.Status, run.Output = "completed", string(output)
	if runErr != nil {
		run.Status, run.Error = "failed", runErr.Error()
	}
	saveCtx, saveCancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer saveCancel()
	result := s.db.WithContext(saveCtx).Model(&models.AgentWorkflowRun{}).Where("id = ?", run.ID).
		Updates(map[string]any{"status": run.Status, "output": run.Output, "steps": run.Steps, "error": run.Error})
	if result.Error != nil {
		workflowError(w, result.Error)
		return
	}
	if result.RowsAffected != 1 {
		workflowError(w, gorm.ErrRecordNotFound)
		return
	}
	if eventID != "" {
		stage := "completed_no_reply"
		if replySent {
			stage = "reply_sent"
		}
		if runErr != nil {
			stage = "workflow_failed"
		}
		s.markTelegramDelivery(r, stage, 204, row.ID, run.ID)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	proauth.WriteJSON(w, 200, run)
}

func (s modelConnections) callWorkflowAgent(r *http.Request, projectID uint, agent models.ProjectAgent, prompt string, input json.RawMessage, runID *string) (json.RawMessage, error) {
	text, err := s.callAgentText(r, projectID, agent, prompt+"\n\nWorkflow input (JSON):\n"+string(input), "workflow", runID)
	if err != nil {
		return nil, err
	}
	if json.Valid([]byte(text)) {
		return json.RawMessage(text), nil
	}
	return json.Marshal(text)
}

func (s modelConnections) callAgentText(r *http.Request, projectID uint, agent models.ProjectAgent, task, source string, runID *string) (string, error) {
	useWorkflow := agent.Settings.ExecutionMode == "workflow" && source != "workflow"
	if !useWorkflow && (agent.Settings.APIConnection == "" || agent.Settings.APIModel == "") {
		return "", errors.New("select an API connection and model for the agent")
	}
	response := &agentAPIResponse{headers: make(http.Header)}
	var connection ModelConnection
	ok := true
	model := agent.Settings.APIModel
	if useWorkflow {
		model = "workflow"
	} else {
		r.SetPathValue("id", agent.Settings.APIConnection)
		connection, ok = s.connection(response, r)
	}
	if ok {
		s.runChat(response, r, connection, modelChatInput{
			ProjectID: projectID, AgentID: agent.ID, DirectAgent: true, NoDelegation: source == "delegation" || source == "workflow", RunSource: source, Model: model, Stream: true,
			Messages: []modelChatMessage{{Role: "user", Content: task}},
		})
	}
	*runID = response.headers.Get(agentRunHeader)
	if err := r.Context().Err(); err != nil {
		return "", err
	}
	if response.status >= 400 {
		var body struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(response.pending, &body) == nil && body.Error != "" {
			return "", errors.New(body.Error)
		}
		return "", errors.New("agent request failed")
	}
	if response.failed || response.finishReason == "" {
		return "", errors.New("agent response ended before completion")
	}
	text := strings.TrimSpace(response.text.String())
	if len(text) > 64<<10 {
		return "", errors.New("agent result exceeds 64 KiB")
	}
	return text, nil
}
