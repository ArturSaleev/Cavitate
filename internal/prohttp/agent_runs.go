package prohttp

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/ArturSaleev/Cavitate/internal/models"
	"github.com/ArturSaleev/Cavitate/internal/proauth"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const agentRunHeader = "X-Cavitate-Run-ID"
const agentRunTimeout = 6 * time.Minute

type delegationRunStepKey struct{}

func lockAgentWorkspace(tx *gorm.DB, projectID uint, workspace *models.AgentWorkspace) error {
	// Acquire the SQLite write lock before reading to avoid upgrading a read transaction.
	if tx.Dialector.Name() == "sqlite" {
		if err := tx.Model(&models.AgentWorkspace{}).Where("project_id = ?", projectID).
			UpdateColumn("version", gorm.Expr("version")).Error; err != nil {
			return err
		}
	}
	return tx.Clauses(clause.Locking{Strength: "UPDATE"}).Take(workspace, "project_id = ?", projectID).Error
}

func (s modelConnections) startAgentRun(ctx context.Context, input modelChatInput) (models.AgentRun, error) {
	run := models.AgentRun{
		ID: uuid.NewString(), ProjectID: input.ProjectID, AgentID: input.AgentID, ChatID: input.ChatID,
		Source: input.RunSource, Status: "running", Steps: []models.AgentRunStep{},
	}
	if run.Source == "" {
		run.Source = "chat"
	}
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var workspace models.AgentWorkspace
		if err := lockAgentWorkspace(tx, run.ProjectID, &workspace); err != nil {
			return err
		}
		state, err := readAgentState(workspace)
		if err != nil {
			return err
		}
		for _, agent := range state.Agents {
			if agent.ID != run.AgentID {
				continue
			}
			run.AgentName = agent.Name
			if run.ChatID == "" {
				return tx.Create(&run).Error
			}
			for _, chat := range agent.Chats {
				if chat.ID == run.ChatID {
					return tx.Create(&run).Error
				}
			}
		}
		return gorm.ErrRecordNotFound
	})
	if taskID, ok := ctx.Value(backgroundAgentTaskKey{}).(string); ok && err == nil {
		s.db.WithContext(ctx).Model(&models.AgentDelegation{}).Where("id = ? AND target_id = ? AND status = ?", taskID, run.AgentID, "running").Update("run_id", run.ID)
	}
	return run, err
}

func (s modelConnections) saveAgentRun(ctx context.Context, run *models.AgentRun) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	steps, _ := json.Marshal(run.Steps)
	if err := s.db.WithContext(ctx).Model(&models.AgentRun{}).Where("id = ?", run.ID).
		Updates(map[string]any{"steps": string(steps), "status": run.Status, "summary": run.Summary, "duration_ms": run.DurationMS}).Error; err != nil {
		slog.Warn("could not update agent run", "run_id", run.ID)
	}
}

// Observe the existing SSE protocol while forwarding the original bytes and flushes.
type agentRunWriter struct {
	http.ResponseWriter
	stream agentAPIResponse
}

func (w *agentRunWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *agentRunWriter) setAgentUsage(usage *agentTokenUsage) {
	if observer, ok := w.ResponseWriter.(interface{ setAgentUsage(*agentTokenUsage) }); ok {
		observer.setAgentUsage(usage)
	}
}

func (w *agentRunWriter) WriteHeader(status int) {
	w.stream.WriteHeader(status)
	w.ResponseWriter.WriteHeader(status)
}

func (w *agentRunWriter) Write(p []byte) (int, error) {
	if w.stream.status < 400 && !w.stream.failed {
		_, _ = w.stream.Write(p)
	}
	n, err := w.ResponseWriter.Write(p)
	if err != nil {
		w.stream.failed = true
	}
	return n, err
}

func (s modelConnections) finishAgentRun(ctx context.Context, run *models.AgentRun, writer *agentRunWriter) {
	run.DurationMS = time.Since(run.CreatedAt).Milliseconds()
	switch {
	case writer.stream.status >= 400 || run.Summary == "provider_tool_round_failed" || run.Summary == "empty_response":
		run.Status = "failed"
		if run.Summary == "" {
			switch writer.stream.status {
			case 401, 403:
				run.Summary = "provider_auth_failed"
			case 429:
				run.Summary = "provider_rate_limited"
			case 408, 504:
				run.Summary = "timeout"
			default:
				run.Summary = "request_failed"
			}
		}
	case !writer.stream.failed && writer.stream.finishReason != "":
		run.Status = "completed"
	case errors.Is(ctx.Err(), context.Canceled):
		run.Status, run.Summary = "canceled", "canceled"
		if run.Source == "chat" {
			run.Summary = "chat_connection_closed"
		}
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		run.Status, run.Summary = "failed", "timeout"
	default:
		run.Status = "failed"
		if run.Summary == "" {
			run.Summary = "incomplete"
		}
	}
	s.saveAgentRun(ctx, run)
}

