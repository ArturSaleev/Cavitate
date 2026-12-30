package prohttp

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/ArturSaleev/Cavitate/app"
	"github.com/ArturSaleev/Cavitate/internal/models"
	"github.com/ArturSaleev/Cavitate/internal/proauth"
	"github.com/ArturSaleev/Cavitate/internal/proragbox"
	"github.com/ArturSaleev/Cavitate/internal/skills"
	"github.com/blevesearch/bleve/v2"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const projectArchiveLimit = 256 << 20

type transferTable struct {
	model   any
	key     string
	numeric bool
}

// This allowlist deliberately excludes users, sessions and OAuth token stores.
var transferTables = map[string]transferTable{
	"project_workspace_bindings":  {&proragbox.ProjectWorkspaceBinding{}, "", false},
	"project_collection_bindings": {&proragbox.ProjectCollectionBinding{}, "", false},
	"knowledge_base_bindings":     {&proragbox.KnowledgeBaseBinding{}, "", false},
	"telegram_deliveries":         {&models.TelegramDelivery{}, "id", true},
	"audit_logs":                  {&models.AuditLog{}, "id", true},
	"performance_metrics":         {&models.PerformanceMetric{}, "id", true},
	"projects":                    {&models.Project{}, "id", true},
	"project_oauth_clients":       {&models.ProjectOAuthClient{}, "id", true},
	"mcp_servers":                 {&models.MCPServer{}, "id", true},
	"agent_workspaces":            {&models.AgentWorkspace{}, "", false},
	"agent_conversations":         {&models.AgentConversation{}, "", false},
	"agent_api_sessions":          {&models.AgentAPISession{}, "", false},
	"agent_usages":                {&models.AgentUsage{}, "", false},
	"agent_workflows":             {&models.AgentWorkflow{}, "id", false},
	"agent_workflow_runs":         {&models.AgentWorkflowRun{}, "id", false},
	"agent_runs":                  {&models.AgentRun{}, "id", false},
	"agent_schedules":             {&models.AgentSchedule{}, "id", false},
	"agent_memories":              {&models.AgentMemory{}, "id", false},
	"agent_delegations":           {&models.AgentDelegation{}, "id", false},
	"project_file_folders":        {&models.ProjectFileFolder{}, "id", false},
	"workflow_plugin_connections": {&models.WorkflowPluginConnection{}, "id", false},
	"installed_integrations":      {&models.InstalledIntegration{}, "id", true},
	"project_package_instances":   {&models.ProjectPackageInstance{}, "id", true},
	"installed_packages":          {&models.InstalledPackage{}, "id", true},
	"project_clis":                {&models.ProjectCLI{}, "", false},
	"cli_registry":                {&models.CLI{}, "id", true},
	"project_rag_collections":     {&models.ProjectRAGCollection{}, "", false},
	"rag_collections":             {&models.RAGCollection{}, "id", true},
	"project_skills":              {&skills.Binding{}, "", false},
	"skills":                      {&skills.Skill{}, "id", false},
	"skill_jobs":                  {&skills.Job{}, "id", false},
	"model_connections":           {&ModelConnection{}, "id", true},
}
var transferOrder = []string{"projects", "project_oauth_clients", "model_connections", "cli_registry", "skills", "rag_collections", "installed_packages", "mcp_servers", "project_file_folders", "agent_workflows", "agent_runs", "agent_workflow_runs", "workflow_plugin_connections", "installed_integrations", "project_package_instances", "agent_workspaces", "agent_conversations", "agent_api_sessions", "agent_usages", "agent_schedules", "agent_memories", "agent_delegations", "project_clis", "project_rag_collections", "project_skills", "skill_jobs", "project_workspace_bindings", "project_collection_bindings", "knowledge_base_bindings", "audit_logs", "performance_metrics", "telegram_deliveries"}

type archiveRow = map[string]any
type projectArchive struct {
	Format  string                  `json:"format"`
	Version int                     `json:"version"`
	Tables  map[string][]archiveRow `json:"tables"`
	// Source roots are informational; import never writes to paths from the archive.
	Roots map[string]string `json:"roots"`
}
type projectTransfer struct {
	db   *gorm.DB
	root string
}

