package storage

import (
	"encoding/json"
	"errors"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ArturSaleev/Cavitate/internal/models"
	"github.com/ArturSaleev/Cavitate/internal/projectfiles"
)

func TestProjectFilesMigrationBackupAndReopen(t *testing.T) {
	root := t.TempDir()
	dbPath := filepath.Join(root, "mcpbox.db")
	store, err := NewStore(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	p := models.Project{Name: "File project", Prompt: "Original project prompt"}
	if err = store.CreateProject(t.Context(), &p); err != nil {
		t.Fatal(err)
	}
	// Simulate an older binary with inline payloads, including independent sessions.
	legacy := models.InitialAgentWorkspace(p)
	var state models.AgentWorkspaceState
	json.Unmarshal([]byte(legacy.State), &state)
	state.Agents[0].Settings.Soul = "Persistent soul"
	state.Agents[0].Settings.APIModel = "saved-model"
	b, _ := json.Marshal(state)
	legacy.State = string(b)
	db := rawProjectDB(store.DB())
	if err = db.Table("agent_workspaces").Where("project_id = ?", p.ID).Update("state", legacy.State).Error; err != nil {
		t.Fatal(err)
	}
	if err = rawProjectDB(store.DB()).Table("projects").Where("id = ?", p.ID).Update("prompt", p.Prompt).Error; err != nil {
		t.Fatal(err)
	}
	memory := models.AgentMemory{ID: "memory", ProjectID: p.ID, AgentID: "main", Status: "saved", TopicKey: "fact", Topic: "Fact", Text: "Durable report fact"}
	if err = rawProjectDB(store.DB()).Create(&memory).Error; err != nil {
		t.Fatal(err)
	}
	for _, chat := range []string{"one", "two"} {
		row := models.AgentConversation{ProjectID: p.ID, ChatID: chat, History: `{"messages":["` + chat + `"]}`, Version: 3}
		if err = rawProjectDB(store.DB()).Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	store.Close()
	for i := 0; i < 2; i++ {
		store, err = NewStore(dbPath)
		if err != nil {
			t.Fatal(err)
		}
		if err = store.VerifyProjectFiles(); err != nil {
			t.Fatal(err)
		}
		var workspace models.AgentWorkspace
		if err = store.DB().First(&workspace, "project_id = ?", p.ID).Error; err != nil {
			t.Fatal(err)
		}
		var got models.AgentWorkspaceState
		json.Unmarshal([]byte(workspace.State), &got)
		if got.Agents[0].Settings.Soul != "Persistent soul" || got.Agents[0].Settings.Prompt != p.Prompt || got.Agents[0].Settings.APIModel != "saved-model" {
			t.Fatal("workspace payload changed")
		}
		var saved models.AgentMemory
		if err = store.DB().First(&saved, "id = ?", memory.ID).Error; err != nil || saved.Text != memory.Text {
			t.Fatal("memory lost", err)
		}
		var chats []models.AgentConversation
		if err = store.DB().Order("chat_id").Find(&chats).Error; err != nil || len(chats) != 2 || !strings.Contains(chats[0].History, "one") || !strings.Contains(chats[1].History, "two") {
			t.Fatalf("chat isolation lost: %+v %v", chats, err)
		}
		var raw models.AgentWorkspace
		if err = rawProjectDB(store.DB()).First(&raw, "project_id = ?", p.ID).Error; err != nil || !strings.HasPrefix(raw.State, projectfiles.Prefix) || strings.Contains(raw.State, "Persistent soul") {
			t.Fatal("workspace still inline")
		}
		store.Close()
	}
	backups, err := filepath.Glob(filepath.Join(root, "backups", "project-files", "*.db"))
	if err != nil || len(backups) != 1 {
		t.Fatalf("migration must back up exactly once: %v %v", backups, err)
	}
	// A backup can be opened by the old implementation without needing payload files.
	backupDB, err := gorm.Open(sqlite.Open(backups[0]), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	var restored models.AgentWorkspace
	if err = backupDB.First(&restored, "project_id = ?", p.ID).Error; err != nil || restored.State != legacy.State {
		t.Fatal("backup did not preserve legacy payload", err)
	}
	sqlDB, _ := backupDB.DB()
	sqlDB.Close()
}

func TestProjectFileTransactionsAndMissingPayload(t *testing.T) {
	root := t.TempDir()
	store, err := NewStore(filepath.Join(root, "mcpbox.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	p := models.Project{Name: "Transactional", Prompt: "Original"}
	if err = store.CreateProject(t.Context(), &p); err != nil {
		t.Fatal(err)
	}
	canceled := errors.New("rollback fixture")
	err = store.DB().Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&models.Project{}).Where("id = ?", p.ID).Update("prompt", "Uncommitted").Error; err != nil {
			return err
		}
		var inside models.Project
		if err := tx.First(&inside, p.ID).Error; err != nil || inside.Prompt != "Uncommitted" {
			t.Fatalf("read own transaction: %v %+v", err, inside)
		}
		return canceled
	})
	if !errors.Is(err, canceled) {
		t.Fatal(err)
	}
	var got models.Project
	if err = store.DB().First(&got, p.ID).Error; err != nil || got.Prompt != "Original" {
		t.Fatal("rollback published an uncommitted file", err)
	}
	// Lost optimistic updates must not publish an inline payload.
	result := store.DB().Model(&models.AgentWorkspace{}).Where("project_id = ? AND version = ?", p.ID, 999).Updates(map[string]any{"state": models.InitialAgentWorkspace(p).State, "version": 1000})
	if result.Error != nil || result.RowsAffected != 0 {
		t.Fatal("stale update changed the workspace", result.Error)
	}
	var raw models.Project
	rawProjectDB(store.DB()).First(&raw, p.ID)
	if err = os.Remove(filepath.Join(root, strings.TrimPrefix(raw.Prompt, projectfiles.Prefix))); err != nil {
		t.Fatal(err)
	}
	if err = store.DB().First(&got, p.ID).Error; err == nil {
		t.Fatal("missing file silently accepted")
	}
}

func TestProjectFileWriteFailureRollsBackCreate(t *testing.T) {
	root := t.TempDir()
	store, err := NewStore(filepath.Join(root, "mcpbox.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err = os.WriteFile(filepath.Join(root, "projects"), []byte("blocked"), 0600); err != nil {
		t.Fatal(err)
	}
	p := models.Project{Name: "Must roll back"}
	if err = store.CreateProject(t.Context(), &p); err == nil {
		t.Fatal("write failure was ignored")
	}
	var count int64
	store.DB().Model(&models.Project{}).Count(&count)
	if count != 0 {
		t.Fatal("failed file write left a project in SQL")
	}
}
