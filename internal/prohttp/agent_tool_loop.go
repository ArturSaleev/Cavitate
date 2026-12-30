package prohttp

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/ArturSaleev/Cavitate/connectruntime"
	"github.com/ArturSaleev/Cavitate/internal/models"
)

const maxRepeatedToolAttempts = 3
const agentToolTimeout = 5 * time.Minute
const agentToolFinalReserve = 20 * time.Second

var errAgentToolContextFull = errors.New("tool conversation exceeds 16 MiB")
var errAgentToolStreamIncomplete = errors.New("provider stream ended before completion")

type agentFunctionCall struct {
	ID        string
	Name      string
	Arguments string
}

type agentToolRound struct {
	Text          string
	Calls         []agentFunctionCall
	AppendResults func([]string)
}

type agentToolNext func(context.Context, string) (agentToolRound, error)

func (s modelConnections) runAgentTools(w http.ResponseWriter, r *http.Request, connection ModelConnection, input modelChatInput, run *models.AgentRun) bool {
	if input.ProjectID == 0 {
		return false
	}
	limit := agentToolTimeout
	if r.Context().Value(backgroundAgentTaskKey{}) != nil {
		limit = backgroundAgentTaskTimeout - time.Minute
	}
	requestCtx, finish := context.WithTimeout(r.Context(), limit)
	defer finish()
	deadline, _ := requestCtx.Deadline()
	ctx, cancel := context.WithDeadline(requestCtx, deadline.Add(-min(agentToolFinalReserve, time.Until(deadline)/4)))
	defer cancel()
	var tools []connectruntime.AgentTool
	if s.runtime != nil && s.runtime.AgentTools != nil &&
		len(input.AgentSettings.CLIIDs)+len(input.AgentSettings.MCPIDs)+len(input.AgentSettings.FileFolderIDs) > 0 {
		discoveryCtx, finishDiscovery := context.WithTimeout(ctx, 30*time.Second)
		assigned, err := s.runtime.AgentTools.AgentTools(discoveryCtx, input.ProjectID, input.AgentID)
		finishDiscovery()
		if err != nil {
			modelError(w, 502, err.Error())
			return true
		}
		tools = assigned
	}
	if !input.NoDelegation {
		delegate, err := s.delegationTool(r.WithContext(ctx), input)
		if err != nil {
			modelError(w, 500, "could not load subagents")
			return true
		}
		if delegate != nil {
			tools = append(tools, *delegate)
			tools = append(tools, s.backgroundTaskTools(input, delegate.Parameters)...)
		}
	}
	if s.db != nil && teamAllowed(s.db.WithContext(ctx), input.ProjectID, input.AgentID) {
		tools = append(tools, s.teamTool(input.ProjectID, input.AgentID))
	}
	tools = append(tools, s.memoryTool(input))
	if imageTool := s.imageTool(input); imageTool != nil {
		tools = append(tools, *imageTool)
	}
	if len(tools) == 0 {
		return false
	}
	byName := make(map[string]connectruntime.AgentTool, len(tools))
	if len(tools) > 64 {
		modelError(w, 400, "agent has more than 64 available tools")
		return true
	}
	total := 0
	for _, tool := range tools {
		total += len(tool.Parameters) + len(tool.Description)
		byName[tool.Name] = tool
	}
	if total > 256<<10 {
		modelError(w, 400, "agent tool definitions exceed 256 KiB")
		return true
	}
	next, ok := s.toolRounds(w, r.WithContext(ctx), connection, input, tools)
	if !ok {
		return true
	}

	if input.ChatID != "" && !input.DirectAgent && input.RunSource == "" {
		stream, err := startAgentChatToolStream(r.Context(), w)
		if err != nil {
			return true
		}
		defer stream.stop()
		w = stream
	}
	s.runAgentToolRounds(w, ctx, requestCtx, r.Context(), next, byName, run)
	return true
}

type agentToolCallKey struct {
	name string
	args [32]byte
}

func toolCallKey(call agentFunctionCall) agentToolCallKey {
	args := []byte(strings.TrimSpace(call.Arguments))
	if len(args) <= 64<<10 && json.Valid(args) {
		decoder := json.NewDecoder(bytes.NewReader(args))
		decoder.UseNumber()
		var value any
		if decoder.Decode(&value) == nil {
			if canonical, err := json.Marshal(value); err == nil {
				args = canonical
			}
		}
	}
	return agentToolCallKey{name: call.Name, args: sha256.Sum256(args)}
}

