package prohttp

import (
	"encoding/json"
	"errors"
	"github.com/ArturSaleev/Cavitate/internal/skills"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"

	"github.com/ArturSaleev/Cavitate/app"
	"github.com/ArturSaleev/Cavitate/internal/models"
	"github.com/ArturSaleev/Cavitate/internal/proauth"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type agentProjects struct{ db *gorm.DB }

var errAgentConflict = errors.New("project changed in another window; reload before saving")

func registerAgentProjectRoutes(runtime *app.RuntimeContext, mux *http.ServeMux, auth *proauth.Service) {
	registerProjectTransferRoutes(runtime, mux, auth)
	s := agentProjects{db: runtime.DB}
	base := "/api/pro/ai/projects/{projectID}"
	for pattern, handler := range map[string]http.HandlerFunc{
		"GET " + base + "/file-folders":               s.fileFolders,
		"POST " + base + "/file-folders":              s.fileFolders,
		"PUT " + base + "/file-folders/{folderID}":    s.fileFolders,
		"DELETE " + base + "/file-folders/{folderID}": s.fileFolders,
		"GET " + base + "/workspace":                  s.workspace,
		"PUT " + base + "/workspace":                  s.workspace,
		"GET " + base + "/chats/{chatID}":             s.history,
		"PUT " + base + "/chats/{chatID}":             s.history,
		"POST " + base + "/import-browser":            s.importBrowser,
	} {
		mux.HandleFunc(pattern, proauth.Middleware(auth, "pro:admin", handler))
	}
}

func (s agentProjects) project(w http.ResponseWriter, r *http.Request) (models.Project, bool) {
	id, err := strconv.ParseUint(r.PathValue("projectID"), 10, 32)
	var project models.Project
	if err != nil || id == 0 {
		modelError(w, 400, "invalid project ID")
		return project, false
	}
	err = s.db.WithContext(r.Context()).First(&project, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		modelError(w, 404, "project not found")
		return project, false
	}
	if err != nil {
		modelError(w, 500, "could not load project")
		return project, false
	}
	return project, true
}
func agentProjectError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errAgentConflict):
		modelError(w, 409, err.Error())
	case errors.Is(err, gorm.ErrRecordNotFound):
		modelError(w, 404, "project or chat not found")
	default:
		modelError(w, 500, "could not save project data")
	}
}
func readAgentState(row models.AgentWorkspace) (models.AgentWorkspaceState, error) {
	var state models.AgentWorkspaceState
	err := json.Unmarshal([]byte(row.State), &state)
	return state, err
}
func (s agentProjects) workspace(w http.ResponseWriter, r *http.Request) {
	project, ok := s.project(w, r)
	if !ok {
		return
	}
	if r.Method == http.MethodGet {
		initial := models.InitialAgentWorkspace(project)
		if err := s.db.WithContext(r.Context()).Clauses(clause.OnConflict{DoNothing: true}).Create(&initial).Error; err != nil {
			agentProjectError(w, err)
			return
		}
		var row models.AgentWorkspace
		if err := s.db.WithContext(r.Context()).First(&row, "project_id = ?", project.ID).Error; err != nil {
			agentProjectError(w, err)
			return
		}
		if err := s.migrateAgentResources(r, project, &row); err != nil {
			agentProjectError(w, err)
			return
		}
		state, err := readAgentState(row)
		if err != nil {
			agentProjectError(w, err)
			return
		}
		proauth.WriteJSON(w, 200, map[string]any{"state": state, "version": row.Version, "imported": row.LegacySource != ""})
		return
	}
	var input struct {
		State   models.AgentWorkspaceState `json:"state"`
		Version uint64                     `json:"version"`
	}
	if !readBoundedModelJSON(w, r, &input, 2<<20) {
		return
	}
	if err := models.ValidateAgentWorkspace(input.State); err != nil {
		modelError(w, 400, err.Error())
		return
	}
	if err := s.validateAssignments(r, project.ID, input.State); err != nil {
		modelError(w, 400, err.Error())
		return
	}
	encoded, _ := json.Marshal(input.State)
	err := s.db.WithContext(r.Context()).Transaction(func(tx *gorm.DB) error {
		var previous models.AgentWorkspace
		if err := lockAgentWorkspace(tx, project.ID, &previous); err != nil {
			return err
		}
		old, err := readAgentState(previous)
		if err != nil {
			return err
		}
		oldMain, newMain := "", ""
		for _, agent := range old.Agents {
			if agent.Role == "main" {
				oldMain = agent.ID
			}
		}
		chatIDs := []string{}
		agentIDs := []string{}
		for _, agent := range input.State.Agents {
			agentIDs = append(agentIDs, agent.ID)
			if agent.Role == "main" {
				newMain = agent.ID
			}
			for _, chat := range agent.Chats {
				chatIDs = append(chatIDs, chat.ID)
			}
		}
		for _, a := range old.Agents {
			if !slices.Contains(agentIDs, a.ID) && teamAllowed(tx, project.ID, a.ID) {
				if e := tx.Create(&models.TeamEntry{ProjectID: project.ID, Kind: "revoke", Agent: a.ID}).Error; e != nil {
					return e
				}
			}
		}
		if oldMain != newMain {
			return errAgentConflict
		}
		result := tx.Model(&models.AgentWorkspace{}).Where("project_id = ? AND version = ?", project.ID, input.Version).
			Updates(map[string]any{"state": string(encoded), "version": input.Version + 1})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return errAgentConflict
		}
		if err := tx.Where("project_id = ? AND agent_id NOT IN ?", project.ID, agentIDs).Delete(&models.AgentAPISession{}).Error; err != nil {
			return err
		}
		if err := tx.Where("project_id = ? AND agent_id NOT IN ?", project.ID, agentIDs).Delete(&models.AgentWorkflowRun{}).Error; err != nil {
			return err
		}
		if err := tx.Where("project_id = ? AND agent_id NOT IN ?", project.ID, agentIDs).Delete(&models.WorkflowPluginConnection{}).Error; err != nil {
			return err
		}
		if err := tx.Where("project_id = ? AND agent_id NOT IN ?", project.ID, agentIDs).Delete(&models.AgentWorkflow{}).Error; err != nil {
			return err
		}
		if err := tx.Where("project_id = ? AND agent_id NOT IN ?", project.ID, agentIDs).Delete(&models.AgentSchedule{}).Error; err != nil {
			return err
		}
		if err := tx.Where("project_id = ? AND agent_id NOT IN ?", project.ID, agentIDs).Delete(&models.AgentMemory{}).Error; err != nil {
			return err
		}
		if err := tx.Where("project_id = ? AND agent_id NOT IN ?", project.ID, agentIDs).Delete(&models.AgentDelegation{}).Error; err != nil {
			return err
		}
		if err := tx.Where("project_id = ? AND (agent_id NOT IN ? OR (chat_id <> '' AND chat_id NOT IN ?))", project.ID, agentIDs, chatIDs).Delete(&models.AgentRun{}).Error; err != nil {
			return err
		}
		return tx.Where("project_id = ? AND chat_id NOT IN ?", project.ID, chatIDs).Delete(&models.AgentConversation{}).Error
	})
	if err != nil {
		agentProjectError(w, err)
		return
	}
	proauth.WriteJSON(w, 200, map[string]any{"version": input.Version + 1, "state": input.State})
}

