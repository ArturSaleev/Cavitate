package prohttp

import (
	_ "embed"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/ArturSaleev/Cavitate/internal/models"
	"github.com/ArturSaleev/Cavitate/internal/proauth"
	"github.com/google/uuid"
	"gorm.io/gorm/clause"
)

//go:embed workflow_plugin_catalog.json
var workflowPluginCatalog []byte

type workflowPluginEntry struct {
	ID          string            `json:"id"`
	Name        string            `json:"name"`
	Description map[string]string `json:"description"`
	Installed   bool              `json:"installed"`
}

type workflowPluginCredentials struct {
	WebhookStatus string `json:"webhookStatus,omitempty"`
	WebhookURL    string `json:"webhookURL,omitempty"`
	Token         string `json:"token,omitempty"`
	Secret        string `json:"secret,omitempty"`
	Endpoint      string `json:"endpoint,omitempty"`
}

var pluginWebhookSecret = regexp.MustCompile(`^[A-Za-z0-9_-]{32,256}$`)

func (s modelConnections) registerWorkflowPluginRoutes(mux *http.ServeMux, auth *proauth.Service, base string) {
	mux.HandleFunc("POST "+base+"/plugins/{connectionID}/telegram", s.telegramConnectionWorkflow)
	for pattern, handler := range map[string]http.HandlerFunc{
		"GET " + modelRoute + "plugins":                                s.workflowPluginMarket,
		"POST " + modelRoute + "plugins/{pluginID}":                    s.workflowPluginMarket,
		"GET " + base + "/plugins/{connectionID}/telegram-access":      s.manageTelegramAccess,
		"POST " + base + "/plugins/{connectionID}/telegram-access":     s.manageTelegramAccess,
		"GET " + base + "/plugins/{connectionID}/telegram-diagnostics": s.telegramDiagnostics,
		"GET " + base + "/plugins":                                     s.agentWorkflowPlugins,
		"POST " + base + "/plugins":                                    s.agentWorkflowPlugins,
		"PUT " + base + "/plugins/{connectionID}":                      s.agentWorkflowPlugins,
		"DELETE " + base + "/plugins/{connectionID}":                   s.agentWorkflowPlugins,
	} {
		mux.HandleFunc(pattern, proauth.Middleware(auth, "pro:admin", handler))
	}
}

func (s modelConnections) workflowPluginMarket(w http.ResponseWriter, r *http.Request) {
	var catalog []workflowPluginEntry
	if err := json.Unmarshal(workflowPluginCatalog, &catalog); err != nil {
		workflowError(w, err)
		return
	}
	if r.Method == http.MethodPost {
		for _, entry := range catalog {
			if entry.ID != r.PathValue("pluginID") {
				continue
			}
			if err := s.db.WithContext(r.Context()).Clauses(clause.OnConflict{DoNothing: true}).Create(&models.WorkflowPluginInstallation{ID: entry.ID}).Error; err != nil {
				workflowError(w, err)
				return
			}
			proauth.WriteJSON(w, 200, map[string]bool{"ok": true})
			return
		}
		modelError(w, 404, "plugin not in catalog")
		return
	}
	var installed []models.WorkflowPluginInstallation
	if err := s.db.WithContext(r.Context()).Find(&installed).Error; err != nil {
		workflowError(w, err)
		return
	}
	for i := range catalog {
		for _, item := range installed {
			if item.ID == catalog[i].ID {
				catalog[i].Installed = true
				break
			}
		}
	}
	proauth.WriteJSON(w, 200, catalog)
}

