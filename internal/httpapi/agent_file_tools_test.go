package httpapi

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/ArturSaleev/Cavitate/connectruntime"
	"github.com/ArturSaleev/Cavitate/internal/agentfiles"
	"github.com/ArturSaleev/Cavitate/internal/models"
	"github.com/ArturSaleev/Cavitate/internal/orchestrator"
	"github.com/ArturSaleev/Cavitate/internal/storage"
)

func TestAgentFileToolsEnforceFolderAssignments(t *testing.T) {
	ctx := t.Context()
	store, err := storage.NewStore(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	project := models.Project{Name: "File project"}
	if err := store.CreateProject(ctx, &project); err != nil {
		t.Fatal(err)
	}
	api := NewServer(store, orchestrator.NewRegistry(ctx))
	loadTools := func() []connectruntime.AgentTool {
		t.Helper()
		tools, err := api.AgentTools(ctx, project.ID, "main")
		if err != nil {
			t.Fatal(err)
		}
		return tools
	}
	if tools := loadTools(); len(tools) != 0 {
		t.Fatalf("unconfigured agent received tools: %v", tools)
	}

	inbox, err := agentfiles.CanonicalDirectory(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	reports, err := agentfiles.CanonicalDirectory(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(inbox, "orders.csv"), []byte("order,total"), 0o600); err != nil {
		t.Fatal(err)
	}
	folders := []models.ProjectFileFolder{
		{ID: "inbox-id", ProjectID: project.ID, Alias: "inbox", Path: inbox},
		{ID: "reports-id", ProjectID: project.ID, Alias: "reports", Path: reports, CanCreate: true},
		{ID: "other-id", ProjectID: project.ID + 1, Alias: "other", Path: reports},
	}
	db := store.DB()
	if err := db.Create(&folders).Error; err != nil {
		t.Fatal(err)
	}
	var state models.AgentWorkspaceState
	if err := json.Unmarshal([]byte(models.InitialAgentWorkspace(project).State), &state); err != nil {
		t.Fatal(err)
	}
	assign := func(ids ...string) {
		t.Helper()
		state.Agents[0].Settings.FileFolderIDs = ids
		encoded, err := json.Marshal(state)
		if err != nil {
			t.Fatal(err)
		}
		if err := db.Model(&models.AgentWorkspace{}).Where("project_id = ?", project.ID).Update("state", string(encoded)).Error; err != nil {
			t.Fatal(err)
		}
	}
	assign("inbox-id", "other-id")
	tools := loadTools()
	if len(tools) != 2 || tools[0].Name != "files_list" || tools[1].Name != "files_read_text" {
		t.Fatalf("read-only agent received unexpected tools: %v", tools)
	}
	assign("inbox-id", "reports-id")
	tools = loadTools()
	if len(tools) != 3 || tools[2].Name != "files_create_text" {
		t.Fatalf("agent with write access received unexpected tools: %v", tools)
	}

	value, err := tools[0].Call(ctx, json.RawMessage(`{"folder":"inbox","path":".","query":"orders"}`))
	if err != nil {
		t.Fatal(err)
	}
	list, ok := value.(agentfiles.Listing)
	if !ok || len(list.Entries) != 1 || list.Entries[0].Path != "orders.csv" {
		t.Fatalf("unexpected search result: %+v", value)
	}
	value, err = tools[1].Call(ctx, json.RawMessage(`{"folder":"inbox","path":"orders.csv"}`))
	if err != nil || string(value.(json.RawMessage)) != `{"sha256":"`+agentfiles.TextHash("order,total")+`","text":"order,total"}` {
		t.Fatalf("unexpected read result: %s (%v)", value, err)
	}
	for _, arguments := range []string{
		`{"folder":"inbox","path":"daily.md","content":"denied"}`,
		`{"folder":"reports","path":"../outside.md","content":"denied"}`,
		`{"folder":"other","path":"daily.md","content":"denied"}`,
	} {
		if _, err := tools[2].Call(ctx, json.RawMessage(arguments)); err == nil {
			t.Fatal("unexpectedly allowed a file create")
		}
	}
	if err := os.Symlink(inbox, filepath.Join(reports, "escape")); err == nil {
		if _, err := tools[1].Call(ctx, json.RawMessage(`{"folder":"reports","path":"escape/orders.csv"}`)); err == nil {
			t.Fatal("read followed a symlink out of the root")
		}
		if _, err := tools[2].Call(ctx, json.RawMessage(`{"folder":"reports","path":"escape/outside.md","content":"denied"}`)); err == nil {
			t.Fatal("create followed a symlink out of the root")
		}
	}

	create := json.RawMessage(`{"folder":"reports","path":"daily.md","content":"report"}`)
	if _, err := tools[2].Call(ctx, create); err != nil {
		t.Fatal(err)
	}
	if _, err := tools[2].Call(ctx, json.RawMessage(`{"folder":"reports","path":"daily.md","content":"replacement"}`)); err == nil {
		t.Fatal("create replaced a pre-existing file")
	}
	if content, err := os.ReadFile(filepath.Join(reports, "daily.md")); err != nil || string(content) != "report" {
		t.Fatalf("unexpected on-disk report: %q (%v)", content, err)
	}

	editArgs := json.RawMessage(`{"folder":"reports","path":"daily.md","content":"edited","expected_sha256":"` + agentfiles.TextHash("report") + `"}`)
	if _, err := api.callAgentFiles(ctx, project.ID, "main", "files_replace_text", editArgs); err == nil {
		t.Fatal("creation permission granted editing")
	}
	if err := db.Model(&models.ProjectFileFolder{}).Where("id = ?", folders[1].ID).Update("can_edit", true).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := api.callAgentFiles(ctx, project.ID, "main", "files_replace_text", editArgs); err != nil {
		t.Fatal(err)
	}
	if _, err := api.callAgentFiles(ctx, project.ID, "main", "files_replace_text", editArgs); err == nil {
		t.Fatal("stale edit accepted")
	}
	if err := db.Model(&models.ProjectFileFolder{}).Where("id = ?", folders[1].ID).Update("can_edit", false).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := api.callAgentFiles(ctx, project.ID, "main", "files_replace_text", editArgs); err == nil {
		t.Fatal("revoked edit permission was ignored")
	}
	if err := db.Delete(&folders[1]).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := tools[2].Call(ctx, create); err == nil {
		t.Fatal("cached tool retained deleted folder access")
	}
	assign()
	if _, err := tools[1].Call(ctx, json.RawMessage(`{"folder":"inbox","path":"orders.csv"}`)); err == nil {
		t.Fatal("cached tool retained revoked agent access")
	}
}
