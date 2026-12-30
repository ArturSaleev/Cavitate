package prohttp

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/ArturSaleev/Cavitate/internal/models"
	"github.com/ArturSaleev/Cavitate/internal/rag"
	"github.com/ArturSaleev/Cavitate/internal/skills"
	"github.com/ArturSaleev/Cavitate/internal/storage"
)

func TestProjectArchiveRoundTrip(t *testing.T) {
	root := t.TempDir()
	store, e := storage.NewStore(filepath.Join(root, "mcpbox.db"))
	if e != nil {
		t.Fatal(e)
	}
	defer store.Close()
	db := store.DB()
	if e = db.AutoMigrate(&ModelConnection{}); e != nil {
		t.Fatal(e)
	}
	p := models.Project{Name: "Synthetic", Prompt: "project prompt", PromptProfilesJSON: `[{"name":"profile","prompt":"full prompt"}]`}
	if e = store.CreateProject(t.Context(), &p); e != nil {
		t.Fatal(e)
	}
	connection := ModelConnection{Name: "OAuth", Provider: "codex", BaseURL: "https://example.invalid", APIKey: "never-export-credential"}
	db.Create(&connection)
	server := models.MCPServer{ProjectID: p.ID, Name: "MCP", Transport: "http_stream", URL: "https://example.invalid/mcp", OAuthAccessToken: "never-export-access", OAuthRefreshToken: "never-export-refresh", HeadersJSON: `[{"key":"Authorization","value":"never-export-header"}]`, EnvJSON: `[{"key":"API_KEY","value":"never-export-env"},{"key":"COLOR","value":"blue"}]`}
	db.Create(&server)
	skill, e := skills.New(db, filepath.Join(root, "skill_store")).CreateText(t.Context(), "Example", "Synthetic", "Skill instructions")
	if e != nil {
		t.Fatal(e)
	}
	folder := filepath.Join(root, "assigned")
	os.MkdirAll(folder, 0700)
	os.WriteFile(filepath.Join(folder, "example.txt"), []byte("file content"), 0600)
	f := models.ProjectFileFolder{ID: "folder-original", ProjectID: p.ID, Alias: "test", Path: folder}
	db.Create(&f)
	cli := models.CLI{Name: "Synthetic CLI", Slug: "synthetic", Binary: "echo"}
	db.Create(&cli)
	indexPath := filepath.Join(root, "knowledge_base", "indexes", "original")
	collection, e := rag.NewCollection("knowledge-original", "Knowledge", indexPath)
	if e != nil {
		t.Fatal(e)
	}
	if e = collection.IndexFolder(folder); e != nil {
		t.Fatal(e)
	}
	collection.Close()
	kb := models.RAGCollection{CollectionID: "knowledge-original", Name: "Knowledge", SourcePath: folder, IndexPath: indexPath}
	db.Create(&kb)
	encrypted, e := (modelConnections{dataRoot: root}).encryptAPIKey(`{"token":"never-export-plugin","secret":"never-export-secret","endpoint":"https://example.invalid/hook"}`)
	if e != nil {
		t.Fatal(e)
	}
	db.Create(&models.WorkflowPluginConnection{ID: "plugin-original", ProjectID: p.ID, AgentID: "main", Plugin: "http", Name: "Hook", Credentials: encrypted})
	db.Create(&models.ProjectOAuthClient{ProjectID: p.ID, Name: "client", RedirectURI: "https://example.invalid/callback", Token: "never-export-client"})
	flow := models.AgentWorkflow{ID: "flow-original", ProjectID: p.ID, AgentID: "main", Definition: `{"name":"Flow","steps":[]}`, Version: 1}
	db.Create(&flow)
	var ws models.AgentWorkspace
	db.First(&ws, "project_id = ?", p.ID)
	var state models.AgentWorkspaceState
	json.Unmarshal([]byte(ws.State), &state)
	state.Agents[0].Settings = models.AgentSettings{Prompt: "agent prompt", Soul: "soul", APIConnection: strconv.Itoa(int(connection.ID)), APIModel: "saved-model", SkillIDs: []string{skill.ID}, MCPIDs: []uint{server.ID}, CLIIDs: []uint{cli.ID}, FileFolderIDs: []string{f.ID}, RAGIDs: []string{kb.CollectionID}, ExecutionMode: "workflow", WorkflowID: flow.ID}
	state.Agents[0].Chats[0].Connection = strconv.Itoa(int(connection.ID))
	state.Agents[0].Chats[0].Model = "chat-model"
	encoded, _ := json.Marshal(state)
	db.Model(&ws).Update("state", string(encoded))
	db.Create(&models.AgentConversation{ProjectID: p.ID, ChatID: "main-chat", History: `{"messages":[{"content":"synthetic history"}]}`, Version: 7})
	for _, status := range []string{"saved", "pending"} {
		if err := db.Create(&models.AgentMemory{ID: "memory-" + status, ProjectID: p.ID, AgentID: "main", Status: status, TopicKey: memoryTopicKey(status), Topic: status, Text: "durable report fact"}).Error; err != nil {
			t.Fatal(err)
		}
	}
	service := projectTransfer{db, root}
	request := httptest.NewRequest("GET", "/", nil)
	request.SetPathValue("projectID", strconv.Itoa(int(p.ID)))
	out := httptest.NewRecorder()
	service.export(out, request)
	if out.Code != 200 {
		t.Fatalf("export %d %s", out.Code, out.Body.String())
	}
	zr, e := zip.NewReader(bytes.NewReader(out.Body.Bytes()), int64(out.Body.Len()))
	if e != nil {
		t.Fatal(e)
	}
	for _, file := range zr.File {
		if file.Name == "project.json" {
			reader, _ := file.Open()
			data, _ := io.ReadAll(reader)
			reader.Close()
			var manifest projectArchive
			if err := json.Unmarshal(data, &manifest); err != nil || manifest.Version != 2 {
				t.Fatalf("invalid v2 manifest: %v", err)
			}
			if _, ok := manifest.Tables["projects"][0]["id"]; ok {
				t.Fatal("export retained project ID")
			}
			for table, rows := range manifest.Tables {
				for _, row := range rows {
					if _, ok := row["project_id"]; ok {
						t.Fatalf("export retained owner in %s", table)
					}
				}
			}
			if bytes.Contains(data, []byte("cavitate-file:v1:")) {
				t.Fatal("archive leaked local file references")
			}
			if strings.Contains(string(data), "never-export") {
				t.Fatalf("credentials leaked: %s", data)
			}
		}
	}
	// Import into a different data root and a database that already has resources.
	targetRoot := t.TempDir()
	target, e := storage.NewStore(filepath.Join(targetRoot, "mcpbox.db"))
	if e != nil {
		t.Fatal(e)
	}
	defer target.Close()
	target.DB().AutoMigrate(&ModelConnection{})
	target.DB().Create(&ModelConnection{Name: "existing"})
	target.DB().Create(&models.MCPServer{Name: "existing", ProjectID: 999})
	target.DB().Create(&models.CLI{Name: "existing", Slug: "existing"})
	importer := projectTransfer{target.DB(), targetRoot}
	for n := 0; n < 2; n++ {
		response := httptest.NewRecorder()
		importer.importProject(response, httptest.NewRequest("POST", "/", bytes.NewReader(out.Body.Bytes())))
		if response.Code != 201 {
			t.Fatalf("import %d %s", response.Code, response.Body.String())
		}
		var result struct {
			ProjectID uint `json:"project_id"`
		}
		json.Unmarshal(response.Body.Bytes(), &result)
		if err := target.VerifyProjectFiles(); err != nil {
			t.Fatal(err)
		}
		var got models.AgentWorkspace
		target.DB().First(&got, "project_id = ?", result.ProjectID)
		json.Unmarshal([]byte(got.State), &state)
		a := state.Agents[0]
		if a.Settings.APIModel != "saved-model" || a.Chats[0].Model != "chat-model" || a.Settings.Prompt != "agent prompt" || a.Settings.Soul != "soul" {
			t.Fatalf("settings lost: %+v", a)
		}
		var memories []models.AgentMemory
		if err := target.DB().Where("project_id = ? AND agent_id = ?", result.ProjectID, a.ID).Find(&memories).Error; err != nil || len(memories) != 2 {
			t.Fatalf("memory transfer failed: %v %+v", err, memories)
		}
		for _, memory := range memories {
			if memory.Text != "durable report fact" {
				t.Fatal("memory text lost")
			}
		}
		var c ModelConnection
		target.DB().First(&c, a.Settings.APIConnection)
		if c.Name != "OAuth" || c.APIKey != "" || c.ID == 1 {
			t.Fatalf("connection mapping: %+v", c)
		}
		var m models.MCPServer
		target.DB().First(&m, a.Settings.MCPIDs[0])
		if m.Name != "MCP" || m.ProjectID != result.ProjectID || m.OAuthAccessToken != "" {
			t.Fatalf("MCP mapping: %+v", m)
		}
		item, e := skills.New(target.DB(), filepath.Join(targetRoot, "skill_store")).Get(t.Context(), a.Settings.SkillIDs[0])
		if e != nil {
			t.Fatal(e)
		}
		b, e := skills.New(target.DB(), filepath.Join(targetRoot, "skill_store")).ReadPackageFile(t.Context(), item.ID, "SKILL.md")
		if e != nil || !bytes.Contains(b, []byte("Skill instructions")) {
			t.Fatalf("Skill files: %s %v", b, e)
		}
		var importedFolder models.ProjectFileFolder
		target.DB().First(&importedFolder, "id = ?", a.Settings.FileFolderIDs[0])
		b, e = os.ReadFile(filepath.Join(importedFolder.Path, "example.txt"))
		if e != nil || string(b) != "file content" {
			t.Fatalf("folder files %s %v", b, e)
		}
		var importedFlow models.AgentWorkflow
		target.DB().First(&importedFlow, "id = ?", a.Settings.WorkflowID)
		if importedFlow.ProjectID != result.ProjectID || !strings.Contains(importedFlow.Definition, "Flow") {
			t.Fatal("workflow lost")
		}
		var importedKB models.RAGCollection
		target.DB().First(&importedKB, "collection_id = ?", a.Settings.RAGIDs[0])
		index, e := rag.NewCollection(importedKB.CollectionID, importedKB.Name, importedKB.IndexPath)
		if e != nil {
			t.Fatal(e)
		}
		hits, e := index.Search("content", 5)
		index.Close()
		if e != nil || len(hits) == 0 {
			t.Fatalf("knowledge index lost: %v", e)
		}
		var plugin models.WorkflowPluginConnection
		target.DB().First(&plugin, "project_id = ?", result.ProjectID)
		plain, e := (modelConnections{dataRoot: targetRoot}).decryptAPIKey(plugin.Credentials)
		if e != nil || !strings.Contains(plain, "https://example.invalid/hook") || strings.Contains(plain, "never-export") {
			t.Fatalf("plugin settings lost: %s %v", plain, e)
		}
		var client models.ProjectOAuthClient
		target.DB().First(&client, "project_id = ?", result.ProjectID)
		if client.Name != "client" || client.Token == "" || strings.Contains(client.Token, "never-export") {
			t.Fatal("client metadata lost")
		}
		var history models.AgentConversation
		target.DB().First(&history, "project_id = ?", result.ProjectID)
		if !strings.Contains(history.History, "synthetic history") {
			t.Fatal("history lost")
		}
	}
}

