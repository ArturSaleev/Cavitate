package prohttp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ArturSaleev/Cavitate/internal/models"
	"github.com/ArturSaleev/Cavitate/internal/proauth"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

const projectFunnelPort = "8443"

type funnelRunner func(context.Context, ...string) ([]byte, error)
type funnelServer struct {
	server *http.Server
	target string
}
type projectFunnels struct {
	api     modelConnections
	run     funnelRunner
	mu      sync.Mutex
	servers map[uint]funnelServer
}
type funnelView struct {
	Installed bool   `json:"installed"`
	Ready     bool   `json:"ready"`
	Enabled   bool   `json:"enabled"`
	AutoStart bool   `json:"autoStart"`
	Active    bool   `json:"active"`
	URL       string `json:"url,omitempty"`
	Status    string `json:"status"`
}
type funnelConfig struct {
	Web map[string]struct {
		Handlers map[string]struct{ Proxy string }
	} `json:"Web"`
	AllowFunnel map[string]bool                 `json:"AllowFunnel"`
	TCP         map[string]struct{ HTTPS bool } `json:"TCP"`
}

var errFunnelUnavailable = errors.New("tailscale unavailable")

func tailscaleBinary() string {
	if path, err := exec.LookPath("tailscale"); err == nil {
		return path
	}
	candidates := []string{"/Applications/Tailscale.app/Contents/MacOS/Tailscale", "/usr/local/bin/tailscale", "/opt/homebrew/bin/tailscale"}
	if base := os.Getenv("ProgramFiles"); filepath.IsAbs(base) {
		candidates = append(candidates, filepath.Join(base, "Tailscale", "tailscale.exe"))
	}
	for _, path := range candidates {
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			return path
		}
	}
	return ""
}

type funnelOutput struct{ bytes.Buffer }

func (b *funnelOutput) Write(p []byte) (int, error) {
	if b.Len()+len(p) > 2<<20 {
		return 0, io.ErrShortBuffer
	}
	return b.Buffer.Write(p)
}
func runTailscale(ctx context.Context, args ...string) ([]byte, error) {
	binary := tailscaleBinary()
	if binary == "" {
		return nil, errFunnelUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, args...)
	var output funnelOutput
	cmd.Stdout = &output
	cmd.Stderr = io.Discard
	cmd.Stdin = nil
	err := cmd.Run()
	return output.Bytes(), err
}
func (f *projectFunnels) register(mux *http.ServeMux, auth *proauth.Service) {
	base := modelRoute + "projects/{projectID}/telegram-funnel"
	mux.HandleFunc("GET "+base, proauth.Middleware(auth, "pro:admin", f.handle))
	mux.HandleFunc("PUT "+base, proauth.Middleware(auth, "pro:admin", f.handle))
}
func funnelMount(row models.ProjectFunnel) string { return "/cavitate-telegram/" + row.ID + "/" }
func (f *projectFunnels) probe(ctx context.Context) (funnelView, string, funnelConfig) {
	view := funnelView{Status: "not_installed"}
	var config funnelConfig
	raw, err := f.run(ctx, "status", "--json")
	if errors.Is(err, errFunnelUnavailable) {
		return view, "", config
	}
	view.Installed = true
	if err != nil {
		view.Status = "not_running"
		return view, "", config
	}
	var state struct {
		BackendState string
		Self         struct{ DNSName string }
	}
	if json.Unmarshal(raw, &state) != nil {
		view.Status = "failed"
		return view, "", config
	}
	if state.BackendState != "Running" {
		view.Status = "login_required"
		return view, "", config
	}
	host := strings.TrimSuffix(strings.ToLower(state.Self.DNSName), ".")
	if !strings.HasSuffix(host, ".ts.net") || strings.ContainsAny(host, "/\\ :@?#") {
		view.Status = "dns_required"
		return view, "", config
	}
	raw, err = f.run(ctx, "funnel", "status", "--json")
	if err != nil || json.Unmarshal(raw, &config) != nil {
		view.Status = "funnel_unavailable"
		return view, "", config
	}
	view.Ready = true
	view.Status = "ready"
	return view, host, config
}
func (f *projectFunnels) view(ctx context.Context, row models.ProjectFunnel) funnelView {
	view, host, config := f.probe(ctx)
	view.Enabled = row.Enabled
	view.AutoStart = row.AutoStart
	if row.ID == "" {
		view.AutoStart = true
	}
	view.URL = row.URL
	if !view.Ready {
		return view
	}
	server, ok := f.servers[row.ProjectID]
	handler := config.Web[host+":"+projectFunnelPort].Handlers[funnelMount(row)]
	view.Active = ok && row.Enabled && handler.Proxy == server.target && config.AllowFunnel[host+":"+projectFunnelPort]
	if view.Active {
		view.Status = "active"
	} else if !row.Enabled && row.Status != "" {
		view.Status = row.Status
	} else if row.Enabled {
		view.Status = "inactive"
	}
	return view
}
func (f *projectFunnels) origin(projectID uint) string {
	var row models.ProjectFunnel
	if f.api.db.Where("project_id = ? AND enabled = ?", projectID, true).Take(&row).Error != nil {
		return ""
	}
	return row.URL
}

