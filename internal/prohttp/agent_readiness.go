package prohttp

import (
	"net/http"
	"strconv"

	"github.com/ArturSaleev/Cavitate/internal/agentfiles"
	"github.com/ArturSaleev/Cavitate/internal/models"
	"github.com/ArturSaleev/Cavitate/internal/proauth"
)

// Readiness checks local configuration only. It does not call the provider or
// assert that remote credentials, rate limits or model availability are valid.
func (s modelConnections) agentReadiness(w http.ResponseWriter, r *http.Request) {
	project, agent, ok := s.requestedAgent(w, r)
	if !ok {
		return
	}
	issues := []string{}
	if project.IsPaused || project.IdentityVerification {
		issues = append(issues, "project_unavailable")
	}
	if agent.Settings.ExecutionMode == "workflow" {
		var count int64
		if agent.Settings.WorkflowID == "" || s.db.WithContext(r.Context()).Model(&models.AgentWorkflow{}).Where("id = ? AND project_id = ? AND agent_id = ?", agent.Settings.WorkflowID, project.ID, agent.ID).Count(&count).Error != nil || count == 0 {
			issues = append(issues, "workflow_not_configured")
		}
	}
	if agent.Settings.APIConnection == "" || agent.Settings.APIModel == "" {
		issues = append(issues, "model_not_configured")
	} else {
		id, err := strconv.ParseUint(agent.Settings.APIConnection, 10, 64)
		var count int64
		if err != nil || s.db.WithContext(r.Context()).Model(&ModelConnection{}).Where("id = ?", id).Count(&count).Error != nil || count == 0 {
			issues = append(issues, "model_connection_missing")
		}
	}
	var folders []models.ProjectFileFolder
	if len(agent.Settings.FileFolderIDs) > 0 {
		if s.db.WithContext(r.Context()).Where("project_id = ? AND id IN ?", project.ID, agent.Settings.FileFolderIDs).Find(&folders).Error != nil || len(folders) != len(agent.Settings.FileFolderIDs) {
			issues = append(issues, "folder_unavailable")
		} else {
			for _, folder := range folders {
				root, err := agentfiles.Open(folder.Path)
				if err != nil {
					issues = append(issues, "folder_unavailable")
					break
				}
				root.Close()
			}
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	proauth.WriteJSON(w, 200, map[string]any{"configured": len(issues) == 0, "issues": issues, "providerChecked": false, "connection": agent.Settings.APIConnection, "model": agent.Settings.APIModel})
}
