package prohttp

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/ArturSaleev/Cavitate/internal/models"
	"github.com/ArturSaleev/Cavitate/internal/storage"
)

func TestTelegramChannelNormalHistoryDeduplicationAndRetry(t *testing.T) {
	root := t.TempDir()
	store, err := storage.NewStore(filepath.Join(root, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	store.DB().AutoMigrate(&ModelConnection{})
	var mu sync.Mutex
	modelCalls, sendCalls := 0, 0
	failSend := false
	var messageCounts []int
	var destinations []int64
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []modelChatMessage `json:"messages"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		modelCalls++
		messageCounts = append(messageCounts, len(body.Messages))
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"synthetic reply\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	defer provider.Close()
	service := modelConnections{db: store.DB(), dataRoot: root, client: &http.Client{Transport: telegramTestTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "api.telegram.org" {
			return http.DefaultTransport.RoundTrip(r)
		}
		if !strings.HasSuffix(r.URL.Path, "/sendMessage") {
			t.Error("unexpected Telegram operation")
		}
		var body struct {
			ChatID int64  `json:"chat_id"`
			Text   string `json:"text"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		if body.Text != "synthetic reply" && !(body.ChatID == 77 && strings.HasPrefix(body.Text, "Доступ разрешён")) {
			t.Error("wrong reply")
		}
		mu.Lock()
		sendCalls++
		destinations = append(destinations, body.ChatID)
		fail := failSend
		failSend = false
		mu.Unlock()
		text := `{"ok":true}`
		if fail {
			text = `{"ok":false}`
		}
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(text))}, nil
	})}}
	project := models.Project{Name: "Synthetic", Prompt: "Agent prompt"}
	store.CreateProject(t.Context(), &project)
	model := ModelConnection{Name: "Synthetic", BaseURL: provider.URL}
	store.DB().Create(&model)
	var workspace models.AgentWorkspace
	store.DB().First(&workspace, "project_id = ?", project.ID)
	state, _ := readAgentState(workspace)
	state.Agents[0].Settings.APIConnection = fmtUint(model.ID)
	state.Agents[0].Settings.APIModel = "fixture"
	encoded, _ := json.Marshal(state)
	store.DB().Model(&workspace).Update("state", string(encoded))
	secret := strings.Repeat("s", 32)
	config := workflowPluginCredentials{Token: "123:synthetic", Secret: secret}
	raw, _ := json.Marshal(config)
	encrypted, _ := service.encryptAPIKey(string(raw))
	connection := models.WorkflowPluginConnection{ID: "synthetic-channel", ProjectID: project.ID, AgentID: "main", Plugin: "telegram", Credentials: encrypted}
	store.DB().Create(&connection)
	message := "hello"
	deliver := func(id, chat int64) *httptest.ResponseRecorder {
		payload := fmt.Sprintf(`{"update_id":%d,"message":{"text":%q,"chat":{"id":%d,"type":"private"},"from":{"id":%d,"is_bot":false}}}`, id, message, chat, chat)
		r := httptest.NewRequest("POST", "/", strings.NewReader(payload))
		r.SetPathValue("projectID", fmtUint(project.ID))
		r.SetPathValue("agentID", "main")
		r.SetPathValue("connectionID", connection.ID)
		r.Header.Set("X-Telegram-Bot-Api-Secret-Token", secret)
		w := httptest.NewRecorder()
		service.telegramConnectionWorkflow(w, r)
		return w
	}
	if w := deliver(10, 77); w.Code != 204 || modelCalls != 0 || sendCalls != 0 {
		t.Fatal("unpaired user triggered agent")
	}
	type accessReply struct {
		Access models.TelegramAccess
		Code   string
	}
	manage := func(method, body string) accessReply {
		r := httptest.NewRequest(method, "/", strings.NewReader(body))
		r.SetPathValue("projectID", fmtUint(project.ID))
		r.SetPathValue("agentID", "main")
		r.SetPathValue("connectionID", connection.ID)
		w := httptest.NewRecorder()
		service.manageTelegramAccess(w, r)
		var result accessReply
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil {
			t.Fatal(w.Code, w.Body.String())
		}
		return result
	}
	issued := manage("POST", `{"action":"issue"}`)
	if len(issued.Code) != 10 || manage("GET", "").Code != "" {
		t.Fatal("code disclosure or missing code")
	}
	message = "/auth " + issued.Code
	if w := deliver(11, 77); w.Code != 204 || modelCalls != 0 || sendCalls != 1 {
		t.Fatal("pairing failed")
	}
	members := manage("GET", "").Access.Members
	if len(members) != 1 || members[0].ID != "77" {
		t.Fatal("member missing")
	}
	manage("POST", fmt.Sprintf(`{"action":"revoke","session":%q}`, members[0].Session))
	message = "hello"
	if w := deliver(12, 77); w.Code != 204 || modelCalls != 0 || sendCalls != 1 {
		t.Fatal("revocation failed")
	}
	sendCalls = 0
	authorizeFixture(t, service, connection.ID, project.ID, 42, 99)
	if w := deliver(1, 42); w.Code != 204 {
		t.Fatalf("normal agent without a workflow: %d %s", w.Code, w.Body.String())
	}
	if w := deliver(1, 42); w.Code != 204 || modelCalls != 1 || sendCalls != 1 {
		t.Fatal("duplicate update reran or resent reply")
	}
	failSend = true
	if w := deliver(2, 42); w.Code != 503 {
		t.Fatal("failed sending not reported")
	}
	if w := deliver(2, 42); w.Code != 204 || modelCalls != 2 || sendCalls != 3 {
		t.Fatal("send retry called model again")
	}
	if w := deliver(3, 99); w.Code != 204 {
		t.Fatal(w.Body.String())
	}
	if len(messageCounts) != 3 || messageCounts[0] != 2 || messageCounts[1] != 4 || messageCounts[2] != 2 {
		t.Fatalf("history crossed Telegram conversations: %v", messageCounts)
	}
	if destinations[len(destinations)-1] != 99 {
		t.Fatal("reply sent to another chat")
	}
	var sessions []models.AgentAPISession
	store.DB().Find(&sessions)
	if len(sessions) != 2 || !strings.HasPrefix(sessions[0].SessionID, telegramSessionPrefix) {
		t.Fatal("Telegram session isolation missing")
	}
	var receipts []models.TelegramReceipt
	store.DB().Find(&receipts)
	for _, receipt := range receipts {
		if receipt.Status != "completed" || receipt.Response != "" {
			t.Fatal("completed reply was not cleared")
		}
	}
	var last models.TelegramDelivery
	store.DB().Order("id DESC").First(&last)
	if last.Stage != "reply_sent" || last.RunID == "" {
		t.Fatalf("missing run/reply log: %+v", last)
	}
	// REST callers cannot open a Telegram conversation by choosing its internal ID.
	r := httptest.NewRequest("POST", "/", strings.NewReader(`{"messages":[{"role":"user","content":"hello"}],"session_id":"`+sessions[0].SessionID+`"}`))
	r.SetPathValue("projectID", fmtUint(project.ID))
	r.SetPathValue("agentID", "main")
	w := httptest.NewRecorder()
	service.directAgentCompletion(w, r)
	if w.Code != 400 {
		t.Fatal("REST accessed reserved Telegram session")
	}
}

