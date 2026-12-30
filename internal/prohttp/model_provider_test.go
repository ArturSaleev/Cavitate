package prohttp

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

type providerTestTransport func(*http.Request) (*http.Response, error)

func (f providerTestTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestNativeOAuthProvidersReachChat(t *testing.T) {
	t.Setenv("CAVITATE_ANTIGRAVITY_CLIENT_ID", "synthetic-client")
	t.Setenv("CAVITATE_ANTIGRAVITY_CLIENT_SECRET", "synthetic-secret")

	for _, test := range []struct {
		provider string
		chatPath string
		stream   string
		device   bool
	}{
		{"claude", "/v1/messages", "data: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"text_delta\",\"text\":\"hello\"}}\n\ndata: {\"type\":\"message_stop\"}\n\n", false},
		{"antigravity", "/v1internal:streamGenerateContent", "data: {\"response\":{\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"hello\"}]},\"finishReason\":\"STOP\"}]}}\n\n", false},
		{"kimi", "/coding/v1/chat/completions", "data: {\"choices\":[{\"delta\":{\"content\":\"hello\"}}]}\n\ndata: [DONE]\n\n", true},
		{"qwen", "/compatible-mode/v1/chat/completions", "data: {\"choices\":[{\"delta\":{\"content\":\"hello\"}}]}\n\ndata: [DONE]\n\n", true},
		{"xai", "/v1/responses", "data: {\"type\":\"response.output_text.delta\",\"delta\":\"hello\"}\n\ndata: {\"type\":\"response.completed\"}\n\n", true},
	} {
		t.Run(test.provider, func(t *testing.T) {
			root := t.TempDir()
			db, err := gorm.Open(sqlite.Open(filepath.Join(root, "models.db")), &gorm.Config{})
			if err != nil {
				t.Fatal(err)
			}
			if err := db.AutoMigrate(&ModelConnection{}); err != nil {
				t.Fatal(err)
			}
			s := modelConnections{db: db, dataRoot: root, oauth: &modelOAuth{flows: make(map[string]modelOAuthFlow)}}
			provider := s.provider(test.provider)
			tokenURL, _ := url.Parse(provider.token)
			polls := 0
			s.client = &http.Client{Transport: providerTestTransport(func(r *http.Request) (*http.Response, error) {
				if test.provider == "qwen" && r.UserAgent() != qwenUserAgent {
					t.Error("missing Qwen user agent")
				}
				res := httptest.NewRecorder()
				switch {
				case r.URL.String() == provider.device:
					_, _ = io.WriteString(res, `{"device_code":"synthetic-device","user_code":"ABCD","verification_uri":"https://example.com/verify","expires_in":120,"interval":5}`)
				case r.URL.Host == tokenURL.Host && r.URL.Path == tokenURL.Path:
					fields := map[string]string{}
					if test.provider == "claude" {
						_ = json.NewDecoder(r.Body).Decode(&fields)
					} else {
						_ = r.ParseForm()
						for key := range r.Form {
							fields[key] = r.Form.Get(key)
						}
					}
					if fields["client_id"] != provider.clientID {
						t.Error("wrong OAuth client")
					}
					if fields["grant_type"] == "refresh_token" {
						if fields["refresh_token"] != "synthetic-refresh" {
							t.Error("missing saved refresh token")
						}
						_, _ = io.WriteString(res, `{"access_token":"synthetic-rotated-token","refresh_token":"synthetic-rotated-refresh","expires_in":3600}`)
						return res.Result(), nil
					}
					if test.device {
						if fields["device_code"] != "synthetic-device" {
							t.Error("wrong device code")
						}
						polls++
						if polls == 1 {
							_, _ = io.WriteString(res, `{"error":"authorization_pending"}`)
							return res.Result(), nil
						}
					} else if fields["code_verifier"] == "" || fields["code"] != "synthetic-code" {
						t.Error("missing browser exchange fields")
					}
					_, _ = io.WriteString(res, `{"access_token":"synthetic-provider-token","refresh_token":"synthetic-refresh","expires_in":30}`)
				case r.Header.Get("Authorization") != "Bearer synthetic-rotated-token":
					t.Errorf("missing provider authorization for %s", r.URL.Path)
					res.WriteHeader(http.StatusUnauthorized)
				case strings.HasSuffix(r.URL.Path, "/models"):
					_, _ = io.WriteString(res, `{"data":[{"id":"synthetic-model"}]}`)
				case r.URL.Path == "/v1internal:fetchAvailableModels":
					_, _ = io.WriteString(res, `{"models":{"synthetic-model":{}}}`)
				case r.URL.Path == "/v1internal:loadCodeAssist":
					_, _ = io.WriteString(res, `{"cloudaicompanionProject":"synthetic-project"}`)
				case r.URL.Path == test.chatPath:
					res.Header().Set("Content-Type", "text/event-stream")
					_, _ = io.WriteString(res, test.stream)
				default:
					t.Errorf("unexpected provider request %s %s", r.Method, r.URL.Path)
					res.WriteHeader(http.StatusNotFound)
				}
				return res.Result(), nil
			})}

			start := httptest.NewRequest(http.MethodPost, "/oauth/start", strings.NewReader(`{"provider":"`+test.provider+`"}`))
			recorder := httptest.NewRecorder()
			s.startOAuth(recorder, start)
			var login modelOAuthResult
			if err := json.NewDecoder(recorder.Body).Decode(&login); err != nil || recorder.Code != http.StatusOK || login.State == "" || login.URL == "" {
				t.Fatalf("OAuth start failed: %d %+v", recorder.Code, login)
			}
			var connectionID uint
			if test.device {
				if login.UserCode != "ABCD" {
					t.Fatal("device login did not expose the user code")
				}
				var result modelOAuthResult
				for i := 0; i < 2; i++ {
					flow := s.oauth.flows[login.State]
					flow.nextPoll = time.Now().Add(-time.Second)
					s.oauth.flows[login.State] = flow
					recorder = httptest.NewRecorder()
					s.oauthStatus(recorder, httptest.NewRequest(http.MethodGet, "/oauth/status?state="+login.State, nil))
					if err := json.NewDecoder(recorder.Body).Decode(&result); err != nil {
						t.Fatal(err)
					}
					if i == 0 && result.Status != "wait" {
						t.Fatalf("pending device flow returned %s", result.Status)
					}
				}
				connectionID = result.ConnectionID
			} else {
				payload, _ := json.Marshal(map[string]string{
					"provider": test.provider, "state": login.State,
					"redirect_url": provider.redirect + "?code=synthetic-code&state=" + login.State,
				})
				recorder = httptest.NewRecorder()
				s.oauthCallback(recorder, httptest.NewRequest(http.MethodPost, "/oauth/callback", strings.NewReader(string(payload))))
				var result modelOAuthResult
				if err := json.NewDecoder(recorder.Body).Decode(&result); err != nil || recorder.Code != http.StatusOK {
					t.Fatalf("callback failed with %d: %v", recorder.Code, err)
				}
				connectionID = result.ConnectionID
			}
			if connectionID == 0 {
				t.Fatal("OAuth did not save a connection")
			}
			id := strconv.FormatUint(uint64(connectionID), 10)
			request := httptest.NewRequest(http.MethodGet, "/models", nil)
			request.SetPathValue("id", id)
			recorder = httptest.NewRecorder()
			s.models(recorder, request)
			if recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), "synthetic-model") {
				t.Fatalf("model list failed: %d %s", recorder.Code, recorder.Body)
			}
			request = httptest.NewRequest(http.MethodPost, "/chat", strings.NewReader(`{"model":"synthetic-model","messages":[{"role":"user","content":"hi"}]}`))
			request.SetPathValue("id", id)
			recorder = httptest.NewRecorder()
			s.chat(recorder, request)
			if recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), `"content":"hello"`) || !strings.Contains(recorder.Body.String(), "[DONE]") {
				t.Fatalf("chat failed: %d %s", recorder.Code, recorder.Body)
			}
		})
	}
}