func registerProjectTransferRoutes(runtime *app.RuntimeContext, mux *http.ServeMux, auth *proauth.Service) {
	s := projectTransfer{runtime.DB, runtime.DataRoot}
	mux.HandleFunc("GET /api/pro/ai/projects/{projectID}/export", proauth.Middleware(auth, "pro:admin", s.export))
	mux.HandleFunc("POST /api/pro/ai/projects/import", proauth.Middleware(auth, "pro:admin", s.importProject))
}
func transferString(v any) string {
	if v == nil {
		return ""
	}
	return fmt.Sprint(v)
}

func (s projectTransfer) collect(db *gorm.DB, id uint) (projectArchive, error) {
	a := projectArchive{Format: "cavitate-project", Version: 2, Tables: map[string][]archiveRow{}, Roots: map[string]string{}}
	for _, name := range transferOrder {
		if name == "knowledge_base_bindings" {
			continue
		}
		if (name == "project_workspace_bindings" || name == "project_collection_bindings") && !db.Migrator().HasTable(name) {
			continue
		}
		if name == "model_connections" || name == "cli_registry" || name == "skills" || name == "rag_collections" || name == "installed_packages" {
			continue
		}
		query := db.Table(name).Where("project_id = ?", id)
		if name == "projects" {
			query = db.Table(name).Where("id = ?", id)
		}
		var rows []archiveRow
		if err := query.Find(&rows).Error; err != nil {
			return a, err
		}
		a.Tables[name] = rows
	}
	if len(a.Tables["projects"]) != 1 {
		return a, gorm.ErrRecordNotFound
	}
	// Include resources assigned directly to agents as well as legacy project bindings.
	refs := map[string]map[string]bool{}
	add := func(table string, value any) {
		v := transferString(value)
		if v != "" && v != "0" {
			if refs[table] == nil {
				refs[table] = map[string]bool{}
			}
			refs[table][v] = true
		}
	}
	for _, row := range a.Tables["project_clis"] {
		add("cli_registry", row["cli_id"])
	}
	for _, row := range a.Tables["project_skills"] {
		add("skills", row["skill_id"])
	}
	for _, row := range a.Tables["project_rag_collections"] {
		add("rag_collections", row["rag_collection_id"])
	}
	for _, row := range a.Tables["project_package_instances"] {
		add("installed_packages", row["installed_package_id"])
	}
	var ragIDs []string
	for _, row := range a.Tables["agent_workspaces"] {
		var state models.AgentWorkspaceState
		if err := json.Unmarshal([]byte(transferString(row["state"])), &state); err != nil {
			return a, err
		}
		for _, agent := range state.Agents {
			add("model_connections", agent.Settings.APIConnection)
			if agent.Settings.Images != nil {
				add("model_connections", agent.Settings.Images.Connection)
			}
			for _, chat := range agent.Chats {
				add("model_connections", chat.Connection)
			}
			for _, v := range agent.Settings.CLIIDs {
				add("cli_registry", v)
			}
			for _, v := range agent.Settings.SkillIDs {
				add("skills", v)
			}
			ragIDs = append(ragIDs, agent.Settings.RAGIDs...)
		}
	}
	if len(ragIDs) > 0 {
		var rows []archiveRow
		if err := db.Table("rag_collections").Where("collection_id IN ?", ragIDs).Find(&rows).Error; err != nil {
			return a, err
		}
		for _, r := range rows {
			add("rag_collections", r["id"])
		}
	}
	for _, table := range []string{"model_connections", "cli_registry", "skills", "rag_collections", "installed_packages"} {
		ids := []string{}
		for id := range refs[table] {
			ids = append(ids, id)
		}
		if len(ids) > 0 {
			var rows []archiveRow
			if err := db.Table(table).Where("id IN ?", ids).Find(&rows).Error; err != nil {
				return a, err
			}
			a.Tables[table] = rows
		}
	}
	if db.Migrator().HasTable("knowledge_base_bindings") {
		ids := []any{}
		for _, row := range a.Tables["rag_collections"] {
			ids = append(ids, row["id"])
		}
		if len(ids) > 0 {
			var rows []archiveRow
			if err := db.Table("knowledge_base_bindings").Where("rag_collection_id IN ?", ids).Find(&rows).Error; err != nil {
				return a, err
			}
			a.Tables["knowledge_base_bindings"] = rows
		}
	}
	for table, rows := range a.Tables {
		stmt := &gorm.Statement{DB: db}
		if err := stmt.Parse(transferTables[table].model); err != nil {
			return a, err
		}
		for _, row := range rows {
			for key := range row {
				if stmt.Schema.FieldsByDBName[key] == nil {
					delete(row, key)
				}
			}
			if table == "workflow_plugin_connections" {
				raw, err := (modelConnections{dataRoot: s.root}).decryptAPIKey(transferString(row["credentials"]))
				if err != nil {
					return a, errors.New("could not decode plugin settings")
				}
				row["credentials"] = raw
			}
			sanitizeTransferRow(table, row)
		}
	}
	return a, nil
}

