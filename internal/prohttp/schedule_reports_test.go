package prohttp

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ArturSaleev/Cavitate/internal/models"
	"github.com/ArturSaleev/Cavitate/internal/storage"
)

func TestScheduleReportOwnerAndFollowup(t *testing.T) {
	root := t.TempDir()
	store, err := storage.NewStore(filepath.Join(root, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	db := store.DB()
	sent := 0
	service := modelConnections{db: db, dataRoot: root, client: &http.Client{Transport: telegramTestTransport(func(r *http.Request) (*http.Response, error) {
		var body struct {
			ID   int64 `json:"chat_id"`
			Text string
		}
		if json.NewDecoder(r.Body).Decode(&body) != nil || body.ID != 77 || !strings.Contains(body.Text, "Выбрана тема") || !strings.Contains(body.Text, "Проверить статью") {
			t.Error("unexpected notification")
		}
		sent++
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"ok":true}`))}, nil
	})}}
	row := models.AgentSchedule{ID: "daily", ProjectID: 1, AgentID: "main", TimeZone: "Asia/Almaty"}
	if err = os.Mkdir(filepath.Join(root, "schedule-reports"), 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(root, "schedule-reports", "daily.json"), []byte(`{"connection":"bot"}`), 0600); err != nil {
		t.Fatal(err)
	}
	connection, err := service.scheduleReportConnection(row)
	if err != nil || connection != "bot" {
		t.Fatal("missing report route")
	}
	encrypted, err := service.encryptAPIKey(`{"token":"synthetic"}`)
	if err != nil {
		t.Fatal(err)
	}
	session := fmt.Sprintf("%s%x", telegramSessionPrefix, sha256.Sum256([]byte("bot:77")))
	access := models.TelegramAccess{ProjectID: 1, ConnectionID: "bot", OwnerSession: session, Members: []models.TelegramMember{{ID: "77", Owner: true, Session: session}}}
	run := models.AgentRun{ProjectID: 1, AgentID: "main", Source: "schedule", Status: "completed", ID: "run", Steps: []models.AgentRunStep{{Kind: "delegation", Name: "start_subagent_task", Status: "completed"}}}
	for _, item := range []any{&models.WorkflowPluginConnection{ID: "bot", AgentID: "main", ProjectID: 1, Plugin: "telegram", Credentials: encrypted}, &access, &run} {
		if err = db.Create(item).Error; err != nil {
			t.Fatal(err)
		}
	}
	body := []byte(`{"choices":[{"message":{"content":"{\"status\":\"completed\",\"decision\":\"Выбрана тема\",\"proposal\":\"Проверить статью\"}"}}]}`)
	status, _, pending := service.finishScheduleReport(t.Context(), row, connection, "run", "completed", body)
	if status != "partial" || !pending || sent != 1 || db.First(&run).Error != nil || run.Status != "partial" {
		t.Fatalf("status=%s pending=%v sent=%d", status, pending, sent)
	}
	now := time.Date(2026, 12, 21, 4, 0, 0, 0, time.UTC)
	next := now.Add(24 * time.Hour)
	if follow := scheduleFollowup(row, pending, now, &next); follow == nil || follow.Sub(now) != 35*time.Minute {
		t.Fatal("no continuation")
	}
	row.Continuation = true
	if scheduleFollowup(row, true, now, &next) != nil {
		t.Fatal("repeated continuation")
	}
	access.Members[0].ID = "78"
	if scheduleOwnerID("bot", access) != 0 {
		t.Fatal("accepted mismatched session")
	}
	if err = db.Delete(&access).Error; err != nil {
		t.Fatal(err)
	}
	status, _, _ = service.finishScheduleReport(t.Context(), row, connection, "", "completed", body)
	if status != "partial" || sent != 1 {
		t.Fatal("revoked owner")
	}
	if _, valid := parseScheduleReport([]byte("unexpected raw text")); valid {
		t.Fatal("accepted raw response")
	}
}
