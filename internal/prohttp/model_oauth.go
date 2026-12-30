package prohttp

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/ArturSaleev/Cavitate/internal/proauth"
)

const codexProvider = "codex"
const codexClientID = "app_EMoamEEZ73f0CkXaXp7hrann"
const codexRedirect = "http://localhost:1455/auth/callback"

type modelOAuth struct {
	mu              sync.Mutex
	flows           map[string]modelOAuthFlow
	refreshMu       sync.Mutex
	tokenURL        string
	apiURL          string
	listenCallbacks bool
}

type modelOAuthFlow struct {
	verifier     string
	owner        string
	expires      time.Time
	status       string
	connectionID uint
	provider     string
	deviceCode   string
	deviceID     string
	nextPoll     time.Time
	interval     time.Duration
}

type modelOAuthResult struct {
	Status       string `json:"status"`
	URL          string `json:"url,omitempty"`
	State        string `json:"state,omitempty"`
	ConnectionID uint   `json:"connection_id,omitempty"`
	UserCode     string `json:"user_code,omitempty"`
}

func oauthOwner(r *http.Request) string {
	// A flow belongs to the authenticated admin credential that started it.
	hash := sha256.Sum256([]byte(r.Header.Get("Authorization")))
	return base64.RawURLEncoding.EncodeToString(hash[:])
}

func oauthRandom() string {
	data := make([]byte, 32)
	rand.Read(data)
	return base64.RawURLEncoding.EncodeToString(data)
}

func writeOAuth(w http.ResponseWriter, result modelOAuthResult) {
	w.Header().Set("Cache-Control", "no-store")
	proauth.WriteJSON(w, http.StatusOK, result)
}

func (s modelConnections) startOAuth(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Provider string `json:"provider"`
	}
	if !readModelJSON(w, r, &input) {
		return
	}
	provider := s.provider(input.Provider)
	if input.Provider == "" || provider.id == "" {
		modelError(w, http.StatusBadRequest, "unsupported OAuth provider")
		return
	}
	if provider.id == "antigravity" && (provider.clientID == "" || provider.secret == "") {
		modelError(w, http.StatusServiceUnavailable, "configure the Antigravity OAuth client ID and secret on the Cavitate server")
		return
	}
	if provider.device != "" {
		s.startDeviceOAuth(w, r, provider)
		return
	}
	state, verifier := oauthRandom(), oauthRandom()
	if !s.storeOAuthFlow(w, state, modelOAuthFlow{
		verifier: verifier, owner: oauthOwner(r), provider: provider.id, status: "wait", expires: time.Now().Add(10 * time.Minute),
	}) {
		return
	}
	if s.oauth.listenCallbacks {
		s.listenProviderCallback(provider)
	}

	challenge := sha256.Sum256([]byte(verifier))
	query := url.Values{
		"client_id": {provider.clientID}, "redirect_uri": {provider.redirect}, "response_type": {"code"},
		"scope": {provider.scope}, "state": {state},
		"code_challenge": {base64.RawURLEncoding.EncodeToString(challenge[:])}, "code_challenge_method": {"S256"},
	}
	switch provider.id {
	case codexProvider:
		query.Set("id_token_add_organizations", "true")
		query.Set("codex_cli_simplified_flow", "true")
		query.Set("prompt", "login")
	case "claude":
		query.Set("code", "true")
	case "antigravity":
		query.Set("access_type", "offline")
		query.Set("prompt", "consent")
	}
	writeOAuth(w, modelOAuthResult{Status: "ok", State: state, URL: provider.authorize + "?" + query.Encode()})
}

func (s modelConnections) storeOAuthFlow(w http.ResponseWriter, state string, flow modelOAuthFlow) bool {
	s.oauth.mu.Lock()
	defer s.oauth.mu.Unlock()
	now := time.Now()
	for id, previous := range s.oauth.flows {
		if now.After(previous.expires) {
			delete(s.oauth.flows, id)
		}
	}
	if len(s.oauth.flows) >= 64 {
		modelError(w, http.StatusTooManyRequests, "too many active sign-in attempts")
		return false
	}
	s.oauth.flows[state] = flow
	return true
}

