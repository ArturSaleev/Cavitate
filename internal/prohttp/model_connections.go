package prohttp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/ArturSaleev/Cavitate/app"
	"github.com/ArturSaleev/Cavitate/internal/models"
	"github.com/ArturSaleev/Cavitate/internal/proauth"
	"gorm.io/gorm"
)

const modelRoute = "/api/pro/ai/"

type ModelConnection struct {
	ID       uint   `json:"id"`
	Name     string `json:"name"`
	BaseURL  string `json:"base_url"`
	Provider string `json:"provider,omitempty"`
	APIKey   string `json:"-"`
}

type modelConnections struct {
	packTransport http.RoundTripper
	runtime       *app.RuntimeContext
	dataRoot      string
	db            *gorm.DB
	client        *http.Client
	funnels       *projectFunnels
	oauth         *modelOAuth
}

func registerModelConnectionRoutes(runtime *app.RuntimeContext, mux *http.ServeMux, auth *proauth.Service) {
	service := modelConnections{
		runtime:  runtime,
		dataRoot: runtime.DataRoot,
		db:       runtime.DB,
		client: &http.Client{
			Timeout:       5 * time.Minute,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		oauth: &modelOAuth{
			flows:           make(map[string]modelOAuthFlow),
			tokenURL:        "https://auth.openai.com/oauth/token",
			apiURL:          "https://chatgpt.com/backend-api/codex",
			listenCallbacks: true,
		},
	}
	service.funnels = &projectFunnels{api: service, run: runTailscale, servers: map[uint]funnelServer{}}
	service.funnels.api.funnels = service.funnels
	service.funnels.register(mux, auth)
	service.registerAgentAPIRoutes(mux, auth)
	if runtime.RegisterBackground != nil {
		runtime.RegisterBackground(service.runAgentTasks)
		runtime.RegisterBackground(service.runAgentSchedules)
		runtime.RegisterBackground(service.funnels.background)
	}
	// Connections can target private addresses and are shared by administrators.
	// Restrict setup and use to administrators until per-user policies exist.
	for pattern, handler := range map[string]http.HandlerFunc{
		"GET " + modelRoute + "connections":                   service.list,
		"POST " + modelRoute + "connections":                  service.create,
		"DELETE " + modelRoute + "connections/{id}":           service.remove,
		"GET " + modelRoute + "connections/{id}/models":       service.models,
		"GET " + modelRoute + "connections/{id}/image-models": service.imageModels,
		"POST " + modelRoute + "connections/{id}/chat":        service.chat,
		"POST " + modelRoute + "attachments/extract":          service.extractChatAttachment,
		"POST " + modelRoute + "oauth/start":                  service.startOAuth,
		"GET " + modelRoute + "oauth/status":                  service.oauthStatus,
		"POST " + modelRoute + "oauth/callback":               service.oauthCallback,
	} {
		mux.HandleFunc(pattern, proauth.Middleware(auth, "pro:admin", handler))
	}
}

func modelBaseURL(value string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(value))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" ||
		u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return "", errors.New("enter an HTTP(S) API base URL without credentials, query or fragment")
	}
	return strings.TrimRight(u.String(), "/"), nil
}

// Select the native protocol by connection, never by model name. Other
// OpenAI-compatible services retain Chat Completions (including Google).
func connectionUsesResponses(connection ModelConnection) bool {
	if connection.Provider != "" {
		return connection.Provider == codexProvider || connection.Provider == "xai"
	}
	u, err := url.Parse(connection.BaseURL)
	return err == nil && u.Scheme == "https" && strings.EqualFold(u.Hostname(), "api.openai.com") && strings.TrimRight(u.Path, "/") == "/v1"
}

func modelError(w http.ResponseWriter, status int, message string) {
	proauth.WriteJSON(w, status, map[string]string{"error": message})
}

func readModelJSON(w http.ResponseWriter, r *http.Request, data any) bool {
	return readBoundedModelJSON(w, r, data, 1<<20)
}

func readBoundedModelJSON(w http.ResponseWriter, r *http.Request, data any, limit int64) bool {
	reader := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	reader.DisallowUnknownFields()
	err := reader.Decode(data)
	if err == nil {
		err = reader.Decode(new(any))
		if err == io.EOF {
			return true
		}
	}
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		modelError(w, http.StatusRequestEntityTooLarge, "chat context or attachment exceeds the request limit")
	} else {
		modelError(w, http.StatusBadRequest, "invalid request body")
	}
	return false
}

func (s modelConnections) list(w http.ResponseWriter, r *http.Request) {
	connections := []ModelConnection{}
	if err := s.db.WithContext(r.Context()).Order("id").Find(&connections).Error; err != nil {
		modelError(w, http.StatusInternalServerError, "could not load connections")
		return
	}
	proauth.WriteJSON(w, http.StatusOK, map[string]any{
		"connections": connections,
	})
}

