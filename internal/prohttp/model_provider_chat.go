package prohttp

import (
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"slices"
	"strings"
)

func (s modelConnections) providerModels(w http.ResponseWriter, r *http.Request, connection ModelConnection) {
	path, method := "/models", http.MethodGet
	var payload []byte
	if connection.Provider == "claude" {
		path = "/v1/models"
	}
	if connection.Provider == "antigravity" {
		path, method = "/v1internal:fetchAvailableModels", http.MethodPost
		project, ok := s.antigravityProject(w, r, connection)
		if !ok {
			return
		}
		payload, _ = json.Marshal(map[string]string{"project": project})
	}
	response, err := s.providerRequest(r.Context(), connection, method, path, payload)
	var names []string
	if err == nil {
		defer response.Body.Close()
		var catalog struct {
			Data []struct {
				ID string `json:"id"`
			} `json:"data"`
			Models map[string]json.RawMessage `json:"models"`
		}
		if json.NewDecoder(io.LimitReader(response.Body, 2<<20)).Decode(&catalog) == nil {
			for _, model := range catalog.Data {
				if model.ID != "" {
					names = append(names, model.ID)
				}
			}
			for name := range catalog.Models {
				if !strings.Contains(name, "-image") {
					names = append(names, name)
				}
			}
		}
	}
	// Some CLI backends only expose inference. Keep a text-model fallback
	// from the upstream 8.0.52 catalog when the discovery route is absent.
	if len(names) == 0 {
		switch connection.Provider {
		case "claude":
			names = []string{"claude-sonnet-4-6", "claude-haiku-4-5-20251001", "claude-opus-4-6"}
		case "kimi":
			names = []string{"kimi-k2.7-code", "kimi-k2.8-code", "kimi-k3.1-pro"}
		case "xai":
			names = []string{"grok-4.7", "grok-4.7-build-fast", "grok-4.6"}
		case "qwen":
			modelError(w, http.StatusBadGateway, "could not load Qwen models; check the account and subscription")
			return
		default:
			modelError(w, http.StatusBadGateway, "could not load Antigravity models")
			return
		}
	}
	slices.Sort(names)
	writeModelNames(w, slices.Compact(names))
}

func (s modelConnections) providerChat(w http.ResponseWriter, r *http.Request, connection ModelConnection, input modelChatInput) {
	var payload any
	var path string
	switch connection.Provider {
	case "claude":
		path = "/v1/messages?beta=true"
		payload = map[string]any{"model": input.Model, "messages": claudeChatMessages(input), "stream": true, "max_tokens": 4096, "system": agentSystemPrompt(input)}
	case "kimi", "qwen":
		path = "/chat/completions"
		payload = completionPayload(input)
	case "antigravity":
		project, ok := s.antigravityProject(w, r, connection)
		if !ok {
			return
		}
		path = "/v1internal:streamGenerateContent?alt=sse"
		request := antigravityChatRequest(input)
		payload = map[string]any{
			"project": project, "model": input.Model, "userAgent": "antigravity", "requestType": "agent",
			"requestId": "agent-" + oauthRandom(), "request": request,
		}
	default:
		modelError(w, http.StatusBadRequest, "unsupported OAuth provider")
		return
	}
	data, err := json.Marshal(payload)
	if err != nil {
		modelError(w, http.StatusInternalServerError, "could not encode provider request")
		return
	}
	response, err := s.providerRequest(r.Context(), connection, http.MethodPost, path, data)
	if err != nil {
		modelError(w, http.StatusBadGateway, "provider rejected the request or is unreachable; check the account")
		return
	}
	defer response.Body.Close()
	contentType, _, _ := mime.ParseMediaType(response.Header.Get("Content-Type"))
	if contentType != "text/event-stream" {
		modelError(w, http.StatusBadGateway, "provider did not return a stream")
		return
	}
	writeStreamHeaders(w)
	if connection.Provider == "kimi" || connection.Provider == "qwen" {
		copyModelStream(w, response.Body)
		return
	}
	translateProviderStream(w, response.Body, connection.Provider)
}

func antigravityChatRequest(input modelChatInput) map[string]any {
	contents := make([]map[string]any, 0, len(input.Messages))
	for _, msg := range input.Messages {
		role := msg.Role
		if role == "assistant" {
			role = "model"
		}
		parts := []map[string]any{}
		if msg.Content != "" {
			parts = append(parts, map[string]any{"text": msg.Content})
		}
		for _, image := range msg.Images {
			mime, data := modelImageData(image)
			parts = append(parts, map[string]any{"inlineData": map[string]string{"mimeType": mime, "data": data}})
		}
		contents = append(contents, map[string]any{"role": role, "parts": parts})
	}
	request := map[string]any{"contents": contents}
	if input.SystemPrompt != "" {
		request["systemInstruction"] = map[string]any{"parts": []map[string]string{{"text": input.SystemPrompt}}}
	}
	return request
}

func (s modelConnections) antigravityProject(w http.ResponseWriter, r *http.Request, connection ModelConnection) (string, bool) {
	response, err := s.providerRequest(r.Context(), connection, http.MethodPost, "/v1internal:loadCodeAssist", []byte(`{"metadata":{"ideType":"ANTIGRAVITY"}}`))
	if err != nil {
		modelError(w, http.StatusBadGateway, "could not access the Antigravity project")
		return "", false
	}
	defer response.Body.Close()
	var result struct {
		Project json.RawMessage `json:"cloudaicompanionProject"`
	}
	if json.NewDecoder(io.LimitReader(response.Body, 128<<10)).Decode(&result) == nil {
		var project string
		if json.Unmarshal(result.Project, &project) == nil && project != "" {
			return project, true
		}
		var projectObject struct {
			ID string `json:"id"`
		}
		if json.Unmarshal(result.Project, &projectObject) == nil && projectObject.ID != "" {
			return projectObject.ID, true
		}
	}
	modelError(w, http.StatusBadGateway, "no Antigravity project is available for this account")
	return "", false
}
