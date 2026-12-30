package prohttp

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"sort"
	"strings"

	"github.com/ArturSaleev/Cavitate/connectruntime"
)

func (s modelConnections) chatToolRounds(connection ModelConnection, input modelChatInput, tools []connectruntime.AgentTool) agentToolNext {
	payload := completionPayload(input)
	definitions := make([]map[string]any, 0, len(tools))
	for _, tool := range tools {
		definitions = append(definitions, map[string]any{"type": "function", "function": functionSchema(tool, "parameters")})
	}
	payload["tools"] = definitions
	return func(ctx context.Context, finalInstruction string) (agentToolRound, error) {
		if finalInstruction != "" {
			payload["tool_choice"] = "none"
			messages := payload["messages"].([]map[string]any)
			if input.SystemPrompt != "" {
				messages = messages[1:]
			}
			system := map[string]any{"role": "system", "content": strings.TrimSpace(input.SystemPrompt + "\n\n" + finalInstruction)}
			payload["messages"] = append([]map[string]any{system}, messages...)
		}
		response, err := s.toolProviderRequest(ctx, connection, "/chat/completions", payload)
		if err != nil {
			return agentToolRound{}, err
		}
		var text, reasoning strings.Builder
		calls := make(map[int]agentFunctionCall)
		err = streamToolEvents(response, connection.Provider, func(data string) (bool, error) {
			if data == "[DONE]" {
				return true, nil
			}
			var event struct {
				Error   json.RawMessage
				Choices []struct {
					FinishReason string `json:"finish_reason"`
					Delta        struct {
						Content   string
						Reasoning string `json:"reasoning_content"`
						Calls     []struct {
							Index    int
							ID       string
							Function struct{ Name, Arguments string }
						} `json:"tool_calls"`
					}
				}
			}
			if json.Unmarshal([]byte(data), &event) != nil || hasProviderError(event.Error) {
				return false, errors.New("invalid Chat Completions event")
			}
			if len(event.Choices) == 0 {
				return false, nil
			}
			choice := event.Choices[0]
			text.WriteString(choice.Delta.Content)
			reasoning.WriteString(choice.Delta.Reasoning)
			for _, delta := range choice.Delta.Calls {
				call := calls[delta.Index]
				call.ID += delta.ID
				call.Name += delta.Function.Name
				call.Arguments += delta.Function.Arguments
				calls[delta.Index] = call
			}
			return choice.FinishReason != "", nil
		})
		if err != nil {
			return agentToolRound{Text: text.String()}, err
		}
		indices := make([]int, 0, len(calls))
		for index := range calls {
			indices = append(indices, index)
		}
		sort.Ints(indices)
		round := agentToolRound{Text: text.String()}
		assistantCalls := make([]map[string]any, 0, len(indices))
		for _, index := range indices {
			call := calls[index]
			if call.ID == "" || call.Name == "" {
				return agentToolRound{}, errors.New("provider returned an incomplete tool call")
			}
			round.Calls = append(round.Calls, call)
			assistantCalls = append(assistantCalls, map[string]any{
				"id": call.ID, "type": "function",
				"function": map[string]string{"name": call.Name, "arguments": call.Arguments},
			})
		}
		round.AppendResults = func(results []string) {
			messages := payload["messages"].([]map[string]any)
			assistant := map[string]any{"role": "assistant", "content": round.Text, "tool_calls": assistantCalls}
			if reasoning.Len() > 0 {
				assistant["reasoning_content"] = reasoning.String()
			}
			messages = append(messages, assistant)
			for i, output := range results {
				messages = append(messages, map[string]any{"role": "tool", "tool_call_id": round.Calls[i].ID, "content": output})
			}
			payload["messages"] = messages
		}
		return round, nil
	}
}

