package prohttp

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/ArturSaleev/Cavitate/internal/models"
	"github.com/ArturSaleev/Cavitate/internal/proauth"
)

type telegramTraceKey struct{}
type telegramTrace struct {
	row    models.TelegramDelivery
	status int
}
type telegramResponse struct {
	http.ResponseWriter
	trace *telegramTrace
}

func (w *telegramResponse) WriteHeader(status int) {
	if w.trace.status == 0 {
		w.trace.status = status
	}
	w.ResponseWriter.WriteHeader(status)
}
func (w *telegramResponse) Write(b []byte) (int, error) {
	if w.trace.status == 0 {
		w.WriteHeader(200)
	}
	return w.ResponseWriter.Write(b)
}
func (w *telegramResponse) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (s modelConnections) beginTelegramDelivery(w http.ResponseWriter, r *http.Request, row models.WorkflowPluginConnection) (http.ResponseWriter, *http.Request, func()) {
	if s.db == nil || r.Context().Value(telegramTraceKey{}) != nil {
		return w, r, func() {}
	}
	trace := &telegramTrace{row: models.TelegramDelivery{ProjectID: row.ProjectID, AgentID: row.AgentID, ConnectionID: row.ID, Stage: "received"}}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 2*time.Second)
	defer cancel()
	if s.db.WithContext(ctx).Create(&trace.row).Error != nil {
		return w, r, func() {}
	}
	// Bound storage even for repeated failed authentication attempts.
	keep := s.db.Model(&models.TelegramDelivery{}).Select("id").Where("connection_id = ?", row.ID).Order("id DESC").Limit(100)
	_ = s.db.WithContext(ctx).Where("connection_id = ? AND id NOT IN (?)", row.ID, keep).Delete(&models.TelegramDelivery{}).Error
	r = r.WithContext(context.WithValue(r.Context(), telegramTraceKey{}, trace))
	finish := func() {
		stage := trace.row.Stage
		if stage == "received" || stage == "workflow_selected" || stage == "workflow_started" {
			if trace.status >= 400 {
				stage = "request_rejected"
			} else if stage != "workflow_started" {
				stage = "ignored"
			}
		}
		status := trace.status
		if status == 0 {
			status = 200
		}
		s.markTelegramDelivery(r, stage, status, "", "")
	}
	return &telegramResponse{w, trace}, r, finish
}
func (s modelConnections) markTelegramDelivery(r *http.Request, stage string, status int, workflowID, runID string) {
	trace, _ := r.Context().Value(telegramTraceKey{}).(*telegramTrace)
	if trace == nil || s.db == nil {
		return
	}
	trace.row.Stage = stage
	if status != 0 {
		trace.row.HTTPStatus = status
	}
	if workflowID != "" {
		trace.row.WorkflowID = workflowID
	}
	if runID != "" {
		trace.row.RunID = runID
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 2*time.Second)
	defer cancel()
	_ = s.db.WithContext(ctx).Model(&models.TelegramDelivery{}).Where("id = ?", trace.row.ID).Updates(map[string]any{"stage": trace.row.Stage, "http_status": trace.row.HTTPStatus, "workflow_id": trace.row.WorkflowID, "run_id": trace.row.RunID}).Error
}

type telegramRemoteDiagnostic struct {
	Status         string `json:"status"`
	Username       string `json:"username,omitempty"`
	WebhookMatches bool   `json:"webhookMatches"`
	HasWebhook     bool   `json:"hasWebhook"`
	Pending        int    `json:"pending"`
	LastErrorAt    int64  `json:"lastErrorAt,omitempty"`
	LastError      string `json:"lastError,omitempty"`
}

