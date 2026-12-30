package prohttp

import (
	"bufio"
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

func TestCodexConnectionExchangesRefreshesAndStreams(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			if err := r.ParseForm(); err != nil || r.Form.Get("client_id") != codexClientID {
				t.Errorf("invalid OAuth request")
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			switch r.Form.Get("grant_type") {
			case "authorization_code":
				if r.Form.Get("code_verifier") != "synthetic-verifier" || r.Form.Get("code") != "synthetic-code" {
					t.Error("expected PKCE exchange")
				}
				_, _ = io.WriteString(w, `{"access_token":"synthetic-initial","refresh_token":"synthetic-refresh","expires_in":30}`)
			case "refresh_token":
				if r.Form.Get("refresh_token") != "synthetic-refresh" {
					t.Error("expected saved refresh token")
				}
				_, _ = io.WriteString(w, `{"access_token":"synthetic-rotated","refresh_token":"synthetic-refresh-2","expires_in":3600}`)
			default:
				t.Error("unexpected OAuth grant")
				w.WriteHeader(http.StatusBadRequest)
			}
		case "/models", "/responses":
			if r.Header.Get("Authorization") != "Bearer synthetic-rotated" {
				t.Error("expected refreshed access token")
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			if r.URL.Path == "/models" {
				_, _ = io.WriteString(w, `{"models":[{"slug":"synthetic-model"}]}`)
				return
			}
			var body struct {
				Model string `json:"model"`
				Input []struct {
					Role string `json:"role"`
				} `json:"input"`
				Stream bool `json:"stream"`
				Store  bool `json:"store"`
			}
			if json.NewDecoder(r.Body).Decode(&body) != nil || body.Model != "synthetic-model" ||
				!body.Stream || body.Store || len(body.Input) != 1 || body.Input[0].Role != "user" {
				t.Error("invalid Codex Responses payload")
			}
			// Suppress net/http sniffing to reproduce Codex omitting Content-Type.
			w.Header()["Content-Type"] = nil
			_, _ = io.WriteString(w, "event: response.output_text.delta\ndata: {\"type\":\"response.output_text.delta\",\"delta\":\"hello\"}\n\n"+
				"data: {\"type\":\"response.completed\"}\n\n")
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()

	root := t.TempDir()
	db, err := gorm.Open(sqlite.Open(filepath.Join(root, "test.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&ModelConnection{}); err != nil {
		t.Fatal(err)
	}
	s := modelConnections{
		db: db, dataRoot: root, client: upstream.Client(),
		oauth: &modelOAuth{tokenURL: upstream.URL + "/token", apiURL: upstream.URL, flows: map[string]modelOAuthFlow{
			"synthetic-state": {verifier: "synthetic-verifier", owner: "synthetic-owner", status: "wait", expires: time.Now().Add(time.Minute)},
		}},
	}

	if _, status, _ := s.finishProvider(t.Context(), "synthetic-state", "synthetic-code", "other-owner", codexProvider); status != http.StatusBadRequest {
		t.Fatalf("wrong OAuth owner returned %d", status)
	}
	result, status, message := s.finishProvider(t.Context(), "synthetic-state", "synthetic-code", "synthetic-owner", codexProvider)
	if status != http.StatusOK || result.ConnectionID == 0 {
		t.Fatalf("OAuth completion returned %d: %s", status, message)
	}
	if _, status, _ := s.finishProvider(t.Context(), "synthetic-state", "synthetic-code", "synthetic-owner", codexProvider); status != http.StatusBadRequest {
		t.Fatalf("OAuth replay returned %d", status)
	}
	var connection ModelConnection
	if err := db.First(&connection, result.ConnectionID).Error; err != nil || strings.Contains(connection.APIKey, "synthetic-") {
		t.Fatal("OAuth credentials should be encrypted in storage")
	}

	request := httptest.NewRequest(http.MethodGet, "/models", nil)
	request.SetPathValue("id", strconv.FormatUint(uint64(result.ConnectionID), 10))
	recorder := httptest.NewRecorder()
	s.models(recorder, request)
	if recorder.Code != http.StatusOK || strings.TrimSpace(recorder.Body.String()) != `["synthetic-model"]` {
		t.Fatalf("unexpected model list: %d %s", recorder.Code, recorder.Body)
	}

	request = httptest.NewRequest(http.MethodPost, "/chat", strings.NewReader(`{"model":"synthetic-model","messages":[{"role":"user","content":"hi"}]}`))
	request.SetPathValue("id", strconv.FormatUint(uint64(result.ConnectionID), 10))
	recorder = httptest.NewRecorder()
	s.chat(recorder, request)
	if recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), `"content":"hello"`) ||
		!strings.Contains(recorder.Body.String(), "data: [DONE]") {
		t.Fatalf("unexpected Codex stream: %d %s", recorder.Code, recorder.Body)
	}
}

func TestCodexOAuthURLUsesPKCE(t *testing.T) {
	s := modelConnections{oauth: &modelOAuth{flows: make(map[string]modelOAuthFlow)}}
	request := httptest.NewRequest(http.MethodPost, "/oauth/start", strings.NewReader(`{"provider":"codex"}`))
	recorder := httptest.NewRecorder()
	s.startOAuth(recorder, request)
	var result modelOAuthResult
	if err := json.Unmarshal(recorder.Body.Bytes(), &result); err != nil || recorder.Code != http.StatusOK {
		t.Fatalf("OAuth start failed: %d", recorder.Code)
	}
	target, err := url.Parse(result.URL)
	if err != nil || target.Host != "auth.openai.com" || target.Query().Get("state") != result.State ||
		target.Query().Get("redirect_uri") != codexRedirect || target.Query().Get("code_challenge_method") != "S256" ||
		target.Query().Get("code_challenge") == "" || result.State == "" {
		t.Fatal("invalid Codex authorization URL")
	}
}

func TestCodexStreamWithoutContentType(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		valid      bool
	}{
		{"event", "event: response.output_text.delta\ndata: {\"type\":\"response.output_text.delta\",\"delta\":\"hello\"}\n\ndata: {\"type\":\"response.completed\"}\n\n", true},
		{"data", "data: {\"type\":\"response.output_text.delta\",\"delta\":\"hello\"}\n\ndata: {\"type\":\"response.completed\"}\n\n", true},
		{"json", `{ "error": "synthetic" }`, false},
		{"html", "<html>synthetic</html>", false},
		{"empty", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reader := bufio.NewReader(strings.NewReader(tc.body))
			if got := codexStreamPrefix(reader); got != tc.valid {
				t.Fatalf("stream detection = %v, want %v", got, tc.valid)
			}
			if tc.valid {
				recorder := httptest.NewRecorder()
				translateProviderStream(recorder, reader, codexProvider)
				if !strings.Contains(recorder.Body.String(), `"content":"hello"`) || !strings.Contains(recorder.Body.String(), "data: [DONE]") {
					t.Fatalf("stream prefix lost: %s", recorder.Body)
				}
			}
		})
	}
}

func TestCodexStreamPassesUsageThroughAgentRunWriter(t *testing.T) {
	for _, kind := range []string{"response.completed", "response.incomplete"} {
		t.Run(kind, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			adapter := &agentAPIResponse{downstream: recorder, headers: make(http.Header)}
			writer := &agentRunWriter{ResponseWriter: adapter, stream: agentAPIResponse{observeOnly: true}}
			body := `data: {"type":"` + kind + `","response":{"usage":{"input_tokens":12,"output_tokens":3,"total_tokens":15}}}` + "\n\n"
			translateProviderStream(writer, strings.NewReader(body), codexProvider)
			if adapter.usage == nil || adapter.usage.TotalTokens == nil || *adapter.usage.TotalTokens != 15 {
				t.Fatalf("usage = %+v", adapter.usage)
			}
		})
	}
}