func (s modelConnections) oauthStatus(w http.ResponseWriter, r *http.Request) {
	s.oauth.mu.Lock()
	state := r.URL.Query().Get("state")
	flow, ok := s.oauth.flows[state]
	s.oauth.mu.Unlock()
	result := modelOAuthResult{Status: "error"}
	if ok && flow.owner == oauthOwner(r) && time.Now().Before(flow.expires) {
		if flow.deviceCode != "" && flow.status == "wait" && !time.Now().Before(flow.nextPoll) {
			flow = s.pollDeviceOAuth(r.Context(), state, flow)
		}
		result.Status = flow.status
		result.ConnectionID = flow.connectionID
	}
	writeOAuth(w, result)
}

func (s modelConnections) oauthCallback(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Provider    string `json:"provider"`
		State       string `json:"state"`
		RedirectURL string `json:"redirect_url"`
	}
	if !readModelJSON(w, r, &input) {
		return
	}
	callback, err := url.Parse(input.RedirectURL)
	provider := s.provider(input.Provider)
	if err != nil || input.Provider == "" || provider.redirect == "" || callback.Scheme+"://"+callback.Host+callback.Path != provider.redirect ||
		callback.User != nil || callback.Query().Get("state") != input.State || callback.Query().Get("code") == "" {
		modelError(w, http.StatusBadRequest, "invalid callback URL or mismatched OAuth state")
		return
	}
	result, status, message := s.finishProvider(r.Context(), input.State, callback.Query().Get("code"), oauthOwner(r), provider.id)
	if status != http.StatusOK {
		modelError(w, status, message)
		return
	}
	writeOAuth(w, result)
}

func (s modelConnections) finishProvider(ctx context.Context, state, code, owner, providerID string) (modelOAuthResult, int, string) {
	s.oauth.mu.Lock()
	flow, ok := s.oauth.flows[state]
	if !ok || s.provider(flow.provider).id != providerID || (owner != "" && flow.owner != owner) || time.Now().After(flow.expires) || flow.verifier == "" {
		s.oauth.mu.Unlock()
		return modelOAuthResult{}, http.StatusBadRequest, "OAuth attempt is invalid, expired or already used"
	}
	// Consume the verifier before the exchange so concurrent callbacks cannot reuse the code.
	verifier := flow.verifier
	flow.verifier = ""
	s.oauth.flows[state] = flow
	s.oauth.mu.Unlock()

	defer func() {
		s.oauth.mu.Lock()
		s.oauth.flows[state] = flow
		s.oauth.mu.Unlock()
	}()
	flow.status = "error"
	provider := s.provider(providerID)
	if provider.id == "claude" {
		if value, embeddedState, found := strings.Cut(code, "#"); found {
			if embeddedState != state || value == "" {
				return modelOAuthResult{}, http.StatusBadRequest, "mismatched Claude OAuth state"
			}
			code = value
		}
	}
	form := url.Values{
		"grant_type": {"authorization_code"}, "code": {code},
		"redirect_uri": {provider.redirect}, "code_verifier": {verifier},
	}
	if provider.id == "claude" {
		form.Set("state", state)
	}
	tokens, _, err := s.exchangeProvider(ctx, provider, "", form)
	if err != nil {
		return modelOAuthResult{}, http.StatusBadGateway, "provider rejected the sign-in or could not be reached; start a new sign-in"
	}
	connection := ModelConnection{Name: provider.name + " · OAuth", Provider: provider.id}
	if err := s.saveProviderTokens(ctx, &connection, tokens); err != nil {
		return modelOAuthResult{}, http.StatusInternalServerError, "could not save OAuth credentials"
	}
	flow.status, flow.connectionID = "ok", connection.ID
	return modelOAuthResult{Status: flow.status, ConnectionID: connection.ID}, http.StatusOK, ""
}

func (s modelConnections) listenProviderCallback(provider oauthProvider) {
	callback, err := url.Parse(provider.redirect)
	if err != nil {
		return
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:"+callback.Port())
	if err != nil {
		// An existing listener or a remote browser can use the manual callback.
		return
	}
	mux := http.NewServeMux()
	server := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	mux.HandleFunc("GET "+callback.Path, func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		if r.Host != callback.Host || query.Get("state") == "" || query.Get("code") == "" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		_, status, message := s.finishProvider(r.Context(), query.Get("state"), query.Get("code"), "", provider.id)
		if status != http.StatusOK {
			http.Error(w, message, status)
		} else {
			_, _ = w.Write([]byte("Cavitate: sign-in complete. You can close this tab."))
		}
	})
	go func() {
		timer := time.AfterFunc(10*time.Minute, func() { _ = server.Close() })
		defer timer.Stop()
		_ = server.Serve(listener)
	}()
}
