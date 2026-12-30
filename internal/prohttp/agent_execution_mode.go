package prohttp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/ArturSaleev/Cavitate/internal/models"
	"github.com/ArturSaleev/Cavitate/internal/workflow"
)

// Workflow steps call their assigned models directly, rather than re-entering
// the selected workflow of the agent that owns or performs a step.
func (s modelConnections) runAssignedWorkflow(w http.ResponseWriter, r *http.Request, input modelChatInput, parent *models.AgentRun) {
	if input.AgentSettings.WorkflowID == "" {
		modelError(w, 409, "select a workflow in the agent settings")
		return
	}
	var project models.Project
	if err := s.db.WithContext(r.Context()).First(&project, input.ProjectID).Error; err != nil {
		modelError(w, 404, "project not found")
		return
	}
	message := ""
	for i := len(input.Messages) - 1; i >= 0; i-- {
		if input.Messages[i].Role == "user" {
			message = input.Messages[i].Content
			break
		}
	}
	source := input.RunSource
	if source == "" {
		source = "chat"
	}
	if source == "rest" {
		source = "http"
	}
	value, _ := json.Marshal(map[string]any{"messages": input.Messages, "message": message, "text": message, "source": source})
	if len(value) > 64<<10 {
		modelError(w, 413, "workflow input exceeds 64 KiB")
		return
	}
	request := r.Clone(context.WithValue(r.Context(), automaticChannelReplyKey{}, true))
	request.SetPathValue("workflowID", input.AgentSettings.WorkflowID)
	capture := &workflowCompletionWriter{headers: make(http.Header)}
	s.executeWorkflowInput(capture, request, project, models.ProjectAgent{ID: input.AgentID, Settings: input.AgentSettings}, "", "", nil, value)
	if capture.status >= 400 {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(capture.status)
		_, _ = w.Write(capture.body.Bytes())
		return
	}
	var run models.AgentWorkflowRun
	if json.Unmarshal(capture.body.Bytes(), &run) != nil {
		modelError(w, 500, "could not read workflow result")
		return
	}
	if parent != nil {
		var steps []workflow.Step
		if json.Unmarshal([]byte(run.Steps), &steps) == nil {
			for _, step := range steps {
				status := "completed"
				if step.Error != "" {
					status = "failed"
				}
				parent.Steps = append(parent.Steps, models.AgentRunStep{Kind: "workflow", Name: step.NodeID, Status: status, RunID: step.RunID})
			}
		}
		s.saveAgentRun(r.Context(), parent)
	}
	if run.Status != "completed" {
		if parent != nil {
			parent.Summary = safeAgentFailure(fmt.Errorf("%s", run.Error))
			s.saveAgentRun(r.Context(), parent)
		}
		modelError(w, 502, "workflow failed: "+run.Error)
		return
	}
	text := run.Output
	// Plain text agent results are stored as JSON strings by the workflow engine.
	_ = json.Unmarshal([]byte(run.Output), &text)
	writeStreamHeaders(w)
	payload, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{
		"index": 0, "delta": map[string]string{"content": text}, "finish_reason": "stop",
	}}})
	_, _ = fmt.Fprintf(w, "data: %s\n\ndata: [DONE]\n\n", payload)
}

type workflowCompletionWriter struct {
	headers http.Header
	status  int
	body    bytes.Buffer
}

func (w *workflowCompletionWriter) Header() http.Header         { return w.headers }
func (w *workflowCompletionWriter) WriteHeader(status int)      { w.status = status }
func (w *workflowCompletionWriter) Write(p []byte) (int, error) { return w.body.Write(p) }