func (s modelConnections) agentRun(w http.ResponseWriter, r *http.Request) {
	project, ok := (agentProjects{db: s.db}).project(w, r)
	if !ok {
		return
	}
	var run models.AgentRun
	err := s.db.WithContext(r.Context()).Take(&run, "project_id = ? AND id = ?", project.ID, r.PathValue("runID")).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		modelError(w, 404, "agent run not found")
		return
	}
	if err != nil {
		modelError(w, 500, "could not load agent run")
		return
	}
	markInterruptedAgentRun(&run)
	w.Header().Set("Cache-Control", "no-store")
	proauth.WriteJSON(w, http.StatusOK, run)
}

func (s modelConnections) agentRESTRuns(w http.ResponseWriter, r *http.Request) {
	project, agent, ok := s.requestedAgent(w, r)
	if !ok {
		return
	}
	runs := []models.AgentRun{}
	sources := []string{"rest"}
	if r.URL.Query().Get("include") == "images" {
		sources = append(sources, "image", "schedule", "telegram")
	}
	if r.URL.Query().Get("includeChat") == "1" {
		sources = append(sources, "chat", "delegation", "workflow")
	}
	query := s.db.WithContext(r.Context()).Model(&models.AgentRun{}).
		Where("project_id = ? AND agent_id = ? AND source IN ?", project.ID, agent.ID, sources)
	withTotal := r.URL.Query().Get("withTotal") == "1"
	var total int64
	if withTotal {
		if err := query.Count(&total).Error; err != nil {
			modelError(w, 500, "could not count agent runs")
			return
		}
	}
	err := query.Order("created_at DESC, id DESC").Limit(20).Find(&runs).Error
	if err != nil {
		modelError(w, 500, "could not load agent runs")
		return
	}
	for i := range runs {
		markInterruptedAgentRun(&runs[i])
	}
	w.Header().Set("Cache-Control", "no-store")
	if withTotal {
		proauth.WriteJSON(w, http.StatusOK, map[string]any{"runs": runs, "total": total})
		return
	}
	proauth.WriteJSON(w, http.StatusOK, runs)
}

func markInterruptedAgentRun(run *models.AgentRun) {
	if run.Source == "chat" && run.Status == "canceled" && run.Summary == "canceled" {
		run.Summary = "chat_connection_closed"
	}
	timeout := agentRunTimeout
	if run.Source == "delegation" {
		timeout = backgroundAgentTaskTimeout
	}
	if run.Status == "running" && time.Since(run.CreatedAt) > timeout+time.Minute {
		run.Status, run.Summary = "failed", "interrupted"
		run.DurationMS = 0
		for i := range run.Steps {
			if run.Steps[i].Status == "running" {
				run.Steps[i].Status, run.Steps[i].Summary = "failed", "interrupted"
			}
		}
	}
}

func (s modelConnections) agentOffice(w http.ResponseWriter, r *http.Request) {
	project, ok := (agentProjects{db: s.db}).project(w, r)
	if !ok {
		return
	}
	runs := []models.AgentRun{}
	// Show active work before the latest completed run, even with concurrent calls.
	err := s.db.WithContext(r.Context()).Raw(`
		SELECT * FROM (
			SELECT agent_runs.*, ROW_NUMBER() OVER (
				PARTITION BY agent_id
				ORDER BY CASE WHEN status = 'running' AND created_at >= ? THEN 0 ELSE 1 END,
					created_at DESC, id DESC
			) AS office_rank
			FROM agent_runs WHERE project_id = ?
		) AS ranked WHERE office_rank = 1
	`, time.Now().Add(-backgroundAgentTaskTimeout-time.Minute), project.ID).Scan(&runs).Error
	if err != nil {
		modelError(w, 500, "could not load agent office")
		return
	}
	for i := range runs {
		markInterruptedAgentRun(&runs[i])
	}
	w.Header().Set("Cache-Control", "no-store")
	proauth.WriteJSON(w, http.StatusOK, runs)
}

// Preflight errors must remain visible even when no model request was started.
func (s modelConnections) recordAgentPreflightFailure(r *http.Request, w http.ResponseWriter, projectID uint, agentID, source, summary string) {
	run, err := s.startAgentRun(r.Context(), modelChatInput{ProjectID: projectID, AgentID: agentID, RunSource: source})
	if err != nil {
		return
	}
	run.Status, run.Summary = "failed", summary
	s.saveAgentRun(r.Context(), &run)
	w.Header().Set(agentRunHeader, run.ID)
}