func (s agentProjects) validateAssignments(r *http.Request, projectID uint, state models.AgentWorkspaceState) error {
	previous := map[string]models.AgentSettings{}
	var row models.AgentWorkspace
	if s.db.WithContext(r.Context()).First(&row, "project_id = ?", projectID).Error == nil {
		if old, err := readAgentState(row); err == nil {
			for _, agent := range old.Agents {
				previous[agent.ID] = agent.Settings
			}
		}
	}

	for _, agent := range state.Agents {
		settings := agent.Settings
		prior := previous[agent.ID]
		if settings.ExecutionMode == "workflow" && (settings.WorkflowID != prior.WorkflowID || prior.ExecutionMode != "workflow") {
			var count int64
			if err := s.db.WithContext(r.Context()).Model(&models.AgentWorkflow{}).Where("id = ? AND project_id = ? AND agent_id = ?", settings.WorkflowID, projectID, agent.ID).Count(&count).Error; err != nil || count != 1 {
				return errors.New("selected workflow is unavailable or belongs to another agent")
			}
		}
		settings.SkillIDs = newAgentSelections(settings.SkillIDs, prior.SkillIDs)
		settings.CLIIDs = newAgentSelections(settings.CLIIDs, prior.CLIIDs)
		settings.MCPIDs = newAgentSelections(settings.MCPIDs, prior.MCPIDs)
		settings.FileFolderIDs = newAgentSelections(settings.FileFolderIDs, prior.FileFolderIDs)
		settings.RAGIDs = newAgentSelections(settings.RAGIDs, prior.RAGIDs)
		if settings.CLIWorkdirMode != "" && settings.CLIWorkdirMode != "all" && settings.CLIWorkdirMode != "restricted" {
			return errors.New("invalid agent CLI folder mode")
		}
		if len(settings.CLIAllowedDirectories) > 128 {
			return errors.New("too many CLI folders")
		}
		for _, path := range settings.CLIAllowedDirectories {
			if len(path) > 4096 || !filepath.IsAbs(path) {
				return errors.New("CLI folders must be absolute paths on this host")
			}
		}
		for _, check := range []struct {
			model  any
			query  string
			args   []any
			length int
		}{
			{&skills.Skill{}, "id IN ?", []any{settings.SkillIDs}, len(settings.SkillIDs)},
			{&models.CLI{}, "id IN ? AND is_enabled = ?", []any{settings.CLIIDs, true}, len(settings.CLIIDs)},
			{&models.ProjectFileFolder{}, "project_id = ? AND id IN ?", []any{projectID, settings.FileFolderIDs}, len(settings.FileFolderIDs)},
			{&models.MCPServer{}, "project_id = ? AND id IN ?", []any{projectID, settings.MCPIDs}, len(settings.MCPIDs)},
			{&models.RAGCollection{}, "collection_id IN ? AND service_mode IN ?", []any{settings.RAGIDs, []string{"", models.RAGServiceModeBleveOnly, models.RAGServiceModeDual}}, len(settings.RAGIDs)},
		} {
			if check.length == 0 {
				continue
			}
			var count int64
			if err := s.db.WithContext(r.Context()).Model(check.model).Where(check.query, check.args...).Count(&count).Error; err != nil || int(count) != check.length {
				return errors.New("resource is unavailable or belongs to another project")
			}
		}
	}
	return nil
}

