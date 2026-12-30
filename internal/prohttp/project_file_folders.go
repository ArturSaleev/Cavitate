package prohttp

import (
	"errors"
	"net/http"
	"regexp"
	"strings"

	"github.com/ArturSaleev/Cavitate/internal/agentfiles"
	"github.com/ArturSaleev/Cavitate/internal/models"
	"github.com/ArturSaleev/Cavitate/internal/proauth"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const maxProjectFileFolders = 64

var fileFolderAlias = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,59}$`)

func (s agentProjects) fileFolders(w http.ResponseWriter, r *http.Request) {
	project, ok := s.project(w, r)
	if !ok {
		return
	}
	db := s.db.WithContext(r.Context())
	w.Header().Set("Cache-Control", "no-store")
	switch r.Method {
	case http.MethodGet:
		folders := []models.ProjectFileFolder{}
		if err := db.Where("project_id = ?", project.ID).Order("alias").Find(&folders).Error; err != nil {
			modelError(w, 500, "could not load project folders")
			return
		}
		proauth.WriteJSON(w, 200, folders)
	case http.MethodPost:
		var input struct {
			Alias      string `json:"alias"`
			Path       string `json:"path"`
			CanEdit    bool   `json:"can_edit"`
			CanCreate  bool   `json:"can_create"`
			LSPEnabled bool   `json:"lsp_enabled"`
		}
		if !readBoundedModelJSON(w, r, &input, 16<<10) {
			return
		}
		input.Alias = strings.TrimSpace(input.Alias)
		if !fileFolderAlias.MatchString(input.Alias) {
			modelError(w, 400, "use 1–60 lowercase letters, digits, hyphens or underscores for the folder name")
			return
		}
		dir, err := agentfiles.CanonicalDirectory(strings.TrimSpace(input.Path))
		if err != nil {
			modelError(w, 400, err.Error())
			return
		}
		folder := models.ProjectFileFolder{
			ID: uuid.NewString(), ProjectID: project.ID, Alias: input.Alias, Path: dir, CanCreate: input.CanCreate, CanEdit: input.CanEdit, LSPEnabled: input.LSPEnabled,
		}
		var count, inserted int64
		err = db.Transaction(func(tx *gorm.DB) error {
			var workspace models.AgentWorkspace
			if err := lockAgentWorkspace(tx, project.ID, &workspace); err != nil {
				return err
			}
			if err := tx.Model(&models.ProjectFileFolder{}).Where("project_id = ?", project.ID).Count(&count).Error; err != nil {
				return err
			}
			if count >= maxProjectFileFolders {
				return nil
			}
			result := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&folder)
			inserted = result.RowsAffected
			return result.Error
		})
		switch {
		case errors.Is(err, gorm.ErrRecordNotFound):
			modelError(w, 404, "project workspace not found")
		case err != nil:
			modelError(w, 500, "could not add folder")
		case count >= maxProjectFileFolders:
			modelError(w, 409, "project has reached the folder limit")
		case inserted == 0:
			modelError(w, 409, "folder name is already used in this project")
		default:
			proauth.WriteJSON(w, 201, folder)
		}
	case http.MethodPut:
		var input struct {
			Enabled *bool `json:"lsp_enabled"`
			CanEdit *bool `json:"can_edit"`
		}
		if !readBoundedModelJSON(w, r, &input, 4096) {
			return
		}
		if input.Enabled == nil && input.CanEdit == nil {
			modelError(w, 400, "lsp_enabled or can_edit is required")
			return
		}
		updates := map[string]any{}
		if input.Enabled != nil {
			updates["lsp_enabled"] = *input.Enabled
		}
		if input.CanEdit != nil {
			updates["can_edit"] = *input.CanEdit
		}
		result := db.Model(&models.ProjectFileFolder{}).Where("project_id = ? AND id = ?", project.ID, r.PathValue("folderID")).Updates(updates)
		switch {
		case result.Error != nil:
			modelError(w, 500, "could not update code analysis setting")
		case result.RowsAffected == 0:
			modelError(w, 404, "project folder not found")
		default:
			proauth.WriteJSON(w, 200, map[string]bool{"ok": true})
		}
	case http.MethodDelete:
		result := db.Where("project_id = ? AND id = ?", project.ID, r.PathValue("folderID")).Delete(&models.ProjectFileFolder{})
		switch {
		case result.Error != nil:
			modelError(w, 500, "could not remove folder access")
		case result.RowsAffected == 0:
			modelError(w, 404, "project folder not found")
		default:
			proauth.WriteJSON(w, 200, map[string]bool{"ok": true})
		}
	}
}
