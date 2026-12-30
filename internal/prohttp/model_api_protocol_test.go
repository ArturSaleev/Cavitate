package prohttp

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ArturSaleev/Cavitate/connectruntime"
)

func TestAPIProtocolSelection(t *testing.T) {
	for _, tc := range []struct {
		base, provider string
		responses      bool
	}{
		{"https://api.openai.com/v1", "", true},
		{"https://api.openai.com/v1/", "", true},
		{"https://generativelanguage.googleapis.com/v1beta/openai", "", false},
		{"http://localhost:11434/v1", "", false},
		{"https://api.openai.com.example.test/v1", "", false},
		{"", "codex", true}, {"", "xai", true}, {"", "claude", false},
	} {
		if got := connectionUsesResponses(ModelConnection{BaseURL: tc.base, Provider: tc.provider}); got != tc.responses {
			t.Errorf("%s %s: %v", tc.base, tc.provider, got)
		}
	}
}

func TestOpenAIAPIResponsesToolContinuation(t *testing.T) {
	for _, model := range []string{"gpt-6-luna", "gpt-6-sol", "future-model"} {
		t.Run(model, func(t *testing.T) {
			count := 0
			service := modelConnections{client: &http.Client{Transport: providerTestTransport(func(r *http.Request) (*http.Response, error) {
				count++
				if r.URL.String() != "https://api.openai.com/v1/responses" || r.Header.Get("Authorization") != "Bearer synthetic-key" {
					t.Fatalf("incorrect routing: %s", r.URL)
				}
				body, _ := io.ReadAll(r.Body)
				var payload map[string]any
				if json.Unmarshal(body, &payload) != nil || payload["model"] != model || payload["store"] != false {
					t.Fatalf("invalid payload: %s", body)
				}
				if strings.Contains(string(body), "reasoning_effort") {
					t.Fatal("model-specific workaround sent")
				}
				rec := httptest.NewRecorder()
				rec.Header().Set("Content-Type", "text/event-stream")
				if count == 1 {
					io.WriteString(rec, "data: {\"type\":\"response.completed\",\"response\":{\"output\":[{\"type\":\"reasoning\",\"id\":\"rs_1\",\"encrypted_content\":\"synthetic-reasoning\",\"summary\":[]},{\"type\":\"function_call\",\"name\":\"lookup\",\"call_id\":\"call_1\",\"arguments\":\"{}\"}],\"usage\":{\"input_tokens\":10,\"output_tokens\":3}}}\n\n")
				} else {
					if !strings.Contains(string(body), "function_call_output") || !strings.Contains(string(body), "synthetic-reasoning") || !strings.Contains(string(body), "fixture result") {
						t.Fatalf("continuation lost context: %s", body)
					}
					io.WriteString(rec, "data: {\"type\":\"response.completed\",\"response\":{\"output\":[{\"type\":\"message\",\"content\":[{\"type\":\"output_text\",\"text\":\"done\"}]}]}}\n\n")
				}
				return rec.Result(), nil
			})}}
			connection := ModelConnection{BaseURL: "https://api.openai.com/v1", APIKey: "synthetic-key"}
			// Exercise protocol dispatch as well as API-key transport.
			writer := &protocolUsageWriter{ResponseRecorder: httptest.NewRecorder()}
			request := httptest.NewRequest("POST", "/", nil)
			next, ok := service.toolRounds(writer, request, connection, modelChatInput{Model: model}, []connectruntime.AgentTool{{Name: "lookup"}})
			if !ok {
				t.Fatal("no protocol")
			}

			first, err := next(t.Context(), "")
			if err != nil || len(first.Calls) != 1 {
				t.Fatalf("first round: %+v %v", first, err)
			}
			if writer.usage == nil || writer.usage.InputTokens == nil || *writer.usage.InputTokens != 10 {
				t.Fatal("API usage lost")
			}
			first.AppendResults([]string{"fixture result"})
			final, err := next(t.Context(), "")
			if err != nil || final.Text != "done" || count != 2 {
				t.Fatalf("final: %+v %v requests=%d", final, err, count)
			}
		})
	}
}

type protocolUsageWriter struct {
	*httptest.ResponseRecorder
	usage *agentTokenUsage
}

func (w *protocolUsageWriter) setAgentUsage(usage *agentTokenUsage) { w.usage = usage }

func TestOpenAIAPIResponsesPlainChat(t *testing.T) {
	service := modelConnections{client: &http.Client{Transport: providerTestTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/v1/responses" {
			t.Fatalf("wrong protocol: %s", r.URL)
		}
		rec := httptest.NewRecorder()
		rec.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(rec, "data: {\"type\":\"response.output_text.delta\",\"delta\":\"fixture reply\"}\n\ndata: {\"type\":\"response.completed\",\"response\":{\"usage\":{\"input_tokens\":7,\"output_tokens\":2}}}\n\n")
		return rec.Result(), nil
	})}}
	writer := &protocolUsageWriter{ResponseRecorder: httptest.NewRecorder()}
	service.responsesChat(writer, httptest.NewRequest("POST", "/", nil), ModelConnection{BaseURL: "https://api.openai.com/v1", APIKey: "synthetic-key"}, modelChatInput{Model: "future-model"})
	if !strings.Contains(writer.Body.String(), "fixture reply") || !strings.Contains(writer.Body.String(), "[DONE]") || writer.usage == nil || writer.usage.OutputTokens == nil || *writer.usage.OutputTokens != 2 {
		t.Fatalf("stream or usage missing: %s %+v", writer.Body, writer.usage)
	}
}
