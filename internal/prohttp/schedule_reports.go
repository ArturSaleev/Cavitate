package prohttp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/ArturSaleev/Cavitate/internal/models"
)

const scheduleReportInstruction = `
Верни только JSON без Markdown {"status":"completed","decision":"...","proposal":"..."}.
status = pending при ожидающих результатах или необходимости продолжить работу, partial при неполной проверке или ошибке, completed только при полном выполнении. Напиши по-русски решение с основанием и конкретное предложение владельцу, каждое до 700 символов без переносов строк, слешей, обратных кавычек и знака @. Только безопасная сводка, исключи секреты, персональные данные, код, ссылки, пути, команды и сырой вывод. Доставкой в личный Telegram владельца занимается Cavitate.`

// Only a local administrator can opt a schedule into outbound delivery.
func (s modelConnections) scheduleReportConnection(row models.AgentSchedule) (string, error) {
	if s.dataRoot == "" || !filepath.IsLocal(row.ID) || filepath.Base(row.ID) != row.ID {
		return "", nil
	}
	raw, err := os.ReadFile(filepath.Join(s.dataRoot, "schedule-reports", row.ID+".json"))
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	var route struct {
		Connection string `json:"connection"`
	}
	if err = json.Unmarshal(raw, &route); err != nil {
		return "", err
	}
	if route.Connection == "" {
		return "", errors.New("missing connection")
	}
	return route.Connection, nil
}

func scheduleFollowup(row models.AgentSchedule, pending bool, now time.Time, next *time.Time) *time.Time {
	if !pending || row.Continuation || next == nil {
		return nil
	}
	follow := now.Add(35 * time.Minute)
	loc, err := time.LoadLocation(row.TimeZone)
	if err != nil || !follow.Before(*next) || now.In(loc).YearDay() != follow.In(loc).YearDay() {
		return nil
	}
	return &follow
}

type scheduleReport struct{ Status, Decision, Proposal string }

func parseScheduleReport(body []byte) (scheduleReport, bool) {
	var response struct {
		Choices []struct{ Message struct{ Content string } }
	}
	var report scheduleReport
	if json.Unmarshal(body, &response) != nil || len(response.Choices) != 1 || json.Unmarshal([]byte(response.Choices[0].Message.Content), &report) != nil {
		return report, false
	}
	for _, field := range []string{report.Decision, report.Proposal} {
		if strings.TrimSpace(field) == "" || len([]rune(field)) > 700 || strings.ContainsAny(field, "/\\`@") || strings.IndexFunc(field, unicode.IsControl) >= 0 {
			return report, false
		}
	}
	return report, report.Status == "completed" || report.Status == "partial" || report.Status == "pending"
}

func scheduleOwnerID(connection string, access models.TelegramAccess) int64 {
	for _, m := range access.Members {
		if !m.Owner || m.Session != access.OwnerSession {
			continue
		}
		id, err := strconv.ParseInt(m.ID, 10, 64)
		if err != nil || id <= 0 {
			continue
		}
		sum := sha256.Sum256([]byte(connection + ":" + strconv.FormatInt(id, 10)))
		if m.Session == telegramSessionPrefix+hex.EncodeToString(sum[:]) {
			return id
		}
	}
	return 0
}

func (s modelConnections) sendScheduleReport(ctx context.Context, row models.AgentSchedule, connection, text string) bool {
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, "/", nil)
	bot, config, err := s.workflowPluginConnection(req, row.ProjectID, row.AgentID, connection)
	if err != nil || bot.Plugin != "telegram" || config.Token == "" {
		return false
	}
	var access models.TelegramAccess
	if s.db.WithContext(ctx).Where("connection_id=? AND project_id=?", connection, row.ProjectID).Take(&access).Error != nil {
		return false
	}
	id := scheduleOwnerID(connection, access)
	return id > 0 && s.telegramSendChunk(ctx, config.Token, id, text)
}

func (s modelConnections) finishScheduleReport(parent context.Context, row models.AgentSchedule, connection, runID, status string, body []byte) (string, string, bool) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(parent), 20*time.Second)
	defer cancel()
	message := "Плановое задание завершилось с ошибкой. Проверьте журнал Cavitate."
	pending, summary := false, ""
	if status == "completed" {
		var run models.AgentRun
		if runID != "" && s.db.WithContext(ctx).Where("id=? AND project_id=? AND agent_id=? AND source=?", runID, row.ProjectID, row.AgentID, "schedule").Take(&run).Error == nil {
			for _, step := range run.Steps {
				if step.Kind == "delegation" && step.Name == "start_subagent_task" && step.Status == "completed" {
					pending = true
				}
			}
		}
		report, valid := parseScheduleReport(body)
		if run.Summary != "" && report.Status == "completed" {
			report.Status = "partial"
		}
		if !valid {
			status, summary = "partial", "schedule_report_invalid"
			message = "Задание выполнено частично. Агент не вернул корректную сводку. Проверьте журнал Cavitate."
		} else {
			pending = report.Status == "pending" || pending
			title := "Плановое задание завершено."
			if report.Status != "completed" || pending {
				status = "partial"
				title = "Плановое задание выполнено частично."
			}
			message = title + "\nРешение — " + report.Decision + "\nПредложение — " + report.Proposal
		}
	}
	if !s.sendScheduleReport(ctx, row, connection, message) {
		slog.Warn("schedule Telegram report unavailable")
		if status == "completed" {
			status = "partial"
		}
		summary = "telegram_report_failed"
	}
	if status == "partial" && runID != "" {
		values := map[string]any{"status": status}
		if summary != "" {
			values["summary"] = summary
		}
		if err := s.db.WithContext(ctx).Model(&models.AgentRun{}).Where("id=? AND project_id=? AND agent_id=? AND source=? AND status=?", runID, row.ProjectID, row.AgentID, "schedule", "completed").Updates(values).Error; err != nil {
			slog.Warn("could not save partial schedule result")
		}
	}
	return status, runID, pending
}