// Remove structured authentication material on both sides of the transfer.
func sensitiveTransferKey(key string) bool {
	key = strings.ToLower(strings.NewReplacer("_", "", "-", "", " ", "").Replace(key))
	if strings.HasSuffix(key, "paramsjson") || strings.HasSuffix(key, "tokenurl") || strings.HasSuffix(key, "tokenenvvar") || key == "maxtokens" || key == "maxoutputtokens" || key == "tokenbudget" || key == "tokenlimit" {
		return false
	}
	return strings.Contains(key, "token") && !strings.HasSuffix(key, "tokenurl") && !strings.HasSuffix(key, "tokenenvvar") || strings.Contains(key, "secret") || strings.Contains(key, "password") || key == "authorization" || key == "apikey" || key == "cookie" || key == "setcookie"
}
func scrubTransferJSON(v any) {
	switch value := v.(type) {
	case map[string]any:
		if sensitiveTransferKey(transferString(value["key"])) {
			value["value"] = ""
		}
		for k, x := range value {
			if sensitiveTransferKey(k) {
				value[k] = ""
			} else {
				if text, ok := x.(string); ok {
					value[k] = sanitizeTransferURL(text)
				}
				scrubTransferJSON(x)
			}
		}
	case []any:
		for i, x := range value {
			if text, ok := x.(string); ok {
				value[i] = sanitizeTransferURL(text)
				if i > 0 {
					previous, ok := value[i-1].(string)
					if ok && strings.HasPrefix(previous, "-") && sensitiveTransferKey(previous) {
						value[i] = ""
					}
				}
			}
			scrubTransferJSON(x)
		}
	}
}
func sanitizeTransferRow(table string, row archiveRow) {
	for key, value := range row {
		if sensitiveTransferKey(key) {
			row[key] = ""
			if strings.HasSuffix(key, "_expiry") {
				row[key] = nil
			}
			continue
		}
		if text, ok := value.(string); ok {
			row[key] = sanitizeTransferURL(text)
		}
		if text, ok := value.(string); ok && (strings.HasSuffix(key, "_json") || key == "credentials" || key == "manifest_snapshot" || key == "detail" || key == "definition") {
			var v any
			if json.Unmarshal([]byte(text), &v) == nil {
				scrubTransferJSON(v)
				if table == "workflow_plugin_connections" && key == "credentials" {
					if config, ok := v.(map[string]any); ok {
						delete(config, "webhookURL")
						config["webhookStatus"] = "pending"
					}
				}
				b, _ := json.Marshal(v)
				row[key] = string(b)
			}
		}
	}
	if table == "mcp_servers" {
		for _, key := range []string{"launch_command", "command"} {
			if text, ok := row[key].(string); ok {
				row[key] = transferCommandSecret.ReplaceAllString(text, `${1}""`)
			}
		}
	}
	if table == "model_connections" {
		row["api_key"] = ""
	}
	if table == "mcp_servers" {
		row["o_auth_connected_at"] = nil
		row["o_auth_token_expiry"] = nil
		row["o_auth_last_error"] = ""
		row["health_status"] = "unknown"
		row["health_error"] = ""
		row["health_checked_at"] = nil
	}
}