func hasAgentChat(state models.AgentWorkspaceState, chatID string) bool {
	for _, agent := range state.Agents {
		for _, chat := range agent.Chats {
			if chat.ID == chatID {
				return true
			}
		}
	}
	return false
}
func validateAgentHistory(history json.RawMessage) bool {
	var data struct {
		Messages []json.RawMessage `json:"messages"`
	}
	return json.Unmarshal(history, &data) == nil && data.Messages != nil && len(data.Messages) <= 10000
}
func (s agentProjects) history(w http.ResponseWriter, r *http.Request) {
	project, ok := s.project(w, r)
	if !ok {
		return
	}
	chatID := r.PathValue("chatID")
	var input struct {
		History json.RawMessage `json:"history"`
		Version uint64          `json:"version"`
	}
	if r.Method == http.MethodPut {
		if !readBoundedModelJSON(w, r, &input, 16<<20) {
			return
		}
		if !validateAgentHistory(input.History) {
			modelError(w, 400, "invalid conversation history")
			return
		}
	}
	var output models.AgentConversation
	err := s.db.WithContext(r.Context()).Transaction(func(tx *gorm.DB) error {
		var row models.AgentWorkspace
		if err := tx.First(&row, "project_id = ?", project.ID).Error; err != nil {
			return err
		}
		state, err := readAgentState(row)
		if err != nil {
			return err
		}
		if !hasAgentChat(state, chatID) {
			return gorm.ErrRecordNotFound
		}
		err = tx.First(&output, "project_id = ? AND chat_id = ?", project.ID, chatID).Error
		if r.Method == http.MethodGet {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				output = models.AgentConversation{History: `{"messages":[]}`}
				return nil
			}
			return err
		}
		if errors.Is(err, gorm.ErrRecordNotFound) && input.Version == 0 {
			output = models.AgentConversation{ProjectID: project.ID, ChatID: chatID, History: string(input.History), Version: 1}
			return tx.Create(&output).Error
		}
		if err != nil {
			return err
		}
		result := tx.Model(&models.AgentConversation{}).Where("project_id = ? AND chat_id = ? AND version = ?", project.ID, chatID, input.Version).
			Updates(map[string]any{"history": string(input.History), "version": input.Version + 1})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return errAgentConflict
		}
		output.Version = input.Version + 1
		return nil
	})
	if err != nil {
		agentProjectError(w, err)
		return
	}
	if r.Method == http.MethodGet {
		proauth.WriteJSON(w, 200, map[string]any{"history": json.RawMessage(output.History), "version": output.Version})
		return
	}
	proauth.WriteJSON(w, 200, map[string]any{"version": output.Version})
}

