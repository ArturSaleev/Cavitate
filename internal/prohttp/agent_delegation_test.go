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
)

func TestAgentDelegationUsesDirectChildSettings(t *testing.T) {
	root := t.TempDir()
	store, err := storage.NewStore(filepath.Join(root, "cavitate.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	db := store.DB()
	if err := db.AutoMigrate(&ModelConnection{}); err != nil {
		t.Fatal(err)
	}

	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			Model    string             `json:"model"`
			Messages []modelChatMessage `json:"messages"`
			Tools    json.RawMessage    `json:"tools"`
		}
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			t.Error(err)
			w.WriteHeader(400)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		var delta string
		finish := "stop"
		switch input.Model {
		case "parent-model":
			last := input.Messages[len(input.Messages)-1]
			if last.Role == "user" {
				if !strings.Contains(string(input.Tools), "Researcher") || strings.Contains(string(input.Tools), "grandchild") {
					t.Errorf("unexpected parent tools: %s", input.Tools)
				}
				delta = `{"tool_calls":[{"index":0,"id":"task-1","type":"function","function":{"name":"delegate_to_subagent","arguments":"{\"agent_id\":\"child\",\"task\":\"Find evidence\"}"}}]}`
				finish = "tool_calls"
			} else {
				if last.Role != "tool" || !strings.Contains(last.Content, "child result") {
					t.Errorf("parent did not receive the result: %+v", last)
				}
				delta = `{"content":"parent reply"}`
			}
		case "child-model":
			if len(input.Messages) != 2 || input.Messages[0].Content != "Research prompt" ||
				input.Messages[1].Content != "Find evidence" || strings.Contains(string(input.Tools), "delegate_to_subagent") {
				t.Errorf("unexpected child context: %+v", input)
			}
			delta = `{"content":"child result"}`
		default:
			t.Errorf("unexpected model: %s", input.Model)
			w.WriteHeader(400)
			return
		}
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":%s,\"finish_reason\":%q}]}\n\ndata: [DONE]\n\n", delta, finish)
	}))
	defer provider.Close()

	connection := ModelConnection{Name: "Fixture", BaseURL: provider.URL}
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
	settings := state.Agents[0].Settings
	settings.APIConnection = fmt.Sprint(connection.ID)
	settings.APIModel = "parent-model"
	state.Agents[0].Settings = settings
	settings.APIModel = "child-model"
	settings.Prompt = "Research prompt"
	state.Agents = append(state.Agents,
		models.ProjectAgent{ID: "child", ParentID: "main", Name: "Researcher", Settings: settings},
		models.ProjectAgent{ID: "grandchild", ParentID: "child", Name: "Grandchild", Settings: settings},
	)
	// Keep the caller chat tree unchanged while testing delegation bookkeeping.
	recordRESTChats := false
	state.Agents[0].Settings.RecordRESTChats = &recordRESTChats
	encoded, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&models.AgentWorkspace{}).Where("project_id = ?", project.ID).Update("state", string(encoded)).Error; err != nil {
		t.Fatal(err)
	}

	service := modelConnections{db: db, client: provider.Client(), dataRoot: root}
	request := httptest.NewRequest("POST", "/", strings.NewReader(`{"messages":[{"role":"user","content":"Research this"}]}`))
	request.SetPathValue("projectID", fmt.Sprint(project.ID))
	request.SetPathValue("agentID", "main")
	tool, err := service.delegationTool(request, modelChatInput{ProjectID: project.ID, AgentID: "main"})
	if err != nil || tool == nil {
		t.Fatalf("delegation unavailable: %v", err)
	}
	if _, err := tool.Call(t.Context(), json.RawMessage(`{"agent_id":"grandchild","task":"Find evidence"}`)); err == nil {
		t.Fatal("parent could delegate to a grandchild")
	}
	response := httptest.NewRecorder()
	service.directAgentCompletion(response, request)
	if response.Code != 200 || !strings.Contains(response.Body.String(), "parent reply") {
		t.Fatalf("completion failed: %d %s", response.Code, response.Body.String())
	}
	runID := response.Header().Get(agentRunHeader)
	if runID == "" || !strings.Contains(response.Body.String(), runID) {
		t.Fatal("completion did not expose the run ID")
	}
	request.SetPathValue("runID", runID)
	runResponse := httptest.NewRecorder()
	service.agentRun(runResponse, request)
	var run models.AgentRun
	if err := json.Unmarshal(runResponse.Body.Bytes(), &run); err != nil || run.Status != "completed" ||
		run.Source != "rest" || len(run.Steps) != 1 || run.Steps[0].Name != "Researcher" ||
		run.Steps[0].Status != "completed" || run.Steps[0].RunID == "" {
		t.Fatalf("unexpected run: %d %s", runResponse.Code, runResponse.Body.String())
	}
	var childRun models.AgentRun
	if err := db.Take(&childRun, "id = ?", run.Steps[0].RunID).Error; err != nil ||
		childRun.Source != "delegation" || childRun.AgentID != "child" || childRun.Status != "completed" {
		t.Fatalf("unexpected child run: %+v (%v)", childRun, err)
	}
	otherProject := models.Project{Name: "Other project"}
	if err := store.CreateProject(t.Context(), &otherProject); err != nil {
		t.Fatal(err)
	}
	foreign := request.Clone(request.Context())
	foreign.SetPathValue("projectID", fmt.Sprint(otherProject.ID))
	foreignResponse := httptest.NewRecorder()
	service.agentRun(foreignResponse, foreign)
	if foreignResponse.Code != http.StatusNotFound {
		t.Fatalf("foreign project read run: %d", foreignResponse.Code)
	}
	journal := httptest.NewRecorder()
	service.agentDelegations(journal, request)
	var entries []models.AgentDelegation
	if err := json.Unmarshal(journal.Body.Bytes(), &entries); err != nil || len(entries) != 1 ||
		entries[0].TargetID != "child" || entries[0].Status != "completed" ||
		entries[0].Task != "Find evidence" || entries[0].Result != "child result" {
		t.Fatalf("unexpected journal: %d %s", journal.Code, journal.Body.String())
	}
	incoming := httptest.NewRequest("GET", "/?chatID=child-chat", nil)
	incoming.SetPathValue("projectID", fmt.Sprint(project.ID))
	incoming.SetPathValue("agentID", "child")
	incomingResponse := httptest.NewRecorder()
	service.agentDelegations(incomingResponse, incoming)
	var incomingEntries []models.AgentDelegation
	if err := json.Unmarshal(incomingResponse.Body.Bytes(), &incomingEntries); err != nil || len(incomingEntries) != 1 || incomingEntries[0].RunID != childRun.ID {
		t.Fatalf("executor cannot see incoming result: %d %s", incomingResponse.Code, incomingResponse.Body.String())
	}
	historyRequest := httptest.NewRequest("GET", "/?includeChat=1&withTotal=1", nil)
	historyRequest.SetPathValue("projectID", fmt.Sprint(project.ID))
	historyRequest.SetPathValue("agentID", "child")
	historyResponse := httptest.NewRecorder()
	service.agentRESTRuns(historyResponse, historyRequest)
	var history struct {
		Runs  []models.AgentRun
		Total int
	}
	if err := json.Unmarshal(historyResponse.Body.Bytes(), &history); err != nil || history.Total != 1 || len(history.Runs) != 1 || history.Runs[0].ID != childRun.ID {
		t.Fatalf("executor history omitted delegation: %d %s", historyResponse.Code, historyResponse.Body.String())
	}
	foreignJournal := httptest.NewRecorder()
	service.agentDelegations(foreignJournal, foreign)
	var foreignEntries []models.AgentDelegation
	if err := json.Unmarshal(foreignJournal.Body.Bytes(), &foreignEntries); err != nil || len(foreignEntries) != 0 {
		t.Fatal("foreign project saw task results")
	}
	var workspace models.AgentWorkspace
	if err := db.Take(&workspace, "project_id = ?", project.ID).Error; err != nil {
		t.Fatal(err)
	}
	var savedState models.AgentWorkspaceState
	if err := json.Unmarshal([]byte(workspace.State), &savedState); err != nil {
		t.Fatal(err)
	}
	normalized, _ := json.Marshal(savedState)
	if string(normalized) != string(encoded) {
		t.Fatal("delegation changed the UI workspace")
	}
}