func (s modelConnections) runAgentToolRounds(w http.ResponseWriter, workCtx, finalCtx, parent context.Context, next agentToolNext, byName map[string]connectruntime.AgentTool, run *models.AgentRun) {
	failures := make(map[agentToolCallKey]int)
	var previousRound [32]byte
	repeatedRounds := 0
	var lastText string

	for {
		round, err := next(workCtx, "")
		switch {
		case parent.Err() != nil:
			return
		case workCtx.Err() != nil:
			finalizeAgentTools(w, finalCtx, parent, next, run, lastText, "tool_time_budget", "The time available for tool calls ran out.")
			return
		case errors.Is(err, errAgentToolContextFull):
			finalizeAgentTools(w, finalCtx, parent, next, run, lastText, "tool_context_budget", "The tool results exceeded the conversation size budget.")
			return
		case err != nil:
			run.Summary = "provider_tool_round_failed"
			if errors.Is(err, errAgentToolStreamIncomplete) {
				run.Summary = "incomplete"
				if round.Text != "" {
					writeStreamHeaders(w)
					chunk, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"delta": map[string]string{"content": round.Text}}}})
					failure, _ := json.Marshal(map[string]any{"error": map[string]string{"message": "model stream ended before completion"}})
					_, _ = fmt.Fprintf(w, "data: %s\n\ndata: %s\n\n", chunk, failure)
					return
				}
			}
			writeAgentToolError(w, "model tool round failed: "+err.Error())
			return
		case len(round.Calls) == 0:
			if strings.TrimSpace(round.Text) == "" {
				run.Summary = "empty_response"
				writeAgentToolError(w, "the model finished without returning an answer")
				return
			}
			writeAgentText(w, round.Text)
			return
		}
		if strings.TrimSpace(round.Text) != "" {
			lastText = round.Text
		}
		outputs := make([]string, len(round.Calls))
		signatures := make([]string, 0, len(round.Calls))
		allSucceeded := true
		var summary, reason string
		for i, call := range round.Calls {
			if parent.Err() != nil {
				return
			}
			if reason == "" && workCtx.Err() != nil {
				summary, reason = "tool_time_budget", "The time available for tool calls ran out."
			}
			if reason != "" {
				outputs[i] = `{"error":"tool call was skipped because the run is finishing"}`
				continue
			}
			key := toolCallKey(call)
			tool, allowed := byName[call.Name]
			step := models.AgentRunStep{Kind: tool.Kind, Name: tool.Label, Status: "running"}
			if !allowed {
				step.Kind, step.Name = "tool", "unassigned_tool"
			} else if step.Name == "" {
				step.Name = tool.Name
			}
			if failures[key] >= maxRepeatedToolAttempts {
				step.Status, step.Summary = "failed", "tool_retry_blocked"
				run.Steps = append(run.Steps, step)
				s.saveAgentRun(workCtx, run)
				outputs[i] = `{"error":"this call was blocked after three consecutive failures"}`
				summary, reason = "tool_retry_blocked", "A tool call was blocked after three consecutive failures with the same arguments."
				continue
			}
			run.Steps = append(run.Steps, step)
			s.saveAgentRun(workCtx, run)
			current := &run.Steps[len(run.Steps)-1]
			started := time.Now()
			outputs[i] = executeAgentTool(workCtx, tool, allowed, call.Arguments, current)
			current.DurationMS = time.Since(started).Milliseconds()
			s.saveAgentRun(workCtx, run)
			if current.Status == "completed" {
				delete(failures, key)
				signatures = append(signatures, fmt.Sprintf("%q:%x:%x", key.name, key.args, sha256.Sum256([]byte(outputs[i]))))
				continue
			}
			allSucceeded = false
			failures[key]++
			if failures[key] == maxRepeatedToolAttempts {
				body, _ := json.Marshal(map[string]any{
					"error":  "this tool call failed three times; do not repeat it with the same arguments",
					"result": json.RawMessage(outputs[i]),
				})
				outputs[i] = string(body)
			}
		}
		round.AppendResults(outputs)
		if reason == "" && workCtx.Err() != nil {
			summary, reason = "tool_time_budget", "The time available for tool calls ran out."
		}
		if reason == "" && allSucceeded {
			slices.Sort(signatures)
			fingerprint := sha256.Sum256([]byte(strings.Join(signatures, "\n")))
			if fingerprint == previousRound {
				repeatedRounds++
			} else {
				previousRound, repeatedRounds = fingerprint, 1
			}
			if repeatedRounds == maxRepeatedToolAttempts {
				summary, reason = "tool_no_progress", "The same tool calls returned the same results in three consecutive rounds."
			}
		} else {
			repeatedRounds = 0
			previousRound = [32]byte{}
		}
		if reason != "" {
			finalizeAgentTools(w, finalCtx, parent, next, run, lastText, summary, reason)
			return
		}
	}
}

