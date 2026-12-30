package prohttp

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/ArturSaleev/Cavitate/internal/models"
	"github.com/ArturSaleev/Cavitate/internal/proauth"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func (s modelConnections) registerAgentAPIRoutes(mux *http.ServeMux, auth *proauth.Service) {
	mux.HandleFunc("POST "+modelRoute+"packs/catalog", proauth.Middleware(auth, "pro:admin", s.packCatalog))
	mux.HandleFunc("POST "+modelRoute+"packs/roles", proauth.Middleware(auth, "pro:admin", s.roles))
	mux.HandleFunc("POST "+modelRoute+"packs/inventory", proauth.Middleware(auth, "pro:admin", s.packInventory))
	mux.HandleFunc("POST "+modelRoute+"packs/{action}", proauth.Middleware(auth, "pro:admin", s.packAPI))
	for _, method := range []string{"GET ", "POST "} {
		mux.HandleFunc(method+modelRoute+"projects/{projectID}/team-memory", proauth.Middleware(auth, "pro:admin", s.teamAPI))
	}
	base := modelRoute + "projects/{projectID}/agents/{agentID}"
	mux.HandleFunc("GET "+base+"/readiness", proauth.Middleware(auth, "pro:admin", s.agentReadiness))
	mux.HandleFunc("GET "+modelRoute+"projects/{projectID}/runs/{runID}", proauth.Middleware(auth, "pro:admin", s.agentRun))
	mux.HandleFunc("GET "+modelRoute+"projects/{projectID}/office", proauth.Middleware(auth, "pro:admin", s.agentOffice))
	for _, route := range []string{"GET " + base + "/memory", "POST " + base + "/memory",
		"PUT " + base + "/memory/{memoryID}", "DELETE " + base + "/memory/{memoryID}"} {
		mux.HandleFunc(route, proauth.Middleware(auth, "pro:admin", s.agentMemory))
	}
	s.registerWorkflowRoutes(mux, auth, base+"/workflows")
	s.registerWorkflowPluginRoutes(mux, auth, base)
	s.registerScheduleRoutes(mux, auth, base+"/schedules")
	mux.HandleFunc("POST "+base+"/delegations/tasks", proauth.Middleware(auth, "pro:admin", s.agentTaskCreate))
	mux.HandleFunc("POST "+base+"/delegations/tasks/{taskID}/cancel", proauth.Middleware(auth, "pro:admin", s.agentTaskCancel))
	mux.HandleFunc("GET "+base+"/delegations/tasks/{taskID}", proauth.Middleware(auth, "pro:admin", s.agentTaskGet))
	mux.HandleFunc("GET "+base+"/delegations", proauth.Middleware(auth, "pro:admin", s.agentDelegations))
	mux.HandleFunc("POST /v1/chat/completions", proauth.Middleware(auth, "pro:admin", s.directAgentCompletion))
	mux.HandleFunc("GET "+base+"/images/{imageID}", proauth.Middleware(auth, "pro:admin", s.agentImageArtifact))
	mux.HandleFunc("POST "+base+"/images", proauth.Middleware(auth, "pro:admin", s.agentImage))
	mux.HandleFunc("POST "+base+"/completions", proauth.Middleware(auth, "pro:admin", s.directAgentCompletion))
	mux.HandleFunc("GET "+base+"/usage", proauth.Middleware(auth, "pro:admin", s.agentUsage))
	mux.HandleFunc("GET "+base+"/runs", proauth.Middleware(auth, "pro:admin", s.agentRESTRuns))
	mux.HandleFunc("GET "+base+"/runs/{runID}/transcript", proauth.Middleware(auth, "pro:admin", s.agentRESTTranscript))
	mux.HandleFunc("POST "+base+"/chats/{chatID}/completions", proauth.Middleware(auth, "pro:admin", s.agentCompletion))
}

func (s modelConnections) requestedAgent(w http.ResponseWriter, r *http.Request) (models.Project, models.ProjectAgent, bool) {
	return s.resolveAgent(w, r, false)
}