func (s modelConnections) create(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Name     string `json:"name"`
		BaseURL  string `json:"base_url"`
		Provider string `json:"provider,omitempty"`
		APIKey   string `json:"api_key"`
	}
	if !readModelJSON(w, r, &input) {
		return
	}
	baseURL, err := modelBaseURL(input.BaseURL)
	if err != nil {
		modelError(w, http.StatusBadRequest, err.Error())
		return
	}
	name := strings.TrimSpace(input.Name)
	key := strings.TrimSpace(input.APIKey)
	if name == "" || len(name) > 100 || len(baseURL) > 2048 || len(key) > 8192 || strings.ContainsAny(key, "\r\n") {
		modelError(w, http.StatusBadRequest, "invalid connection name, URL or API key")
		return
	}
	encrypted, err := s.encryptAPIKey(key)
	if err != nil {
		modelError(w, http.StatusInternalServerError, "could not protect the connection credential")
		return
	}
	connection := ModelConnection{Name: name, BaseURL: baseURL, APIKey: encrypted}
	if err := s.db.WithContext(r.Context()).Create(&connection).Error; err != nil {
		modelError(w, http.StatusInternalServerError, "could not save connection")
		return
	}
	proauth.WriteJSON(w, http.StatusCreated, connection)
}

func (s modelConnections) remove(w http.ResponseWriter, r *http.Request) {
	result := s.db.WithContext(r.Context()).Where("id = ?", r.PathValue("id")).Delete(&ModelConnection{})
	if result.Error != nil {
		modelError(w, http.StatusInternalServerError, "could not remove connection")
		return
	}
	if result.RowsAffected == 0 {
		modelError(w, http.StatusNotFound, "connection not found")
		return
	}
	proauth.WriteJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

func (s modelConnections) connection(w http.ResponseWriter, r *http.Request) (ModelConnection, bool) {
	id := r.PathValue("id")
	var connection ModelConnection
	err := s.db.WithContext(r.Context()).Where("id = ?", id).Take(&connection).Error
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		modelError(w, http.StatusNotFound, "connection not found")
	case err != nil:
		modelError(w, http.StatusInternalServerError, "could not load connection")
	default:
		if connection.Provider != "" {
			return connection, true
		}
		connection.APIKey, err = s.decryptAPIKey(connection.APIKey)
		if err != nil {
			modelError(w, http.StatusInternalServerError, "could not unlock the connection credential")
			break
		}
		return connection, true
	}
	return ModelConnection{}, false
}

func (s modelConnections) upstream(ctx context.Context, method, target, key string, payload any) (*http.Response, error) {
	var body io.Reader
	if payload != nil {
		encoded, err := json.Marshal(payload)
		if err != nil {
			return nil, err
		}
		body = bytes.NewReader(encoded)
	}
	request, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return nil, err
	}
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if key != "" {
		request.Header.Set("Authorization", "Bearer "+key)
	}
	response, err := s.client.Do(request)
	if err != nil {
		return nil, err
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		response.Body.Close()
		return nil, errors.New(http.StatusText(response.StatusCode))
	}
	return response, nil
}

func (s modelConnections) models(w http.ResponseWriter, r *http.Request) {
	connection, ok := s.connection(w, r)
	if !ok {
		return
	}
	if connection.Provider == codexProvider {
		s.codexModels(w, r, connection)
		return
	}
	if connection.Provider != "" {
		s.providerModels(w, r, connection)
		return
	}
	response, err := s.upstream(r.Context(), http.MethodGet, connection.BaseURL+"/models", connection.APIKey, nil)
	if err != nil {
		modelError(w, http.StatusBadGateway, "model provider rejected the request or is unreachable")
		return
	}
	defer response.Body.Close()
	var models struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 2<<20)).Decode(&models); err != nil {
		modelError(w, http.StatusBadGateway, "invalid model list from provider")
		return
	}
	names := make([]string, 0, len(models.Data))
	for _, model := range models.Data {
		if model.ID != "" {
			names = append(names, model.ID)
		}
	}
	writeModelNames(w, names)
}

func writeModelNames(w http.ResponseWriter, names []string) {
	proauth.WriteJSON(w, http.StatusOK, names)
}

