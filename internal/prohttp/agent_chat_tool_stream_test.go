package prohttp

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/ArturSaleev/Cavitate/internal/models"
)

func TestAgentChatToolStreamFlushesBeforeModelAndReportsFailure(t *testing.T) {
	finishRound := make(chan struct{})
	result := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(agentRunHeader, "test-run")
		writer := &agentRunWriter{ResponseWriter: w, stream: agentAPIResponse{observeOnly: true}}
		stream, err := startAgentChatToolStream(r.Context(), writer)
		if err != nil {
			result <- err.Error()
			return
		}
		defer stream.stop()
		run := &models.AgentRun{}
		next := func(ctx context.Context, _ string) (agentToolRound, error) {
			select {
			case <-ctx.Done():
				return agentToolRound{}, ctx.Err()
			case <-finishRound:
				return agentToolRound{}, errors.New("test provider failure")
			}
		}
		(modelConnections{}).runAgentToolRounds(stream, r.Context(), r.Context(), r.Context(), next, nil, run)
		if !writer.stream.failed {
			result <- "observer did not record the SSE error"
			return
		}
		result <- run.Summary
	}))
	defer server.Close()
	client := server.Client()
	client.Timeout = 3 * time.Second
	response, err := client.Get(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	reader := bufio.NewReader(response.Body)
	initial, err := reader.ReadString('\n')
	if err != nil || initial != ": working\n" || response.Header.Get(agentRunHeader) != "test-run" {
		t.Fatalf("stream did not expose the running request: %q (%v)", initial, err)
	}
	close(finishRound)
	body, err := io.ReadAll(reader)
	if err != nil || !strings.Contains(string(body), `"message":"model tool round failed: test provider failure"`) {
		t.Fatalf("missing terminal SSE error: %q (%v)", body, err)
	}
	if summary := <-result; summary != "provider_tool_round_failed" {
		t.Fatalf("unexpected run summary: %s", summary)
	}
}
