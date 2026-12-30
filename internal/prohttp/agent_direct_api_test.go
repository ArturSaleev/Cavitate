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

func TestDirectAgentCompletionFormatsAndSessionHistory(t *testing.T) {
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
		var request modelChatInput
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
			w.WriteHeader(400)
			return
		}
		if request.Model != "fixture-model" || request.Messages[0].Content != "Agent prompt" {
			t.Error("agent model or prompt missing")
		}
		messages := request.Messages[1:]
		last := messages[len(messages)-1].Content
		switch last {
		case "continue":
			if len(messages) != 3 || messages[0].Content != "first" || messages[1].Content != "reply to first" {
				t.Errorf("session history missing: %+v", messages)
			}
		case "standalone", "first", "interrupted":
			if len(messages) != 1 {
				t.Error("history leaked into a separate request")
			}
		}
		w.Header().Set("Content-Type", "text/event-stream")
		chunk, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{
			"delta": map[string]string{"content": "reply to " + last},
		}}})
		fmt.Fprintf(w, "data: %s\r\n\r\n", chunk)
		if last != "interrupted" {
			fmt.Fprint(w, "data: [DONE]\n\n")
		}
	}))
	defer provider.Close()
	connection := ModelConnection{Name: "Fixture", BaseURL: provider.URL}
	if err := db.Create(&connection).Error; err != nil {
		t.Fatal(err)
	}
	project := models.Project{Name: "Test", Prompt: "Agent prompt"}
	if err := store.CreateProject(t.Context(), &project); err != nil {
		t.Fatal(err)
	}
	state, err := readAgentState(models.InitialAgentWorkspace(project))
	if err != nil {
		t.Fatal(err)
	}
	state.Agents[0].Settings.APIConnection = fmt.Sprint(connection.ID)
	state.Agents[0].Settings.APIModel = "fixture-model"
	recordRESTChats := false
	state.Agents[0].Settings.RecordRESTChats = &recordRESTChats
	encoded, _ := json.Marshal(state)
	if err := db.Model(&models.AgentWorkspace{}).Where("project_id = ?", project.ID).Update("state", string(encoded)).Error; err != nil {
		t.Fatal(err)
	}
	service := modelConnections{db: db, client: provider.Client(), dataRoot: root}
	invoke := func(payload string, alias bool) *httptest.ResponseRecorder {
		t.Helper()
		request := httptest.NewRequest("POST", "/", strings.NewReader(payload))
		if !alias {
			request.SetPathValue("projectID", fmt.Sprint(project.ID))
			request.SetPathValue("agentID", "main")
		}
		response := httptest.NewRecorder()
		service.directAgentCompletion(response, request)
		return response
	}

	first := invoke(`{"session_id":"dialog","messages":[{"role":"user","content":"first"}]}`, false)
	if first.Header().Get("X-Cavitate-Model") != "fixture-model" {
		t.Fatal("configured model missing from accounting header")
	}
	if first.Code != 200 || !strings.Contains(first.Body.String(), `"content":"reply to first"`) {
		t.Fatalf("JSON completion failed: %d %s", first.Code, first.Body.String())
	}
	stream := invoke(fmt.Sprintf(`{"model":"cavitate/%d/main","stream":true,"session_id":"dialog","messages":[{"role":"user","content":"continue"}]}`, project.ID), true)
	if stream.Code != 200 || stream.Header().Get("Content-Type") != "text/event-stream" ||
		stream.Header().Get(agentRunHeader) == "" ||
		!strings.Contains(stream.Body.String(), stream.Header().Get(agentRunHeader)) ||
		!strings.Contains(stream.Body.String(), "reply to continue") || !strings.HasSuffix(stream.Body.String(), "data: [DONE]\n\n") {
		t.Fatalf("SSE completion failed: %d %s", stream.Code, stream.Body.String())
	}
	standalone := invoke(`{"messages":[{"role":"user","content":"standalone"}]}`, false)
	if standalone.Code != 200 {
		t.Fatalf("standalone completion failed: %s", standalone.Body.String())
	}
	failed := invoke(`{"session_id":"failed","messages":[{"role":"user","content":"interrupted"}]}`, false)
	if failed.Code != 502 {
		t.Fatalf("incomplete stream should fail: %d %s", failed.Code, failed.Body.String())
	}
	var failedRun models.AgentRun
	if err := db.Take(&failedRun, "id = ?", failed.Header().Get(agentRunHeader)).Error; err != nil ||
		failedRun.Status != "failed" || failedRun.Summary != "incomplete" {
		t.Fatalf("interrupted stream must be recorded as failed: %+v (%v)", failedRun, err)
	}
	var sessions []models.AgentAPISession
	if err := db.Find(&sessions).Error; err != nil {
		t.Fatal(err)
	}
	if len(sessions) != 1 || sessions[0].SessionID != "dialog" || sessions[0].Version != 2 {
		t.Fatalf("expected only the reused session, got %+v", sessions)
	}
	if err := service.saveAPISession(httptest.NewRequest("POST", "/", nil),
		models.AgentAPISession{ProjectID: project.ID, AgentID: "main", SessionID: "dialog", Version: 1}, "[]"); err != errAgentConflict {
		t.Fatalf("stale session write must fail: %v", err)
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
		t.Fatal("API requests changed the UI chats")
	}
	state.Agents[0].Settings.RecordRESTChats = nil
	configured, _ := json.Marshal(state)
	if err := db.Model(&workspace).Update("state", string(configured)).Error; err != nil {
		t.Fatal(err)
	}
	input := `{"messages":[{"role":"user","content":"{\"book\":6}"}]}`
	recorded := invoke(input, false)
	recordedError := invoke(`{"messages":[{"role":"user","content":"interrupted"}]}`, false)
	if recorded.Code != 200 || recordedError.Code != 502 {
		t.Fatalf("recording changed REST behavior: %d %d", recorded.Code, recordedError.Code)
	}
	if err := db.Take(&workspace, "project_id = ?", project.ID).Error; err != nil {
		t.Fatal(err)
	}
	saved, err := readAgentState(workspace)
	if err != nil || len(saved.Agents[0].Chats) != len(state.Agents[0].Chats)+2 {
		t.Fatalf("expected two new REST chats: %v", err)
	}
	for i, expected := range []struct{ input, reply, errorPrefix, runID string }{
		{"interrupted", "reply to interrupted", "HTTP 502", recordedError.Header().Get(agentRunHeader)},
		{`{"book":6}`, `reply to {"book":6}`, "", recorded.Header().Get(agentRunHeader)},
	} {
		var conversation models.AgentConversation
		if err := db.Take(&conversation, "project_id = ? AND chat_id = ?", project.ID, saved.Agents[0].Chats[i].ID).Error; err != nil {
			t.Fatal(err)
		}
		request := httptest.NewRequest("GET", "/", nil)
		request.SetPathValue("projectID", fmt.Sprint(project.ID))
		request.SetPathValue("agentID", "main")
		request.SetPathValue("runID", expected.runID)
		transcript := httptest.NewRecorder()
		service.agentRESTTranscript(transcript, request)
		if transcript.Code != http.StatusOK || strings.TrimSpace(transcript.Body.String()) != conversation.History {
			t.Fatalf("REST transcript did not return the saved history: HTTP %d", transcript.Code)
		}

		var history struct {
			Messages []struct {
				Message struct {
					Content  []struct{ Text string }
					Metadata struct{ Custom map[string]string }
				}
			}
		}
		if err := json.Unmarshal([]byte(conversation.History), &history); err != nil || len(history.Messages) != 2 {
			t.Fatalf("expected one input and one reply: %v", err)
		}
		reply := history.Messages[1].Message
		failure := reply.Metadata.Custom["restError"]
		if history.Messages[0].Message.Content[0].Text != expected.input || reply.Content[0].Text != expected.reply ||
			reply.Metadata.Custom["agentRunID"] != expected.runID || !strings.HasPrefix(failure, expected.errorPrefix) ||
			(expected.errorPrefix == "" && failure != "") {
			t.Fatal("REST chat did not preserve input, reply, run ID or error")
		}
	}

}
