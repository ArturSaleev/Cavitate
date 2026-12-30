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

func TestAgentMemoryCommandAndProposalReview(t *testing.T) {
	store, err := storage.NewStore(filepath.Join(t.TempDir(), "cavitate.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	project := models.Project{Name: "Memory fixture"}
	if err := store.CreateProject(t.Context(), &project); err != nil {
		t.Fatal(err)
	}
	state, err := readAgentState(models.InitialAgentWorkspace(project))
	if err != nil {
		t.Fatal(err)
	}
	state.Agents = append(state.Agents, models.ProjectAgent{ID: "child", ParentID: "main", Name: "Child"})
	encoded, _ := json.Marshal(state)
	if err := store.DB().Model(&models.AgentWorkspace{}).Where("project_id = ?", project.ID).
		Update("state", string(encoded)).Error; err != nil {
		t.Fatal(err)
	}
	service := modelConnections{db: store.DB()}
	input := modelChatInput{
		ProjectID: project.ID, AgentID: "main", ChatID: "main-chat", Model: "fixture",
		Messages: []modelChatMessage{{Role: "user", Content: "Запомни: Язык отчётов | Пиши на русском"}},
	}
	recorder := httptest.NewRecorder()
	service.runChat(recorder, httptest.NewRequest("POST", "/", nil), ModelConnection{}, input)
	if recorder.Code != 200 || !strings.Contains(recorder.Body.String(), "Сохранил в память") {
		t.Fatalf("unexpected command response: %d %s", recorder.Code, recorder.Body.String())
	}

	tool := service.memoryProposalTool(input)
	if _, err := tool.Call(t.Context(), json.RawMessage(`{"topic":"Язык отчётов","text":"Use English"}`)); err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest("GET", "/", nil)
	request.SetPathValue("projectID", fmt.Sprint(project.ID))
	request.SetPathValue("agentID", "main")
	checkContext := func(agentID, includes, excludes string) {
		t.Helper()
		next := modelChatInput{ProjectID: project.ID, AgentID: agentID, DirectAgent: true,
			Messages: []modelChatMessage{{Role: "user", Content: "Prepare report"}}}
		if err := service.prepareAgentContext(request, &next); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(next.SystemPrompt, includes) || strings.Contains(next.SystemPrompt, excludes) {
			t.Fatalf("unexpected agent context: %s", next.SystemPrompt)
		}
	}
	checkContext("main", "Пиши на русском", "Use English")
	checkContext("child", "", "Пиши на русском")
	list := httptest.NewRecorder()
	service.agentMemory(list, request)
	var rows []models.AgentMemory
	if err := json.Unmarshal(list.Body.Bytes(), &rows); err != nil || len(rows) != 2 {
		t.Fatalf("unexpected memory list: %d %s", list.Code, list.Body.String())
	}
	var pending models.AgentMemory
	for _, row := range rows {
		if row.Status == "pending" {
			pending = row
		}
	}
	if pending.ID == "" {
		t.Fatal("suggestion not found")
	}

	update := func(agent string) *httptest.ResponseRecorder {
		request := httptest.NewRequest("PUT", "/", strings.NewReader(`{"topic":"Язык отчётов","text":"Use simple English"}`))
		request.SetPathValue("projectID", fmt.Sprint(project.ID))
		request.SetPathValue("agentID", agent)
		request.SetPathValue("memoryID", pending.ID)
		response := httptest.NewRecorder()
		service.agentMemory(response, request)
		return response
	}
	if forbidden := update("child"); forbidden.Code != http.StatusNotFound {
		t.Fatalf("another agent approved the suggestion: %d %s", forbidden.Code, forbidden.Body.String())
	}
	if approved := update("main"); approved.Code != http.StatusOK {
		t.Fatalf("approval failed: %d %s", approved.Code, approved.Body.String())
	}
	checkContext("main", "Use simple English", "Пиши на русском")
	checkContext("child", "", "Use simple English")
	list = httptest.NewRecorder()
	service.agentMemory(list, request)
	if err := json.Unmarshal(list.Body.Bytes(), &rows); err != nil || len(rows) != 1 || rows[0].Status != "saved" {
		t.Fatalf("approval must replace the existing topic: %s", list.Body.String())
	}
}

func TestAgentMemoryAllSources(t *testing.T) {
	store, err := storage.NewStore(filepath.Join(t.TempDir(), "cavitate.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	project := models.Project{Name: "Channel memory"}
	if err := store.CreateProject(t.Context(), &project); err != nil {
		t.Fatal(err)
	}
	service := modelConnections{db: store.DB()}
	for _, source := range []string{"", "rest", "telegram", "schedule", "workflow", "delegation"} {
		t.Run(source, func(t *testing.T) {
			input := modelChatInput{ProjectID: project.ID, AgentID: "main", DirectAgent: true, RunSource: source,
				Messages: []modelChatMessage{{Role: "user", Content: "Запомни: Channel | " + source + " value"}}}
			response := httptest.NewRecorder()
			if !service.saveMemoryCommand(response, httptest.NewRequest("POST", "/", nil), input) || response.Code != 200 {
				t.Fatalf("command: %d %s", response.Code, response.Body.String())
			}
			tool := service.memoryTool(input)
			if tool.Name != "save_agent_memory" {
				t.Fatal(tool.Name)
			}
			for _, text := range []string{"first", "updated"} {
				args, _ := json.Marshal(memoryDraft{Topic: "Reports", Text: text})
				if _, err := tool.Call(t.Context(), args); err != nil {
					t.Fatal(err)
				}
			}
			next := input
			if err := service.prepareAgentContext(httptest.NewRequest("POST", "/", nil), &next); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(next.SystemPrompt, "updated") || strings.Contains(next.SystemPrompt, "first") {
				t.Fatal("saved facts missing or stale")
			}
		})
	}
	var rows []models.AgentMemory
	if err := store.DB().Where("project_id = ?", project.ID).Find(&rows).Error; err != nil || len(rows) != 2 {
		t.Fatalf("upsert failed: %v %+v", err, rows)
	}
	input := modelChatInput{ProjectID: project.ID, AgentID: "main", AgentSettings: models.AgentSettings{MemorySuggestions: true}}
	if tool := service.memoryTool(input); tool.Name != "propose_agent_memory" {
		t.Fatal("review mode lost")
	}
	if service.saveMemoryCommand(httptest.NewRecorder(), httptest.NewRequest("POST", "/", nil), modelChatInput{ProjectID: project.ID}) {
		t.Fatal("empty input handled as command")
	}
}

func TestAgentAutomaticMemoryModelRoundTrip(t *testing.T) {
	store, err := storage.NewStore(filepath.Join(t.TempDir(), "memory.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	project := models.Project{Name: "Memory tool round trip"}
	if err := store.CreateProject(t.Context(), &project); err != nil {
		t.Fatal(err)
	}
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload struct {
			Messages []struct {
				Role string `json:"role"`
			}
			Tools []struct {
				Function struct {
					Name string `json:"name"`
				} `json:"function"`
			}
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Error(err)
			w.WriteHeader(400)
			return
		}
		found := false
		for _, tool := range payload.Tools {
			found = found || tool.Function.Name == "save_agent_memory"
		}
		if !found {
			t.Error("automatic memory tool missing")
		}
		w.Header().Set("Content-Type", "text/event-stream")
		if payload.Messages[len(payload.Messages)-1].Role == "tool" {
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Saved facts\"},\"finish_reason\":\"stop\"}]}\n\n")
		} else {
			args, _ := json.Marshal(memoryDraft{Topic: "Reports", Text: "Verified report catalog"})
			event, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"delta": map[string]any{"tool_calls": []any{map[string]any{"index": 0, "id": "memory-call", "function": map[string]any{"name": "save_agent_memory", "arguments": string(args)}}}}, "finish_reason": "tool_calls"}}})
			fmt.Fprintf(w, "data: %s\n\n", event)
		}
	}))
	defer provider.Close()
	service := modelConnections{db: store.DB(), client: provider.Client()}
	for _, source := range []string{"", "rest", "telegram", "schedule", "workflow", "delegation"} {
		t.Run(source, func(t *testing.T) {
			if err := memoryScope(store.DB(), project.ID, "main").Where("1 = 1").Delete(&models.AgentMemory{}).Error; err != nil {
				t.Fatal(err)
			}
			input := modelChatInput{ProjectID: project.ID, AgentID: "main", DirectAgent: true, RunSource: source, Model: "fixture", Messages: []modelChatMessage{{Role: "user", Content: "List the reports"}}}
			response := httptest.NewRecorder()
			service.runChat(response, httptest.NewRequest("POST", "/", nil), ModelConnection{BaseURL: provider.URL}, input)
			if response.Code != 200 || !strings.Contains(response.Body.String(), "Saved facts") {
				t.Fatalf("%d %s", response.Code, response.Body.String())
			}
			var memory models.AgentMemory
			if err := memoryScope(store.DB(), project.ID, "main").Where("status = ?", "saved").Take(&memory).Error; err != nil || memory.Text != "Verified report catalog" {
				t.Fatalf("memory not persisted: %+v %v", memory, err)
			}
		})
	}
}
