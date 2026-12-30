package prohttp

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ArturSaleev/Cavitate/internal/models"
	"github.com/ArturSaleev/Cavitate/internal/storage"
)

func TestReadAgentImageRequiresCompletedPNG(t *testing.T) {
	var fixture bytes.Buffer
	if err := png.Encode(&fixture, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	item := fmt.Sprintf(`data: {"type":"response.output_item.done","item":{"type":"image_generation_call","result":%q}}`+"\n\n",
		base64.StdEncoding.EncodeToString(fixture.Bytes()))
	completed := `data: {"type":"response.completed","response":{"status":"completed","usage":{"total_tokens":37}}}` + "\n\n"
	result, usage, err := readAgentImage(strings.NewReader(item + completed))
	if usage == nil || usage.TotalTokens == nil || *usage.TotalTokens != 37 {
		t.Fatalf("usage = %+v", usage)
	}
	if err != nil || !bytes.Equal(result, fixture.Bytes()) {
		t.Fatalf("unexpected PNG result: %v", err)
	}
	for _, stream := range []string{item, completed, item + `data: {"type":"response.failed"}` + "\n\n"} {
		if _, _, err := readAgentImage(strings.NewReader(stream)); err == nil {
			t.Fatal("incomplete or invalid stream accepted")
		}
	}
}

func TestAgentImageAppearsInActivityAndHistory(t *testing.T) {
	root := t.TempDir()
	store, err := storage.NewStore(filepath.Join(root, "image.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	db := store.DB()
	if err := db.AutoMigrate(&ModelConnection{}); err != nil {
		t.Fatal(err)
	}
	service := modelConnections{db: db, dataRoot: root, oauth: &modelOAuth{}}
	connection := ModelConnection{Provider: codexProvider, Name: "Fixture"}
	if err := service.saveProviderTokens(t.Context(), &connection, providerTokens{Access: "fixture", Expiry: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	project := models.Project{Name: "Image test"}
	if err := store.CreateProject(t.Context(), &project); err != nil {
		t.Fatal(err)
	}
	state, err := readAgentState(models.InitialAgentWorkspace(project))
	if err != nil {
		t.Fatal(err)
	}
	state.Agents[0].Settings.APIConnection = "unused-text-connection"
	state.Agents[0].Settings.Images = &models.AgentImageSettings{Enabled: true, Connection: fmt.Sprint(connection.ID), Model: "fixture-image-model", HostModel: "fixture-host-model"}
	state.Agents[0].Settings.APIModel = "fixture-text-model"
	encoded, _ := json.Marshal(state)
	if err := db.Model(&models.AgentWorkspace{}).Where("project_id = ?", project.ID).Update("state", string(encoded)).Error; err != nil {
		t.Fatal(err)
	}
	request := func(method, path, body string) *http.Request {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.SetPathValue("projectID", fmt.Sprint(project.ID))
		r.SetPathValue("agentID", "main")
		return r
	}
	list := func(handler http.HandlerFunc, path string) []models.AgentRun {
		w := httptest.NewRecorder()
		handler(w, request(http.MethodGet, path, ""))
		var runs []models.AgentRun
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &runs) != nil {
			t.Fatalf("list runs failed: %d %s", w.Code, w.Body)
		}
		return runs
	}
	var fixture bytes.Buffer
	if err := png.Encode(&fixture, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	service.client = &http.Client{Transport: providerTestTransport(func(r *http.Request) (*http.Response, error) {
		var payload struct {
			Model string `json:"model"`
			Tools []struct {
				Model string `json:"model"`
			} `json:"tools"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Fatal(err)
		}
		if payload.Model != "fixture-host-model" || len(payload.Tools) != 1 || payload.Tools[0].Model != "fixture-image-model" {
			t.Fatalf("configured image models not used: %+v", payload)
		}
		runs := list(service.agentOffice, "/")
		if len(runs) != 1 || runs[0].Source != "image" || runs[0].Status != "running" {
			t.Fatalf("active image run missing: %+v", runs)
		}
		w := httptest.NewRecorder()
		fmt.Fprintf(w, `data: {"type":"response.completed","response":{"output":[{"type":"image_generation_call","result":%q}]}}`+"\n\n",
			base64.StdEncoding.EncodeToString(fixture.Bytes()))
		return w.Result(), nil
	})}
	response := httptest.NewRecorder()
	service.agentImage(response, request(http.MethodPost, "/", `{"prompt":"Synthetic image"}`))
	if response.Header().Get("X-Cavitate-Model") != "fixture-host-model" || response.Header().Get("X-Cavitate-Image-Model") != "fixture-image-model" || response.Header().Get("X-Cavitate-Usage-Components") == "" {
		t.Fatal("image accounting headers missing")
	}
	runID := response.Header().Get(agentRunHeader)
	if response.Code != 200 || runID == "" || !bytes.Equal(response.Body.Bytes(), fixture.Bytes()) {
		t.Fatalf("image response failed: %d", response.Code)
	}
	runs := list(service.agentRESTRuns, "/?include=images")
	if len(runs) != 1 || runs[0].ID != runID || runs[0].Status != "completed" ||
		len(runs[0].Steps) != 1 || runs[0].Steps[0].Name != "fixture-image-model · 1024x1024" {
		t.Fatalf("completed image run missing: %+v", runs)
	}
	if len(list(service.agentRESTRuns, "/")) != 0 {
		t.Fatal("legacy REST history must exclude image runs")
	}
	chatRun := models.AgentRun{
		ID: "canceled-chat", ProjectID: project.ID, AgentID: "main",
		Source: "chat", Status: "canceled", Summary: "canceled",
	}
	if err := db.Create(&chatRun).Error; err != nil {
		t.Fatal(err)
	}
	if runs := list(service.agentRESTRuns, "/?include=images"); len(runs) != 1 || runs[0].Source != "image" {
		t.Fatalf("existing API unexpectedly included chat runs: %+v", runs)
	}
	if runs := list(service.agentRESTRuns, "/?includeChat=1"); len(runs) != 1 ||
		runs[0].ID != chatRun.ID || runs[0].Summary != "chat_connection_closed" {
		t.Fatalf("chat cancellation missing from history: %+v", runs)
	}
}

func TestAgentImageRequiresExplicitSeparateConfiguration(t *testing.T) {
	store, err := storage.NewStore(filepath.Join(t.TempDir(), "images.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	db := store.DB()
	if err := db.AutoMigrate(&ModelConnection{}); err != nil {
		t.Fatal(err)
	}
	connection := ModelConnection{Name: "Text Grok", Provider: "xai"}
	if err := db.Create(&connection).Error; err != nil {
		t.Fatal(err)
	}
	project := models.Project{Name: "Optional images"}
	if err := store.CreateProject(t.Context(), &project); err != nil {
		t.Fatal(err)
	}
	state, err := readAgentState(models.InitialAgentWorkspace(project))
	if err != nil {
		t.Fatal(err)
	}
	state.Agents[0].Settings.APIConnection = fmt.Sprint(connection.ID)
	state.Agents[0].Settings.APIModel = "fixture-grok"
	service := modelConnections{db: db}
	for _, imageSettings := range []*models.AgentImageSettings{
		nil,
		{Enabled: false, Connection: fmt.Sprint(connection.ID), Model: "unused", HostModel: "unused"},
		{Enabled: true},
		{Enabled: true, Connection: fmt.Sprint(connection.ID), Model: "fixture-image", HostModel: "fixture-host"},
	} {
		state.Agents[0].Settings.Images = imageSettings
		data, _ := json.Marshal(state)
		if err := db.Model(&models.AgentWorkspace{}).Where("project_id = ?", project.ID).Update("state", string(data)).Error; err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest("POST", "/", strings.NewReader(`{"prompt":"test"}`))
		req.SetPathValue("projectID", fmt.Sprint(project.ID))
		req.SetPathValue("agentID", "main")
		rec := httptest.NewRecorder()
		service.agentImage(rec, req)
		if rec.Code != 409 {
			t.Fatalf("unexpected image response: %d %s", rec.Code, rec.Body)
		}
		if imageSettings == nil || !imageSettings.Enabled {
			req = httptest.NewRequest("GET", "/", nil)
			req.SetPathValue("projectID", fmt.Sprint(project.ID))
			req.SetPathValue("agentID", "main")
			rec = httptest.NewRecorder()
			service.agentUsage(rec, req)
			var usage struct {
				ImageModel     string `json:"image_model"`
				ImageHostModel string `json:"image_host_model"`
			}
			if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &usage) != nil || usage.ImageModel != "" || usage.ImageHostModel != "" {
				t.Fatalf("disabled images advertise a model: %d %s", rec.Code, rec.Body)
			}
		}
	}
}

func TestImageAccountingDeduplicatesToolEventsAndPreservesDetails(t *testing.T) {
	var fixture bytes.Buffer
	if err := png.Encode(&fixture, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	item := map[string]any{"id": "img-1", "type": "image_generation_call", "result": base64.StdEncoding.EncodeToString(fixture.Bytes()),
		"usage": map[string]any{"input_tokens": 300, "output_tokens": 1000, "input_tokens_details": map[string]int{"text_tokens": 100, "image_tokens": 200}}}
	done, _ := json.Marshal(map[string]any{"type": "response.output_item.done", "item": item})
	final, _ := json.Marshal(map[string]any{"type": "response.completed", "response": map[string]any{"status": "completed", "output": []any{item}, "usage": map[string]any{"input_tokens": 1000, "output_tokens": 100, "input_tokens_details": map[string]int{"cached_tokens": 500}}}})
	_, usage, parts, err := readAgentImageAccounting(strings.NewReader("data: " + string(done) + "\n\ndata: " + string(final) + "\n\n"))
	if err != nil || usage == nil || len(parts) != 2 {
		t.Fatalf("accounting: %v %+v", err, parts)
	}
	if parts[0].Kind != "host" || *parts[0].Usage.InputDetails.CachedTokens != 500 || parts[1].Kind != "image" || *parts[1].Usage.InputDetails.ImageTokens != 200 {
		t.Fatalf("wrong components: %+v", parts)
	}
	// Missing tool counters must stay explicitly unknown.
	final, _ = json.Marshal(map[string]any{"type": "response.completed", "response": map[string]any{"output": []any{map[string]string{"type": "image_generation_call", "result": base64.StdEncoding.EncodeToString(fixture.Bytes())}}}})
	_, _, parts, err = readAgentImageAccounting(strings.NewReader("data: " + string(final) + "\n\n"))
	if err != nil || len(parts) != 2 || parts[1].Usage != nil {
		t.Fatalf("unknown usage invented: %+v %v", parts, err)
	}
}
