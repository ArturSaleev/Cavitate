package prohttp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ArturSaleev/Cavitate/connectruntime"
	"github.com/ArturSaleev/Cavitate/internal/models"
	"github.com/ArturSaleev/Cavitate/internal/storage"
)

func TestAgentToolLoopProgressAndFinalization(t *testing.T) {
	store, err := storage.NewStore(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	service := modelConnections{db: store.DB()}

	t.Run("distinct calls can exceed twelve", func(t *testing.T) {
		executed := 0
		tool := connectruntime.AgentTool{Name: "read", Call: func(_ context.Context, arguments json.RawMessage) (any, error) {
			executed++
			return arguments, nil
		}}
		next := func(_ context.Context, final string) (agentToolRound, error) {
			if final != "" {
				t.Fatalf("unexpected early finalization: %s", final)
			}
			if executed == 18 {
				return agentToolRound{Text: "Overview complete"}, nil
			}
			return agentToolRound{
				Calls:         []agentFunctionCall{{Name: tool.Name, Arguments: fmt.Sprintf(`{"path":"file-%d"}`, executed)}},
				AppendResults: func([]string) {},
			}, nil
		}
		run, response := &models.AgentRun{}, httptest.NewRecorder()
		service.runAgentToolRounds(response, t.Context(), t.Context(), t.Context(), next, map[string]connectruntime.AgentTool{tool.Name: tool}, run)
		if executed != 18 || response.Code != 200 || !strings.Contains(response.Body.String(), "Overview complete") || run.Summary != "" {
			t.Fatalf("calls=%d status=%d summary=%s response=%s", executed, response.Code, run.Summary, response.Body)
		}
	})

	t.Run("three failures block the same canonical call", func(t *testing.T) {
		executed, otherExecuted, rounds := 0, 0, 0
		tool := connectruntime.AgentTool{Name: "read", Call: func(_ context.Context, arguments json.RawMessage) (any, error) {
			if strings.Contains(string(arguments), "other") {
				otherExecuted++
				return "other evidence", nil
			}
			executed++
			return nil, errors.New("file is unavailable")
		}}
		next := func(_ context.Context, final string) (agentToolRound, error) {
			if final != "" {
				if rounds != 5 {
					t.Fatalf("finalized after %d rounds", rounds)
				}
				return agentToolRound{Text: "Partial overview"}, nil
			}
			rounds++
			arguments := `{"folder":"repo","path":"missing"}`
			if rounds%2 == 0 {
				arguments = `{ "path": "missing", "folder": "repo" }`
			}
			if rounds == 4 {
				arguments = `{"folder":"repo","path":"other"}`
			}
			return agentToolRound{
				Calls: []agentFunctionCall{{Name: tool.Name, Arguments: arguments}},
				AppendResults: func(outputs []string) {
					if rounds == 3 && (!strings.Contains(outputs[0], "failed three times") || !strings.Contains(outputs[0], "file is unavailable")) {
						t.Errorf("third error lost the cause: %s", outputs[0])
					}
					if rounds == 5 && !strings.Contains(outputs[0], "blocked") {
						t.Errorf("fourth identical call was not marked blocked: %s", outputs[0])
					}
				},
			}, nil
		}
		run, response := &models.AgentRun{}, httptest.NewRecorder()
		service.runAgentToolRounds(response, t.Context(), t.Context(), t.Context(), next, map[string]connectruntime.AgentTool{tool.Name: tool}, run)
		if executed != 3 || otherExecuted != 1 || response.Code != 200 || !strings.Contains(response.Body.String(), "Partial overview") ||
			run.Summary != "tool_retry_blocked" || run.Steps[4].Summary != "tool_retry_blocked" {
			t.Fatalf("failed calls=%d other calls=%d run=%+v response=%s", executed, otherExecuted, run, response.Body)
		}
	})

	t.Run("identical successful rounds stop without progress", func(t *testing.T) {
		executed := 0
		tool := connectruntime.AgentTool{Name: "list", Call: func(context.Context, json.RawMessage) (any, error) {
			executed++
			return "same listing", nil
		}}
		next := func(_ context.Context, final string) (agentToolRound, error) {
			if final != "" {
				return agentToolRound{Text: "Listing summarized"}, nil
			}
			return agentToolRound{
				Calls:         []agentFunctionCall{{Name: tool.Name, Arguments: "{}"}},
				AppendResults: func([]string) {},
			}, nil
		}
		run, response := &models.AgentRun{}, httptest.NewRecorder()
		service.runAgentToolRounds(response, t.Context(), t.Context(), t.Context(), next, map[string]connectruntime.AgentTool{tool.Name: tool}, run)
		if executed != 3 || run.Summary != "tool_no_progress" || !strings.Contains(response.Body.String(), "Listing summarized") {
			t.Fatalf("calls=%d summary=%s response=%s", executed, run.Summary, response.Body)
		}
	})

	t.Run("tool deadline reserves a final request", func(t *testing.T) {
		workCtx, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
		defer cancel()
		next := func(ctx context.Context, final string) (agentToolRound, error) {
			if final == "" {
				return agentToolRound{}, ctx.Err()
			}
			if ctx.Err() != nil {
				t.Fatalf("final request got the expired tool context")
			}
			return agentToolRound{}, errors.New("provider unavailable")
		}
		run, response := &models.AgentRun{}, httptest.NewRecorder()
		service.runAgentToolRounds(response, workCtx, t.Context(), t.Context(), next, nil, run)
		if response.Code != 200 || run.Summary != "tool_time_budget" || !strings.Contains(response.Body.String(), "could not produce a final summary") {
			t.Fatalf("summary=%s response=%s", run.Summary, response.Body)
		}
	})
}
