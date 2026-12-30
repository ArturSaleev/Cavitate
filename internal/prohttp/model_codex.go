package prohttp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type providerTokens struct {
	Access   string    `json:"access_token"`
	Refresh  string    `json:"refresh_token"`
	Account  string    `json:"account_id"`
	DeviceID string    `json:"device_id,omitempty"`
	Expiry   time.Time `json:"expiry"`
}

// The token came directly from the provider over TLS. This claim only supplies
// the upstream routing header and is never used to authenticate a Cavitate user.
func codexAccount(idToken string) string {
	parts := strings.Split(idToken, ".")
	if len(parts) != 3 {
		return ""
	}
	data, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return ""
	}
	var claims struct {
		Auth struct {
			Account string `json:"chatgpt_account_id"`
		} `json:"https://api.openai.com/auth"`
	}
	if json.Unmarshal(data, &claims) != nil {
		return ""
	}
	return claims.Auth.Account
}

func (s modelConnections) saveProviderTokens(ctx context.Context, connection *ModelConnection, tokens providerTokens) error {
	value, err := json.Marshal(tokens)
	if err != nil {
		return err
	}
	encrypted, err := s.encryptAPIKey(string(value))
	if err != nil {
		return err
	}
	if connection.ID == 0 {
		connection.APIKey = encrypted
		return s.db.WithContext(ctx).Create(connection).Error
	}
	result := s.db.WithContext(ctx).Model(connection).Where("api_key = ?", connection.APIKey).Update("api_key", encrypted)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return errors.New("OAuth connection changed during refresh")
	}
	return nil
}

func (s modelConnections) providerCredential(ctx context.Context, connection ModelConnection) (providerTokens, error) {
	s.oauth.refreshMu.Lock()
	defer s.oauth.refreshMu.Unlock()
	// Read again under the lock so concurrent requests use the rotated token.
	if err := s.db.WithContext(ctx).First(&connection, connection.ID).Error; err != nil {
		return providerTokens{}, err
	}
	raw, err := s.decryptAPIKey(connection.APIKey)
	if err != nil {
		return providerTokens{}, err
	}
	var tokens providerTokens
	if err := json.Unmarshal([]byte(raw), &tokens); err != nil {
		return providerTokens{}, err
	}
	if time.Until(tokens.Expiry) > time.Minute {
		return tokens, nil
	}
	if tokens.Refresh == "" {
		return providerTokens{}, errors.New("OAuth sign-in expired")
	}
	provider := s.provider(connection.Provider)
	form := url.Values{"grant_type": {"refresh_token"}, "refresh_token": {tokens.Refresh}}
	if provider.id == codexProvider {
		form.Set("scope", "openid profile email")
	}
	if provider.id == "claude" {
		form.Set("scope", provider.scope)
	}
	refreshed, _, err := s.exchangeProvider(ctx, provider, tokens.DeviceID, form)
	if err != nil {
		return providerTokens{}, err
	}
	if refreshed.Refresh == "" {
		refreshed.Refresh = tokens.Refresh
	}
	if refreshed.Account == "" {
		refreshed.Account = tokens.Account
	}
	// Persist a rotated refresh token even if the chat request was cancelled
	// just after the provider returned it.
	saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	return refreshed, s.saveProviderTokens(saveCtx, &connection, refreshed)
}

func (s modelConnections) providerRequest(ctx context.Context, connection ModelConnection, method, path string, payload []byte) (*http.Response, error) {
	if connection.Provider == "" {
		var body any
		if len(payload) > 0 {
			body = json.RawMessage(payload)
		}
		return s.upstream(ctx, method, connection.BaseURL+path, connection.APIKey, body)
	}
	tokens, err := s.providerCredential(ctx, connection)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, method, s.provider(connection.Provider).api+path, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+tokens.Access)
	if tokens.Account != "" {
		req.Header.Set("ChatGPT-Account-Id", tokens.Account)
	}
	switch connection.Provider {
	case codexProvider:
		req.Header.Set("Originator", "cavitate")
	case "claude":
		req.Header.Set("Anthropic-Version", "2023-06-01")
		req.Header.Set("Anthropic-Beta", "oauth-2025-04-20")
	case "kimi":
		setKimiHeaders(req, tokens.DeviceID)
	case "qwen":
		req.Header.Set("User-Agent", qwenUserAgent)
	case "xai":
		const grokClientVersion = "1.0.46"
		req.Header.Set("X-XAI-Token-Auth", "xai-grok-cli")
		req.Header.Set("X-Grok-Client-Version", grokClientVersion)
		req.Header.Set("X-Grok-Client-Identifier", "grok-shell")
		req.Header.Set("X-AuthenticateResponse", "authenticate-response")
		req.Header.Set("User-Agent", "xai-grok-workspace/"+grokClientVersion)
	case "antigravity":
		req.Header.Set("User-Agent", "antigravity")
	}
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "text/event-stream, application/json")
	} else {
		req.Header.Set("Accept", "application/json")
	}
	response, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	if response.StatusCode != http.StatusOK {
		response.Body.Close()
		return nil, errors.New("Codex rejected the request")
	}
	return response, nil
}

func (s modelConnections) codexModels(w http.ResponseWriter, r *http.Request, connection ModelConnection) {
	response, err := s.providerRequest(r.Context(), connection, http.MethodGet, "/models?client_version=0.159.0", nil)
	if err != nil {
		modelError(w, http.StatusBadGateway, "could not load Codex models; check the account or sign in again")
		return
	}
	defer response.Body.Close()
	var catalog struct {
		Models []struct {
			Slug string `json:"slug"`
		} `json:"models"`
	}
	if json.NewDecoder(io.LimitReader(response.Body, 2<<20)).Decode(&catalog) != nil {
		modelError(w, http.StatusBadGateway, "invalid Codex model list")
		return
	}
	names := make([]string, 0, len(catalog.Models))
	for _, model := range catalog.Models {
		if model.Slug != "" {
			names = append(names, model.Slug)
		}
	}
	writeModelNames(w, names)
}

