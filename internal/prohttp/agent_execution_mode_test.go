package prohttp

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ArturSaleev/Cavitate/internal/models"
	"github.com/ArturSaleev/Cavitate/internal/storage"
	"github.com/ArturSaleev/Cavitate/internal/workflow"
)

func TestAgentWorkflowModeRoutesRequestsAndDoesNotRecurse(t *testing.T) {
	root := t.TempDir()
	store, err := storage.NewStore(filepath.Join(root, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	db := store.DB()
	if err := db.AutoMigrate(&ModelConnection{}); err != nil {
		t.Fatal(err)
	}
	calls := 0
	expectWorkflow := true
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		var request struct {
			Messages []modelChatMessage `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
		}
		data, _ := json.Marshal(request)
		if !strings.Contains(string(data), "Agent instructions") || !strings.Contains(string(data), "Agent personality") {
			t.Error("step lost agent context")
		}
		if expectWorkflow && !strings.Contains(string(data), "Step instructions") {
			t.Error("workflow was bypassed")
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"step result\"}}]}\n\ndata: [DONE]\n\n")
	}))
	defer provider.Close()
	connection := ModelConnection{Name: "Test", BaseURL: provider.URL}
	if err := db.Create(&connection).Error; err != nil {
		t.Fatal(err)
	}
	project := models.Project{Name: "Test"}
	if err := store.CreateProject(t.Context(), &project); err != nil {
		t.Fatal(err)
	}
	state, err := readAgentState(models.InitialAgentWorkspace(project))
	if err != nil {
		t.Fatal(err)
	}
	state.Agents[0].Settings = models.AgentSettings{ExecutionMode: "workflow", WorkflowID: "selected", APIConnection: fmt.Sprint(connection.ID), APIModel: "test", Prompt: "Agent instructions", Soul: "Agent personality"}
	save := func() {
		t.Helper()
		data, _ := json.Marshal(state)
		if err := db.Model(&models.AgentWorkspace{}).Where("project_id = ?", project.ID).Update("state", string(data)).Error; err != nil {
			t.Fatal(err)
		}
	}
	save()
	definition := workflow.Definition{Name: "Test", Nodes: []workflow.Node{{ID: "start", Kind: "start"}, {ID: "a", Kind: "agent", Prompt: "Step instructions one"}, {ID: "b", Kind: "agent", Prompt: "Step instructions two"}, {ID: "end", Kind: "result"}}, Edges: []workflow.Edge{{Source: "start", Target: "a"}, {Source: "a", Target: "b"}, {Source: "b", Target: "end"}}}
	encoded, _ := json.Marshal(definition)
	row := models.AgentWorkflow{ID: "selected", ProjectID: project.ID, AgentID: "main", Definition: string(encoded), Version: 1}
	if err := db.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	service := modelConnections{db: db, client: provider.Client(), dataRoot: root}
	for _, source := range []string{"chat", "rest", "schedule"} {
		t.Run(source, func(t *testing.T) {
			calls = 0
			req := httptest.NewRequest("POST", "/", strings.NewReader(`{"messages":[{"role":"user","content":"hello"}]}`))
			req.SetPathValue("projectID", fmt.Sprint(project.ID))
			req.SetPathValue("agentID", "main")
			req.SetPathValue("chatID", "main-chat")
			rec := httptest.NewRecorder()
			if source == "chat" {
				service.agentCompletion(rec, req)
			} else {
				service.runDirectAgentCompletion(rec, req, source)
			}
			if rec.Code != 200 || !strings.Contains(rec.Body.String(), "step result") || calls != 2 {
				t.Fatalf("status=%d calls=%d body=%s", rec.Code, calls, rec.Body)
			}
			var run models.AgentWorkflowRun
			if err := db.Where("workflow_id = ?", "selected").Order("created_at DESC").First(&run).Error; err != nil || run.Status != "completed" {
				t.Fatalf("workflow run not completed: %+v %v", run, err)
			}
		})
	}
	// Legacy and explicit normal mode ignore a saved workflow selection.
	for _, mode := range []string{"", "normal"} {
		expectWorkflow = false
		state.Agents[0].Settings.ExecutionMode = mode
		save()
		calls = 0
		req := httptest.NewRequest("POST", "/", strings.NewReader(`{"messages":[{"role":"user","content":"hello"}]}`))
		req.SetPathValue("projectID", fmt.Sprint(project.ID))
		req.SetPathValue("agentID", "main")
		rec := httptest.NewRecorder()
		service.directAgentCompletion(rec, req)
		if rec.Code != 200 || calls != 1 {
			t.Fatalf("normal mode: %d calls=%d %s", rec.Code, calls, rec.Body)
		}
	}
	expectWorkflow = true
	state.Agents[0].Settings.ExecutionMode = "workflow"
	// The owner needs no model when the graph contains no agent step.
	noModel := workflow.Definition{Name: "Passthrough", Nodes: []workflow.Node{{ID: "start", Kind: "start"}, {ID: "end", Kind: "result", Path: "message"}}, Edges: []workflow.Edge{{Source: "start", Target: "end"}}}
	data, _ := json.Marshal(noModel)
	if err := db.Model(&models.AgentWorkflow{}).Where("id = ?", row.ID).Update("definition", string(data)).Error; err != nil {
		t.Fatal(err)
	}
	state.Agents[0].Settings.APIConnection = ""
	state.Agents[0].Settings.APIModel = ""
	save()
	req := httptest.NewRequest("POST", "/", strings.NewReader(`{"messages":[{"role":"user","content":"passthrough"}]}`))
	req.SetPathValue("projectID", fmt.Sprint(project.ID))
	req.SetPathValue("agentID", "main")
	rec := httptest.NewRecorder()
	service.directAgentCompletion(rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "passthrough") {
		t.Fatalf("model-free workflow: %d %s", rec.Code, rec.Body)
	}
	// A failed agent step must be reported as failure, never as a completion.
	if err := db.Model(&models.AgentWorkflow{}).Where("id = ?", row.ID).Update("definition", string(encoded)).Error; err != nil {
		t.Fatal(err)
	}
	req = httptest.NewRequest("POST", "/", strings.NewReader(`{"messages":[{"role":"user","content":"hello"}]}`))
	req.SetPathValue("projectID", fmt.Sprint(project.ID))
	req.SetPathValue("agentID", "main")
	rec = httptest.NewRecorder()
	service.directAgentCompletion(rec, req)
	if rec.Code != 502 {
		t.Fatalf("failed workflow: %d %s", rec.Code, rec.Body)
	}
	// An unavailable selection must fail without calling a model as a fallback.
	for _, id := range []string{"missing", "foreign"} {
		if id == "foreign" {
			other := row
			other.ID = id
			other.AgentID = "other"
			if err := db.Create(&other).Error; err != nil {
				t.Fatal(err)
			}
		}
		state.Agents[0].Settings.WorkflowID = id
		save()
		calls = 0
		req := httptest.NewRequest("POST", "/", strings.NewReader(`{"messages":[{"role":"user","content":"hello"}]}`))
		req.SetPathValue("projectID", fmt.Sprint(project.ID))
		req.SetPathValue("agentID", "main")
		rec := httptest.NewRecorder()
		service.directAgentCompletion(rec, req)
		if rec.Code != 404 || calls != 0 {
			t.Fatalf("unavailable workflow fell back: %d calls=%d %s", rec.Code, calls, rec.Body)
		}
	}
}
