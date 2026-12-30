package prohttp

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/ArturSaleev/Cavitate/internal/models"
	"github.com/ArturSaleev/Cavitate/internal/proauth"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const maxAgentAPIBytes = 8 << 20

func (s modelConnections) directAgentCompletion(w http.ResponseWriter, r *http.Request) {
	s.runDirectAgentCompletion(w, r, "rest")
}

func (s modelConnections) runDirectAgentCompletion(w http.ResponseWriter, r *http.Request, source string) {
	var body struct {
		Model     string             `json:"model"`
		Messages  []modelChatMessage `json:"messages"`
		Stream    bool               `json:"stream"`
		SessionID string             `json:"session_id"`
	}
	if !readBoundedModelJSON(w, r, &body, maxAgentAPIBytes) {
		return
	}
	if r.PathValue("agentID") == "" {
		parts := strings.SplitN(body.Model, "/", 3)
		if len(parts) != 3 || parts[0] != "cavitate" || parts[1] == "" || parts[2] == "" {
			modelError(w, 400, "model must be cavitate/<projectID>/<agentID>")
			return
		}
		r.SetPathValue("projectID", parts[1])
		r.SetPathValue("agentID", parts[2])
	}
	if len(body.Messages) == 0 || len(body.SessionID) > 128 || strings.IndexFunc(body.SessionID, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsControl(r)
	}) >= 0 || !utf8.ValidString(body.SessionID) {
		modelError(w, 400, "messages are required; session_id must be at most 128 bytes without whitespace")
		return
	}
	if source != "telegram" && strings.HasPrefix(body.SessionID, telegramSessionPrefix) {
		modelError(w, 400, "session_id uses a reserved channel prefix")
		return
	}
	project, agent, ok := s.resolveAgent(w, r, source != "schedule")
	if !ok {
		return
	}
	if (source == "schedule" || source == "telegram") && project.IsPaused {
		w.WriteHeader(http.StatusLocked)
		return
	}
	prefix := fmt.Sprintf("cavitate/%d/", project.ID)
	alias := prefix + agent.APIIdentifier()
	if body.Model != "" && (!strings.HasPrefix(body.Model, prefix) || !agent.MatchesAPIIdentifier(strings.TrimPrefix(body.Model, prefix))) {
		modelError(w, 400, "model does not match the requested agent")
		return
	}
	response := &agentAPIResponse{
		downstream: w, headers: make(http.Header), stream: body.Stream,
		id: "chatcmpl-" + uuid.NewString(), model: alias, created: time.Now().Unix(),
	}
	if source != "telegram" && agent.Settings.RecordsRESTChats() {
		defer s.saveRESTChat(r.Context(), project.ID, agent.ID, agent.Settings, body.Messages, response)
	}
	if agent.Settings.ExecutionMode != "workflow" && (agent.Settings.APIConnection == "" || agent.Settings.APIModel == "") {
		s.recordAgentPreflightFailure(r, w, project.ID, agent.ID, source, "model_not_configured")
		response.headers.Set(agentRunHeader, w.Header().Get(agentRunHeader))
		response.writeError(409, "select an API connection and model in the agent settings")
		return
	}
	var connection ModelConnection
	model := agent.Settings.APIModel
	w.Header().Set("X-Cavitate-Model", model)
	if agent.Settings.ExecutionMode == "workflow" {
		model = "workflow"
	} else {
		r.SetPathValue("id", agent.Settings.APIConnection)
		connection, ok = s.connection(response, r)
		if !ok {
			s.recordAgentPreflightFailure(r, w, project.ID, agent.ID, source, "model_connection_missing")
			response.headers.Set(agentRunHeader, w.Header().Get(agentRunHeader))
			response.forwardError()
			return
		}
	}

	messages := body.Messages
	session := models.AgentAPISession{ProjectID: project.ID, AgentID: agent.ID, SessionID: body.SessionID}
	if body.SessionID != "" {
		var stored models.AgentAPISession
		err := s.db.WithContext(r.Context()).Where(&session).Take(&stored).Error
		if err == nil {
			session = stored
			var previous []modelChatMessage
			if json.Unmarshal([]byte(stored.Messages), &previous) != nil {
				response.writeError(500, "could not read API session")
				return
			}
			messages = append(previous, body.Messages...)
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			response.writeError(500, "could not load API session")
			return
		}
		encoded, _ := json.Marshal(messages)
		if len(encoded) > maxAgentAPIBytes {
			response.writeError(413, "API session is full; use a new session_id")
			return
		}
	}

	s.runChat(response, r, connection, modelChatInput{
		ProjectID: project.ID, AgentID: agent.ID, DirectAgent: true, RunSource: source,
		Model: model, Messages: messages, Stream: true,
	})
	if id := response.headers.Get(agentRunHeader); id != "" {
		w.Header().Set(agentRunHeader, id)
	}
	if response.usage != nil && !response.started {
		writeAgentUsage(w.Header(), response.usage)
	}
	if r.Context().Err() != nil {
		return
	}
	if response.status >= 400 {
		response.forwardError()
		return
	}
	if response.failed || response.finishReason == "" {
		response.writeError(502, "model stream ended before completion")
		return
	}
	if body.SessionID != "" {
		history, _ := json.Marshal(append(messages, modelChatMessage{Role: "assistant", Content: response.text.String()}))
		if len(history) > maxAgentAPIBytes {
			response.writeError(413, "API session is full; use a new session_id")
			return
		}
		if err := s.saveAPISession(r, session, string(history)); err != nil {
			if errors.Is(err, errAgentConflict) {
				response.writeError(409, "API session changed during this request; retry the message")
			} else {
				response.writeError(500, "could not save API session")
			}
			return
		}
	}
	response.complete()
}