func (s modelConnections) resolveAgent(w http.ResponseWriter, r *http.Request, allowAlias bool) (models.Project, models.ProjectAgent, bool) {
	project, ok := (agentProjects{db: s.db}).project(w, r)
	if !ok {
		return project, models.ProjectAgent{}, false
	}
	var row models.AgentWorkspace
	err := s.db.WithContext(r.Context()).First(&row, "project_id = ?", project.ID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		modelError(w, http.StatusNotFound, "agent not found")
		return project, models.ProjectAgent{}, false
	}
	if err == nil {
		var state models.AgentWorkspaceState
		state, err = readAgentState(row)
		if err == nil {
			for _, agent := range state.Agents {
				if agent.ID == r.PathValue("agentID") || (allowAlias && agent.MatchesAPIIdentifier(r.PathValue("agentID"))) {
					return project, agent, true
				}
			}
			modelError(w, http.StatusNotFound, "agent not found")
			return project, models.ProjectAgent{}, false
		}
	}
	modelError(w, http.StatusInternalServerError, "could not load agent")
	return project, models.ProjectAgent{}, false
}

func (s modelConnections) agentCompletion(w http.ResponseWriter, r *http.Request) {
	project, agent, ok := s.requestedAgent(w, r)
	if !ok {
		return
	}
	for _, chat := range agent.Chats {
		if chat.ID != r.PathValue("chatID") {
			continue
		}
		if agent.Settings.ExecutionMode != "workflow" && (chat.Connection == "" || chat.Model == "") {
			modelError(w, http.StatusConflict, "select a connection and model in this chat first")
			return
		}
		var body struct {
			Messages []modelChatMessage `json:"messages"`
		}
		if !readBoundedModelJSON(w, r, &body, 8<<20) {
			return
		}
		if agent.Settings.ExecutionMode == "workflow" {
			s.runChat(w, r, ModelConnection{}, modelChatInput{ProjectID: project.ID, AgentID: agent.ID, ChatID: chat.ID, Model: "workflow", Messages: body.Messages, Stream: true})
			return
		}
		r.SetPathValue("id", chat.Connection)
		connection, ok := s.connection(w, r)
		if ok {
			s.runChat(w, r, connection, modelChatInput{
				ProjectID: project.ID, AgentID: agent.ID, ChatID: chat.ID,
				Model: chat.Model, Messages: body.Messages, Stream: true,
			})
		}
		return
	}
	modelError(w, http.StatusNotFound, "chat not found for this agent")
}

func (s modelConnections) agentUsage(w http.ResponseWriter, r *http.Request) {
	project, agent, ok := s.requestedAgent(w, r)
	if !ok {
		return
	}
	var usage models.AgentUsage
	err := s.db.WithContext(r.Context()).First(&usage, "project_id = ? AND agent_id = ?", project.ID, agent.ID).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		modelError(w, http.StatusInternalServerError, "could not load agent usage")
		return
	}
	imageModel, imageHostModel := "", ""
	if images := agent.Settings.Images; images != nil && images.Enabled {
		imageModel, imageHostModel = images.Model, images.HostModel
	}
	proauth.WriteJSON(w, http.StatusOK, map[string]any{
		"image_model": imageModel, "image_host_model": imageHostModel,
		"requests": usage.Requests, "last_request_at": usage.LastRequestAt, "chats": len(agent.Chats),
		"image_settings": agent.Settings.Images,
	})
}

func (s modelConnections) recordAgentRequest(ctx context.Context, input modelChatInput) {
	if input.ProjectID == 0 {
		return
	}
	now := time.Now().UTC()
	usage := models.AgentUsage{ProjectID: input.ProjectID, AgentID: input.AgentID, Requests: 1, LastRequestAt: now}
	err := s.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "project_id"}, {Name: "agent_id"}},
		DoUpdates: clause.Assignments(map[string]any{
			"requests":        gorm.Expr("agent_usages.requests + 1"),
			"last_request_at": gorm.Expr("CASE WHEN agent_usages.last_request_at < ? THEN ? ELSE agent_usages.last_request_at END", now, now),
		}),
	}).Create(&usage).Error
	if err != nil {
		slog.Warn("could not record agent usage", "project_id", input.ProjectID)
	}
}
