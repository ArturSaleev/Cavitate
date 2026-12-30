package prohttp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ArturSaleev/Cavitate/internal/models"
	"github.com/ArturSaleev/Cavitate/internal/storage"
)

func TestBackgroundTasksPersistScopeCancelAndComplete(t *testing.T) {
	store, err := storage.NewStore(filepath.Join(t.TempDir(), "jobs.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	db := store.DB()
	if err := db.AutoMigrate(&ModelConnection{}); err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	providerCanceled := make(chan struct{})
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload struct {
			Messages []modelChatMessage `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&payload)
		if len(payload.Messages) > 0 && payload.Messages[len(payload.Messages)-1].Content == "wait for cancellation" {
			close(started)
			<-r.Context().Done()
			close(providerCanceled)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"job result\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	defer provider.Close()
	conn := ModelConnection{Name: "Fixture", BaseURL: provider.URL}
	db.Create(&conn)
	project := models.Project{Name: "Jobs"}
	if err := store.CreateProject(t.Context(), &project); err != nil {
		t.Fatal(err)
	}
	state, err := readAgentState(models.InitialAgentWorkspace(project))
	if err != nil {
		t.Fatal(err)
	}
	state.Agents = append(state.Agents, models.ProjectAgent{ID: "child", ParentID: "main", Name: "Worker", Settings: models.AgentSettings{APIConnection: fmt.Sprint(conn.ID), APIModel: "fixture"}})
	body, _ := json.Marshal(state)
	db.Model(&models.AgentWorkspace{}).Where("project_id = ?", project.ID).Update("state", string(body))
	service := modelConnections{db: db, client: provider.Client()}
	if _, err := service.enqueueAgentTask(t.Context(), project.ID, "wrong-owner", "child", "task"); err == nil {
		t.Fatal("accepted foreign child")
	}
	canceled, err := service.enqueueAgentTask(t.Context(), project.ID, "main", "child", "cancel me")
	if err != nil {
		t.Fatal(err)
	}
	if err := service.cancelAgentTask(t.Context(), project.ID, "foreign", canceled.ID); err == nil {
		t.Fatal("foreign owner canceled task")
	}
	if err := service.cancelAgentTask(t.Context(), project.ID, "main", canceled.ID); err != nil {
		t.Fatal(err)
	}
	service.executeAgentTask(t.Context(), canceled)
	var saved models.AgentDelegation
	db.Take(&saved, "id = ?", canceled.ID)
	if saved.Status != "canceled" {
		t.Fatal("canceled job ran")
	}
	entry, err := service.enqueueAgentTask(t.Context(), project.ID, "main", "child", "work")
	if err != nil {
		t.Fatal(err)
	}
	service.executeAgentTask(t.Context(), entry)
	saved = models.AgentDelegation{}
	db.Take(&saved, "id = ?", entry.ID)
	if saved.Status != "completed" || saved.Result != "job result" || saved.RunID == "" {
		t.Fatalf("job did not finish: %+v", saved)
	}
	r := httptest.NewRequest("GET", "/", nil)
	if _, err := service.scopedAgentTask(r, project.ID, "foreign", entry.ID); err == nil {
		t.Fatal("foreign owner read result")
	}
	if _, err := service.scopedAgentTask(r, project.ID, "main", entry.ID); err != nil {
		t.Fatal(err)
	}
	waiting, err := service.enqueueAgentTask(t.Context(), project.ID, "main", "child", "wait for cancellation")
	if err != nil {
		t.Fatal(err)
	}
	stopped := make(chan struct{})
	go func() { defer close(stopped); service.executeAgentTask(t.Context(), waiting) }()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("task did not start")
	}
	if err := service.cancelAgentTask(t.Context(), project.ID, "main", waiting.ID); err != nil {
		t.Fatal(err)
	}
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("task did not stop")
	}
	select {
	case <-providerCanceled:
	case <-time.After(5 * time.Second):
		t.Fatal("provider request was not canceled")
	}
	var canceledRun models.AgentDelegation
	db.Take(&canceledRun, "id = ?", waiting.ID)
	if canceledRun.Status != "canceled" || canceledRun.RunID == "" {
		t.Fatalf("canceled task lost status or execution link: %+v", canceledRun)
	}
	// A previous running task must be failed after restart, never replayed.
	interrupted := models.AgentDelegation{ID: "interrupted", ProjectID: project.ID, AgentID: "main", Background: true, Status: "running"}
	db.Create(&interrupted)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); service.runAgentTasks(ctx) }()
	deadline := time.After(3 * time.Second)
	for {
		var current models.AgentDelegation
		db.Take(&current, "id = ?", interrupted.ID)
		if current.Status == "failed" && current.Error == "interrupted" {
			break
		}
		select {
		case <-deadline:
			cancel()
			<-done
			t.Fatal("running task not recovered")
		case <-time.After(10 * time.Millisecond):
		}
	}
	cancel()
	<-done
	// Early missing-model failures are visible in the execution journal.
	request := httptest.NewRequest("POST", "/", strings.NewReader(`{"messages":[{"role":"user","content":"hello"}]}`))
	request.SetPathValue("projectID", fmt.Sprint(project.ID))
	request.SetPathValue("agentID", "main")
	readiness := httptest.NewRecorder()
	service.agentReadiness(readiness, request)
	if readiness.Code != 200 || !strings.Contains(readiness.Body.String(), "model_not_configured") {
		t.Fatalf("missing readiness issue: %d %s", readiness.Code, readiness.Body.String())
	}
	response := httptest.NewRecorder()
	service.directAgentCompletion(response, request)
	var run models.AgentRun
	db.Take(&run, "id = ?", response.Header().Get(agentRunHeader))
	if response.Code != 409 || run.Summary != "model_not_configured" {
		t.Fatalf("preflight failure missing: %d %+v", response.Code, run)
	}
}