func (s modelConnections) saveAPISession(r *http.Request, session models.AgentAPISession, history string) error {
	return s.db.WithContext(r.Context()).Transaction(func(tx *gorm.DB) error {
		var workspace models.AgentWorkspace
		if err := tx.Take(&workspace, "project_id = ?", session.ProjectID).Error; err != nil {
			return err
		}
		state, err := readAgentState(workspace)
		if err != nil {
			return err
		}
		found := false
		for _, agent := range state.Agents {
			if agent.ID == session.AgentID {
				found = true
				break
			}
		}
		if !found {
			return gorm.ErrRecordNotFound
		}
		var result *gorm.DB
		if session.Version == 0 {
			session.Version, session.Messages = 1, history
			result = tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&session)
		} else {
			result = tx.Model(&models.AgentAPISession{}).
				Where("project_id = ? AND agent_id = ? AND session_id = ? AND version = ?", session.ProjectID, session.AgentID, session.SessionID, session.Version).
				Updates(map[string]any{"messages": history, "version": session.Version + 1})
		}
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return errAgentConflict
		}
		return nil
	})
}

const agentUsageHeader = "X-Cavitate-Usage"

// Only provider-reported numeric counters cross the agent API boundary.
type agentTokenUsage struct {
	InputTokens   *int64             `json:"input_tokens,omitempty"`
	OutputTokens  *int64             `json:"output_tokens,omitempty"`
	TotalTokens   *int64             `json:"total_tokens,omitempty"`
	InputDetails  *agentTokenDetails `json:"input_tokens_details,omitempty"`
	OutputDetails *agentTokenDetails `json:"output_tokens_details,omitempty"`
}

type agentTokenDetails struct {
	CachedTokens    *int64 `json:"cached_tokens,omitempty"`
	ReasoningTokens *int64 `json:"reasoning_tokens,omitempty"`
	TextTokens      *int64 `json:"text_tokens,omitempty"`
	ImageTokens     *int64 `json:"image_tokens,omitempty"`
}

func addAgentTokenCount(total **int64, count *int64) {
	if count == nil || *count < 0 {
		return
	}
	if *total == nil {
		value := *count
		*total = &value
	} else {
		**total += *count
	}
}

func writeAgentUsage(headers http.Header, usage *agentTokenUsage) {
	if usage != nil && (usage.InputTokens != nil || usage.OutputTokens != nil || usage.TotalTokens != nil) {
		data, _ := json.Marshal(usage)
		headers.Set(agentUsageHeader, string(data))
	}
}

// agentAPIResponse adapts the provider stream to a consistent completion shape.
// The final event is sent only after any session history has been saved.
type agentAPIResponse struct {
	downstream              http.ResponseWriter
	headers                 http.Header
	stream, started, failed bool
	observeOnly             bool
	status, received        int
	id, model, finishReason string
	created                 int64
	errorMessage            string
	usage                   *agentTokenUsage
	pending                 []byte
	data                    []string
	text                    strings.Builder
}

