package prohttp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata"

	"github.com/ArturSaleev/Cavitate/internal/models"
	"github.com/ArturSaleev/Cavitate/internal/proauth"
	"github.com/google/uuid"
	"github.com/robfig/cron/v3"
	"gorm.io/gorm"
)

const (
	scheduleInterval = 5 * time.Second
	scheduleTimeout  = agentRunTimeout
	scheduleDateTime = "2006-01-02T15:04"
)

var scheduleParser = cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow)

type scheduleInput struct {
	Prompt   string `json:"prompt"`
	TimeZone string `json:"time_zone"`
	OnceAt   string `json:"once_at"`
	Cron     string `json:"cron"`
	Enabled  bool   `json:"enabled"`
}

func (input *scheduleInput) next(now time.Time, requireFuture bool) (*time.Time, error) {
	if input.TimeZone == "" || input.TimeZone == "Local" {
		return nil, errors.New("use an IANA time zone, such as Asia/Almaty or UTC")
	}
	zone, err := time.LoadLocation(input.TimeZone)
	if err != nil {
		return nil, errors.New("invalid time zone")
	}
	var next time.Time
	switch {
	case input.OnceAt != "" && input.Cron == "":
		next, err = time.ParseInLocation(scheduleDateTime, input.OnceAt, zone)
		if err != nil || next.Format(scheduleDateTime) != input.OnceAt {
			return nil, errors.New("invalid local date or time")
		}
		if requireFuture && !next.After(now) {
			return nil, errors.New("one-time execution must be in the future")
		}
	case input.OnceAt == "" && input.Cron != "":
		if len(strings.Fields(input.Cron)) != 5 || strings.Contains(input.Cron, "=") {
			return nil, errors.New("cron requires five fields: minute, hour, day, month, weekday")
		}
		rule, err := scheduleParser.Parse(input.Cron)
		if err != nil {
			return nil, errors.New("invalid cron expression")
		}
		next = rule.Next(now.In(zone))
		if next.IsZero() {
			return nil, errors.New("cron has no upcoming execution")
		}
	default:
		return nil, errors.New("provide a date and time or a cron expression")
	}
	next = next.UTC()
	return &next, nil
}

func (s modelConnections) registerScheduleRoutes(mux *http.ServeMux, auth *proauth.Service, base string) {
	for _, pattern := range []string{"GET " + base, "POST " + base, "PUT " + base + "/{scheduleID}", "DELETE " + base + "/{scheduleID}"} {
		mux.HandleFunc(pattern, proauth.Middleware(auth, "pro:admin", s.agentSchedules))
	}
}

func (s modelConnections) agentSchedules(w http.ResponseWriter, r *http.Request) {
	project, agent, ok := s.requestedAgent(w, r)
	if !ok {
		return
	}
	db := s.db.WithContext(r.Context())
	owned := db.Model(&models.AgentSchedule{}).Where("project_id = ? AND agent_id = ?", project.ID, agent.ID)
	item := owned.Session(&gorm.Session{}).Where("id = ?", r.PathValue("scheduleID"))
	switch r.Method {
	case http.MethodGet:
		rows := []models.AgentSchedule{}
		if err := owned.Order("next_run, id").Find(&rows).Error; err != nil {
			modelError(w, 500, "could not load schedules")
			return
		}
		for i := range rows {
			if rows[i].Status == "running" && rows[i].LastRun != nil && time.Since(*rows[i].LastRun) > scheduleTimeout+time.Minute {
				rows[i].Status = "interrupted"
			}
		}
		w.Header().Set("Cache-Control", "no-store")
		proauth.WriteJSON(w, http.StatusOK, rows)
	case http.MethodDelete:
		result := item.Delete(&models.AgentSchedule{})
		if result.Error != nil {
			modelError(w, 500, "could not delete schedule")
		} else if result.RowsAffected == 0 {
			modelError(w, 404, "schedule not found")
		} else {
			proauth.WriteJSON(w, http.StatusOK, map[string]bool{"ok": true})
		}
	default:
		var input scheduleInput
		if !readBoundedModelJSON(w, r, &input, 128<<10) {
			return
		}
		input.Prompt = strings.TrimSpace(input.Prompt)
		input.TimeZone = strings.TrimSpace(input.TimeZone)
		input.Cron = strings.TrimSpace(input.Cron)
		if input.Prompt == "" || len(input.Prompt) > 64_000 || len(input.TimeZone) > 100 || len(input.Cron) > 128 {
			modelError(w, 400, "a prompt of at most 64000 bytes and a valid schedule are required")
			return
		}
		next, err := input.next(time.Now(), input.Enabled)
		if err != nil {
			modelError(w, 400, err.Error())
			return
		}
		if !input.Enabled {
			next = nil
		}
		if r.Method == http.MethodPost {
			row := models.AgentSchedule{
				ID: uuid.NewString(), ProjectID: project.ID, AgentID: agent.ID,
				Prompt: input.Prompt, TimeZone: input.TimeZone, OnceAt: input.OnceAt,
				Cron: input.Cron, Enabled: input.Enabled, NextRun: next,
			}
			err := db.Transaction(func(tx *gorm.DB) error {
				var workspace models.AgentWorkspace
				if err := lockAgentWorkspace(tx, project.ID, &workspace); err != nil {
					return err
				}
				state, err := readAgentState(workspace)
				if err != nil {
					return err
				}
				for _, candidate := range state.Agents {
					if candidate.ID == agent.ID {
						return tx.Create(&row).Error
					}
				}
				return gorm.ErrRecordNotFound
			})
			if errors.Is(err, gorm.ErrRecordNotFound) {
				modelError(w, 404, "agent not found")
				return
			}
			if err != nil {
				modelError(w, 500, "could not create schedule")
				return
			}
			proauth.WriteJSON(w, http.StatusCreated, row)
			return
		}
		result := item.Updates(map[string]any{
			"prompt": input.Prompt, "time_zone": input.TimeZone, "once_at": input.OnceAt,
			"cron": input.Cron, "enabled": input.Enabled, "next_run": next, "continuation": false, "revision": gorm.Expr("revision + 1"),
		})
		if result.Error != nil {
			modelError(w, 500, "could not update schedule")
		} else if result.RowsAffected == 0 {
			modelError(w, 404, "schedule not found")
		} else {
			proauth.WriteJSON(w, http.StatusOK, map[string]bool{"ok": true})
		}
	}
}