func (s modelConnections) agentWorkflowPlugins(w http.ResponseWriter, r *http.Request) {
	project, agent, ok := s.requestedAgent(w, r)
	if !ok {
		return
	}
	db := s.db.WithContext(r.Context())
	owned := db.Where("project_id = ? AND agent_id = ?", project.ID, agent.ID)
	if r.Method == http.MethodGet {
		result := struct {
			Connections []workflowPluginView `json:"connections"`
			Presets     []workflowPluginView `json:"presets"`
		}{}
		var connections, presets []models.WorkflowPluginConnection
		if err := owned.Order("name, id").Find(&connections).Error; err != nil {
			workflowError(w, err)
			return
		}
		if err := db.Where("project_id = 0 AND agent_id = ''").Order("name, id").Find(&presets).Error; err != nil {
			workflowError(w, err)
			return
		}
		for _, row := range connections {
			result.Connections = append(result.Connections, s.pluginView(row))
		}
		for _, row := range presets {
			result.Presets = append(result.Presets, s.pluginView(row))
		}
		if result.Connections == nil {
			result.Connections = []workflowPluginView{}
		}
		if result.Presets == nil {
			result.Presets = []workflowPluginView{}
		}
		proauth.WriteJSON(w, 200, result)
		return
	}
	if r.Method == http.MethodDelete {
		removed := owned.Where("id = ?", r.PathValue("connectionID")).Delete(&models.WorkflowPluginConnection{})
		if err := removed.Error; err != nil {
			workflowError(w, err)
			return
		}
		if removed.RowsAffected == 0 {
			modelError(w, 404, "connection not found")
			return
		}
		if err := db.Where("project_id=? AND connection_id=?", project.ID, r.PathValue("connectionID")).Delete(&models.TelegramAccess{}).Error; err != nil {
			workflowError(w, err)
			return
		}
		if err := db.Where("project_id = ? AND connection_id = ?", project.ID, r.PathValue("connectionID")).Delete(&models.TelegramReceipt{}).Error; err != nil {
			workflowError(w, err)
			return
		}
		proauth.WriteJSON(w, 200, map[string]bool{"ok": true})
		return
	}
	var input struct {
		workflowPluginCredentials
		Plugin   string `json:"plugin"`
		Name     string `json:"name"`
		PresetID string `json:"presetId"`
		SaveFrom string `json:"saveFrom"`
	}
	if !readBoundedModelJSON(w, r, &input, 16<<10) {
		return
	}
	input.Name = strings.TrimSpace(input.Name)
	if input.Name == "" || len(input.Name) > 128 {
		modelError(w, 400, "invalid connection name")
		return
	}
	row := models.WorkflowPluginConnection{ID: uuid.NewString(), ProjectID: project.ID, AgentID: agent.ID, Plugin: input.Plugin}
	switch {
	case r.Method == http.MethodPut:
		row = models.WorkflowPluginConnection{}
		if err := owned.Take(&row, "id = ?", r.PathValue("connectionID")).Error; err != nil {
			workflowError(w, err)
			return
		}
	case input.SaveFrom != "":
		var source models.WorkflowPluginConnection
		if err := owned.Take(&source, "id = ?", input.SaveFrom).Error; err != nil {
			workflowError(w, err)
			return
		}
		row.ProjectID, row.AgentID, row.Plugin, row.Credentials = 0, "", source.Plugin, source.Credentials
	case input.PresetID != "":
		var source models.WorkflowPluginConnection
		if err := db.Take(&source, "id = ? AND project_id = 0 AND agent_id = ''", input.PresetID).Error; err != nil {
			workflowError(w, err)
			return
		}
		row.Plugin, row.Credentials = source.Plugin, source.Credentials
	}
	row.Name = input.Name
	if err := db.Take(&models.WorkflowPluginInstallation{}, "id = ?", row.Plugin).Error; err != nil {
		workflowError(w, err)
		return
	}
	if row.Credentials == "" || input.workflowPluginCredentials != (workflowPluginCredentials{}) {
		var config workflowPluginCredentials
		if row.Credentials != "" {
			raw, err := s.decryptAPIKey(row.Credentials)
			if err != nil || json.Unmarshal([]byte(raw), &config) != nil {
				modelError(w, 500, "could not unlock plugin settings")
				return
			}
		}
		if input.Token != "" {
			config.Token = strings.TrimSpace(input.Token)
		}
		if input.Secret != "" {
			config.Secret = strings.TrimSpace(input.Secret)
		}
		if input.Endpoint != "" {
			config.Endpoint = strings.TrimSpace(input.Endpoint)
		}
		switch row.Plugin {
		case "telegram":
			if config.Secret == "" {
				config.Secret = oauthRandom()
			}
			if !telegramBotToken.MatchString(config.Token) || !pluginWebhookSecret.MatchString(config.Secret) {
				modelError(w, 400, "a Telegram token and a 32–256 character webhook secret are required")
				return
			}
		case "http":
			endpoint, err := url.Parse(config.Endpoint)
			if err != nil || endpoint.Host == "" || (endpoint.Scheme != "http" && endpoint.Scheme != "https") {
				modelError(w, 400, "a valid HTTP or HTTPS endpoint is required")
				return
			}
		}
		raw, _ := json.Marshal(config)
		var err error
		row.Credentials, err = s.encryptAPIKey(string(raw))
		if err != nil {
			workflowError(w, err)
			return
		}
	}
	if row.Plugin == "telegram" && row.ProjectID != 0 {
		duplicate, err := s.telegramBotAlreadyConnected(r, &row)
		if err != nil {
			workflowError(w, err)
			return
		}
		if duplicate {
			modelError(w, 409, "this Telegram bot already has a Cavitate connection; use a different bot token")
			return
		}
	}
	if r.Method == http.MethodPut {
		result := s.db.WithContext(r.Context()).Model(&models.WorkflowPluginConnection{}).Where("id = ? AND project_id = ? AND agent_id = ?", row.ID, project.ID, agent.ID).
			Updates(map[string]any{"name": row.Name, "credentials": row.Credentials})
		if result.Error != nil {
			workflowError(w, result.Error)
			return
		}
		if result.RowsAffected != 1 {
			modelError(w, 404, "connection not found")
			return
		}
	} else if err := db.Create(&row).Error; err != nil {
		workflowError(w, err)
		return
	}
	if row.Plugin == "telegram" && row.ProjectID != 0 {
		if err := s.registerTelegramWebhook(r, &row); err != nil {
			workflowError(w, err)
			return
		}
	}
	proauth.WriteJSON(w, 200, s.pluginView(row))
}

func (s modelConnections) workflowPluginConnection(r *http.Request, projectID uint, agentID, id string) (models.WorkflowPluginConnection, workflowPluginCredentials, error) {
	var row models.WorkflowPluginConnection
	var config workflowPluginCredentials
	err := s.db.WithContext(r.Context()).Take(&row, "id = ? AND project_id = ? AND agent_id = ?", id, projectID, agentID).Error
	if err != nil {
		return row, config, err
	}
	raw, err := s.decryptAPIKey(row.Credentials)
	if err == nil {
		err = json.Unmarshal([]byte(raw), &config)
	}
	return row, config, err
}