// Only the Telegram POST endpoint for this project exists on this listener.
// Both preserved and stripped Funnel mount prefixes are accepted.
func (f *projectFunnels) gateway(row models.ProjectFunnel) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/pro/ai/projects/{projectID}/agents/{agentID}/plugins/{connectionID}/telegram", func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("projectID") != strconv.FormatUint(uint64(row.ProjectID), 10) {
			http.NotFound(w, r)
			return
		}
		var saved models.ProjectFunnel
		var project models.Project
		db := f.api.db.WithContext(r.Context())
		if db.Where("project_id = ? AND enabled = ?", row.ProjectID, true).Take(&saved).Error != nil || db.First(&project, row.ProjectID).Error != nil {
			http.NotFound(w, r)
			return
		}
		f.api.telegramConnectionWorkflow(w, r)
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, funnelMount(row)) {
			clone := r.Clone(r.Context())
			u := *r.URL
			u.Path = "/" + strings.TrimPrefix(r.URL.Path, funnelMount(row))
			u.RawPath = ""
			clone.URL = &u
			r = clone
		}
		mux.ServeHTTP(w, r)
	})
}
func (f *projectFunnels) ensure(ctx context.Context, row *models.ProjectFunnel) string {
	view, host, config := f.probe(ctx)
	if !view.Ready {
		return view.Status
	}
	// Funnel makes the entire HTTPS port public. Refuse foreign Serve/Funnel
	// handlers on that port rather than accidentally publishing another service.
	var owned []models.ProjectFunnel
	if f.api.db.Find(&owned).Error != nil {
		return "failed"
	}
	mounts := map[string]string{}
	for _, item := range owned {
		mounts[funnelMount(item)] = item.Target
	}
	for address, web := range config.Web {
		if strings.HasSuffix(address, ":"+projectFunnelPort) {
			for path, handler := range web.Handlers {
				target, known := mounts[path]
				if !known || target == "" || handler.Proxy != target {
					return "conflict"
				}
			}
		}
	}
	if tcp, exists := config.TCP[projectFunnelPort]; exists && !tcp.HTTPS {
		return "conflict"
	}
	server, exists := f.servers[row.ProjectID]
	if !exists {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return "failed"
		}
		httpServer := &http.Server{Handler: f.gateway(*row), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 3 * time.Minute, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16 << 10}
		server = funnelServer{server: httpServer, target: "http://" + listener.Addr().String()}
		f.servers[row.ProjectID] = server
		go func() { _ = httpServer.Serve(listener) }()
	}
	existing := config.Web[host+":"+projectFunnelPort].Handlers[funnelMount(*row)].Proxy
	if existing != "" && existing != row.Target && existing != server.target {
		f.close(row.ProjectID)
		return "conflict"
	}
	if existing == "" {
		row.Target = server.target
		if f.api.db.WithContext(ctx).Model(&models.ProjectFunnel{}).Where("project_id = ?", row.ProjectID).Update("target", row.Target).Error != nil {
			f.close(row.ProjectID)
			return "failed"
		}
	}
	if existing != server.target || !config.AllowFunnel[host+":"+projectFunnelPort] {
		if _, err := f.run(ctx, "funnel", "--bg", "--yes", "--https="+projectFunnelPort, "--set-path="+funnelMount(*row), server.target); err != nil {
			f.close(row.ProjectID)
			return "permission_required"
		}
	}
	row.Target = server.target
	if f.api.db.WithContext(ctx).Model(&models.ProjectFunnel{}).Where("project_id = ?", row.ProjectID).Update("target", row.Target).Error != nil {
		f.close(row.ProjectID)
		return "failed"
	}
	// Verify what Tailscale installed instead of treating exit status as proof.
	raw, err := f.run(ctx, "funnel", "status", "--json")
	var installed funnelConfig
	if err != nil || json.Unmarshal(raw, &installed) != nil || installed.Web[host+":"+projectFunnelPort].Handlers[funnelMount(*row)].Proxy != server.target || !installed.AllowFunnel[host+":"+projectFunnelPort] {
		f.close(row.ProjectID)
		return "failed"
	}
	row.URL = "https://" + host + ":" + projectFunnelPort + funnelMount(*row)
	row.URL = strings.TrimRight(row.URL, "/")
	row.Target = server.target
	row.Enabled = true
	row.Status = "active"
	if f.api.db.WithContext(ctx).Save(row).Error != nil {
		f.close(row.ProjectID)
		return "failed"
	}
	return "active"
}
func (f *projectFunnels) close(projectID uint) {
	if server, ok := f.servers[projectID]; ok {
		_ = server.server.Close()
		delete(f.servers, projectID)
	}
}
func (f *projectFunnels) disable(ctx context.Context, row *models.ProjectFunnel) string {
	// Deny incoming requests before touching external configuration.
	f.clearBotStatus(ctx, row.ProjectID, row.URL)
	row.Enabled = false
	row.Status = "disabled"
	if f.api.db.WithContext(ctx).Save(row).Error != nil {
		return "failed"
	}
	f.close(row.ProjectID)
	view, host, config := f.probe(ctx)
	if !view.Ready {
		return "disabled_pending_cleanup"
	}
	proxy := config.Web[host+":"+projectFunnelPort].Handlers[funnelMount(*row)].Proxy
	if proxy == "" {
		return f.finishDisabled(ctx, row)
	}
	if proxy != row.Target {
		return "conflict"
	}
	if _, err := f.run(ctx, "funnel", "--yes", "--https="+projectFunnelPort, "--set-path="+funnelMount(*row), "off"); err != nil {
		return "disabled_pending_cleanup"
	}
	return f.finishDisabled(ctx, row)
}
func (f *projectFunnels) finishDisabled(ctx context.Context, row *models.ProjectFunnel) string {
	row.Target = ""
	row.URL = ""
	row.Status = "disabled"
	if f.api.db.WithContext(ctx).Save(row).Error != nil {
		return "failed"
	}
	return "disabled"
}
func (f *projectFunnels) handle(w http.ResponseWriter, r *http.Request) {
	project, ok := (agentProjects{db: f.api.db}).project(w, r)
	if !ok {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	var row models.ProjectFunnel
	err := f.api.db.Where("project_id = ?", project.ID).Take(&row).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		modelError(w, 500, "could not load project tunnel")
		return
	}
	if r.Method == http.MethodGet {
		proauth.WriteJSON(w, 200, f.view(r.Context(), row))
		return
	}
	var input struct {
		Enabled   *bool `json:"enabled"`
		AutoStart *bool `json:"autoStart"`
	}
	if !readBoundedModelJSON(w, r, &input, 1024) {
		return
	}
	if input.Enabled == nil || input.AutoStart == nil {
		modelError(w, 400, "enabled and autoStart are required")
		return
	}
	if row.ID == "" {
		row = models.ProjectFunnel{ProjectID: project.ID, ID: uuid.NewString()}
		if f.api.db.Create(&row).Error != nil {
			modelError(w, 500, "could not save project tunnel")
			return
		}
	}
	row.AutoStart = *input.AutoStart
	var status string
	if *input.Enabled {
		status = f.ensure(r.Context(), &row)
	} else {
		status = f.disable(r.Context(), &row)
	}
	row.Status = status
	_ = f.api.db.Model(&models.ProjectFunnel{}).Where("project_id = ?", project.ID).Updates(map[string]any{"auto_start": row.AutoStart, "status": status}).Error
	view := f.view(r.Context(), row)
	view.Status = status
	if status == "active" {
		f.registerBots(r.Context(), row.ProjectID)
	}
	proauth.WriteJSON(w, 200, view)
}
func (f *projectFunnels) registerBots(ctx context.Context, projectID uint) {
	var rows []models.WorkflowPluginConnection
	if f.api.db.WithContext(ctx).Where("project_id = ? AND plugin = ?", projectID, "telegram").Find(&rows).Error != nil {
		return
	}
	for _, row := range rows {
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, "http://localhost/", nil)
		_ = f.api.registerTelegramWebhook(req, &row)
	}
}
func (f *projectFunnels) background(ctx context.Context) {
	defer func() {
		f.mu.Lock()
		defer f.mu.Unlock()
		cleanup, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		for id := range f.servers {
			var row models.ProjectFunnel
			if f.api.db.Where("project_id = ?", id).Take(&row).Error == nil {
				view, host, config := f.probe(cleanup)
				if view.Ready && config.Web[host+":"+projectFunnelPort].Handlers[funnelMount(row)].Proxy == row.Target {
					_, _ = f.run(cleanup, "funnel", "--yes", "--https="+projectFunnelPort, "--set-path="+funnelMount(row), "off")
				}
			}
			f.close(id)
		}
	}()

	f.reconcile(ctx)
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			f.reconcile(ctx)
		}
	}
}

