package prohttp

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/ArturSaleev/Cavitate/internal/models"
)

type workflowPluginView struct {
	models.WorkflowPluginConnection
	WebhookStatus string `json:"webhookStatus,omitempty"`
	WebhookURL    string `json:"webhookURL,omitempty"`
}

func (s modelConnections) pluginView(row models.WorkflowPluginConnection) workflowPluginView {
	view := workflowPluginView{WorkflowPluginConnection: row}
	if row.Plugin == "telegram" && row.ProjectID != 0 {
		raw, err := s.decryptAPIKey(row.Credentials)
		var config workflowPluginCredentials
		if err == nil && json.Unmarshal([]byte(raw), &config) == nil {
			view.WebhookStatus = config.WebhookStatus
			view.WebhookURL = config.WebhookURL
		}
		if view.WebhookStatus == "" {
			view.WebhookStatus = "pending"
		}
	}
	return view
}

func telegramPublicOrigin(r *http.Request) string {
	origin := strings.TrimRight(strings.TrimSpace(os.Getenv("CAVITATE_PUBLIC_URL")), "/")
	if origin == "" {
		scheme := "http"
		if r.TLS != nil {
			scheme = "https"
		}
		host := r.Host
		// Forwarded headers are accepted from a local/private reverse proxy only.
		remote, _, _ := net.SplitHostPort(r.RemoteAddr)
		ip := net.ParseIP(remote)
		if ip != nil && (ip.IsLoopback() || ip.IsPrivate()) {
			if value := r.Header.Get("X-Forwarded-Proto"); value != "" {
				scheme = value
			}
			if value := r.Header.Get("X-Forwarded-Host"); value != "" {
				host = value
			}
		}
		origin = scheme + "://" + host
	}
	u, err := url.Parse(origin)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	ip := net.ParseIP(host)
	if host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") || (ip != nil && (ip.IsLoopback() || ip.IsPrivate() || ip.IsUnspecified() || ip.IsLinkLocalUnicast())) {
		return ""
	}
	if port := u.Port(); port != "" && port != "443" && port != "80" && port != "88" && port != "8443" {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

// Register only after the encrypted connection is durable. Never return provider
// errors verbatim: their URLs and response bodies may contain the bot token.
func (s modelConnections) registerTelegramWebhook(r *http.Request, row *models.WorkflowPluginConnection) error {
	raw, err := s.decryptAPIKey(row.Credentials)
	if err != nil {
		return err
	}
	var config workflowPluginCredentials
	if err = json.Unmarshal([]byte(raw), &config); err != nil {
		return err
	}
	origin := telegramPublicOrigin(r)
	if s.funnels != nil {
		if managed := s.funnels.origin(row.ProjectID); managed != "" {
			origin = managed
		}
	}
	config.WebhookURL = ""
	config.WebhookStatus = "requires_https"
	if !telegramBotToken.MatchString(config.Token) || !pluginWebhookSecret.MatchString(config.Secret) {
		config.WebhookStatus = "requires_token"
	} else if origin != "" {
		config.WebhookURL = origin + modelRoute + "projects/" + strconv.FormatUint(uint64(row.ProjectID), 10) + "/agents/" + url.PathEscape(row.AgentID) + "/plugins/" + url.PathEscape(row.ID) + "/telegram"
		config.WebhookStatus = s.setTelegramWebhook(r.Context(), config)
	}
	rawBytes, err := json.Marshal(config)
	if err != nil {
		return err
	}
	row.Credentials, err = s.encryptAPIKey(string(rawBytes))
	if err != nil {
		return err
	}
	return s.db.WithContext(r.Context()).Model(&models.WorkflowPluginConnection{}).Where("id = ?", row.ID).Update("credentials", row.Credentials).Error
}

func (s modelConnections) setTelegramWebhook(ctx context.Context, config workflowPluginCredentials) string {
	payload, _ := json.Marshal(map[string]any{"url": config.WebhookURL, "secret_token": config.Secret, "allowed_updates": []string{"message"}})
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.telegram.org/bot"+config.Token+"/setWebhook", bytes.NewReader(payload))
	if err != nil {
		return "failed"
	}
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	if s.client != nil {
		client.Transport = s.client.Transport
	}
	response, err := client.Do(req)
	if err != nil {
		return "failed"
	}
	defer response.Body.Close()
	var result struct {
		OK bool `json:"ok"`
	}
	if response.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(response.Body, 64<<10)).Decode(&result) != nil || !result.OK {
		return "failed"
	}
	return "registered"
}

// The stable connection URL does not depend on which workflow is later chosen.
// A connection must be selected as the trigger of exactly one saved workflow.
func (s modelConnections) telegramConnectionWorkflow(w http.ResponseWriter, r *http.Request) {
	s.telegramAgentChannel(w, r)
}

func (s modelConnections) telegramBotAlreadyConnected(r *http.Request, row *models.WorkflowPluginConnection) (bool, error) {
	raw, err := s.decryptAPIKey(row.Credentials)
	if err != nil {
		return false, err
	}
	var selected workflowPluginCredentials
	if err = json.Unmarshal([]byte(raw), &selected); err != nil {
		return false, err
	}
	if selected.Token == "" {
		return false, nil
	}
	var rows []models.WorkflowPluginConnection
	if err = s.db.WithContext(r.Context()).Where("plugin = ? AND project_id <> 0 AND id <> ?", "telegram", row.ID).Find(&rows).Error; err != nil {
		return false, err
	}
	for _, other := range rows {
		raw, err := s.decryptAPIKey(other.Credentials)
		if err != nil {
			return false, err
		}
		var config workflowPluginCredentials
		if err = json.Unmarshal([]byte(raw), &config); err != nil {
			return false, err
		}
		if config.Token == selected.Token {
			return true, nil
		}
	}
	return false, nil
}
