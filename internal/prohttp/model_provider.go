package prohttp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

const qwenUserAgent = "Cavitate/1.0"

type oauthProvider struct {
	id, name, clientID, secret, scope       string
	authorize, redirect, device, token, api string
}

func (s modelConnections) provider(id string) oauthProvider {
	switch id {
	case "", codexProvider:
		return oauthProvider{id: codexProvider, name: "OpenAI Codex", clientID: codexClientID,
			scope: "openid email profile offline_access", authorize: "https://auth.openai.com/oauth/authorize",
			redirect: codexRedirect, token: s.oauth.tokenURL, api: s.oauth.apiURL}
	case "claude":
		return oauthProvider{id: id, name: "Claude", clientID: "9d1c250a-e61b-44d9-88ed-5944d1962f5e",
			scope:     "user:profile user:inference user:sessions:claude_code user:mcp_servers user:file_upload",
			authorize: "https://claude.ai/oauth/authorize", redirect: "http://localhost:54545/callback",
			token: "https://platform.claude.com/v1/oauth/token", api: "https://api.anthropic.com"}
	case "antigravity":
		return oauthProvider{id: id, name: "Antigravity", clientID: strings.TrimSpace(os.Getenv("CAVITATE_ANTIGRAVITY_CLIENT_ID")),
			secret:    strings.TrimSpace(os.Getenv("CAVITATE_ANTIGRAVITY_CLIENT_SECRET")),
			scope:     "https://www.googleapis.com/auth/cloud-platform https://www.googleapis.com/auth/userinfo.email https://www.googleapis.com/auth/userinfo.profile https://www.googleapis.com/auth/aicode https://www.googleapis.com/auth/cclog https://www.googleapis.com/auth/experimentsandconfigs",
			authorize: "https://accounts.google.com/o/oauth2/v2/auth", redirect: "http://localhost:51121/oauth-callback",
			token: "https://oauth2.googleapis.com/token", api: "https://daily-cloudcode-pa.googleapis.com"}
	case "kimi":
		return oauthProvider{id: id, name: "Kimi", clientID: "17e5f671-d194-4dfb-9706-5516cb48c098",
			device: "https://auth.kimi.com/api/oauth/device_authorization", token: "https://auth.kimi.com/api/oauth/token",
			api: "https://api.kimi.com/coding/v1"}
	case "qwen":
		return oauthProvider{id: id, name: "Qwen", clientID: "qwen-code-cli",
			scope: "model:invoke profile:read", device: "https://auth.qwen.ai/api/oauth/device/code",
			token: "https://auth.qwen.ai/api/oauth/token", api: "https://api.qwen.ai/compatible-mode/v1"}
	case "xai":
		return oauthProvider{id: id, name: "xAI", clientID: "b1a00492-073a-47ea-816f-4c329264a828",
			scope:  "openid profile email offline_access grok-cli:access api:access",
			device: "https://auth.x.ai/oauth2/device/code", token: "https://auth.x.ai/oauth2/token",
			api: "https://cli-chat-proxy.grok.com/v1"}
	default:
		return oauthProvider{}
	}
}

type oauthDeviceCode struct {
	DeviceCode  string `json:"device_code"`
	UserCode    string `json:"user_code"`
	URL         string `json:"verification_uri"`
	CompleteURL string `json:"verification_uri_complete"`
	ExpiresIn   int    `json:"expires_in"`
	Interval    int    `json:"interval"`
}

type oauthTokenReply struct {
	Access    string  `json:"access_token"`
	Refresh   string  `json:"refresh_token"`
	IDToken   string  `json:"id_token"`
	ExpiresIn float64 `json:"expires_in"`
	Error     string  `json:"error"`
}

func (s modelConnections) providerOAuthPost(ctx context.Context, p oauthProvider, endpoint, deviceID string, form url.Values, result any) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	form.Set("client_id", p.clientID)
	if p.secret != "" {
		form.Set("client_secret", p.secret)
	}
	body := []byte(form.Encode())
	contentType := "application/x-www-form-urlencoded"
	if p.id == "claude" {
		values := make(map[string]string, len(form))
		for key := range form {
			values[key] = form.Get(key)
		}
		body, _ = json.Marshal(values)
		contentType = "application/json"
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	request.Header.Set("Content-Type", contentType)
	request.Header.Set("Accept", "application/json")
	switch p.id {
	case "kimi":
		setKimiHeaders(request, deviceID)
	case "qwen":
		request.Header.Set("User-Agent", qwenUserAgent)
	}
	response, err := s.client.Do(request)
	if err != nil {
		return 0, err
	}
	defer response.Body.Close()
	return response.StatusCode, json.NewDecoder(io.LimitReader(response.Body, 128<<10)).Decode(result)
}

func setKimiHeaders(request *http.Request, deviceID string) {
	request.Header.Set("X-Msh-Platform", "Cavitate")
	request.Header.Set("X-Msh-Version", "1.0")
	request.Header.Set("X-Msh-Device-Name", "Cavitate")
	request.Header.Set("X-Msh-Device-Model", "Desktop")
	request.Header.Set("X-Msh-Device-Id", deviceID)
}

func (s modelConnections) exchangeProvider(ctx context.Context, p oauthProvider, deviceID string, form url.Values) (providerTokens, string, error) {
	var reply oauthTokenReply
	status, err := s.providerOAuthPost(ctx, p, p.token, deviceID, form, &reply)
	if err != nil || status != http.StatusOK || reply.Error != "" ||
		reply.Access == "" || reply.ExpiresIn <= 0 || reply.ExpiresIn > 31*24*60*60 {
		return providerTokens{}, reply.Error, errors.New("invalid provider token response")
	}
	return providerTokens{
		Access: reply.Access, Refresh: reply.Refresh, Account: codexAccount(reply.IDToken), DeviceID: deviceID,
		Expiry: time.Now().Add(time.Duration(reply.ExpiresIn * float64(time.Second))),
	}, "", nil
}