func TestProjectArchiveLegacyOwnerAndDeletedID(t *testing.T) {
	root := t.TempDir()
	store, err := storage.NewStore(filepath.Join(root, "mcpbox.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	db := store.DB()
	p := models.Project{Name: "Original"}
	if err := store.CreateProject(t.Context(), &p); err != nil {
		t.Fatal(err)
	}
	deleted := models.Project{Name: "Deleted", Token: "synthetic-deleted"}
	if err := db.Create(&deleted).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Delete(&deleted).Error; err != nil {
		t.Fatal(err)
	}

	legacy := projectArchive{Format: "cavitate-project", Version: 1, Tables: map[string][]archiveRow{
		"projects":         {{"id": p.ID, "name": p.Name}},
		"agent_workspaces": {{"project_id": p.ID, "state": models.InitialAgentWorkspace(p).State, "version": 1}},
	}}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	f, err := zw.Create("project.json")
	if err != nil {
		t.Fatal(err)
	}
	if err = json.NewEncoder(f).Encode(legacy); err != nil {
		t.Fatal(err)
	}
	if err = zw.Close(); err != nil {
		t.Fatal(err)
	}
	out := httptest.NewRecorder()
	projectTransfer{db, root}.importProject(out, httptest.NewRequest("POST", "/", &buf))
	var result struct {
		ProjectID uint `json:"project_id"`
	}
	if out.Code != 201 || json.Unmarshal(out.Body.Bytes(), &result) != nil || result.ProjectID <= deleted.ID {
		t.Fatalf("expected fresh ID after %d, got %d %s", deleted.ID, out.Code, out.Body.String())
	}
	for _, id := range []uint{p.ID, result.ProjectID} {
		var workspace models.AgentWorkspace
		if err := db.First(&workspace, "project_id = ?", id).Error; err != nil {
			t.Fatal(err)
		}
	}
}

func TestProjectArchiveRejectsInvalidInput(t *testing.T) {
	root := t.TempDir()
	store, e := storage.NewStore(filepath.Join(root, "mcpbox.db"))
	if e != nil {
		t.Fatal(e)
	}
	defer store.Close()
	service := projectTransfer{store.DB(), root}
	for _, name := range []string{"../escape", "/absolute", "files/0/../../escape", "files\\escape", "project.json"} {
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		f, _ := zw.Create(name)
		f.Write([]byte(`{"format":"cavitate-project","version":999}`))
		zw.Close()
		out := httptest.NewRecorder()
		service.importProject(out, httptest.NewRequest("POST", "/", bytes.NewReader(buf.Bytes())))
		if out.Code != 400 {
			t.Fatalf("accepted %q: %d", name, out.Code)
		}
	}
	var count int64
	store.DB().Model(&models.Project{}).Count(&count)
	if count != 0 {
		t.Fatal("invalid import created project")
	}
}

func TestProjectArchiveRollbackRemovesFiles(t *testing.T) {
	root := t.TempDir()
	store, e := storage.NewStore(filepath.Join(root, "mcpbox.db"))
	if e != nil {
		t.Fatal(e)
	}
	defer store.Close()
	db := store.DB()
	p := models.Project{Name: "Rollback"}
	store.CreateProject(t.Context(), &p)
	skill, e := skills.New(db, filepath.Join(root, "skill_store")).CreateText(t.Context(), "Synthetic", "", "instructions")
	if e != nil {
		t.Fatal(e)
	}
	db.Create(&skills.Binding{ProjectID: p.ID, SkillID: skill.ID})
	service := projectTransfer{db, root}
	req := httptest.NewRequest("GET", "/", nil)
	req.SetPathValue("projectID", strconv.Itoa(int(p.ID)))
	out := httptest.NewRecorder()
	service.export(out, req)
	if out.Code != 200 {
		t.Fatal(out.Body.String())
	}
	// Force a failure after resource files and rows have been imported.
	if e = db.Exec(`CREATE TRIGGER reject_imported_workspace BEFORE INSERT ON agent_workspaces BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END`).Error; e != nil {
		t.Fatal(e)
	}
	imported := httptest.NewRecorder()
	service.importProject(imported, httptest.NewRequest("POST", "/", bytes.NewReader(out.Body.Bytes())))
	if imported.Code != 400 {
		t.Fatal(imported.Code)
	}
	var count int64
	db.Model(&models.Project{}).Count(&count)
	if count != 1 {
		t.Fatal("project transaction was not rolled back")
	}
	entries, _ := os.ReadDir(filepath.Join(root, "skill_store", "packages"))
	if len(entries) != 1 {
		t.Fatalf("orphaned Skill packages: %d", len(entries))
	}
	entries, _ = os.ReadDir(filepath.Join(root, "project_imports"))
	if len(entries) != 0 {
		t.Fatal("orphaned resource files")
	}
}

func TestProjectArchiveRedactsStructuredCredentials(t *testing.T) {
	row := archiveRow{
		"env_json":                 `[{"key":"API_KEY","value":"synthetic-secret"},{"key":"LANG","value":"ru"}]`,
		"headers_json":             `[{"key":"Authorization","value":"synthetic-secret"}]`,
		"args_json":                `["--token","synthetic-secret","--color","blue"]`,
		"launch_command":           `runner --token 'synthetic-secret' --color blue`,
		"o_auth_token_params_json": `{"audience":"example","client_secret":"synthetic-secret","max_tokens":2048}`,
		"url":                      "https://user:synthetic-secret@example.invalid/mcp?access_token=synthetic-secret&mode=tools",
	}
	sanitizeTransferRow("mcp_servers", row)
	raw, _ := json.Marshal(row)
	if strings.Contains(string(raw), "synthetic-secret") {
		t.Fatalf("credential leaked: %s", raw)
	}
	for _, expected := range []string{"audience", "example", "max_tokens", "2048", "blue", "mode=tools", "LANG", "ru"} {
		if !strings.Contains(string(raw), expected) {
			t.Fatalf("lost noncredential %q: %s", expected, raw)
		}
	}
}