func (s projectTransfer) export(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseUint(r.PathValue("projectID"), 10, 32)
	if err != nil || id == 0 {
		modelError(w, 400, "invalid project ID")
		return
	}
	var a projectArchive
	err = s.db.WithContext(r.Context()).Transaction(func(tx *gorm.DB) error { var e error; a, e = s.collect(tx, uint(id)); return e })
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			modelError(w, 404, "project not found")
		} else {
			modelError(w, 500, "could not collect project archive")
		}
		return
	}
	var buffer bytes.Buffer
	zw := zip.NewWriter(&buffer)
	var total int64
	snapshots, err := os.MkdirTemp("", "cavitate-export-")
	if err != nil {
		modelError(w, 500, "could not prepare export")
		return
	}
	defer os.RemoveAll(snapshots)
	databaseFiles := map[string]bool{}
	if s.db.Dialector.Name() == "sqlite" {
		var databases []struct{ File string }
		if e := s.db.Raw("PRAGMA database_list").Scan(&databases).Error; e != nil {
			modelError(w, 500, "could not identify credential stores")
			return
		}
		for _, database := range databases {
			if database.File != "" {
				path, _ := filepath.Abs(database.File)
				for _, suffix := range []string{"", "-wal", "-shm", "-journal"} {
					databaseFiles[path+suffix] = true
				}
			}
		}
	}
	indexRoots := map[string]bool{}
	for _, row := range a.Tables["rag_collections"] {
		indexRoots[transferString(row["index_path"])] = true
	}
	count := 0
	addRoot := func(source string) error {
		if source == "" {
			return nil
		}
		source = filepath.Clean(source)
		for _, existing := range a.Roots {
			if existing == source {
				return nil
			}
		}
		key := fmt.Sprintf("files/%d", len(a.Roots))
		a.Roots[key] = source
		readSource := source
		if indexRoots[source] {
			index, err := bleve.OpenUsing(source, map[string]any{"read_only": true})
			if err != nil {
				return errors.New("could not open knowledge index snapshot")
			}
			readSource = filepath.Join(snapshots, fmt.Sprint(len(a.Roots)))
			copyable, ok := index.(bleve.IndexCopyable)
			if !ok {
				index.Close()
				return errors.New("knowledge index does not support snapshots")
			}
			err = copyable.CopyTo(bleve.FileSystemDirectory(readSource))
			closeErr := index.Close()
			if err != nil || closeErr != nil {
				return errors.New("could not snapshot knowledge index")
			}
		}
		root, err := os.OpenRoot(readSource)
		if err != nil {
			return errors.New("a project resource directory is unavailable")
		}
		defer root.Close()
		return fs.WalkDir(root.FS(), ".", func(path string, d fs.DirEntry, e error) error {
			if e != nil {
				return e
			}
			// Never include Cavitate's credential stores through a broad folder assignment.
			absolute, _ := filepath.Abs(filepath.Join(readSource, filepath.FromSlash(path)))
			if databaseFiles[absolute] {
				return nil
			}
			name := d.Name()
			if name == ".mcpboxpro" || name == "project_imports" {
				if d.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
			if name == ".cavitate-model-key" || strings.HasPrefix(name, ".cavitate-key-") || name == "mcpbox.db" || strings.HasPrefix(name, "mcpbox.db-") {
				return nil
			}
			if d.IsDir() {
				return nil
			}
			if d.Type()&os.ModeSymlink != 0 {
				return errors.New("resource contains a symbolic link; export requires regular files")
			}
			info, e := d.Info()
			if e != nil {
				return e
			}
			if !info.Mode().IsRegular() {
				return errors.New("resource contains a non-regular file")
			}
			total += info.Size()
			count++
			if total > projectArchiveLimit || count > 20000 {
				return errors.New("project files exceed the 256 MiB or 20000 file limit")
			}
			f, e := root.Open(path)
			if e != nil {
				return e
			}
			defer f.Close()
			h := &zip.FileHeader{Name: key + "/" + filepath.ToSlash(path), Method: zip.Deflate}
			h.SetMode(info.Mode().Perm())
			out, e := zw.CreateHeader(h)
			if e != nil {
				return e
			}
			_, e = io.Copy(out, io.LimitReader(f, info.Size()))
			return e
		})
	}
	for _, table := range []string{"projects", "skills", "rag_collections", "installed_packages", "project_file_folders", "skill_jobs"} {
		for _, row := range a.Tables[table] {
			var paths []string
			switch table {
			case "projects":
				paths = []string{transferString(row["root_path"])}
			case "skill_jobs":
				path := filepath.Join(s.root, "skill_store", "jobs", fmt.Sprint(id), transferString(row["id"]))
				if _, e := os.Stat(path); e == nil {
					paths = []string{path}
				}
			case "skills":
				paths = []string{filepath.Join(s.root, "skill_store", "packages", transferString(row["id"]))}
			case "rag_collections":
				paths = []string{transferString(row["source_path"]), transferString(row["index_path"])}
			case "installed_packages":
				paths = []string{transferString(row["install_dir"])}
			case "project_file_folders":
				paths = []string{transferString(row["path"])}
			}
			for _, path := range paths {
				if err = addRoot(path); err != nil {
					modelError(w, 400, err.Error())
					return
				}
			}
		}
	}
	// A single-project archive has implicit ownership.
	delete(a.Tables["projects"][0], "id")
	for _, rows := range a.Tables {
		for _, row := range rows {
			delete(row, "project_id")
		}
	}
	data, err := json.Marshal(a)
	if err == nil {
		var out io.Writer
		out, err = zw.Create("project.json")
		if err == nil {
			_, err = out.Write(data)
		}
	}
	if err == nil {
		err = zw.Close()
	}
	if err != nil || buffer.Len() > projectArchiveLimit {
		modelError(w, 400, "project archive exceeds the export limit")
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	name := []rune(strings.Map(func(r rune) rune {
		if r < 32 || r == 127 || strings.ContainsRune(`<>:"/\|?*`, r) {
			return '-'
		}
		return r
	}, transferString(a.Tables["projects"][0]["name"])))
	if len(name) > 120 {
		name = name[:120]
	}
	filename := strings.Trim(string(name), ". ")
	if filename == "" {
		filename = "project"
	}
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": filename + ".zip"}))
	w.Header().Set("Cache-Control", "no-store")
	w.Write(buffer.Bytes())
}

func (s projectTransfer) importProject(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, projectArchiveLimit))
	if err != nil {
		modelError(w, 413, "project archive exceeds 256 MiB")
		return
	}
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		modelError(w, 400, "expected a Cavitate project ZIP archive")
		return
	}
	var a projectArchive
	seen := map[string]bool{}
	var total uint64
	for _, f := range zr.File {
		if !fs.ValidPath(f.Name) || strings.Contains(f.Name, "\\") || seen[f.Name] || !f.Mode().IsRegular() {
			modelError(w, 400, "invalid or duplicate archive path")
			return
		}
		seen[f.Name] = true
		if f.UncompressedSize64 > projectArchiveLimit || total+f.UncompressedSize64 > projectArchiveLimit || len(zr.File) > 20001 {
			modelError(w, 413, "expanded project archive exceeds the limit")
			return
		}
		total += f.UncompressedSize64
		if f.Name == "project.json" {
			reader, e := f.Open()
			if e != nil {
				err = e
				break
			}
			decoder := json.NewDecoder(io.LimitReader(reader, projectArchiveLimit+1))
			decoder.UseNumber()
			decoder.DisallowUnknownFields()
			err = decoder.Decode(&a)
			if err == nil && decoder.Decode(new(any)) != io.EOF {
				err = errors.New("extra JSON data")
			}
			reader.Close()
			if err != nil {
				break
			}
		}
	}
	if err != nil || a.Format != "cavitate-project" || (a.Version != 1 && a.Version != 2) || len(a.Tables["projects"]) != 1 {
		modelError(w, 400, "invalid project archive or unsupported version")
		return
	}
	for table, rows := range a.Tables {
		spec, ok := transferTables[table]
		if !ok {
			modelError(w, 400, "unsupported archive table")
			return
		}
		stmt := &gorm.Statement{DB: s.db}
		if err = stmt.Parse(spec.model); err != nil {
			modelError(w, 500, "could not read project schema")
			return
		}
		for _, row := range rows {
			if row == nil {
				modelError(w, 400, "invalid archive row")
				return
			}
			if stmt.Schema.FieldsByDBName["project_id"] != nil {
				row["project_id"] = nil // assigned after the project insert, including for v1
			}
			for column := range row {
				if stmt.Schema.FieldsByDBName[column] == nil {
					modelError(w, 400, "unsupported archive column")
					return
				}
			}
			sanitizeTransferRow(table, row)
		}
	}
	if err := validateTransferReferences(a); err != nil {
		modelError(w, 400, err.Error())
		return
	}
	if len(a.Tables["agent_workspaces"]) != 1 {
		modelError(w, 400, "archive requires one agent workspace")
		return
	}
	var state models.AgentWorkspaceState
	if json.Unmarshal([]byte(transferString(a.Tables["agent_workspaces"][0]["state"])), &state) != nil || models.ValidateAgentWorkspace(state) != nil {
		modelError(w, 400, "invalid project workspace")
		return
	}
	// All file writes are contained in a fresh directory. Failed imports remove it.
	parent := filepath.Join(s.root, "project_imports")
	if err = os.MkdirAll(parent, 0700); err != nil {
		modelError(w, 500, "could not prepare import")
		return
	}
	dest, err := os.MkdirTemp(parent, "project-")
	if err != nil {
		modelError(w, 500, "could not prepare import")
		return
	}
	committed := false
	var skillPaths []string
	defer func() {
		if !committed {
			os.RemoveAll(dest)
			for _, path := range skillPaths {
				os.RemoveAll(path)
			}
		}
	}()
	replacements := map[string]string{}
	for key, source := range a.Roots {
		parts := strings.Split(key, "/")
		if len(parts) != 2 || parts[0] != "files" || parts[1] == "" || strings.Contains(key, "\\") || !fs.ValidPath(key) || source == "" {
			modelError(w, 400, "invalid resource root")
			return
		}
		if _, exists := replacements[source]; exists {
			modelError(w, 400, "duplicate resource root")
			return
		}
		replacements[source] = filepath.Join(dest, filepath.FromSlash(key))
		if err = os.MkdirAll(replacements[source], 0700); err != nil {
			modelError(w, 500, "could not create resource directory")
			return
		}
	}
	for _, f := range zr.File {
		if f.Name == "project.json" {
			continue
		}
		parts := strings.SplitN(f.Name, "/", 3)
		if len(parts) != 3 || a.Roots[parts[0]+"/"+parts[1]] == "" {
			modelError(w, 400, "file is outside a resource root")
			return
		}
		target := filepath.Join(dest, filepath.FromSlash(f.Name))
		if err = os.MkdirAll(filepath.Dir(target), 0700); err != nil {
			break
		}
		var in io.ReadCloser
		in, err = f.Open()
		if err != nil {
			break
		}
		var out *os.File
		out, err = os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, f.Mode().Perm()&0777)
		if err == nil {
			_, err = io.Copy(out, io.LimitReader(in, projectArchiveLimit+1))
			closeErr := out.Close()
			if err == nil {
				err = closeErr
			}
		}
		in.Close()
		if err != nil {
			break
		}
	}
	if err != nil {
		modelError(w, 400, "could not extract project resources")
		return
	}
	var projectID uint
	err = s.db.WithContext(r.Context()).Transaction(func(tx *gorm.DB) error {
		for _, table := range []string{"project_workspace_bindings", "project_collection_bindings", "knowledge_base_bindings"} {
			if len(a.Tables[table]) > 0 && !tx.Migrator().HasTable(table) {
				if e := tx.AutoMigrate(transferTables[table].model); e != nil {
					return e
				}
			}
		}
		mappings := map[string]map[string]any{}
		for _, table := range transferOrder {
			spec := transferTables[table]
			mappings[table] = map[string]any{}
			if spec.key == "" || spec.numeric {
				continue
			}
			for _, row := range a.Tables[table] {
				old := transferString(row[spec.key])
				next := uuid.NewString()
				if table == "skills" {
					next = strings.ReplaceAll(uuid.NewString(), "-", "") + strings.ReplaceAll(uuid.NewString(), "-", "")
				}
				mappings[table][old] = next
			}
		}
		remap := func(table string, v any) any {
			if x, ok := mappings[table][transferString(v)]; ok {
				return x
			}
			return v
		}
		// UUIDs are globally unique; numeric resource IDs need field-specific maps.
		stringIDs := map[string]string{}
		for table, m := range mappings {
			if !transferTables[table].numeric {
				for old, next := range m {
					stringIDs[old] = transferString(next)
				}
			}
		}
		for _, row := range a.Tables["rag_collections"] {
			old := transferString(row["collection_id"])
			stringIDs[old] = "import-" + uuid.NewString()
		}
		var rewrite func(any, string) any
		rewrite = func(value any, key string) any {
			switch v := value.(type) {
			case map[string]any:
				for k, x := range v {
					v[k] = rewrite(x, k)
				}
				return v
			case []any:
				for i, x := range v {
					v[i] = rewrite(x, key)
				}
				return v
			case string:
				if key == "connection" || key == "apiConnection" {
					return transferString(remap("model_connections", v))
				}
				if key == "mcpIds" {
					return remap("mcp_servers", v)
				}
				if key == "cliIds" {
					return remap("cli_registry", v)
				}
				if x, ok := stringIDs[v]; ok {
					return x
				}
				// Rewrite paths only inside configuration, never free-form chat text or prompts.
				if strings.Contains(strings.ToLower(key), "path") || strings.Contains(strings.ToLower(key), "dir") || key == "command" || key == "launch_command" || key == "args_json" {
					return replaceTransferPaths(v, replacements)
				}
			case json.Number:
				if key == "mcpIds" {
					return remap("mcp_servers", v)
				}
				if key == "cliIds" {
					return remap("cli_registry", v)
				}
			}
			return value
		}
		for _, table := range transferOrder {
			spec := transferTables[table]
			for _, row := range a.Tables[table] {
				oldID := transferString(row[spec.key])
				if spec.numeric {
					delete(row, spec.key)
				} else if spec.key != "" {
					row[spec.key] = remap(table, row[spec.key])
				}
				if _, ok := row["project_id"]; ok {
					row["project_id"] = projectID
				}
				for column, target := range map[string]string{"connection_id": "workflow_plugin_connections", "server_id": "mcp_servers", "cli_id": "cli_registry", "rag_collection_id": "rag_collections", "installed_package_id": "installed_packages", "skill_id": "skills", "workflow_id": "agent_workflows", "run_id": "agent_runs"} {
					if row[column] != nil {
						row[column] = remap(target, row[column])
					}
				}
				if table == "agent_delegations" && (row["status"] == "queued" || row["status"] == "running") {
					row["status"], row["error"] = "failed", "interrupted"
				}
				if table == "project_oauth_clients" {
					row["token"] = oauthRandom()
				}
				if table == "projects" {
					row["token"] = oauthRandom()
					row["bearer_token"] = oauthRandom()
					row["name"] = transferString(row["name"]) + " (import)"
				}
				if table == "cli_registry" {
					row["slug"] = "import-" + uuid.NewString()
				}
				if table == "rag_collections" {
					row["collection_id"] = stringIDs[transferString(row["collection_id"])]
				}
				for key, value := range row {
					text, ok := value.(string)
					if !ok {
						continue
					}
					if key == "state" || key == "definition" || key == "steps" || key == "credentials" || strings.HasSuffix(key, "_json") || key == "profile" {
						var nested any
						d := json.NewDecoder(strings.NewReader(text))
						d.UseNumber()
						if d.Decode(&nested) == nil {
							encoded, e := json.Marshal(rewrite(nested, key))
							if e != nil {
								return e
							}
							row[key] = string(encoded)
							continue
						}
					}
					if key == "collection_id" || key == spec.key {
						continue
					}
					row[key] = rewrite(text, key)
				}
				// Skills resolve package paths from their IDs. Move only imported packages.
				if table == "skills" {
					old := ""
					for k, v := range mappings[table] {
						if v == row["id"] {
							old = k
							break
						}
					}
					source := filepath.Join(s.root, "skill_store", "packages", old)
					path := ""
					for original, next := range replacements {
						if filepath.Clean(original) == source || strings.HasSuffix(strings.ReplaceAll(original, "\\", "/"), "/skill_store/packages/"+old) {
							path = next
						}
					}
					if path == "" {
						return errors.New("missing Skill package")
					}
					target := filepath.Join(s.root, "skill_store", "packages", transferString(row["id"]))
					if e := os.MkdirAll(filepath.Dir(target), 0700); e != nil {
						return e
					}
					if e := os.Rename(path, target); e != nil {
						return e
					}
					skillPaths = append(skillPaths, target)
				}
				if table == "agent_workspaces" {
					row["legacy_source"] = ""
				}
				if table == "workflow_plugin_connections" {
					encrypted, e := (modelConnections{dataRoot: s.root}).encryptAPIKey(transferString(row["credentials"]))
					if e != nil {
						return e
					}
					row["credentials"] = encrypted
					if e = tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&models.WorkflowPluginInstallation{ID: transferString(row["plugin"])}).Error; e != nil {
						return e
					}
				}
				if table == "skill_jobs" {
					old := ""
					for k, v := range mappings[table] {
						if v == row["id"] {
							old = k
							break
						}
					}
					for source, path := range replacements {
						if strings.HasSuffix(strings.ReplaceAll(source, "\\", "/"), "/"+old) {
							target := filepath.Join(s.root, "skill_store", "jobs", fmt.Sprint(projectID), transferString(row["id"]))
							if e := os.MkdirAll(filepath.Dir(target), 0700); e != nil {
								return e
							}
							if e := os.Rename(path, target); e != nil {
								return e
							}
							skillPaths = append(skillPaths, target)
						}
					}
				}
				// Let the destination sequence allocate IDs even after deletions.
				if spec.numeric {
					if e := tx.Model(spec.model).Table(table).Create(&row).Error; e != nil {
						return e
					}
					id, e := strconv.ParseUint(transferString(row["id"]), 10, strconv.IntSize)
					if e != nil || id == 0 {
						return errors.New("missing generated ID")
					}
					if table == "projects" {
						projectID = uint(id)
					} else {
						mappings[table][oldID] = id
					}
					continue
				}
				if e := tx.Table(table).Create(row).Error; e != nil {
					return e
				}
			}
		}
		return nil
	})
	if err != nil {
		modelError(w, 400, "could not import project: invalid resources or conflicting data")
		return
	}
	committed = true
	proauth.WriteJSON(w, 201, map[string]any{"project_id": projectID, "authorization_required": true})
}

