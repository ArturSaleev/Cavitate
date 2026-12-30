package prohttp

import (
	"context"
	"encoding/json"
	"github.com/ArturSaleev/Cavitate/internal/models"
	"github.com/ArturSaleev/Cavitate/internal/storage"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestWorkflowHTTPActionReceivesOriginalInputAndPreviousOutput(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct{ Input, Value json.RawMessage }
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if r.Method != http.MethodPost || string(request.Input) != `{"text":"hello"}` || string(request.Value) != `"reply"` {
			t.Errorf("unexpected action request: %s %s %s", r.Method, request.Input, request.Value)
		}
		_, _ = w.Write([]byte(`{"draft_id":12}`))
	}))
	defer server.Close()
	actions, err := json.Marshal(map[string]string{"crm.draft": server.URL})
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("CAVITATE_WORKFLOW_ACTIONS", string(actions))
	value, err := executeWorkflowAction(context.Background(), "crm.draft", "", nil, json.RawMessage(`{"text":"hello"}`), json.RawMessage(`"reply"`))
	if err != nil || string(value) != `{"draft_id":12}` {
		t.Fatalf("unexpected result %s: %v", value, err)
	}
}

func TestTelegramWorkflowRejectsUnauthenticatedRequests(t *testing.T) {
	t.Setenv("CAVITATE_TELEGRAM_SUPPORT_SECRET", "synthetic-test-secret-0123456789") //gitleaks:allow
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	req.SetPathValue("connection", "SUPPORT")
	response := httptest.NewRecorder()
	(modelConnections{}).telegramWorkflow(response, req)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("expected unauthorized, got %d", response.Code)
	}
}

func TestWorkflowPluginPresetCreatesIndependentAgentConnection(t *testing.T) {
	root := t.TempDir()
	store, err := storage.NewStore(filepath.Join(root, "plugins.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	service := modelConnections{db: store.DB(), dataRoot: root}
	var first, second models.Project
	first.Name, second.Name = "First", "Second"
	for _, project := range []*models.Project{&first, &second} {
		if err := store.CreateProject(t.Context(), project); err != nil {
			t.Fatal(err)
		}
	}
	request := func(method string, project models.Project, id, body string, handler http.HandlerFunc) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, "/", strings.NewReader(body))
		r.SetPathValue("projectID", fmtUint(project.ID))
		r.SetPathValue("agentID", "main")
		r.SetPathValue("pluginID", "http")
		r.SetPathValue("connectionID", id)
		w := httptest.NewRecorder()
		handler(w, r)
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", method, w.Code, w.Body.String())
		}
		return w
	}
	request("POST", first, "", "", service.workflowPluginMarket)
	decode := func(w *httptest.ResponseRecorder) models.WorkflowPluginConnection {
		t.Helper()
		var row models.WorkflowPluginConnection
		if err := json.Unmarshal(w.Body.Bytes(), &row); err != nil || row.ID == "" {
			t.Fatalf("invalid connection response: %s (%v)", w.Body, err)
		}
		if strings.Contains(w.Body.String(), "example.test") {
			t.Fatal("response disclosed plugin settings")
		}
		return row
	}
	original := decode(request("POST", first, "", `{"plugin":"http","name":"CRM","endpoint":"https://example.test/first"}`, service.agentWorkflowPlugins))
	preset := decode(request("POST", first, "", `{"name":"Shared","saveFrom":"`+original.ID+`"}`, service.agentWorkflowPlugins))
	copy := decode(request("POST", second, "", `{"name":"Copy","presetId":"`+preset.ID+`","endpoint":"https://example.test/second"}`, service.agentWorkflowPlugins))
	if original.ID == copy.ID {
		t.Fatal("preset reused the original ID")
	}
	r := httptest.NewRequest("GET", "/", nil)
	_, config, err := service.workflowPluginConnection(r, first.ID, "main", original.ID)
	if err != nil || config.Endpoint != "https://example.test/first" {
		t.Fatalf("original settings changed: %v", err)
	}
	if _, _, err := service.workflowPluginConnection(r, second.ID, "main", original.ID); err == nil {
		t.Fatal("other agent could access the original connection")
	}
	_, config, err = service.workflowPluginConnection(r, second.ID, "main", copy.ID)
	if err != nil || config.Endpoint != "https://example.test/second" {
		t.Fatalf("copy did not preserve override: %v", err)
	}
}