func (f *projectFunnels) clearBotStatus(ctx context.Context, projectID uint, origin string) {
	if origin == "" {
		return
	}
	var rows []models.WorkflowPluginConnection
	if f.api.db.WithContext(ctx).Where("project_id = ? AND plugin = ?", projectID, "telegram").Find(&rows).Error != nil {
		return
	}
	for _, row := range rows {
		raw, err := f.api.decryptAPIKey(row.Credentials)
		if err != nil {
			continue
		}
		var config workflowPluginCredentials
		if json.Unmarshal([]byte(raw), &config) != nil || !strings.HasPrefix(config.WebhookURL, origin+"/") {
			continue
		}
		config.WebhookStatus = "pending"
		config.WebhookURL = ""
		data, _ := json.Marshal(config)
		encrypted, err := f.api.encryptAPIKey(string(data))
		if err == nil {
			_ = f.api.db.WithContext(ctx).Model(&models.WorkflowPluginConnection{}).Where("id = ?", row.ID).Update("credentials", encrypted).Error
		}
	}
}

func (f *projectFunnels) reconcile(ctx context.Context) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var rows []models.ProjectFunnel
	if f.api.db.WithContext(ctx).Find(&rows).Error != nil {
		return
	}
	for i := range rows {
		row := &rows[i]
		if ctx.Err() != nil {
			return
		}
		var count int64
		if f.api.db.Model(&models.Project{}).Where("id = ?", row.ProjectID).Count(&count).Error != nil {
			continue
		}
		if count == 0 || !row.Enabled {
			if row.Target != "" {
				row.Status = f.disable(ctx, row)
				_ = f.api.db.Model(&models.ProjectFunnel{}).Where("project_id = ?", row.ProjectID).Update("status", row.Status).Error
			}
			if count == 0 && row.Status == "disabled" {
				_ = f.api.db.Delete(row).Error
			}
			continue
		}
		_, running := f.servers[row.ProjectID]
		if !row.AutoStart && !running {
			continue
		}
		oldURL := row.URL
		status := f.ensure(ctx, row)
		_ = f.api.db.Model(&models.ProjectFunnel{}).Where("project_id = ?", row.ProjectID).Update("status", status).Error
		if status == "active" && (!running || oldURL != row.URL) {
			f.registerBots(ctx, row.ProjectID)
		}
	}
}
