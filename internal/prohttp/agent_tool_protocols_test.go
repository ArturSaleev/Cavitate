package prohttp

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ArturSaleev/Cavitate/connectruntime"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestNativeToolRoundTrips(t *testing.T) {
	const responseCall = `{"type":"response.output_item.done","item":{"type":"function_call","name":"lookup","call_id":"call_1","arguments":"{}"}}`
	const responseText = `{"type":"response.output_text.delta","delta":"fixture reply"}`
	const responseDone = `{"type":"response.completed"}`
	for _, tc := range []struct {
		provider     string
		first, final []string
		resultKey    string
		contentType  string
	}{
		{"codex", []string{responseCall, responseDone}, []string{responseText, responseDone}, "function_call_output", "text/event-stream"},
		{"xai", []string{responseCall, responseDone}, []string{responseText, responseDone}, "function_call_output", "text/event-stream"},
		{"kimi", []string{
			`{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"call_1","function":{"name":"lookup","arguments":"{"}}]}}]}`,
			`{"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"}"}}]},"finish_reason":"tool_calls"}]}`,
		}, []string{`{"choices":[{"delta":{"content":"fixture reply"},"finish_reason":"stop"}]}`}, "tool_call_id", "text/event-stream"},
		{"claude", []string{`{"content":[{"type":"tool_use","id":"call_1","name":"lookup","input":{}}],"stop_reason":"tool_use"}`},
			[]string{`{"content":[{"type":"text","text":"fixture reply"}],"stop_reason":"end_turn"}`}, "tool_result", "application/json"},
		{"antigravity", []string{`{"response":{"candidates":[{"finishReason":"STOP","content":{"parts":[{"functionCall":{"name":"lookup","args":{}},"thoughtSignature":"fixture-signature"}]}}]}}`},
			[]string{`{"response":{"candidates":[{"finishReason":"STOP","content":{"parts":[{"text":"fixture reply"}]}}]}}`}, "functionResponse", "text/event-stream"},
	} {
		t.Run(tc.provider, func(t *testing.T) {
			root := t.TempDir()
			db, err := gorm.Open(sqlite.Open(filepath.Join(root, "model.db")), &gorm.Config{})
			if err != nil {
				t.Fatal(err)
			}
			sqlDB, err := db.DB()
			if err != nil {
				t.Fatal(err)
			}
			defer sqlDB.Close()
			if err := db.AutoMigrate(&ModelConnection{}); err != nil {
				t.Fatal(err)
			}
			service := modelConnections{db: db, dataRoot: root, oauth: &modelOAuth{apiURL: "https://example.test"}}
			connection := ModelConnection{Provider: tc.provider, Name: "Fixture"}
			if err := service.saveProviderTokens(t.Context(), &connection, providerTokens{Access: "synthetic-token", Expiry: time.Now().Add(time.Hour)}); err != nil {
				t.Fatal(err)
			}
			count := 0
			service.client = &http.Client{Transport: providerTestTransport(func(request *http.Request) (*http.Response, error) {
				recorder := httptest.NewRecorder()
				if request.URL.Path == "/v1internal:loadCodeAssist" {
					_, _ = io.WriteString(recorder, `{"cloudaicompanionProject":"fixture"}`)
					return recorder.Result(), nil
				}
				count++
				body, _ := io.ReadAll(request.Body)
				if !json.Valid(body) || !strings.Contains(string(body), "lookup") {
					t.Error("tool schema missing")
				}
				events := tc.first
				if count == 2 {
					events = tc.final
					if !strings.Contains(string(body), "Finish from existing evidence.") {
						t.Error("final instruction missing")
					}
					switch tc.provider {
					case "antigravity":
						if !strings.Contains(string(body), `"functionCallingConfig":{"mode":"NONE"}`) {
							t.Error("Gemini final request still permits tool calls")
						}
					case "claude":
						if !strings.Contains(string(body), `"tool_choice":{"type":"none"}`) {
							t.Error("Claude final request still permits tool calls")
						}
					default:
						if !strings.Contains(string(body), `"tool_choice":"none"`) {
							t.Error("final request still permits tool calls")
						}
					}
					if !strings.Contains(string(body), tc.resultKey) || !strings.Contains(string(body), "fixture output") {
						t.Errorf("tool result missing for %s", tc.provider)
					}
					if tc.provider == "antigravity" && !strings.Contains(string(body), "fixture-signature") {
						t.Error("lost Gemini thought signature")
					}
				}
				recorder.Header().Set("Content-Type", tc.contentType)
				for _, event := range events {
					if tc.contentType == "text/event-stream" {
						event = "data: " + event + "\n\n"
					}
					_, _ = io.WriteString(recorder, event)
				}
				return recorder.Result(), nil
			})}
			tools := []connectruntime.AgentTool{{Name: "lookup", Parameters: json.RawMessage(`{"type":"object"}`)}}
			input := modelChatInput{Model: "fixture", Messages: []modelChatMessage{{Role: "user", Content: "lookup"}}}
			next, ok := service.toolRounds(httptest.NewRecorder(), httptest.NewRequest("POST", "/", nil), connection, input, tools)
			if !ok {
				t.Fatal("could not prepare provider")
			}
			first, err := next(t.Context(), "")
			if err != nil || len(first.Calls) != 1 || first.Calls[0].Name != "lookup" || first.Calls[0].Arguments != "{}" {
				t.Fatalf("wrong tool round: %+v, %v", first.Calls, err)
			}
			first.AppendResults([]string{"fixture output"})
			final, err := next(t.Context(), "Finish from existing evidence.")
			if err != nil || len(final.Calls) != 0 || final.Text != "fixture reply" {
				t.Fatalf("wrong final round: %+v, %v", final.Calls, err)
			}
		})
	}
}