func responsesInput(input modelChatInput) []map[string]any {
	items := make([]map[string]any, 0, len(input.Messages))
	for _, message := range input.Messages {
		part := "input_text"
		if message.Role == "assistant" {
			part = "output_text"
		}
		content := []map[string]string{}
		if message.Content != "" {
			content = append(content, map[string]string{"type": part, "text": message.Content})
		}
		for _, image := range message.Images {
			content = append(content, map[string]string{"type": "input_image", "image_url": image, "detail": "auto"})
		}
		items = append(items, map[string]any{"type": "message", "role": message.Role, "content": content})
	}
	return items
}

func (s modelConnections) responsesChat(w http.ResponseWriter, r *http.Request, connection ModelConnection, input modelChatInput) {
	items := responsesInput(input)
	payload, err := json.Marshal(map[string]any{
		"model": input.Model, "input": items, "stream": true, "store": false,
		"instructions": agentSystemPrompt(input),
	})
	if err != nil {
		modelError(w, http.StatusInternalServerError, "could not encode Codex request")
		return
	}
	response, err := s.providerRequest(r.Context(), connection, http.MethodPost, "/responses", payload)
	if err != nil {
		modelError(w, http.StatusBadGateway, "provider rejected the request or is unreachable; check the account")
		return
	}
	defer response.Body.Close()
	contentType, _, _ := mime.ParseMediaType(response.Header.Get("Content-Type"))
	var stream io.Reader = response.Body
	// Codex can omit Content-Type on otherwise valid SSE responses. Inspect
	// only a small prefix, preserving it for the event parser below.
	if connection.Provider == codexProvider && response.Header.Get("Content-Type") == "" {
		reader := bufio.NewReader(response.Body)
		if codexStreamPrefix(reader) {
			contentType = "text/event-stream"
		}
		stream = reader
	}
	if contentType != "text/event-stream" {
		modelError(w, http.StatusBadGateway, "provider did not return a stream")
		return
	}
	writeStreamHeaders(w)
	provider := connection.Provider
	if connectionUsesResponses(connection) {
		provider = codexProvider
	}
	translateProviderStream(w, stream, provider)
}

func translateProviderStream(w http.ResponseWriter, body io.Reader, provider string) {
	controller := http.NewResponseController(w)
	scanner := bufio.NewScanner(io.LimitReader(body, 8<<20))
	scanner.Buffer(make([]byte, 16<<10), 1<<20)
	var data []string
	for scanner.Scan() {
		line := scanner.Text()
		if value, ok := strings.CutPrefix(line, "data:"); ok {
			data = append(data, strings.TrimPrefix(value, " "))
		}
		if line != "" || len(data) == 0 {
			continue
		}
		payload := []byte(strings.Join(data, "\n"))
		data = data[:0]
		delta, done, failed := providerTextEvent(provider, payload)
		if (done || failed) && provider == codexProvider {
			if observer, ok := w.(interface{ setAgentUsage(*agentTokenUsage) }); ok {
				var event struct {
					Response struct {
						Usage *agentTokenUsage `json:"usage"`
					} `json:"response"`
				}
				if json.Unmarshal(payload, &event) == nil && event.Response.Usage != nil {
					observer.setAgentUsage(event.Response.Usage)
				}
			}
		}
		if failed {
			return
		}
		if delta != "" {
			chunk, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"delta": map[string]string{"content": delta}}}})
			if _, err := fmt.Fprintf(w, "data: %s\n\n", chunk); err != nil || controller.Flush() != nil {
				return
			}
		}
		if done {
			_, _ = io.WriteString(w, "data: [DONE]\n\n")
			return
		}
	}
}

func providerTextEvent(provider string, payload []byte) (text string, done bool, failed bool) {
	if string(payload) == "[DONE]" {
		return "", true, false
	}
	var event struct {
		Type     string          `json:"type"`
		Delta    json.RawMessage `json:"delta"`
		Error    json.RawMessage `json:"error"`
		Response struct {
			Candidates []struct {
				FinishReason string `json:"finishReason"`
				Content      struct {
					Parts []struct {
						Text    string `json:"text"`
						Thought bool   `json:"thought"`
					} `json:"parts"`
				} `json:"content"`
			} `json:"candidates"`
		} `json:"response"`
	}
	if err := json.Unmarshal(payload, &event); err != nil || (len(event.Error) != 0 && string(event.Error) != "null") {
		return "", false, true
	}
	switch event.Type {
	case "response.output_text.delta":
		_ = json.Unmarshal(event.Delta, &text)
	case "content_block_delta":
		var delta struct {
			Type string `json:"type"`
			Text string `json:"text"`
		}
		if json.Unmarshal(event.Delta, &delta) == nil && delta.Type == "text_delta" {
			text = delta.Text
		}
	case "response.completed", "message_stop":
		done = true
	case "response.failed", "response.incomplete", "error":
		failed = true
	}
	if provider == "antigravity" && len(event.Response.Candidates) != 0 {
		candidate := event.Response.Candidates[0]
		for _, part := range candidate.Content.Parts {
			if !part.Thought {
				text += part.Text
			}
		}
		done = candidate.FinishReason == "STOP" || candidate.FinishReason == "MAX_TOKENS"
		failed = candidate.FinishReason != "" && !done
	}
	return text, done, failed
}

func agentSystemPrompt(input modelChatInput) string {
	if input.SystemPrompt != "" {
		return input.SystemPrompt
	}
	return "You are a helpful assistant."
}
