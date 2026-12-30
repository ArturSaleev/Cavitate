package prohttp

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"

	"github.com/ArturSaleev/Cavitate/internal/models"
	"github.com/ArturSaleev/Cavitate/internal/proauth"
)

const telegramSendAction = "telegram.send"

var telegramConnectionName = regexp.MustCompile(`^[A-Z][A-Z0-9_]{0,63}$`)
var telegramBotToken = regexp.MustCompile(`^[0-9]+:[A-Za-z0-9_-]+$`)

type telegramEvent struct {
	ChatID int64  `json:"chat_id"`
	Text   string `json:"text"`
}

func (s modelConnections) telegramWorkflow(w http.ResponseWriter, r *http.Request) {
	connection := r.PathValue("connection")
	secret := os.Getenv("CAVITATE_TELEGRAM_" + connection + "_SECRET")
	if !telegramConnectionName.MatchString(connection) {
		projectID, _ := strconv.ParseUint(r.PathValue("projectID"), 10, 32)
		row, config, err := s.workflowPluginConnection(r, uint(projectID), r.PathValue("agentID"), connection)
		if err == nil && row.Plugin == "telegram" {
			var finish func()
			w, r, finish = s.beginTelegramDelivery(w, r, row)
			defer finish()
			secret = config.Secret
		} else {
			secret = ""
		}
	}
	if len(secret) < 32 ||
		subtle.ConstantTimeCompare([]byte(secret), []byte(r.Header.Get("X-Telegram-Bot-Api-Secret-Token"))) != 1 {
		s.markTelegramDelivery(r, "secret_rejected", 401, "", "")
		modelError(w, http.StatusUnauthorized, "invalid Telegram webhook credentials")
		return
	}
	project, owner, ok := s.requestedAgent(w, r)
	if !ok {
		return
	}
	var update struct {
		ID      *int64 `json:"update_id"`
		Message struct {
			Text string `json:"text"`
			Chat struct {
				ID int64 `json:"id"`
			} `json:"chat"`
			From struct {
				IsBot bool `json:"is_bot"`
			} `json:"from"`
		} `json:"message"`
	}
	// Telegram adds fields over time; decode only the fields used by the trigger.
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	if err := decoder.Decode(&update); err != nil {
		s.markTelegramDelivery(r, "invalid_update", 400, "", "")
		modelError(w, 400, "invalid Telegram update")
		return
	}
	if decoder.Decode(new(any)) != io.EOF {
		s.markTelegramDelivery(r, "invalid_update", 400, "", "")
		modelError(w, 400, "invalid Telegram update")
		return
	}
	if update.ID == nil {
		s.markTelegramDelivery(r, "invalid_update", 400, "", "")
		modelError(w, 400, "missing Telegram update ID")
		return
	}
	if update.Message.Text == "" || update.Message.Chat.ID == 0 || update.Message.From.IsBot {
		s.markTelegramDelivery(r, "ignored", 204, "", "")
		w.WriteHeader(http.StatusNoContent)
		return
	}
	event, _ := json.Marshal(telegramEvent{ChatID: update.Message.Chat.ID, Text: update.Message.Text})
	s.executeWorkflow(w, r, project, owner, connection, strconv.FormatInt(*update.ID, 10), event)
}

// The process operator registers action endpoints. Graphs only store action IDs.
func configuredWorkflowActions() map[string]string {
	var actions map[string]string
	if json.Unmarshal([]byte(os.Getenv("CAVITATE_WORKFLOW_ACTIONS")), &actions) != nil {
		return nil
	}
	return actions
}

func (s modelConnections) workflowActions(w http.ResponseWriter, r *http.Request) {
	project, agent, ok := s.requestedAgent(w, r)
	if !ok {
		return
	}
	var rows []models.WorkflowPluginConnection
	if err := s.db.WithContext(r.Context()).Where("project_id = ? AND agent_id = ?", project.ID, agent.ID).Find(&rows).Error; err != nil {
		workflowError(w, err)
		return
	}
	actions := map[string]string{}
	for _, row := range rows {
		if row.Plugin == "telegram" {
			actions["telegram.send:"+row.ID] = "Telegram · " + row.Name
		}
		if row.Plugin == "http" {
			actions["http:"+row.ID] = "HTTP · " + row.Name
		}
	}
	proauth.WriteJSON(w, 200, actions)
}

func (s modelConnections) runPluginAction(r *http.Request, projectID uint, agentID, id, trigger string, event, input, value json.RawMessage) (json.RawMessage, error) {
	kind, connection, bound := strings.Cut(id, ":")
	if !bound {
		return executeWorkflowAction(r.Context(), id, trigger, event, input, value)
	}
	row, config, err := s.workflowPluginConnection(r, projectID, agentID, connection)
	if err != nil {
		return nil, errors.New("plugin connection is unavailable for this agent")
	}
	switch {
	case kind == "telegram.send" && row.Plugin == "telegram" && connection == trigger:
		return sendWorkflowTelegram(r.Context(), config.Token, event, value)
	case kind == "http" && row.Plugin == "http":
		return callWorkflowHTTP(r.Context(), config.Endpoint, input, value)
	default:
		return nil, errors.New("plugin action does not match the connection or trigger")
	}
}

func executeWorkflowAction(ctx context.Context, id, connection string, event, input, value json.RawMessage) (json.RawMessage, error) {
	if id == telegramSendAction && telegramConnectionName.MatchString(connection) {
		return sendWorkflowTelegram(ctx, os.Getenv("CAVITATE_TELEGRAM_"+connection+"_TOKEN"), event, value)
	}
	return callWorkflowHTTP(ctx, configuredWorkflowActions()[id], input, value)
}

func sendWorkflowTelegram(ctx context.Context, token string, event, value json.RawMessage) (json.RawMessage, error) {
	var message telegramEvent
	if !telegramBotToken.MatchString(token) || json.Unmarshal(event, &message) != nil {
		return nil, errors.New("Telegram send requires a configured Telegram trigger")
	}
	if json.Unmarshal(value, &message.Text) != nil {
		message.Text = string(value)
	}
	payload, _ := json.Marshal(message)
	response, err := postWorkflowAction(ctx, "https://api.telegram.org/bot"+token+"/sendMessage", payload)
	if err != nil {
		return nil, err
	}
	var result struct {
		OK bool `json:"ok"`
	}
	if json.Unmarshal(response, &result) != nil || !result.OK {
		return nil, errors.New("Telegram rejected the message")
	}
	return value, nil
}

func callWorkflowHTTP(ctx context.Context, endpoint string, input, value json.RawMessage) (json.RawMessage, error) {
	if endpoint == "" {
		return nil, errors.New("workflow action is not installed")
	}
	payload, err := json.Marshal(struct {
		Input json.RawMessage `json:"input"`
		Value json.RawMessage `json:"value"`
	}{Input: input, Value: value})
	if err != nil {
		return nil, err
	}
	return postWorkflowAction(ctx, endpoint, payload)
}

func postWorkflowAction(ctx context.Context, endpoint string, payload []byte) (json.RawMessage, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, errors.New("invalid workflow action endpoint")
	}
	req.Header.Set("Content-Type", "application/json")
	client := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := client.Do(req)
	if err != nil {
		return nil, errors.New("workflow action request failed")
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, errors.New("workflow action returned HTTP " + strconv.Itoa(response.StatusCode))
	}
	const limit = 64 << 10
	body, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil || len(body) > limit || !json.Valid(body) {
		return nil, errors.New("workflow action must return JSON up to 64 KiB")
	}
	return body, nil
}