func (s modelConnections) telegramAPIRead(ctx context.Context, token, method string, out any) bool {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.telegram.org/bot"+token+"/"+method, nil)
	if err != nil {
		return false
	}
	client := &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	if s.client != nil {
		client.Transport = s.client.Transport
	}
	response, err := client.Do(req)
	if err != nil {
		return false
	}
	defer response.Body.Close()
	var envelope struct {
		OK     bool            `json:"ok"`
		Result json.RawMessage `json:"result"`
	}
	return response.StatusCode == 200 && json.NewDecoder(io.LimitReader(response.Body, 64<<10)).Decode(&envelope) == nil && envelope.OK && json.Unmarshal(envelope.Result, out) == nil
}
func telegramRemoteError(text string) string {
	text = strings.ToLower(text)
	for _, rule := range []struct {
		code    string
		needles []string
	}{{"http_401", []string{"401"}}, {"http_404", []string{"404"}}, {"http_409", []string{"409"}}, {"http_502", []string{"502"}}, {"http_503", []string{"503"}}, {"http_500", []string{"500"}}, {"tls", []string{"ssl", "certificate", "tls"}}, {"timeout", []string{"timeout", "timed out"}}, {"connection", []string{"connection", "resolve", "host"}}} {
		for _, needle := range rule.needles {
			if strings.Contains(text, needle) {
				return rule.code
			}
		}
	}
	if text != "" {
		return "other"
	}
	return ""
}
func (s modelConnections) telegramDiagnostics(w http.ResponseWriter, r *http.Request) {
	project, agent, ok := s.requestedAgent(w, r)
	if !ok {
		return
	}
	row, config, err := s.workflowPluginConnection(r, project.ID, agent.ID, r.PathValue("connectionID"))
	if err != nil || row.Plugin != "telegram" {
		modelError(w, 404, "Telegram connection not found")
		return
	}
	var events []models.TelegramDelivery
	if err = s.db.WithContext(r.Context()).Where("project_id = ? AND agent_id = ? AND connection_id = ?", project.ID, agent.ID, row.ID).Order("id DESC").Limit(30).Find(&events).Error; err != nil {
		workflowError(w, err)
		return
	}
	if events == nil {
		events = []models.TelegramDelivery{}
	}
	var workflows []models.AgentWorkflow
	if err = s.db.WithContext(r.Context()).Where("project_id = ? AND agent_id = ?", project.ID, agent.ID).Find(&workflows).Error; err != nil {
		workflowError(w, err)
		return
	}
	bindings := []string{}
	hasReply := false
	for _, flow := range workflows {
		var def struct {
			Telegram string `json:"telegram"`
			Nodes    []struct {
				Kind   string `json:"kind"`
				Plugin string `json:"plugin"`
			} `json:"nodes"`
		}
		if json.Unmarshal([]byte(flow.Definition), &def) == nil && agent.Settings.ExecutionMode == "workflow" && flow.ID == agent.Settings.WorkflowID {
			bindings = append(bindings, flow.ID)
			for _, node := range def.Nodes {
				if node.Kind == "plugin" && node.Plugin == "telegram.send:"+row.ID {
					hasReply = true
				}
			}
		}
	}
	remote := telegramRemoteDiagnostic{Status: "not_checked"}
	if r.URL.Query().Get("check") == "1" {
		remote.Status = "requires_token"
		if telegramBotToken.MatchString(config.Token) {
			var me struct {
				Username string `json:"username"`
			}
			var info struct {
				URL         string `json:"url"`
				Pending     int    `json:"pending_update_count"`
				LastErrorAt int64  `json:"last_error_date"`
				LastError   string `json:"last_error_message"`
			}
			remote.Status = "unavailable"
			if s.telegramAPIRead(r.Context(), config.Token, "getMe", &me) {
				remote.Username = me.Username
				if s.telegramAPIRead(r.Context(), config.Token, "getWebhookInfo", &info) {
					remote.Status = "checked"
					remote.HasWebhook = info.URL != ""
					remote.WebhookMatches = info.URL != "" && info.URL == config.WebhookURL
					remote.Pending = info.Pending
					remote.LastErrorAt = info.LastErrorAt
					remote.LastError = telegramRemoteError(info.LastError)
				}
			}
		}
	}
	proauth.WriteJSON(w, 200, map[string]any{"deliveries": events, "workflows": bindings, "hasReplyStep": hasReply, "remote": remote, "executionMode": agent.Settings.ExecutionMode, "modelReady": agent.Settings.APIConnection != "" && agent.Settings.APIModel != "", "automaticReply": true})
}