type modelChatInput struct {
	RunSource     string               `json:"-"`
	NoDelegation  bool                 `json:"-"`
	AgentSettings models.AgentSettings `json:"-"`
	DirectAgent   bool                 `json:"-"`
	ProjectID     uint                 `json:"project_id,omitempty"`
	AgentID       string               `json:"agent_id,omitempty"`
	ChatID        string               `json:"chat_id,omitempty"`
	SystemPrompt  string               `json:"-"`
	Model         string               `json:"model"`
	Messages      []modelChatMessage   `json:"messages"`
	Stream        bool                 `json:"stream"`
}

type modelChatMessage struct {
	Role    string   `json:"role"`
	Content string   `json:"content"`
	Images  []string `json:"images,omitempty"`
}

func (s modelConnections) chat(w http.ResponseWriter, r *http.Request) {
	connection, ok := s.connection(w, r)
	if !ok {
		return
	}
	var input modelChatInput
	if !readBoundedModelJSON(w, r, &input, 8<<20) {
		return
	}
	s.runChat(w, r, connection, input)
}

func (s modelConnections) runChat(w http.ResponseWriter, r *http.Request, connection ModelConnection, input modelChatInput) {
	if strings.TrimSpace(input.Model) == "" || len(input.Messages) == 0 {
		modelError(w, http.StatusBadRequest, "a model and at least one message are required")
		return
	}
	for _, message := range input.Messages {
		if message.Role != "user" && message.Role != "assistant" {
			modelError(w, http.StatusBadRequest, "unsupported message role")
			return
		}
		if len(message.Images) > 8 || (message.Role != "user" && len(message.Images) != 0) {
			modelError(w, http.StatusBadRequest, "a user message can include at most eight images")
			return
		}
		for _, image := range message.Images {
			if !validModelImage(image) {
				modelError(w, http.StatusBadRequest, "image must be PNG, JPEG or WebP and at most 1 MiB")
				return
			}
		}
	}
	if input.ProjectID != 0 {
		ctx, release, err := s.acquireProjectExecution(r.Context(), input.ProjectID)
		if err != nil {
			modelError(w, 408, "project execution wait canceled")
			return
		}
		defer release()
		r = r.WithContext(ctx)
	}
	if err := s.prepareAgentContext(r, &input); err != nil {
		modelError(w, http.StatusBadRequest, err.Error())
		return
	}
	var run *models.AgentRun
	if input.ProjectID != 0 {
		limit := agentRunTimeout
		if r.Context().Value(backgroundAgentTaskKey{}) != nil {
			limit = backgroundAgentTaskTimeout
		}
		ctx, cancel := context.WithTimeout(r.Context(), limit)
		defer cancel()
		r = r.WithContext(ctx)
		row, err := s.startAgentRun(ctx, input)
		if err != nil {
			modelError(w, 500, "could not start agent run")
			return
		}
		run = &row
		w.Header().Set(agentRunHeader, run.ID)
		writer := &agentRunWriter{ResponseWriter: w, stream: agentAPIResponse{observeOnly: true}}
		defer s.finishAgentRun(ctx, run, writer)
		w = writer
	}
	s.recordAgentRequest(r.Context(), input)
	if s.saveMemoryCommand(w, r, input) {
		return
	}
	if input.AgentSettings.ExecutionMode == "workflow" && input.RunSource != "workflow" {
		s.runAssignedWorkflow(w, r, input, run)
		return
	}
	if s.runAgentTools(w, r, connection, input, run) {
		return
	}
	if connectionUsesResponses(connection) {
		s.responsesChat(w, r, connection, input)
		return
	}
	switch connection.Provider {
	case codexProvider, "xai":
		s.responsesChat(w, r, connection, input)
		return
	case "claude", "kimi", "qwen", "antigravity":
		s.providerChat(w, r, connection, input)
		return
	}
	response, err := s.upstream(r.Context(), http.MethodPost, connection.BaseURL+"/chat/completions", connection.APIKey, completionPayload(input))
	if err != nil {
		modelError(w, http.StatusBadGateway, "model provider rejected the request or is unreachable")
		return
	}
	defer response.Body.Close()
	mediaType, _, _ := mime.ParseMediaType(response.Header.Get("Content-Type"))
	if mediaType != "text/event-stream" {
		modelError(w, http.StatusBadGateway, "model provider did not return a stream")
		return
	}
	writeStreamHeaders(w)
	copyModelStream(w, response.Body)
}

func copyModelStream(w http.ResponseWriter, body io.Reader) {
	controller := http.NewResponseController(w)
	stream := io.LimitReader(body, 8<<20)
	buffer := make([]byte, 16<<10)
	for {
		count, readErr := stream.Read(buffer)
		if count > 0 {
			if _, err := w.Write(buffer[:count]); err != nil {
				return
			}
			if err := controller.Flush(); err != nil {
				return
			}
		}
		if readErr != nil {
			return
		}
	}
}

func writeStreamHeaders(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
}
