package prohttp

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

func (s modelConnections) startDeviceOAuth(w http.ResponseWriter, r *http.Request, provider oauthProvider) {
	deviceID := ""
	if provider.id == "kimi" {
		deviceID = oauthRandom()
	}
	form := url.Values{}
	if provider.scope != "" {
		form.Set("scope", provider.scope)
	}
	var grant oauthDeviceCode
	status, err := s.providerOAuthPost(r.Context(), provider, provider.device, deviceID, form, &grant)
	target := grant.CompleteURL
	if target == "" {
		target = grant.URL
	}
	link, parseErr := url.Parse(target)
	if err != nil || status != http.StatusOK || parseErr != nil || link.Scheme != "https" || link.Hostname() == "" ||
		link.User != nil || grant.DeviceCode == "" || grant.UserCode == "" {
		modelError(w, http.StatusBadGateway, "provider did not return a usable device authorization")
		return
	}
	ttl := min(grant.ExpiresIn, 30*60)
	if ttl <= 0 {
		ttl = 10 * 60
	}
	interval := time.Duration(max(min(grant.Interval, 30*60), 5)) * time.Second
	now := time.Now()
	state := oauthRandom()
	if !s.storeOAuthFlow(w, state, modelOAuthFlow{
		owner: oauthOwner(r), provider: provider.id, status: "wait", deviceCode: grant.DeviceCode, deviceID: deviceID,
		expires: now.Add(time.Duration(ttl) * time.Second), interval: interval, nextPoll: now.Add(interval),
	}) {
		return
	}
	writeOAuth(w, modelOAuthResult{Status: "ok", URL: target, State: state, UserCode: grant.UserCode})
}

func (s modelConnections) pollDeviceOAuth(ctx context.Context, state string, flow modelOAuthFlow) modelOAuthFlow {
	s.oauth.mu.Lock()
	current, ok := s.oauth.flows[state]
	if !ok || current.status != "wait" || time.Now().Before(current.nextPoll) {
		s.oauth.mu.Unlock()
		return current
	}
	// Only one upstream exchange may be active for a device code.
	current.nextPoll = current.expires
	s.oauth.flows[state] = current
	s.oauth.mu.Unlock()

	defer func() {
		s.oauth.mu.Lock()
		s.oauth.flows[state] = flow
		s.oauth.mu.Unlock()
	}()
	provider := s.provider(flow.provider)
	tokens, code, err := s.exchangeProvider(ctx, provider, flow.deviceID, url.Values{
		"grant_type":  {"urn:ietf:params:oauth:grant-type:device_code"},
		"device_code": {flow.deviceCode},
	})
	switch {
	case code == "authorization_pending":
		flow.nextPoll = time.Now().Add(flow.interval)
	case code == "slow_down":
		flow.interval += 5 * time.Second
		flow.nextPoll = time.Now().Add(flow.interval)
	case err != nil:
		flow.status, flow.deviceCode = "error", ""
	default:
		connection := ModelConnection{Name: provider.name + " · OAuth", Provider: provider.id}
		flow.deviceCode = ""
		flow.status = "error"
		saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if s.saveProviderTokens(saveCtx, &connection, tokens) == nil {
			flow.status, flow.connectionID = "ok", connection.ID
		}
	}
	return flow
}
