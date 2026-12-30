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

type telegramTestTransport func(*http.Request) (*http.Response, error)

func (f telegramTestTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestTelegramAutomaticWebhookSetup(t *testing.T) {
	t.Setenv("CAVITATE_PUBLIC_URL", "https://cavitate.example.invalid")
	root := t.TempDir()
	store, err := storage.NewStore(filepath.Join(root, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	project := models.Project{Name: "Synthetic"}
	if err = store.CreateProject(t.Context(), &project); err != nil {
		t.Fatal(err)
	}
	store.DB().Create(&models.WorkflowPluginInstallation{ID: "telegram"})
	calls := 0
	reject := false
	service := modelConnections{db: store.DB(), dataRoot: root, client: &http.Client{Transport: telegramTestTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.Host != "api.telegram.org" || r.URL.Path != "/bot123456:synthetic_test_token/setWebhook" || r.Method != "POST" {
			t.Error("incorrect Telegram API request")
		}
		var body struct {
			URL     string   `json:"url"`
			Secret  string   `json:"secret_token"`
			Updates []string `json:"allowed_updates"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if !pluginWebhookSecret.MatchString(body.Secret) || !strings.HasPrefix(body.URL, "https://cavitate.example.invalid/api/pro/ai/projects/") || !strings.HasSuffix(body.URL, "/telegram") || len(body.Updates) != 1 || body.Updates[0] != "message" {
			t.Error("invalid webhook payload")
		}
		text := `{"ok":true}`
		if reject {
			text = `{"ok":false,"description":"123456:synthetic_test_token"}`
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(text)), Header: http.Header{}}, nil
	})}}
	request := func(method, id, body string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, "http://localhost/plugins", strings.NewReader(body))
		r.SetPathValue("projectID", fmtUint(project.ID))
		r.SetPathValue("agentID", "main")
		r.SetPathValue("connectionID", id)
		w := httptest.NewRecorder()
		service.agentWorkflowPlugins(w, r)
		return w
	}
	created := request("POST", "", `{"plugin":"telegram","name":"Synthetic bot","token":"123456:synthetic_test_token"}`)
	if created.Code != 200 || strings.Contains(created.Body.String(), "synthetic_test_token") {
		t.Fatalf("creation response %d %s", created.Code, created.Body.String())
	}
	var view workflowPluginView
	if err = json.Unmarshal(created.Body.Bytes(), &view); err != nil {
		t.Fatal(err)
	}
	if calls != 1 || view.WebhookStatus != "registered" || view.WebhookURL == "" {
		t.Fatalf("webhook was not registered: %+v", view)
	}
	var row models.WorkflowPluginConnection
	store.DB().First(&row, "id = ?", view.ID)
	raw, err := service.decryptAPIKey(row.Credentials)
	if err != nil {
		t.Fatal(err)
	}
	var config workflowPluginCredentials
	json.Unmarshal([]byte(raw), &config)
	if !pluginWebhookSecret.MatchString(config.Secret) || config.Token != "123456:synthetic_test_token" || strings.Contains(row.Credentials, config.Token) {
		t.Fatal("credentials not generated and encrypted")
	}
	// Retrying keeps the secret; provider errors must not disclose the token.
	reject = true
	updated := request("PUT", row.ID, `{"name":"Renamed"}`)
	if updated.Code != 200 || strings.Contains(updated.Body.String(), config.Token) || !strings.Contains(updated.Body.String(), `"webhookStatus":"failed"`) {
		t.Fatalf("unsafe retry response %s", updated.Body.String())
	}
	store.DB().First(&row, "id = ?", view.ID)
	raw, _ = service.decryptAPIKey(row.Credentials)
	var after workflowPluginCredentials
	json.Unmarshal([]byte(raw), &after)
	if after.Secret != config.Secret {
		t.Fatal("retry changed webhook secret")
	}
	duplicate := request("POST", "", `{"plugin":"telegram","name":"Duplicate","token":"123456:synthetic_test_token"}`)
	if duplicate.Code != 409 || calls != 2 {
		t.Fatal("duplicate bot replaced its webhook")
	}
	// A localhost installation keeps the connection, and makes no outgoing call.
	t.Setenv("CAVITATE_PUBLIC_URL", "")
	local := request("PUT", row.ID, `{"name":"Local"}`)
	if local.Code != 200 || calls != 2 || !strings.Contains(local.Body.String(), `"webhookStatus":"requires_https"`) {
		t.Fatalf("localhost status %s", local.Body.String())
	}
	// The stable receiver verifies its secret before looking up workflows.
	callback := func(secret string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/", strings.NewReader(`{"update_id":7,"extra":"allowed","message":{"message_id":1,"date":123,"text":"","chat":{"id":42,"type":"private"},"from":{"id":42,"first_name":"Synthetic","is_bot":false}}}`))
		r.SetPathValue("projectID", fmtUint(project.ID))
		r.SetPathValue("agentID", "main")
		r.SetPathValue("connectionID", row.ID)
		r.Header.Set("X-Telegram-Bot-Api-Secret-Token", secret)
		w := httptest.NewRecorder()
		service.telegramConnectionWorkflow(w, r)
		return w
	}
	if w := callback("wrong"); w.Code != 401 {
		t.Fatal("unauthenticated Telegram update accepted")
	}
	if w := callback(config.Secret); w.Code != 204 {
		t.Fatal("empty update should not require a workflow")
	}
	definition := `{"telegram":"` + row.ID + `"}`
	store.DB().Create(&models.AgentWorkflow{ID: "synthetic-flow", ProjectID: project.ID, AgentID: "main", Definition: definition, Version: 1})
	if w := callback(config.Secret); w.Code != 204 {
		t.Fatalf("realistic Telegram fields rejected: %d %s", w.Code, w.Body.String())
	}
	store.DB().Create(&models.AgentWorkflow{ID: "duplicate-flow", ProjectID: project.ID, AgentID: "main", Definition: definition, Version: 1})
	if w := callback(config.Secret); w.Code != 204 {
		t.Fatal("empty update should be ignored")
	}
}

func TestTelegramPublicOriginValidation(t *testing.T) {
	for _, value := range []string{"http://example.invalid", "https://localhost", "https://127.0.0.1", "https://192.168.1.1", "https://example.invalid:39181", "https://user:secret@example.invalid", "https://example.invalid/?token=secret", "https://example.invalid/prefix"} {
		t.Setenv("CAVITATE_PUBLIC_URL", value)
		if telegramPublicOrigin(httptest.NewRequest("POST", "https://valid.example.invalid/", nil)) != "" {
			t.Errorf("accepted invalid public URL %q", value)
		}
	}
	t.Setenv("CAVITATE_PUBLIC_URL", "")
	r := httptest.NewRequest("POST", "http://localhost/", nil)
	r.RemoteAddr = "127.0.0.1:1234"
	r.Header.Set("X-Forwarded-Proto", "https")
	r.Header.Set("X-Forwarded-Host", "cavitate.example.invalid")
	if telegramPublicOrigin(r) != "https://cavitate.example.invalid" {
		t.Fatal("local reverse proxy URL not resolved")
	}
	r.RemoteAddr = "8.8.8.8:1234"
	if telegramPublicOrigin(r) != "" {
		t.Fatal("untrusted forwarded headers accepted")
	}
}
