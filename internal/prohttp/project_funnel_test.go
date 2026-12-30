package prohttp

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ArturSaleev/Cavitate/internal/models"
	"github.com/ArturSaleev/Cavitate/internal/storage"
)

type fakeFunnelCLI struct {
	mu        sync.Mutex
	config    funnelConfig
	mutations int
	changed   chan struct{}
}

func newFakeFunnelCLI() *fakeFunnelCLI {
	return &fakeFunnelCLI{config: funnelConfig{Web: map[string]struct {
		Handlers map[string]struct{ Proxy string }
	}{}, AllowFunnel: map[string]bool{}, TCP: map[string]struct{ HTTPS bool }{}}, changed: make(chan struct{}, 10)}
}
func (c *fakeFunnelCLI) run(_ context.Context, args ...string) ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if strings.Join(args, " ") == "status --json" {
		return []byte(`{"BackendState":"Running","Self":{"DNSName":"synthetic.example.ts.net."}}`), nil
	}
	if strings.Join(args, " ") == "funnel status --json" {
		return json.Marshal(c.config)
	}
	if len(args) < 4 || args[0] != "funnel" {
		panic("unexpected CLI command")
	}
	path := ""
	target := ""
	off := false
	for _, arg := range args {
		if strings.HasPrefix(arg, "--set-path=") {
			path = strings.TrimPrefix(arg, "--set-path=")
		}
		if strings.HasPrefix(arg, "http://") {
			target = arg
		}
		if arg == "off" {
			off = true
		}
		if arg == "reset" {
			panic("global reset must never be used")
		}
	}
	if path == "" {
		panic("project-specific mount required")
	}
	address := "synthetic.example.ts.net:8443"
	web := c.config.Web[address]
	if web.Handlers == nil {
		web.Handlers = map[string]struct{ Proxy string }{}
	}
	if off {
		delete(web.Handlers, path)
	} else {
		web.Handlers[path] = struct{ Proxy string }{target}
		c.config.AllowFunnel[address] = true
		c.config.TCP["8443"] = struct{ HTTPS bool }{true}
	}
	c.config.Web[address] = web
	c.mutations++
	select {
	case c.changed <- struct{}{}:
	default:
	}
	return nil, nil
}
func TestProjectFunnelIsolationAndRestart(t *testing.T) {
	root := t.TempDir()
	store, err := storage.NewStore(filepath.Join(root, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	p := models.Project{Name: "Synthetic"}
	store.CreateProject(t.Context(), &p)
	cli := newFakeFunnelCLI()
	f := &projectFunnels{api: modelConnections{db: store.DB(), dataRoot: root}, run: cli.run, servers: map[uint]funnelServer{}}
	f.api.funnels = f
	request := func(method, body string) funnelView {
		t.Helper()
		r := httptest.NewRequest(method, "/", strings.NewReader(body))
		r.SetPathValue("projectID", fmtUint(p.ID))
		w := httptest.NewRecorder()
		f.handle(w, r)
		if w.Code != 200 {
			t.Fatalf("response %d %s", w.Code, w.Body.String())
		}
		var v funnelView
		json.Unmarshal(w.Body.Bytes(), &v)
		return v
	}
	view := request("GET", "")
	if !view.Ready || !view.AutoStart || cli.mutations != 0 {
		t.Fatal("check changed configuration")
	}
	view = request("PUT", `{"enabled":true,"autoStart":true}`)
	if !view.Active || !view.Enabled || !strings.Contains(view.URL, "/cavitate-telegram/") {
		t.Fatalf("not active: %+v", view)
	}
	var row models.ProjectFunnel
	store.DB().First(&row, "project_id = ?", p.ID)
	oldTarget := row.Target
	oldURL := row.URL
	if cli.mutations != 1 {
		t.Fatal("unexpected setup commands")
	}
	request("PUT", `{"enabled":true,"autoStart":true}`)
	if cli.mutations != 1 {
		t.Fatal("idempotent enable changed mapping")
	}
	// No admin routes, cross-project routing or unauthenticated Telegram delivery.
	for _, tc := range []struct {
		path   string
		status int
	}{{"/", 404}, {"/api/projects", 404}, {"/api/pro/ai/projects/999/agents/main/plugins/fixture/telegram", 404}, {"/api/pro/ai/projects/" + fmtUint(p.ID) + "/agents/main/plugins/fixture/telegram", 401}, {funnelMount(row) + "api/projects", 404}} {
		w := httptest.NewRecorder()
		f.gateway(row).ServeHTTP(w, httptest.NewRequest("POST", tc.path, nil))
		if w.Code != tc.status {
			t.Errorf("%s: %d", tc.path, w.Code)
		}
	}
	// Simulate restart with retained SQLite configuration and a stale CLI target.
	f.close(p.ID)
	for len(cli.changed) > 0 {
		<-cli.changed
	}
	next := &projectFunnels{api: f.api, run: cli.run, servers: map[uint]funnelServer{}}
	next.api.funnels = next
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { next.background(ctx); close(done) }()
	select {
	case <-cli.changed:
	case <-time.After(3 * time.Second):
		cancel()
		t.Fatal("startup did not restore Funnel")
	}
	next.mu.Lock()
	var restored models.ProjectFunnel
	store.DB().First(&restored, "project_id = ?", p.ID)
	active := next.view(t.Context(), restored)
	next.mu.Unlock()
	if restored.URL != oldURL || restored.Target == oldTarget || !active.Active {
		cancel()
		t.Fatal("restart did not rebind the saved project")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("background shutdown stuck")
	}
	var saved models.ProjectFunnel
	store.DB().First(&saved, "project_id = ?", p.ID)
	if !saved.Enabled || !saved.AutoStart {
		t.Fatal("shutdown lost autostart preference")
	}
	// Start again and disable only this project's route.
	f = next
	view = request("PUT", `{"enabled":true,"autoStart":true}`)
	if !view.Active {
		t.Fatal("re-enable failed")
	}
	view = request("PUT", `{"enabled":false,"autoStart":true}`)
	if view.Enabled || view.Active || view.Status != "disabled" || len(f.servers) != 0 {
		t.Fatalf("disable failed: %+v", view)
	}
}

func TestProjectFunnelRejectsForeignConfiguration(t *testing.T) {
	root := t.TempDir()
	store, err := storage.NewStore(filepath.Join(root, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	p := models.Project{Name: "Synthetic"}
	store.CreateProject(t.Context(), &p)
	row := models.ProjectFunnel{ProjectID: p.ID, ID: "synthetic-project"}
	store.DB().Create(&row)
	cli := newFakeFunnelCLI()
	cli.config.Web["synthetic.example.ts.net:8443"] = struct {
		Handlers map[string]struct{ Proxy string }
	}{map[string]struct{ Proxy string }{"/private/": {"http://127.0.0.1:12345"}}}
	f := &projectFunnels{api: modelConnections{db: store.DB()}, run: cli.run, servers: map[uint]funnelServer{}}
	if status := f.ensure(t.Context(), &row); status != "conflict" || cli.mutations != 0 || len(f.servers) != 0 {
		t.Fatal("foreign configuration was modified or published")
	}
	f.run = func(context.Context, ...string) ([]byte, error) { return nil, errFunnelUnavailable }
	view := f.view(t.Context(), row)
	if view.Installed || view.Status != "not_installed" {
		t.Fatal("missing optional Tailscale not handled")
	}
}

func TestProjectFunnelHonorsAutostartPreference(t *testing.T) {
	root := t.TempDir()
	store, err := storage.NewStore(filepath.Join(root, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	p := models.Project{Name: "Synthetic"}
	store.CreateProject(t.Context(), &p)
	store.DB().Create(&models.ProjectFunnel{ProjectID: p.ID, ID: "synthetic-no-auto", Enabled: true, AutoStart: false})
	cli := newFakeFunnelCLI()
	f := &projectFunnels{api: modelConnections{db: store.DB()}, run: cli.run, servers: map[uint]funnelServer{}}
	f.reconcile(t.Context())
	if cli.mutations != 0 || len(f.servers) != 0 {
		t.Fatal("disabled autostart was ignored")
	}
}

func TestProjectFunnelDisableKeepsOtherProjects(t *testing.T) {
	root := t.TempDir()
	store, err := storage.NewStore(filepath.Join(root, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	cli := newFakeFunnelCLI()
	f := &projectFunnels{api: modelConnections{db: store.DB(), dataRoot: root}, run: cli.run, servers: map[uint]funnelServer{}}
	rows := []models.ProjectFunnel{}
	for _, name := range []string{"first", "second"} {
		p := models.Project{Name: name}
		store.CreateProject(t.Context(), &p)
		row := models.ProjectFunnel{ProjectID: p.ID, ID: "synthetic-" + name, AutoStart: true}
		store.DB().Create(&row)
		if status := f.ensure(t.Context(), &row); status != "active" {
			t.Fatal(status)
		}
		rows = append(rows, row)
	}
	defer f.close(rows[0].ProjectID)
	defer f.close(rows[1].ProjectID)
	config := workflowPluginCredentials{Token: "123:synthetic", Secret: strings.Repeat("a", 32), WebhookStatus: "registered", WebhookURL: rows[0].URL + "/api/webhook"}
	data, _ := json.Marshal(config)
	encrypted, _ := f.api.encryptAPIKey(string(data))
	plugin := models.WorkflowPluginConnection{ID: "synthetic-bot", ProjectID: rows[0].ProjectID, AgentID: "main", Plugin: "telegram", Credentials: encrypted}
	store.DB().Create(&plugin)
	if status := f.disable(t.Context(), &rows[0]); status != "disabled" {
		t.Fatal(status)
	}
	if !f.view(t.Context(), rows[1]).Active {
		t.Fatal("disabling one project affected another")
	}
	store.DB().First(&plugin, "id = ?", plugin.ID)
	raw, _ := f.api.decryptAPIKey(plugin.Credentials)
	var after workflowPluginCredentials
	json.Unmarshal([]byte(raw), &after)
	if after.WebhookStatus != "pending" || after.WebhookURL != "" || after.Secret != config.Secret || after.Token != config.Token {
		t.Fatal("disconnect status or bot credentials were damaged")
	}
}