func (s agentProjects) importBrowser(w http.ResponseWriter, r *http.Request) {
	project, ok := s.project(w, r)
	if !ok {
		return
	}
	var input struct {
		State     models.AgentWorkspaceState `json:"state"`
		Histories map[string]json.RawMessage `json:"histories"`
		Source    string                     `json:"source"`
		Version   uint64                     `json:"version"`
	}
	if !readBoundedModelJSON(w, r, &input, 16<<20) {
		return
	}
	if input.Source == "" || len(input.Source) > 128 || models.ValidateAgentWorkspace(input.State) != nil {
		modelError(w, 400, "invalid browser import")
		return
	}
	for id, history := range input.Histories {
		if !hasAgentChat(input.State, id) || !validateAgentHistory(history) {
			modelError(w, 400, "invalid imported chat history")
			return
		}
	}
	if err := s.validateAssignments(r, project.ID, input.State); err != nil {
		modelError(w, 400, err.Error())
		return
	}
	encoded, _ := json.Marshal(input.State)
	err := s.db.WithContext(r.Context()).Transaction(func(tx *gorm.DB) error {
		var row models.AgentWorkspace
		if err := tx.First(&row, "project_id = ?", project.ID).Error; err != nil {
			return err
		}
		if row.LegacySource == input.Source {
			return nil
		}
		current, err := readAgentState(row)
		if err != nil {
			return err
		}
		if len(current.Agents) != 1 || len(current.Agents[0].Chats) != 1 || len(current.Links) != 0 {
			return errAgentConflict
		}
		settings := current.Agents[0].Settings
		if settings.Prompt != project.Prompt || settings.Soul != "" || len(settings.SkillIDs)+len(settings.CLIIDs)+len(settings.MCPIDs)+len(settings.RAGIDs)+len(settings.FileFolderIDs) != 0 {
			return errAgentConflict
		}
		var count int64
		if err := tx.Model(&models.AgentConversation{}).Where("project_id = ?", project.ID).Count(&count).Error; err != nil {
			return err
		}
		if count != 0 {
			return errAgentConflict
		}
		result := tx.Model(&models.AgentWorkspace{}).Where("project_id = ? AND version = ?", project.ID, input.Version).
			Updates(map[string]any{"state": string(encoded), "version": input.Version + 1, "legacy_source": input.Source})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return errAgentConflict
		}
		for id, history := range input.Histories {
			if err := tx.Create(&models.AgentConversation{ProjectID: project.ID, ChatID: id, History: string(history), Version: 1}).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		agentProjectError(w, err)
		return
	}
	proauth.WriteJSON(w, 200, map[string]bool{"imported": true})
}

func newAgentSelections[T comparable](selected, previous []T) []T {
	known := make(map[T]bool, len(previous))
	for _, id := range previous {
		known[id] = true
	}
	result := []T{}
	for _, id := range selected {
		if !known[id] {
			result = append(result, id)
		}
	}
	return result
}

// Adopt the legacy project configuration once. Later project changes do not grant
// resources to an agent implicitly; each agent owns its explicit selections.
func (s agentProjects) migrateAgentResources(r *http.Request, project models.Project, row *models.AgentWorkspace) error {
	if row.ResourcesMigrated {
		return nil
	}
	state, err := readAgentState(*row)
	if err != nil {
		return err
	}
	for i := range state.Agents {
		a := &state.Agents[i]
		if a.Role != "main" {
			continue
		}
		var skillIDs []string
		var cliIDs, mcpIDs []uint
		var ragIDs []string
		db := s.db.WithContext(r.Context())
		for _, q := range []struct{ run func() error }{
			{func() error {
				return db.Model(&skills.Binding{}).Where("project_id = ?", project.ID).Pluck("skill_id", &skillIDs).Error
			}},
			{func() error {
				return db.Model(&models.ProjectCLI{}).Where("project_id = ?", project.ID).Pluck("cli_id", &cliIDs).Error
			}},
			{func() error {
				return db.Model(&models.MCPServer{}).Where("project_id = ?", project.ID).Pluck("id", &mcpIDs).Error
			}},
			{func() error {
				return db.Model(&models.RAGCollection{}).Joins("JOIN project_rag_collections AS p ON p.rag_collection_id = rag_collections.id").Where("p.project_id = ? AND rag_collections.service_mode IN ?", project.ID, []string{"", models.RAGServiceModeBleveOnly, models.RAGServiceModeDual}).Pluck("collection_id", &ragIDs).Error
			}},
		} {
			if err := q.run(); err != nil {
				return err
			}
		}
		a.Settings.SkillIDs = append(a.Settings.SkillIDs, newAgentSelections(skillIDs, a.Settings.SkillIDs)...)
		a.Settings.CLIIDs = append(a.Settings.CLIIDs, newAgentSelections(cliIDs, a.Settings.CLIIDs)...)
		a.Settings.MCPIDs = append(a.Settings.MCPIDs, newAgentSelections(mcpIDs, a.Settings.MCPIDs)...)
		a.Settings.RAGIDs = append(a.Settings.RAGIDs, newAgentSelections(ragIDs, a.Settings.RAGIDs)...)
		if a.Settings.CLIWorkdirMode == "" {
			a.Settings.CLIWorkdirMode = project.CLIWorkdirMode
			a.Settings.CLIAllowedDirectories = project.CLIAllowedDirectories
			if a.Settings.CLIWorkdirMode == "" {
				a.Settings.CLIWorkdirMode = "restricted"
				if len(a.Settings.CLIAllowedDirectories) == 0 && project.RootPath != "" {
					a.Settings.CLIAllowedDirectories = []string{project.RootPath}
				}
			}
		}
	}
	encoded, err := json.Marshal(state)
	if err != nil {
		return err
	}
	nextVersion := row.Version
	if string(encoded) != row.State {
		nextVersion++
	}
	result := s.db.WithContext(r.Context()).Model(&models.AgentWorkspace{}).Where("project_id = ? AND version = ? AND resources_migrated = ?", project.ID, row.Version, false).Updates(map[string]any{"state": string(encoded), "version": nextVersion, "resources_migrated": true})
	if result.Error != nil {
		return result.Error
	}
	return s.db.WithContext(r.Context()).First(row, "project_id = ?", project.ID).Error
}