func replaceTransferPaths(text string, paths map[string]string) string {
	// Longest match first so a nested directory keeps its own imported root.
	best := ""
	for source := range paths {
		if len(source) > len(best) && strings.Contains(text, source) {
			best = source
		}
	}
	if best != "" {
		return strings.ReplaceAll(text, best, paths[best])
	}
	return text
}

func sanitizeTransferURL(text string) string {
	u, err := url.Parse(text)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return text
	}
	u.User = nil
	q := u.Query()
	for key := range q {
		if sensitiveTransferKey(key) {
			q.Del(key)
		}
	}
	u.RawQuery = q.Encode()
	return u.String()
}

func validateTransferReferences(a projectArchive) error {
	ids := map[string]map[string]bool{}
	for table, rows := range a.Tables {
		ids[table] = map[string]bool{}
		key := transferTables[table].key
		for _, row := range rows {
			if key != "" && table != "projects" {
				id := transferString(row[key])
				if id == "" || ids[table][id] {
					return errors.New("invalid or duplicate resource ID")
				}
				ids[table][id] = true
			}
		}
	}
	exists := func(table string, value any) bool {
		v := transferString(value)
		return v == "" || v == "0" || ids[table][v]
	}
	for owner, rows := range a.Tables {
		for _, row := range rows {
			if (owner == "audit_logs" || owner == "performance_metrics") && !exists("mcp_servers", row["server_id"]) {
				row["server_id"] = nil
			}
			for column, table := range map[string]string{"server_id": "mcp_servers", "cli_id": "cli_registry", "rag_collection_id": "rag_collections", "installed_package_id": "installed_packages", "skill_id": "skills", "workflow_id": "agent_workflows"} {
				if !exists(table, row[column]) {
					return errors.New("archive contains a missing resource reference")
				}
			}
		}
	}
	ragIDs := map[string]bool{}
	for _, row := range a.Tables["rag_collections"] {
		ragIDs[transferString(row["collection_id"])] = true
	}
	for _, row := range a.Tables["agent_workspaces"] {
		var state models.AgentWorkspaceState
		if err := json.Unmarshal([]byte(transferString(row["state"])), &state); err != nil {
			return err
		}
		for _, agent := range state.Agents {
			if !exists("model_connections", agent.Settings.APIConnection) || !exists("agent_workflows", agent.Settings.WorkflowID) {
				return errors.New("archive contains a missing model connection or workflow")
			}
			if agent.Settings.Images != nil && !exists("model_connections", agent.Settings.Images.Connection) {
				return errors.New("archive contains a missing image connection")
			}
			for _, chat := range agent.Chats {
				if !exists("model_connections", chat.Connection) {
					return errors.New("archive contains a missing chat connection")
				}
			}
			for _, id := range agent.Settings.MCPIDs {
				if !ids["mcp_servers"][fmt.Sprint(id)] {
					return errors.New("archive contains a missing MCP server")
				}
			}
			for _, id := range agent.Settings.CLIIDs {
				if !ids["cli_registry"][fmt.Sprint(id)] {
					return errors.New("archive contains a missing CLI")
				}
			}
			for _, id := range agent.Settings.SkillIDs {
				if !ids["skills"][id] {
					return errors.New("archive contains a missing Skill")
				}
			}
			for _, id := range agent.Settings.FileFolderIDs {
				if !ids["project_file_folders"][id] {
					return errors.New("archive contains a missing folder")
				}
			}
			for _, id := range agent.Settings.RAGIDs {
				if !ragIDs[id] {
					return errors.New("archive contains a missing knowledge collection")
				}
			}
		}
	}
	return nil
}

var transferCommandSecret = regexp.MustCompile(`(?i)((?:--?)?(?:access[_-]?token|refresh[_-]?token|bearer[_-]?token|token|api[_-]?key|password|client[_-]?secret|authorization)(?:=|\s+))("[^"]*"|'[^']*'|[^\s]+)`)