func finalizeAgentTools(w http.ResponseWriter, ctx, parent context.Context, next agentToolNext, run *models.AgentRun, lastText, summary, reason string) {
	run.Summary = summary
	if parent.Err() != nil {
		return
	}
	instruction := reason + " Give a final answer in the user's language using the results already available. State what could not be verified. Do not call any tools."
	round, err := next(ctx, instruction)
	if parent.Err() != nil {
		return
	}
	if err == nil && strings.TrimSpace(round.Text) != "" {
		writeAgentText(w, round.Text)
		return
	}
	message := reason + " The model could not produce a final summary."
	if lastText != "" {
		message = lastText + "\n\n" + message
	}
	writeAgentText(w, message)
}

func writeAgentText(w http.ResponseWriter, content string) {
	if _, started := w.(*agentChatToolStream); !started {
		writeStreamHeaders(w)
	}
	chunk, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"delta": map[string]string{"content": content}}}})
	_, _ = fmt.Fprintf(w, "data: %s\n\ndata: [DONE]\n\n", chunk)
}

func executeAgentTool(ctx context.Context, tool connectruntime.AgentTool, allowed bool, arguments string, step *models.AgentRunStep) string {
	step.Status = "failed"
	switch {
	case !allowed:
		step.Summary = "unassigned_tool"
		return `{"error":"tool is not assigned to this agent"}`
	case len(arguments) > 64<<10 || !json.Valid([]byte(arguments)):
		step.Summary = "invalid_arguments"
		return `{"error":"invalid tool arguments"}`
	}
	if step.Kind == "delegation" {
		ctx = context.WithValue(ctx, delegationRunStepKey{}, step)
	}
	value, callErr := tool.Call(ctx, json.RawMessage(arguments))
	if callErr != nil {
		value = map[string]string{"error": callErr.Error()}
	}
	body, err := json.Marshal(value)
	if err != nil || len(body) > 64<<10 {
		step.Summary = "invalid_output"
		return `{"error":"tool output exceeds the supported size or format"}`
	}
	var result struct {
		IsError    bool              `json:"isError"`
		Content    []json.RawMessage `json:"content"`
		Structured struct {
			ExitCode *int `json:"exit_code"`
		} `json:"structuredContent"`
	}
	_ = json.Unmarshal(body, &result)
	if step.Kind == "cli" && tool.Name == "cli_execute" {
		step.ExitCode = result.Structured.ExitCode
	}
	if step.Kind == "mcp" && result.Content != nil {
		items := len(result.Content)
		step.ResultItems = &items
	}
	switch {
	case errors.Is(ctx.Err(), context.Canceled):
		step.Status, step.Summary = "canceled", "canceled"
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		step.Summary = "timeout"
	case callErr != nil || result.IsError:
		step.Summary = "tool_failed"
		if callErr != nil {
			switch {
			case strings.Contains(callErr.Error(), "file changed since"):
				step.Summary = "file_changed"
			case strings.Contains(callErr.Error(), "configured folder is unavailable"):
				step.Summary = "folder_unavailable"
			case strings.Contains(callErr.Error(), "not assigned"), strings.Contains(callErr.Error(), "does not allow editing"), strings.Contains(callErr.Error(), "reading only"):
				step.Summary = "folder_access_denied"
			}
		}
	default:
		step.Status, step.Summary = "completed", "result_returned"
	}
	return string(body)
}

