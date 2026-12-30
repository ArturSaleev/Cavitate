package prohttp

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ArturSaleev/Cavitate/internal/models"
	"github.com/ArturSaleev/Cavitate/internal/storage"
)

func TestScheduleNext(t *testing.T) {
	now := time.Date(2026, 11, 6, 4, 1, 0, 0, time.UTC) // Friday 09:01 in Almaty
	input := scheduleInput{Cron: "0 9 * * 1-5", TimeZone: "Asia/Almaty"}
	next, err := input.next(now, true)
	if err != nil || !next.Equal(time.Date(2026, 11, 9, 4, 0, 0, 0, time.UTC)) {
		t.Fatalf("weekday schedule: next=%v, err=%v", next, err)
	}
	input.Cron, input.OnceAt = "", "2026-11-06T09:00"
	if _, err := input.next(now, true); err == nil {
		t.Fatal("accepted a past one-time execution")
	}
	input.TimeZone, input.OnceAt = "America/New_York", "2026-03-08T02:30"
	if _, err := input.next(now, false); err == nil {
		t.Fatal("accepted a local time that does not exist during the DST transition")
	}
}

func TestAgentScheduleDispatch(t *testing.T) {
	store, err := storage.NewStore(filepath.Join(t.TempDir(), "cavitate.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	db := store.DB()
	if err := db.AutoMigrate(&ModelConnection{}); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var request modelChatInput
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil ||
			request.Model != "fixture-model" || len(request.Messages) == 0 ||
			request.Messages[len(request.Messages)-1].Content != "Check the inbox" {
			t.Error("scheduled request did not use the saved model and task")
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Inbox checked\"}}]}\n\ndata: [DONE]\n\n")
	}))
	defer provider.Close()
	connection := ModelConnection{Name: "Fixture", BaseURL: provider.URL}
	if err := db.Create(&connection).Error; err != nil {
		t.Fatal(err)
	}
	project := models.Project{Name: "Schedules"}
	if err := store.CreateProject(t.Context(), &project); err != nil {
		t.Fatal(err)
	}
	state, err := readAgentState(models.InitialAgentWorkspace(project))
	if err != nil {
		t.Fatal(err)
	}
	state.Agents[0].Settings.APIConnection = fmt.Sprint(connection.ID)
	state.Agents[0].Settings.APIModel = "fixture-model"
	encoded, _ := json.Marshal(state)
	if err := db.Model(&models.AgentWorkspace{}).Where("project_id = ?", project.ID).Update("state", string(encoded)).Error; err != nil {
		t.Fatal(err)
	}

	service := modelConnections{db: db, client: provider.Client()}
	invoke := func(method, body string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(method, "/", strings.NewReader(body))
		request.SetPathValue("projectID", fmt.Sprint(project.ID))
		request.SetPathValue("agentID", "main")
		response := httptest.NewRecorder()
		service.agentSchedules(response, request)
		return response
	}
	response := invoke(http.MethodPost, fmt.Sprintf(
		`{"prompt":"Check the inbox","time_zone":"UTC","once_at":%q,"enabled":true}`,
		time.Now().UTC().Add(time.Hour).Format(scheduleDateTime)))
	var row models.AgentSchedule
	if response.Code != http.StatusCreated || json.Unmarshal(response.Body.Bytes(), &row) != nil || row.NextRun == nil {
		t.Fatalf("schedule creation: %d %s", response.Code, response.Body)
	}
	response = invoke(http.MethodGet, "")
	var list []models.AgentSchedule
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &list) != nil || len(list) != 1 || list[0].ID != row.ID {
		t.Fatalf("schedule list: %d %s", response.Code, response.Body)
	}

	// Move the due time back rather than waiting for the wall clock.
	if err := db.Model(&row).Update("next_run", time.Now().UTC().Add(-time.Minute)).Error; err != nil {
		t.Fatal(err)
	}
	var dispatchers sync.WaitGroup
	for range 2 {
		dispatchers.Go(func() {
			if err := service.dispatchAgentSchedules(t.Context()); err != nil {
				t.Error(err)
			}
		})
	}
	dispatchers.Wait()
	id := row.ID
	row = models.AgentSchedule{}
	if err := db.Take(&row, "id = ?", id).Error; err != nil {
		t.Fatal(err)
	}
	if row.Enabled || row.NextRun != nil || row.Status != "completed" || row.RunID == "" || calls.Load() != 1 {
		t.Fatalf("unexpected one-time run result: enabled=%v next=%v status=%q run=%q calls=%d",
			row.Enabled, row.NextRun, row.Status, row.RunID, calls.Load())
	}
	var run models.AgentRun
	if err := db.Take(&run, "id = ?", row.RunID).Error; err != nil || run.Source != "schedule" || run.Status != "completed" {
		t.Fatalf("scheduled run history: %+v (%v)", run, err)
	}
}