func TestAutomaticChannelReplyForWorkflowHTTPChatAndTelegram(t *testing.T) {
	root := t.TempDir()
	store, err := storage.NewStore(filepath.Join(root, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	store.DB().AutoMigrate(&ModelConnection{})
	var inputs []string
	sent := 0
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []modelChatMessage `json:"messages"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		inputs = append(inputs, body.Messages[len(body.Messages)-1].Content)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"workflow reply\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	defer provider.Close()
	s := modelConnections{db: store.DB(), dataRoot: root, client: &http.Client{Transport: telegramTestTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "api.telegram.org" {
			return http.DefaultTransport.RoundTrip(r)
		}
		sent++
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"ok":true}`))}, nil
	})}}
	p := models.Project{Name: "Synthetic"}
	store.CreateProject(t.Context(), &p)
	model := ModelConnection{Name: "Synthetic", BaseURL: provider.URL}
	store.DB().Create(&model)
	var ws models.AgentWorkspace
	store.DB().First(&ws, "project_id = ?", p.ID)
	state, _ := readAgentState(ws)
	state.Agents[0].Settings.APIConnection = fmtUint(model.ID)
	state.Agents[0].Settings.APIModel = "fixture"
	state.Agents[0].Settings.ExecutionMode = "workflow"
	state.Agents[0].Settings.WorkflowID = "synthetic-flow"
	record := false
	state.Agents[0].Settings.RecordRESTChats = &record
	raw, _ := json.Marshal(state)
	store.DB().Model(&ws).Update("state", string(raw))
	definition := `{"name":"Shared","telegram":"synthetic-bot","nodes":[{"id":"start","kind":"start"},{"id":"agent","kind":"agent","prompt":"Reply to message"},{"id":"send","kind":"plugin","plugin":"telegram.send:synthetic-bot"},{"id":"result","kind":"result"}],"edges":[{"source":"start","target":"agent"},{"source":"agent","target":"send"},{"source":"send","target":"result"}]}`
	store.DB().Create(&models.AgentWorkflow{ID: "synthetic-flow", ProjectID: p.ID, AgentID: "main", Definition: definition, Version: 1})
	secret := strings.Repeat("z", 32)
	data, _ := json.Marshal(workflowPluginCredentials{Token: "123:synthetic", Secret: secret})
	encrypted, _ := s.encryptAPIKey(string(data))
	store.DB().Create(&models.WorkflowPluginConnection{ID: "synthetic-bot", ProjectID: p.ID, AgentID: "main", Plugin: "telegram", Credentials: encrypted})
	req := func(body string) *http.Request {
		r := httptest.NewRequest("POST", "/", strings.NewReader(body))
		r.SetPathValue("projectID", fmtUint(p.ID))
		r.SetPathValue("agentID", "main")
		return r
	}
	httpResponse := httptest.NewRecorder()
	s.directAgentCompletion(httpResponse, req(`{"messages":[{"role":"user","content":"http message"}]}`))
	if httpResponse.Code != 200 || !strings.Contains(httpResponse.Body.String(), "workflow reply") || sent != 0 {
		t.Fatalf("HTTP reply misrouted: %d %s", httpResponse.Code, httpResponse.Body.String())
	}
	chatResponse := httptest.NewRecorder()
	chatRequest := req(`{"messages":[{"role":"user","content":"chat message"}]}`)
	chatRequest.SetPathValue("chatID", "main-chat")
	s.agentCompletion(chatResponse, chatRequest)
	if chatResponse.Code != 200 || !strings.Contains(chatResponse.Body.String(), "workflow reply") || sent != 0 {
		t.Fatal("chat reply misrouted")
	}
	authorizeFixture(t, s, "synthetic-bot", p.ID, 42)
	telegramRequest := req(`{"update_id":1,"message":{"text":"telegram message","chat":{"id":42,"type":"private"},"from":{"id":42}}}`)
	telegramRequest.SetPathValue("connectionID", "synthetic-bot")
	telegramRequest.Header.Set("X-Telegram-Bot-Api-Secret-Token", secret)
	telegramResponse := httptest.NewRecorder()
	s.telegramConnectionWorkflow(telegramResponse, telegramRequest)
	if telegramResponse.Code != 204 || sent != 1 {
		t.Fatalf("Telegram reply missing or duplicated: %d, sends %d", telegramResponse.Code, sent)
	}
	if len(inputs) != 3 || !strings.Contains(inputs[0], `"source":"http"`) || !strings.Contains(inputs[1], `"source":"chat"`) || !strings.Contains(inputs[2], `"source":"telegram"`) {
		t.Fatalf("channel input not normalized: %v", inputs)
	}
}

func TestTelegramReplySplitsUnicodeSafely(t *testing.T) {
	text := strings.Repeat("🙂", 3000)
	chunks := telegramTextChunks(text)
	if len(chunks) != 2 || strings.Join(chunks, "") != text {
		t.Fatal("unicode reply split corrupted")
	}
}
