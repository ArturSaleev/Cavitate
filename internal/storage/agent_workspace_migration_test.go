package storage

import (
	"encoding/json"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/ArturSaleev/Cavitate/internal/models"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestAgentWorkspaceMigrationBackfillsNullableResourceFlag(t *testing.T) {
	for _, withColumn := range []bool{false, true} {
		name := "missing_column"
		if withColumn {
			name = "nullable_column"
		}
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "legacy.db")
			db, err := gorm.Open(sqlite.Open(path), &gorm.Config{})
			if err != nil {
				t.Fatal(err)
			}
			column := ""
			if withColumn {
				column = ", resources_migrated numeric"
			}
			if err := db.Exec("CREATE TABLE agent_workspaces (project_id integer PRIMARY KEY, state text NOT NULL, version integer NOT NULL DEFAULT 1, legacy_source text" + column + ")").Error; err != nil {
				t.Fatal(err)
			}
			state := `{"agents":[{"id":"main","name":"Preserved agent","role":"main","chats":[{"id":"saved-chat"}],"settings":{"prompt":"Preserved instructions"}}],"activeAgentId":"main","activeChatId":"saved-chat","links":[]}`
			for id := 1; id <= 3; id++ {
				if err := db.Exec("INSERT INTO agent_workspaces(project_id,state,version,legacy_source) VALUES(?,?,?,?)", id, state, 7, "legacy-browser").Error; err != nil {
					t.Fatal(err)
				}
			}
			if withColumn {
				if err := db.Exec("UPDATE agent_workspaces SET resources_migrated = ? WHERE project_id = ?", true, 2).Error; err != nil {
					t.Fatal(err)
				}
				if err := db.Exec("UPDATE agent_workspaces SET resources_migrated = ? WHERE project_id = ?", false, 3).Error; err != nil {
					t.Fatal(err)
				}
			}
			if err := db.AutoMigrate(&models.AgentConversation{}); err != nil {
				t.Fatal(err)
			}
			history := models.AgentConversation{ProjectID: 1, ChatID: "saved-chat", History: `{"messages":[]}`, Version: 4}
			if err := db.Create(&history).Error; err != nil {
				t.Fatal(err)
			}
			sqlDB, _ := db.DB()
			sqlDB.Close()
			// Reopen twice to cover both the upgrade and subsequent normal starts.
			for attempt := 0; attempt < 2; attempt++ {
				store, err := NewStore(path)
				if err != nil {
					t.Fatalf("start %d: %v", attempt, err)
				}
				var rows []models.AgentWorkspace
				if err := store.DB().Order("project_id").Find(&rows).Error; err != nil {
					t.Fatal(err)
				}
				if len(rows) != 3 {
					t.Fatalf("lost workspace rows: %d", len(rows))
				}
				for _, row := range rows {
					var before, after models.AgentWorkspaceState
					if json.Unmarshal([]byte(state), &before) != nil || json.Unmarshal([]byte(row.State), &after) != nil {
						t.Fatal("invalid workspace")
					}
					if !reflect.DeepEqual(before, after) || row.Version != 7 || row.LegacySource != "legacy-browser" {
						t.Fatal("workspace data changed during migration")
					}
					if row.ResourcesMigrated != (withColumn && row.ProjectID == 2) {
						t.Fatalf("wrong migrated flag for project %d", row.ProjectID)
					}
				}
				var saved models.AgentConversation
				if err := store.DB().First(&saved, "project_id = ? AND chat_id = ?", 1, "saved-chat").Error; err != nil {
					t.Fatal(err)
				}
				if saved.History != history.History || saved.Version != 4 {
					t.Fatal("chat history changed during migration")
				}
				var nulls int64
				if err := store.DB().Model(&models.AgentWorkspace{}).Where("resources_migrated IS NULL").Count(&nulls).Error; err != nil || nulls != 0 {
					t.Fatalf("remaining NULLs: %d, %v", nulls, err)
				}
				store.Close()
			}
		})
	}
}
