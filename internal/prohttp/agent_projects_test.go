package prohttp

import (
	"bytes"
	"encoding/json"
	"github.com/ArturSaleev/Cavitate/app"
	"github.com/ArturSaleev/Cavitate/internal/proragbox"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/ArturSaleev/Cavitate/internal/models"
	"github.com/ArturSaleev/Cavitate/internal/rag"
	"github.com/ArturSaleev/Cavitate/internal/storage"
)

func TestAgentProjectWorkspaceAndHistoryRevisions(t *testing.T) {
	store, err := storage.NewStore(filepath.Join(t.TempDir(), "agents.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	project := models.Project{Name: "Synthetic project"}
	if err := store.CreateProject(t.Context(), &project); err != nil {
		t.Fatal(err)
	}
	api := agentProjects{db: store.DB()}
	request := func(method string, handler http.HandlerFunc, body any) *httptest.ResponseRecorder {
		var data []byte
		if body != nil {
			data, _ = json.Marshal(body)
		}
		req := httptest.NewRequest(method, "/", bytes.NewReader(data))
		req.SetPathValue("projectID", fmtUint(project.ID))
		req.SetPathValue("chatID", "main-chat")
		rec := httptest.NewRecorder()
		handler(rec, req)
		return rec
	}
	response := request("GET", api.workspace, nil)
	if response.Code != 200 {
		t.Fatalf("workspace GET: %d %s", response.Code, response.Body)
	}
	var loaded struct {
		State   models.AgentWorkspaceState
		Version uint64
	}
	if err := json.Unmarshal(response.Body.Bytes(), &loaded); err != nil {
		t.Fatal(err)
	}
	if len(loaded.State.Agents) != 1 || loaded.State.Agents[0].Role != "main" {
		t.Fatal("Main Agent was not created with project")
	}
	loaded.State.Agents[0].Settings.Prompt = "Synthetic instructions"
	body := map[string]any{"state": loaded.State, "version": loaded.Version}
	if response = request("PUT", api.workspace, body); response.Code != 200 {
		t.Fatalf("save workspace: %d %s", response.Code, response.Body)
	}
	if response = request("PUT", api.workspace, body); response.Code != 409 {
		t.Fatalf("stale workspace should conflict: %d", response.Code)
	}
	history := map[string]any{"version": 0, "history": map[string]any{"messages": []any{}}}
	if response = request("PUT", api.history, history); response.Code != 200 {
		t.Fatalf("save history: %d %s", response.Code, response.Body)
	}
	if response = request("PUT", api.history, history); response.Code != 409 {
		t.Fatalf("stale history should conflict: %d", response.Code)
	}
	loaded.State.Agents[0].Chats = []models.AgentChat{{ID: "replacement-chat"}}
	loaded.State.ActiveChatID = "replacement-chat"
	if response = request("PUT", api.workspace, map[string]any{"state": loaded.State, "version": loaded.Version + 1}); response.Code != 200 {
		t.Fatalf("replace chat: %d %s", response.Code, response.Body)
	}
	if response = request("PUT", api.history, history); response.Code != 404 {
		t.Fatalf("deleted chat should reject late history writes: %d", response.Code)
	}
	var count int64
	store.DB().Model(&models.AgentConversation{}).Where("project_id = ?", project.ID).Count(&count)
	if count != 0 {
		t.Fatal("deleted chat history remained")
	}
	second := models.Project{Name: "Second project"}
	if err := store.CreateProject(t.Context(), &second); err != nil {
		t.Fatal(err)
	}
	var secondRow models.AgentWorkspace
	if err := store.DB().First(&secondRow, "project_id = ?", second.ID).Error; err != nil {
		t.Fatal(err)
	}
	if strings.Contains(secondRow.State, "Synthetic instructions") {
		t.Fatal("settings leaked across projects")
	}
}

func fmtUint(id uint) string { return strconv.FormatUint(uint64(id), 10) }

func TestProjectCreationAndAgentBackfill(t *testing.T) {
	path := filepath.Join(t.TempDir(), "migration.db")
	store, err := storage.NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	project := models.Project{Name: "Pre-existing project", Prompt: "Legacy project prompt"}
	if err := store.CreateProject(t.Context(), &project); err != nil {
		t.Fatal(err)
	}
	if err := store.DB().Where("project_id = ?", project.ID).Delete(&models.AgentWorkspace{}).Error; err != nil {
		t.Fatal(err)
	}
	store.Close()
	store, err = storage.NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	var row models.AgentWorkspace
	if err := store.DB().First(&row, "project_id = ?", project.ID).Error; err != nil {
		t.Fatal(err)
	}
	state, err := readAgentState(row)
	if err != nil {
		t.Fatal(err)
	}
	if state.Agents[0].Settings.Prompt != project.Prompt {
		t.Fatal("backfill lost existing project prompt")
	}
}

func TestAgentBrowserImportIsAtomicAndIdempotent(t *testing.T) {
	store, err := storage.NewStore(filepath.Join(t.TempDir(), "import.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	project := models.Project{Name: "Imported"}
	if err := store.CreateProject(t.Context(), &project); err != nil {
		t.Fatal(err)
	}
	api := agentProjects{db: store.DB()}
	row := models.InitialAgentWorkspace(project)
	state, _ := readAgentState(row)
	state.Agents[0].Name = "Imported Main Agent"
	input := map[string]any{
		"state": state, "version": 1, "source": "synthetic-browser",
		"histories": map[string]any{"main-chat": map[string]any{"messages": []any{}}},
	}
	run := func() *httptest.ResponseRecorder {
		data, _ := json.Marshal(input)
		req := httptest.NewRequest("POST", "/", bytes.NewReader(data))
		req.SetPathValue("projectID", fmtUint(project.ID))
		rec := httptest.NewRecorder()
		api.importBrowser(rec, req)
		return rec
	}
	if result := run(); result.Code != 200 {
		t.Fatalf("import: %d %s", result.Code, result.Body)
	}
	if result := run(); result.Code != 200 {
		t.Fatalf("retry import: %d %s", result.Code, result.Body)
	}
	var count int64
	store.DB().Model(&models.AgentConversation{}).Where("project_id = ?", project.ID).Count(&count)
	if count != 1 {
		t.Fatal("retry duplicated or lost history")
	}
}

func TestAgentContextUsesAssignedBleveAndRejectsForeignChats(t *testing.T) {
	root := t.TempDir()
	store, err := storage.NewStore(filepath.Join(root, "context.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	project := models.Project{Name: "Context project", Prompt: "Legacy project-only instructions"}
	if err := store.CreateProject(t.Context(), &project); err != nil {
		t.Fatal(err)
	}
	documents := filepath.Join(root, "documents")
	if err := os.Mkdir(documents, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(documents, "facts.txt"), []byte("Synthetic bronze bird lives in the archive."), 0600); err != nil {
		t.Fatal(err)
	}
	indexPath := filepath.Join(root, "index")
	index, err := rag.NewCollection("synthetic-kb", "Synthetic knowledge", indexPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := index.IndexFolder(documents); err != nil {
		t.Fatal(err)
	}
	if err := index.Close(); err != nil {
		t.Fatal(err)
	}
	collection := models.RAGCollection{CollectionID: "synthetic-kb", Name: "Synthetic knowledge", IndexPath: indexPath, ServiceMode: models.RAGServiceModeBleveOnly}
	if err := store.DB().Create(&collection).Error; err != nil {
		t.Fatal(err)
	}
	initial := models.InitialAgentWorkspace(project)
	state, _ := readAgentState(initial)
	state.Agents[0].Settings = models.AgentSettings{Prompt: "Use synthetic sources.", RAGIDs: []string{"synthetic-kb"}, PromptProfiles: []models.ProjectPromptProfile{{ID: "default", Name: "Default", Prompt: "Synthetic profile instructions", IsDefault: true}, {ID: "other", Name: "Other", Prompt: "Do not include this profile"}}}
	data, _ := json.Marshal(state)
	if err := store.DB().Model(&models.AgentWorkspace{}).Where("project_id = ?", project.ID).Update("state", string(data)).Error; err != nil {
		t.Fatal(err)
	}
	service := modelConnections{db: store.DB(), dataRoot: root}
	input := modelChatInput{ProjectID: project.ID, AgentID: "main", ChatID: "main-chat", Messages: []modelChatMessage{{Role: "user", Content: "bronze"}}}
	req := httptest.NewRequest("POST", "/", nil)
	if err := service.prepareAgentContext(req, &input); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(input.SystemPrompt, "Use synthetic sources.") || !strings.Contains(input.SystemPrompt, "Synthetic bronze bird") {
		t.Fatal("agent prompt or assigned Bleve context missing")
	}
	if strings.Contains(input.SystemPrompt, "Synthetic profile instructions") || strings.Contains(input.SystemPrompt, "Do not include this profile") {
		t.Fatal("obsolete agent prompt profile applied")
	}
	if strings.Contains(input.SystemPrompt, "Legacy project-only instructions") {
		t.Fatal("project prompt leaked into agent context")
	}
	input.ChatID = "foreign-chat"
	if err := service.prepareAgentContext(req, &input); err == nil {
		t.Fatal("foreign chat was accepted")
	}
}

func TestAgentResourcesAreDirectAndLegacyMigrationRunsOnce(t *testing.T) {
	store, err := storage.NewStore(filepath.Join(t.TempDir(), "resources.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	project := models.Project{Name: "Legacy", CLIWorkdirMode: "restricted", CLIAllowedDirectories: []string{t.TempDir()}}
	if err := store.CreateProject(t.Context(), &project); err != nil {
		t.Fatal(err)
	}
	entry := models.CLI{Name: "Synthetic CLI", Slug: "synthetic-cli", Binary: "synthetic", IsEnabled: true}
	if err := store.DB().Create(&entry).Error; err != nil {
		t.Fatal(err)
	}
	if err := store.DB().Create(&models.ProjectCLI{ProjectID: project.ID, CLIID: entry.ID}).Error; err != nil {
		t.Fatal(err)
	}
	api := agentProjects{db: store.DB()}
	var row models.AgentWorkspace
	store.DB().First(&row, "project_id = ?", project.ID)
	req := httptest.NewRequest("GET", "/", nil)
	if err := api.migrateAgentResources(req, project, &row); err != nil {
		t.Fatal(err)
	}
	state, _ := readAgentState(row)
	if len(state.Agents[0].Settings.CLIIDs) != 1 || len(state.Agents[0].Settings.CLIAllowedDirectories) != 1 {
		t.Fatal("legacy CLI was not adopted")
	}
	state.Agents[0].Settings.CLIIDs = nil
	state.Agents = append(state.Agents, models.ProjectAgent{ID: "child", Name: "Child", Role: "subagent", ParentID: "main", Chats: []models.AgentChat{{ID: "child-chat"}}, Settings: models.AgentSettings{CLIIDs: []uint{entry.ID}, CLIWorkdirMode: "restricted", CLIAllowedDirectories: []string{t.TempDir()}}})
	// No project binding is needed for an agent to select a registry entry.
	store.DB().Where("project_id = ?", project.ID).Delete(&models.ProjectCLI{})
	if err := api.validateAssignments(req, project.ID, state); err != nil {
		t.Fatalf("direct agent assignment: %v", err)
	}
	encoded, _ := json.Marshal(state)
	store.DB().Model(&row).Update("state", string(encoded))
	row.State = string(encoded)
	if err := api.migrateAgentResources(req, project, &row); err != nil {
		t.Fatal(err)
	}
	restored, _ := readAgentState(row)
	if len(restored.Agents[0].Settings.CLIIDs) != 0 || len(restored.Agents[1].Settings.CLIIDs) != 1 {
		t.Fatal("agent assignments leaked or were reset")
	}
	if restored.Agents[0].Settings.CLIAllowedDirectories[0] == restored.Agents[1].Settings.CLIAllowedDirectories[0] {
		t.Fatal("agent CLI folders leaked")
	}
	foreign := models.Project{Name: "Foreign"}
	store.CreateProject(t.Context(), &foreign)
	foreignServer := models.MCPServer{ProjectID: foreign.ID, Name: "Foreign server", Transport: "http_stream", URL: "http://127.0.0.1:1"}
	store.DB().Create(&foreignServer)
	state.Agents[1].Settings.MCPIDs = []uint{foreignServer.ID}
	if api.validateAssignments(req, project.ID, state) == nil {
		t.Fatal("foreign project server was granted")
	}
}

func TestAgentBleveUploadUsesRuntimeDataRootAndIndexesWithoutHTTP(t *testing.T) {
	root := t.TempDir()
	store, err := storage.NewStore(filepath.Join(root, "upload.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	collection := models.RAGCollection{CollectionID: "synthetic-upload", Name: "Synthetic upload", ServiceMode: models.RAGServiceModeBleveOnly, IndexPath: rag.ResolveIndexPath(root, "synthetic-upload")}
	if err := store.DB().Create(&collection).Error; err != nil {
		t.Fatal(err)
	}
	runtime := &app.RuntimeContext{DB: store.DB(), DataRoot: root, AdminPort: 1}
	source, err := ensureManagedKnowledgeBasePath(proragbox.SharedRAGCollection{CollectionID: collection.CollectionID}, root)
	if err != nil {
		t.Fatal(err)
	}
	if source != rag.ResolveManagedSourcePath(root, collection.CollectionID) {
		t.Fatal("upload escaped runtime data directory")
	}
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	file, _ := writer.CreateFormFile("file", "facts.txt")
	file.Write([]byte("Synthetic orchid marker in the archive"))
	writer.WriteField("storage_mode", "keep")
	writer.Close()
	req := httptest.NewRequest("POST", "/", &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	ragbox, err := proragbox.NewService(store.DB())
	if err != nil {
		t.Fatal(err)
	}
	if err := ragbox.AutoMigrate(t.Context()); err != nil {
		t.Fatal(err)
	}
	bindings, err := proragbox.NewBindingService(store.DB(), store.DB(), root)
	if err != nil {
		t.Fatal(err)
	}
	response, err := handleProKnowledgeBaseFileUpload(t.Context(), runtime, ragbox, bindings, proragbox.SharedRAGCollection{CollectionID: collection.CollectionID, ServiceMode: models.RAGServiceModeBleveOnly}, source, req)
	if err != nil {
		t.Fatal(err)
	}
	if !response.Local.Indexed {
		t.Fatal("upload was not indexed")
	}
	index, err := rag.NewCollection(collection.CollectionID, collection.Name, collection.IndexPath)
	if err != nil {
		t.Fatal(err)
	}
	defer index.Close()
	hits, err := index.Search("orchid", 3)
	if err != nil || len(hits) == 0 {
		t.Fatalf("uploaded file not searchable: %v", err)
	}
}