func (a *agentAPIResponse) Header() http.Header                  { return a.headers }
func (a *agentAPIResponse) WriteHeader(status int)               { a.status = status }
func (a *agentAPIResponse) setAgentUsage(usage *agentTokenUsage) { a.usage = usage }
func (a *agentAPIResponse) FlushError() error                    { return nil }

func (a *agentAPIResponse) Write(p []byte) (int, error) {
	a.received += len(p)
	if a.received > maxAgentAPIBytes {
		a.failed = true
		return 0, errors.New("model response exceeds size limit")
	}
	a.pending = append(a.pending, p...)
	if a.status >= 400 {
		return len(p), nil
	}
	for {
		index := bytes.IndexByte(a.pending, '\n')
		if index == -1 {
			return len(p), nil
		}
		line := strings.TrimSuffix(string(a.pending[:index]), "\r")
		a.pending = a.pending[index+1:]
		if value, ok := strings.CutPrefix(line, "data:"); ok {
			a.data = append(a.data, strings.TrimPrefix(value, " "))
		}
		if line == "" && len(a.data) > 0 {
			payload := strings.Join(a.data, "\n")
			a.data = a.data[:0]
			if err := a.readEvent(payload); err != nil {
				a.failed = true
				return 0, err
			}
		}
	}
}

func (a *agentAPIResponse) readEvent(payload string) error {
	if payload == "[DONE]" {
		if a.finishReason == "" {
			a.finishReason = "stop"
		}
		return nil
	}
	var event struct {
		Error   json.RawMessage `json:"error"`
		Choices []struct {
			Delta struct {
				Content string `json:"content"`
			} `json:"delta"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
	}
	if err := json.Unmarshal([]byte(payload), &event); err != nil {
		return err
	}
	if len(event.Error) > 0 && string(event.Error) != "null" {
		return errors.New("model provider returned a stream error")
	}
	if len(event.Choices) == 0 {
		return nil
	}
	choice := event.Choices[0]
	if choice.FinishReason != "" {
		a.finishReason = choice.FinishReason
	}
	if a.observeOnly || choice.Delta.Content == "" {
		return nil
	}
	a.text.WriteString(choice.Delta.Content)
	if a.stream {
		return a.emit(a.payload("chat.completion.chunk", map[string]any{
			"index": 0, "delta": map[string]string{"role": "assistant", "content": choice.Delta.Content}, "finish_reason": nil,
		}))
	}
	return nil
}

func (a *agentAPIResponse) payload(object string, choice map[string]any) map[string]any {
	payload := map[string]any{
		"id": a.id, "object": object, "created": a.created, "model": a.model, "choices": []any{choice},
	}
	if !a.stream && a.usage != nil {
		payload["usage"] = a.usage
	}
	if id := a.headers.Get(agentRunHeader); id != "" {
		payload["run_id"] = id
	}
	return payload
}

func (a *agentAPIResponse) emit(event any) error {
	if !a.started {
		if id := a.headers.Get(agentRunHeader); id != "" {
			a.downstream.Header().Set(agentRunHeader, id)
		}
		writeStreamHeaders(a.downstream)
		a.started = true
	}
	data, _ := json.Marshal(event)
	if _, err := fmt.Fprintf(a.downstream, "data: %s\n\n", data); err != nil {
		return err
	}
	return http.NewResponseController(a.downstream).Flush()
}

func (a *agentAPIResponse) complete() {
	if a.stream {
		if a.emit(a.payload("chat.completion.chunk", map[string]any{
			"index": 0, "delta": map[string]any{}, "finish_reason": a.finishReason,
		})) == nil {
			_, _ = fmt.Fprint(a.downstream, "data: [DONE]\n\n")
		}
		return
	}
	proauth.WriteJSON(a.downstream, 200, a.payload("chat.completion", map[string]any{
		"index": 0, "message": map[string]string{"role": "assistant", "content": a.text.String()},
		"finish_reason": a.finishReason,
	}))
}

func (a *agentAPIResponse) forwardError() {
	a.downstream.Header().Set("Content-Type", "application/json")
	a.downstream.WriteHeader(a.status)
	_, _ = a.downstream.Write(a.pending)
}

func (a *agentAPIResponse) writeError(status int, message string) {
	a.status, a.errorMessage = status, message
	if !a.started {
		modelError(a.downstream, status, message)
		return
	}
	if a.emit(map[string]any{"error": map[string]any{"message": message, "status": status}}) == nil {
		_, _ = fmt.Fprint(a.downstream, "data: [DONE]\n\n")
	}
}