func (s modelConnections) responsesToolRounds(connection ModelConnection, input modelChatInput, tools []connectruntime.AgentTool, reportUsage func(*agentTokenUsage)) agentToolNext {
	items := make([]any, 0, len(input.Messages))
	for _, item := range responsesInput(input) {
		items = append(items, item)
	}
	definitions := make([]map[string]any, 0, len(tools))
	for _, tool := range tools {
		definition := functionSchema(tool, "parameters")
		definition["type"] = "function"
		definition["strict"] = false
		definitions = append(definitions, definition)
	}
	payload := map[string]any{
		"model": input.Model, "stream": true, "store": false,
		"instructions": agentSystemPrompt(input), "tools": definitions,
	}
	if connection.Provider == codexProvider || (connection.Provider == "" && connectionUsesResponses(connection)) {
		payload["include"] = []string{"reasoning.encrypted_content"}
	}
	return func(ctx context.Context, finalInstruction string) (agentToolRound, error) {
		if finalInstruction != "" {
			payload["tool_choice"] = "none"
			payload["instructions"] = agentSystemPrompt(input) + "\n\n" + finalInstruction
		}
		payload["input"] = items
		response, err := s.toolProviderRequest(ctx, connection, "/responses", payload)
		if err != nil {
			return agentToolRound{}, err
		}
		var text strings.Builder
		var output []json.RawMessage
		err = streamToolEvents(response, connection.Provider, func(data string) (bool, error) {
			if data == "[DONE]" {
				return true, nil
			}
			var event struct {
				Type     string
				Error    json.RawMessage
				Delta    string
				Item     json.RawMessage
				Response struct {
					Output []json.RawMessage
					Usage  *agentTokenUsage
				}
			}
			if json.Unmarshal([]byte(data), &event) != nil {
				return false, errors.New("invalid Responses event")
			}
			if event.Response.Usage != nil {
				reportUsage(event.Response.Usage)
			}
			if hasProviderError(event.Error) {
				return false, errors.New("invalid Responses event")
			}
			switch event.Type {
			case "response.output_text.delta":
				text.WriteString(event.Delta)
			case "response.output_item.done":
				if len(event.Item) > 0 {
					output = append(output, event.Item)
				}
			case "response.completed":
				if len(event.Response.Output) > 0 {
					output = event.Response.Output
				}
				return true, nil
			case "response.failed", "response.incomplete", "error":
				return false, errors.New("provider did not complete the response")
			}
			return false, nil
		})
		if err != nil {
			return agentToolRound{}, err
		}
		round := agentToolRound{Text: text.String()}
		for _, raw := range output {
			var item struct {
				Type, Name, Arguments string
				CallID                string `json:"call_id"`
				Content               []struct{ Type, Text string }
			}
			if json.Unmarshal(raw, &item) != nil {
				return agentToolRound{}, errors.New("invalid Responses output item")
			}
			if item.Type == "function_call" {
				if item.CallID == "" || item.Name == "" {
					return agentToolRound{}, errors.New("provider returned an incomplete tool call")
				}
				round.Calls = append(round.Calls, agentFunctionCall{ID: item.CallID, Name: item.Name, Arguments: item.Arguments})
			}
			if text.Len() == 0 && item.Type == "message" {
				for _, part := range item.Content {
					if part.Type == "output_text" {
						round.Text += part.Text
					}
				}
			}
		}
		round.AppendResults = func(results []string) {
			for _, raw := range output {
				items = append(items, raw)
			}
			for i, result := range results {
				items = append(items, map[string]any{"type": "function_call_output", "call_id": round.Calls[i].ID, "output": result})
			}
		}
		return round, nil
	}
}

func (s modelConnections) claudeToolRounds(connection ModelConnection, input modelChatInput, tools []connectruntime.AgentTool) agentToolNext {
	messages := claudeChatMessages(input)
	definitions := make([]map[string]any, 0, len(tools))
	for _, tool := range tools {
		definitions = append(definitions, functionSchema(tool, "input_schema"))
	}
	payload := map[string]any{
		"model": input.Model, "stream": false, "max_tokens": 4096,
		"system": agentSystemPrompt(input), "tools": definitions,
	}
	return func(ctx context.Context, finalInstruction string) (agentToolRound, error) {
		if finalInstruction != "" {
			payload["tool_choice"] = map[string]string{"type": "none"}
			payload["system"] = agentSystemPrompt(input) + "\n\n" + finalInstruction
		}
		payload["messages"] = messages
		response, err := s.toolProviderRequest(ctx, connection, "/v1/messages?beta=true", payload)
		if err != nil {
			return agentToolRound{}, err
		}
		defer response.Body.Close()
		var message struct {
			Content    []json.RawMessage
			StopReason string `json:"stop_reason"`
		}
		if json.NewDecoder(io.LimitReader(response.Body, 8<<20)).Decode(&message) != nil || message.StopReason == "" {
			return agentToolRound{}, errors.New("invalid Claude response")
		}
		round := agentToolRound{}
		for _, raw := range message.Content {
			var block struct {
				Type, ID, Name, Text string
				Input                json.RawMessage
			}
			if json.Unmarshal(raw, &block) != nil {
				return agentToolRound{}, errors.New("invalid Claude content block")
			}
			switch block.Type {
			case "text":
				round.Text += block.Text
			case "tool_use":
				if block.ID == "" || block.Name == "" {
					return agentToolRound{}, errors.New("provider returned an incomplete tool call")
				}
				round.Calls = append(round.Calls, agentFunctionCall{ID: block.ID, Name: block.Name, Arguments: string(block.Input)})
			}
		}
		round.AppendResults = func(results []string) {
			messages = append(messages, map[string]any{"role": "assistant", "content": message.Content})
			blocks := make([]map[string]any, 0, len(results))
			for i, result := range results {
				blocks = append(blocks, map[string]any{"type": "tool_result", "tool_use_id": round.Calls[i].ID, "content": result})
			}
			messages = append(messages, map[string]any{"role": "user", "content": blocks})
		}
		return round, nil
	}
}

