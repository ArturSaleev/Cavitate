package prohttp

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ArturSaleev/Cavitate/internal/models"
	"github.com/ArturSaleev/Cavitate/internal/storage"
)

func TestTelegramDeliveryLogAndRemoteDiagnostics(t *testing.T) {
	root := t.TempDir()
	store, err := storage.NewStore(filepath.Join(root, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	project := models.Project{Name: "Synthetic"}
	store.CreateProject(t.Context(), &project)
	s := modelConnections{db: store.DB(), dataRoot: root}
	config := workflowPluginCredentials{Token: "123:synthetic_token", Secret: strings.Repeat("x", 32), WebhookURL: "https://example.invalid/expected"}
	raw, _ := json.Marshal(config)
	encrypted, _ := s.encryptAPIKey(string(raw))
	row := models.WorkflowPluginConnection{ID: "synthetic-connection", ProjectID: project.ID, AgentID: "main", Plugin: "telegram", Credentials: encrypted}
	store.DB().Create(&row)
	callback := func(secret string) {
		r := httptest.NewRequest("POST", "/", strings.NewReader(`{"message":"private-message-must-not-be-logged"}`))
		r.SetPathValue("projectID", fmtUint(project.ID))
		r.SetPathValue("agentID", "main")
		r.SetPathValue("connectionID", row.ID)
		r.Header.Set("X-Telegram-Bot-Api-Secret-Token", secret)
		s.telegramConnectionWorkflow(httptest.NewRecorder(), r)
	}
	callback("wrong-secret")
	callback(config.Secret)
	var events []models.TelegramDelivery
	store.DB().Order("id").Find(&events)
	if len(events) != 2 || events[0].Stage != "secret_rejected" || events[0].HTTPStatus != 401 || events[1].Stage != "invalid_update" || events[1].HTTPStatus != 400 {
		t.Fatalf("missing delivery stages: %+v", events)
	}
	calls := 0
	s.client = &http.Client{Transport: telegramTestTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		body := ""
		switch {
		case strings.HasSuffix(r.URL.Path, "/getMe"):
			body = `{"ok":true,"result":{"username":"synthetic_bot"}}`
		case strings.HasSuffix(r.URL.Path, "/getWebhookInfo"):
			body = `{"ok":true,"result":{"url":"https://other.invalid/secret-remote-url","pending_update_count":2,"last_error_date":123,"last_error_message":"Wrong response: 404 synthetic_token private-message-must-not-be-logged"}}`
		default:
			t.Fatal("unexpected remote operation")
		}
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	check := func(remote bool) *httptest.ResponseRecorder {
		target := "/"
		if remote {
			target += "?check=1"
		}
		r := httptest.NewRequest("GET", target, nil)
		r.SetPathValue("projectID", fmtUint(project.ID))
		r.SetPathValue("agentID", "main")
		r.SetPathValue("connectionID", row.ID)
		w := httptest.NewRecorder()
		s.telegramDiagnostics(w, r)
		if w.Code != 200 {
			t.Fatalf("diagnostics %d %s", w.Code, w.Body.String())
		}
		return w
	}
	check(false)
	if calls != 0 {
		t.Fatal("local log view contacted Telegram")
	}
	w := check(true)
	body := w.Body.String()
	for _, secret := range []string{config.Token, config.Secret, "private-message-must-not-be-logged", "secret-remote-url"} {
		if strings.Contains(body, secret) {
			t.Fatal("diagnostic response leaked private data")
		}
	}
	var result struct {
		Remote    telegramRemoteDiagnostic `json:"remote"`
		Workflows []string                 `json:"workflows"`
	}
	json.Unmarshal(w.Body.Bytes(), &result)
	if calls != 2 || result.Remote.Username != "synthetic_bot" || result.Remote.WebhookMatches || !result.Remote.HasWebhook || result.Remote.Pending != 2 || result.Remote.LastError != "http_404" || len(result.Workflows) != 0 {
		t.Fatalf("incorrect diagnostic result: %+v", result)
	}
	// A connected workflow without a send step must be distinguished from a reply.
	flow := models.AgentWorkflow{ID: "synthetic-flow", ProjectID: project.ID, AgentID: "main", Version: 1, Definition: `{"telegram":"synthetic-connection","nodes":[]}`}
	store.DB().Create(&flow)
	local := check(false)
	if !strings.Contains(local.Body.String(), `"hasReplyStep":false`) || !strings.Contains(local.Body.String(), `"automaticReply":true`) {
		t.Fatal("missing workflow/reply-step diagnosis")
	}
}

func TestTelegramDeliveryRetention(t *testing.T) {
	root := t.TempDir()
	store, err := storage.NewStore(filepath.Join(root, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	s := modelConnections{db: store.DB(), dataRoot: root}
	row := models.WorkflowPluginConnection{ID: "synthetic-retention", ProjectID: 1, AgentID: "main"}
	for i := 0; i < 105; i++ {
		_, r, finish := s.beginTelegramDelivery(httptest.NewRecorder(), httptest.NewRequest("POST", "/", nil), row)
		s.markTelegramDelivery(r, "no_workflow", 409, "", "")
		finish()
	}
	var count int64
	store.DB().Model(&models.TelegramDelivery{}).Where("connection_id = ?", row.ID).Count(&count)
	if count != 100 {
		t.Fatalf("unbounded delivery log: %d", count)
	}
}