func (s modelConnections) toolRounds(w http.ResponseWriter, r *http.Request, connection ModelConnection, input modelChatInput, tools []connectruntime.AgentTool) (agentToolNext, bool) {
	protocol := connection.Provider
	if connectionUsesResponses(connection) {
		protocol = codexProvider
	}
	switch protocol {
	case codexProvider, "xai":
		var usage agentTokenUsage
		return s.responsesToolRounds(connection, input, tools, func(round *agentTokenUsage) {
			if observer, ok := w.(interface{ setAgentUsage(*agentTokenUsage) }); ok {
				addAgentTokenCount(&usage.InputTokens, round.InputTokens)
				addAgentTokenCount(&usage.OutputTokens, round.OutputTokens)
				if round.InputDetails != nil {
					if usage.InputDetails == nil {
						usage.InputDetails = &agentTokenDetails{}
					}
					addAgentTokenCount(&usage.InputDetails.CachedTokens, round.InputDetails.CachedTokens)
				}
				if round.OutputDetails != nil {
					if usage.OutputDetails == nil {
						usage.OutputDetails = &agentTokenDetails{}
					}
					addAgentTokenCount(&usage.OutputDetails.ReasoningTokens, round.OutputDetails.ReasoningTokens)
				}
				total := round.TotalTokens
				if total == nil && round.InputTokens != nil && round.OutputTokens != nil {
					value := *round.InputTokens + *round.OutputTokens
					total = &value
				}
				addAgentTokenCount(&usage.TotalTokens, total)
				observer.setAgentUsage(&usage)
			}
		}), true
	case "claude":
		return s.claudeToolRounds(connection, input, tools), true
	case "antigravity":
		project, ok := s.antigravityProject(w, r, connection)
		if !ok {
			return nil, false
		}
		return s.geminiToolRounds(connection, project, input, tools), true
	default:
		return s.chatToolRounds(connection, input, tools), true
	}
}

func (s modelConnections) toolProviderRequest(ctx context.Context, connection ModelConnection, path string, body map[string]any) (*http.Response, error) {
	data, err := json.Marshal(body)
	if err != nil {
		return nil, errors.New("invalid provider payload")
	}
	if len(data) > 16<<20 {
		return nil, errAgentToolContextFull
	}
	if connection.Provider != "" {
		response, err := s.providerRequest(ctx, connection, http.MethodPost, path, data)
		if err != nil {
			return nil, errors.New("provider rejected the request or is unreachable")
		}
		return response, nil
	}
	response, err := s.upstream(ctx, http.MethodPost, connection.BaseURL+path, connection.APIKey, json.RawMessage(data))
	if err != nil {
		return nil, errors.New("provider rejected the request or is unreachable")
	}
	return response, nil
}

func streamToolEvents(response *http.Response, provider string, consume func(string) (bool, error)) error {
	defer response.Body.Close()
	mediaType, _, _ := mime.ParseMediaType(response.Header.Get("Content-Type"))
	var source io.Reader = response.Body
	if mediaType == "" && provider == codexProvider {
		reader := bufio.NewReader(source)
		if codexStreamPrefix(reader) {
			mediaType = "text/event-stream"
		}
		source = reader
	}
	if mediaType != "text/event-stream" {
		return errors.New("provider did not return SSE")
	}
	scanner := bufio.NewScanner(io.LimitReader(source, 8<<20))
	scanner.Buffer(make([]byte, 16<<10), 2<<20)
	var data []string
	for scanner.Scan() {
		line := scanner.Text()
		if value, ok := strings.CutPrefix(line, "data:"); ok {
			data = append(data, strings.TrimPrefix(value, " "))
		}
		if line != "" || len(data) == 0 {
			continue
		}
		done, err := consume(strings.Join(data, "\n"))
		if err != nil || done {
			return err
		}
		data = data[:0]
	}
	return errAgentToolStreamIncomplete
}

func codexStreamPrefix(reader *bufio.Reader) bool {
	prefix, _ := reader.Peek(6)
	return bytes.HasPrefix(prefix, []byte("event:")) || bytes.HasPrefix(prefix, []byte("data:"))
}

func functionSchema(tool connectruntime.AgentTool, parameterKey string) map[string]any {
	description := tool.Description
	if len(description) > 1024 {
		description = strings.ToValidUTF8(description[:1024], "")
	}
	var schema map[string]any
	if json.Unmarshal(tool.Parameters, &schema) != nil || schema == nil {
		schema = make(map[string]any)
	}
	if _, ok := schema["type"]; !ok {
		schema["type"] = "object"
	}
	return map[string]any{"name": tool.Name, "description": description, parameterKey: schema}
}