func (s modelConnections) runAgentSchedules(ctx context.Context) {
	ticker := time.NewTicker(scheduleInterval)
	defer ticker.Stop()
	for ctx.Err() == nil {
		if err := s.dispatchAgentSchedules(ctx); err != nil && ctx.Err() == nil {
			slog.Warn("agent schedule dispatch failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s modelConnections) dispatchAgentSchedules(ctx context.Context) error {
	db := s.db.WithContext(ctx)
	now := time.Now().UTC()
	var due []models.AgentSchedule
	if err := db.Where("enabled = ? AND next_run <= ? AND (status <> ? OR last_run < ?)",
		true, now, "running", now.Add(-scheduleTimeout-time.Minute)).
		Order("next_run, id").Limit(32).Find(&due).Error; err != nil {
		return err
	}
	for _, row := range due {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		started := time.Now().UTC()
		var next *time.Time
		if row.Cron != "" {
			input := scheduleInput{Cron: row.Cron, TimeZone: row.TimeZone}
			next, _ = input.next(started, false)
		}
		// Advance the occurrence before invoking the agent. Replaying an interrupted
		// run could duplicate side effects from MCP or CLI tools.
		result := db.Model(&models.AgentSchedule{}).
			Where("id = ? AND revision = ?", row.ID, row.Revision).
			Updates(map[string]any{
				"next_run": next, "enabled": next != nil, "last_run": started, "status": "running",
				"run_id": "", "continuation": false, "revision": gorm.Expr("revision + 1"),
			})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			continue
		}
		status, runID, pending := s.executeAgentSchedule(ctx, row)
		updates := map[string]any{"status": status, "run_id": runID}
		if follow := scheduleFollowup(row, pending, time.Now().UTC(), next); follow != nil {
			updates["next_run"], updates["continuation"] = follow, true
		}
		finalCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		err := s.db.WithContext(finalCtx).Model(&models.AgentSchedule{}).
			Where("id = ? AND last_run = ? AND revision = ?", row.ID, started, row.Revision+1).
			Updates(updates).Error
		cancel()
		if err != nil {
			return err
		}
	}
	return nil
}

func (s modelConnections) executeAgentSchedule(parent context.Context, row models.AgentSchedule) (string, string, bool) {
	ctx, cancel := context.WithTimeout(parent, scheduleTimeout)
	defer cancel()
	connection, configErr := s.scheduleReportConnection(row)
	if configErr != nil {
		slog.Warn("invalid schedule report configuration")
		return "failed", "", false
	}
	if connection != "" {
		if row.Continuation {
			row.Prompt += "\nЭто продолжение. Забери результаты, не запускай новые фоновые задачи и не дублируй выполненное."
		}
		row.Prompt += scheduleReportInstruction
	}
	body, _ := json.Marshal(map[string]any{"messages": []modelChatMessage{{Role: "user", Content: row.Prompt}}})
	request, _ := http.NewRequestWithContext(ctx, http.MethodPost, "/completions", bytes.NewReader(body))
	request.SetPathValue("projectID", strconv.FormatUint(uint64(row.ProjectID), 10))
	request.SetPathValue("agentID", row.AgentID)
	response := &workflowCompletionWriter{headers: make(http.Header), status: http.StatusOK}
	s.runDirectAgentCompletion(response, request, "schedule")
	status := "completed"
	switch {
	case ctx.Err() != nil:
		status = "interrupted"
	case response.status == http.StatusLocked:
		status = "skipped"
	case response.status >= 400:
		status = "failed"
	}
	runID := response.headers.Get(agentRunHeader)
	if connection == "" || status == "skipped" {
		return status, runID, false
	}
	return s.finishScheduleReport(parent, row, connection, runID, status, response.body.Bytes())
}
