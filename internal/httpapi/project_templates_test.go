package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ArturSaleev/Cavitate/internal/models"
	"github.com/ArturSaleev/Cavitate/internal/orchestrator"
	"github.com/ArturSaleev/Cavitate/internal/storage"
	"github.com/ArturSaleev/Cavitate/internal/workflow"
)

func TestCreateProjectFromExternalTemplate(t *testing.T) {
	root := t.TempDir()
	store, err := storage.NewStore(filepath.Join(root, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	api := NewServer(store, orchestrator.NewRegistry(t.Context()))
	data, err := os.ReadFile("../../project_templates/application-review.json")
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "project_templates")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "review.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "broken.json"), []byte(`{"version":9}`), 0600); err != nil {
		t.Fatal(err)
	}

	list := httptest.NewRecorder()
	api.handleProjectTemplates(list, httptest.NewRequest("GET", "/", nil))
	if list.Code != http.StatusOK || !strings.Contains(list.Body.String(), "review.json") || strings.Contains(list.Body.String(), "broken.json") {
		t.Fatalf("unexpected template list: %d %s", list.Code, list.Body.String())
	}
	for _, body := range []string{
		`{"name":"Invalid","template_file":"../review.json"}`,
		`{"name":"Invalid","template":{"version":9}}`,
		`{"name":"Invalid","template_file":"review.json","template":{}}`,
	} {
		response := httptest.NewRecorder()
		api.handleCreateProject(response, httptest.NewRequest("POST", "/", strings.NewReader(body)))
		if response.Code != http.StatusBadRequest {
			t.Fatalf("invalid template accepted: %d %s", response.Code, response.Body.String())
		}
	}
	for _, body := range []string{
		`{"name":"From folder","template_file":"review.json"}`,
		`{"name":"From upload","template":` + string(data) + `}`,
	} {
		response := httptest.NewRecorder()
		api.handleCreateProject(response, httptest.NewRequest("POST", "/", strings.NewReader(body)))
		var project models.Project
		if response.Code != http.StatusCreated || json.Unmarshal(response.Body.Bytes(), &project) != nil {
			t.Fatalf("create project: %d %s", response.Code, response.Body.String())
		}
		var row models.AgentWorkspace
		if err := store.DB().Take(&row, "project_id = ?", project.ID).Error; err != nil {
			t.Fatal(err)
		}
		var state models.AgentWorkspaceState
		if err := json.Unmarshal([]byte(row.State), &state); err != nil {
			t.Fatal(err)
		}
		settings := state.Agents[0].Settings
		if settings.Prompt == "" || len(settings.SkillIDs) != 1 {
			t.Fatalf("main agent is missing template settings: %+v", settings)
		}
		skill, err := api.skills.ReadPackageFile(t.Context(), settings.SkillIDs[0], "SKILL.md")
		if err != nil || !strings.Contains(string(skill), "20 символов") {
			t.Fatalf("template Skill was not installed: %v", err)
		}
		var saved models.AgentWorkflow
		if err := store.DB().Take(&saved, "project_id = ? AND agent_id = ?", project.ID, state.Agents[0].ID).Error; err != nil {
			t.Fatal(err)
		}
		var definition workflow.Definition
		if err := json.Unmarshal([]byte(saved.Definition), &definition); err != nil ||
			!strings.Contains(string(definition.ExampleInput), "Новая статья") {
			t.Fatalf("workflow example is missing: %v", err)
		}
	}
	var count int64
	if err := store.DB().Model(&models.Project{}).Count(&count).Error; err != nil || count != 2 {
		t.Fatalf("expected exactly two created projects, got %d (%v)", count, err)
	}
}