func (s modelConnections) geminiToolRounds(connection ModelConnection, project string, input modelChatInput, tools []connectruntime.AgentTool) agentToolNext {
	request := antigravityChatRequest(input)
	declarations := make([]map[string]any, 0, len(tools))
	for _, tool := range tools {
		declarations = append(declarations, functionSchema(tool, "parametersJsonSchema"))
	}
	request["tools"] = []map[string]any{{"functionDeclarations": declarations}}
	contents := request["contents"].([]map[string]any)
	payload := map[string]any{
		"project": project, "model": input.Model, "userAgent": "antigravity", "requestType": "agent", "request": request,
	}
	return func(ctx context.Context, finalInstruction string) (agentToolRound, error) {
		if finalInstruction != "" {
			request["toolConfig"] = map[string]any{"functionCallingConfig": map[string]string{"mode": "NONE"}}
			request["systemInstruction"] = map[string]any{"parts": []map[string]string{
				{"text": strings.TrimSpace(input.SystemPrompt + "\n\n" + finalInstruction)},
			}}
		}
		request["contents"] = contents
		payload["requestId"] = "agent-" + oauthRandom()
		response, err := s.toolProviderRequest(ctx, connection, "/v1internal:streamGenerateContent?alt=sse", payload)
		if err != nil {
			return agentToolRound{}, err
		}
		round := agentToolRound{}
		var text strings.Builder
		var parts []json.RawMessage
		err = streamToolEvents(response, connection.Provider, func(data string) (bool, error) {
			if data == "[DONE]" {
				return true, nil
			}
			var event struct {
				Error    json.RawMessage
				Response struct {
					Candidates []struct {
						FinishReason string
						Content      struct{ Parts []json.RawMessage }
					}
				}
			}
			if json.Unmarshal([]byte(data), &event) != nil || hasProviderError(event.Error) {
				return false, errors.New("invalid Gemini event")
			}
			if len(event.Response.Candidates) == 0 {
				return false, nil
			}
			candidate := event.Response.Candidates[0]
			for _, raw := range candidate.Content.Parts {
				var part struct {
					Text         string
					Thought      bool
					FunctionCall *struct {
						ID, Name string
						Args     json.RawMessage
					}
				}
				if json.Unmarshal(raw, &part) != nil {
					return false, errors.New("invalid Gemini content part")
				}
				parts = append(parts, raw)
				if !part.Thought {
					text.WriteString(part.Text)
				}
				if part.FunctionCall != nil {
					call := part.FunctionCall
					if call.Name == "" {
						return false, errors.New("provider returned an incomplete tool call")
					}
					if len(call.Args) == 0 {
						call.Args = json.RawMessage("{}")
					}
					round.Calls = append(round.Calls, agentFunctionCall{ID: call.ID, Name: call.Name, Arguments: string(call.Args)})
				}
			}
			switch candidate.FinishReason {
			case "":
				return false, nil
			case "STOP", "MAX_TOKENS":
				return true, nil
			default:
				return false, errors.New("provider did not complete the response")
			}
		})
		if err != nil {
			return agentToolRound{}, err
		}
		round.Text = text.String()
		round.AppendResults = func(results []string) {
			contents = append(contents, map[string]any{"role": "model", "parts": parts})
			outputs := make([]map[string]any, 0, len(results))
			for i, result := range results {
				call := round.Calls[i]
				value := map[string]any{"name": call.Name, "response": map[string]string{"result": result}}
				if call.ID != "" {
					value["id"] = call.ID
				}
				outputs = append(outputs, map[string]any{"functionResponse": value})
			}
			contents = append(contents, map[string]any{"role": "user", "parts": outputs})
		}
		return round, nil
	}
}

func hasProviderError(value json.RawMessage) bool {
	return len(value) > 0 && string(value) != "null"
}
