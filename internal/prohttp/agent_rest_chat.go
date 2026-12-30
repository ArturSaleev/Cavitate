package prohttp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/ArturSaleev/Cavitate/internal/models"
	"github.com/ArturSaleev/Cavitate/internal/proauth"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func (s modelConnections) saveRESTChat(ctx context.Context, projectID uint, agentID string, settings models.AgentSettings, input []modelChatMessage, response *agentAPIResponse) {
	created := time.Unix(response.created, 0).UTC()
	var parentID any
	messages := make([]map[string]any, 0, len(input)+1)
	appendMessage := func(role string, parts []map[string]string, custom map[string]any) {
		id := uuid.NewString()
		message := map[string]any{
			"id": id, "role": role, "createdAt": created, "content": parts,
			"metadata": map[string]any{"custom": custom, "steps": []any{}, "unstable_annotations": []any{}, "unstable_data": []any{}},
		}
		if role == "assistant" {
			message["status"] = map[string]string{"type": "complete", "reason": "stop"}
		} else {
			message["attachments"] = []any{}
		}
		messages = append(messages, map[string]any{"message": message, "parentId": parentID})
		parentID = id
	}

	for _, message := range input {
		parts := []map[string]string{{"type": "text", "text": message.Content}}
		for _, image := range message.Images {
			parts = append(parts, map[string]string{"type": "image", "image": image})
		}
		role := message.Role
		if role != "assistant" {
			role = "user"
		}
		appendMessage(role, parts, map[string]any{"restRole": message.Role})
	}

	custom := map[string]any{"restRole": "response", "restModel": settings.APIModel}
	runID := response.headers.Get(agentRunHeader)
	if runID != "" {
		custom["agentRunID"] = runID
	}
	if response.finishReason != "" {
		custom["restFinishReason"] = response.finishReason
	}
	switch {
	case response.status >= 400:
		detail := response.errorMessage
		if detail == "" {
			detail = string(response.pending)
		}
		custom["restError"] = fmt.Sprintf("HTTP %d · %s", response.status, detail)
	case ctx.Err() != nil:
		custom["restError"] = ctx.Err().Error()
	}
	appendMessage("assistant", []map[string]string{{"type": "text", "text": response.text.String()}}, custom)
	history, err := json.Marshal(map[string]any{"headId": parentID, "messages": messages})
	if err != nil {
		slog.Warn("could not encode REST chat", "project_id", projectID, "agent_id", agentID)
		return
	}
	chat := models.AgentChat{
		ID: runID, Title: "REST · " + created.Local().Format("02.01 15:04:05"),
		Connection: settings.APIConnection, Model: settings.APIModel,
	}
	if chat.ID == "" {
		chat.ID = uuid.NewString()
	}
	saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	err = s.db.WithContext(saveCtx).Transaction(func(tx *gorm.DB) error {
		var workspace models.AgentWorkspace
		if err := lockAgentWorkspace(tx, projectID, &workspace); err != nil {
			return err
		}
		state, err := readAgentState(workspace)
		if err != nil {
			return err
		}
		for i := range state.Agents {
			agent := &state.Agents[i]
			if agent.ID != agentID {
				continue
			}
			if !agent.Settings.RecordsRESTChats() {
				return nil
			}
			if len(agent.Chats) >= models.MaxAgentChats {
				return errors.New("agent chat limit reached")
			}
			agent.Chats = append([]models.AgentChat{chat}, agent.Chats...)
			encoded, err := json.Marshal(state)
			if err != nil {
				return err
			}
			if err := tx.Model(&workspace).Updates(map[string]any{"state": string(encoded), "version": workspace.Version + 1}).Error; err != nil {
				return err
			}
			return tx.Create(&models.AgentConversation{ProjectID: projectID, ChatID: chat.ID, History: string(history), Version: 1}).Error
		}
		return nil
	})
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		slog.Warn("could not save REST chat", "project_id", projectID, "agent_id", agentID)
	}
}

func (s modelConnections) agentRESTTranscript(w http.ResponseWriter, r *http.Request) {
	project, agent, ok := s.requestedAgent(w, r)
	if !ok {
		return
	}
	runID := r.PathValue("runID")
	var run models.AgentRun
	db := s.db.WithContext(r.Context())
	err := db.Take(&run, "id = ? AND project_id = ? AND agent_id = ? AND source IN ?", runID, project.ID, agent.ID, []string{"rest", "schedule"}).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		modelError(w, http.StatusNotFound, "REST run not found")
		return
	}
	if err != nil {
		modelError(w, http.StatusInternalServerError, "could not load REST run")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	chatIDs := make([]string, 0, len(agent.Chats))
	for _, chat := range agent.Chats {
		chatIDs = append(chatIDs, chat.ID)
	}
	var conversation models.AgentConversation
	chats := db.Where("project_id = ? AND chat_id IN ?", project.ID, chatIDs)
	err = chats.Session(&gorm.Session{}).Take(&conversation, "chat_id = ?", runID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		// Previously recorded REST chats used a separate ID. Their response still carries the run ID.
		err = chats.Where(`EXISTS (
			SELECT 1 FROM json_each(agent_conversations.history, '$.messages') AS item
			WHERE json_extract(item.value, '$.message.metadata.custom.agentRunID') = ?
			  AND json_extract(item.value, '$.message.metadata.custom.restRole') = 'response'
		)`, runID).Take(&conversation).Error
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		proauth.WriteJSON(w, http.StatusOK, nil)
		return
	}
	if err != nil {
		modelError(w, http.StatusInternalServerError, "could not load REST transcript")
		return
	}
	proauth.WriteJSON(w, http.StatusOK, json.RawMessage(conversation.History))
}
