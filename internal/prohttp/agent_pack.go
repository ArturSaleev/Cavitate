package prohttp

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"

	"github.com/ArturSaleev/Cavitate/internal/agentpack"
	"github.com/ArturSaleev/Cavitate/internal/models"
	"github.com/ArturSaleev/Cavitate/internal/proauth"
	"github.com/ArturSaleev/Cavitate/internal/skills"
	"github.com/ArturSaleev/Cavitate/internal/storage"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Only resource identifiers are mapped. The live workspace holds all instructions.
type packReferences struct{ Skills, Flows, ModelHints map[string]string }

func localPackID(used map[string]bool, preferred, prefix string) string {
	name := preferred
	for i := 1; name == "" || used[name]; i++ {
		name = fmt.Sprintf("%s%d", prefix, i)
	}
	used[name] = true
	return name
}

type packBinding struct{ Connection, Model string }
type packRequest struct {
	IncludeMemory   bool
	Archive         []byte
	Plan            json.RawMessage
	Confirm, Source string
	Project         uint
	Bindings        map[string]packBinding
}

func digest(v any) string { b, _ := json.Marshal(v); return fmt.Sprintf("%x", sha256.Sum256(b)) }
func (s modelConnections) packExport(ctx context.Context, id uint) (agentpack.Pack, error) {
	p := agentpack.Pack{Format: 1, Compatibility: "agent-pack-v1", Version: "1.0.0"}
	var project models.Project
	var row models.AgentWorkspace
	var origin models.PackOrigin
	var flows []models.AgentWorkflow
	db := s.db.WithContext(ctx)
	if id == 0 {
		return p, errors.New("select project")
	}
	for _, err := range []error{db.First(&project, id).Error, db.Where("project_id = ?", id).Take(&row).Error, db.Where("project_id = ?", id).Find(&origin).Error, db.Where("project_id = ?", id).Order("id").Find(&flows).Error} {
		if err != nil {
			return p, err
		}
	}
	p.Name, p.Description, p.Rules = project.Name, project.Description, project.Prompt
	var refs packReferences
	if origin.References != "" {
		if err := json.Unmarshal([]byte(origin.References), &refs); err != nil {
			return p, err
		}
	}
	needs := map[string][]string{}
	if origin.Version != "" {
		p.Version, p.Author, p.License, p.Category = origin.Version, origin.Author, origin.License, origin.Category
		if err := json.Unmarshal([]byte(origin.Requirements), &needs); err != nil {
			return p, err
		}
	}
	state, err := readAgentState(row)
	if err != nil {
		return p, err
	}
	p.Links = state.Links
	service := skills.New(db, filepath.Join(s.dataRoot, "skill_store"))
	ids := map[string]string{}
	usedSkills, usedFlows := map[string]bool{}, map[string]bool{}
	flowIDs := map[string]string{}
	for _, f := range flows {
		if key := refs.Flows[f.ID]; key != "" {
			flowIDs[f.ID] = localPackID(usedFlows, key, "flow")
		}
	}
	for _, f := range flows {
		if flowIDs[f.ID] == "" {
			flowIDs[f.ID] = localPackID(usedFlows, f.ID, "flow")
		}
	}
	for _, a := range state.Agents {
		for _, k := range a.Settings.SkillIDs {
			if key := refs.Skills[k]; key != "" {
				usedSkills[key] = true
			}
		}
	}
	for _, a := range state.Agents {
		cfg := a.Settings
		item := agentpack.Agent{Profiles: cfg.PromptProfiles, Alias: a.APIAlias, ID: a.ID, Name: a.Name, Parent: a.ParentID, Position: a.Position, Prompt: cfg.Prompt, Soul: cfg.Soul, Model: cfg.APIModel, Tools: needs[a.ID]}
		if item.Model == "" {
			item.Model = refs.ModelHints[a.ID]
		}
		if cfg.ExecutionMode == "workflow" {
			item.Workflow = flowIDs[cfg.WorkflowID]
			if item.Workflow == "" {
				return p, errors.New("missing assigned workflow")
			}
		}
		for _, key := range cfg.SkillIDs {
			if ids[key] == "" {
				content, e := service.ReadPackageFile(ctx, key, "SKILL.md")
				if e != nil {
					return p, e
				}
				ids[key] = refs.Skills[key]
				if ids[key] == "" {
					ids[key] = localPackID(usedSkills, "", "skill")
				}
				p.Skills = append(p.Skills, agentpack.Skill{ID: ids[key], Markdown: string(content)})
			}
			item.Skills = append(item.Skills, ids[key])
		}
		var servers []models.MCPServer
		var commands []models.CLI
		if err = db.Where("project_id = ? AND id IN ?", id, cfg.MCPIDs).Find(&servers).Error; err != nil {
			return p, err
		}
		if err = db.Where("id IN ?", cfg.CLIIDs).Find(&commands).Error; err != nil {
			return p, err
		}
		for _, m := range servers {
			item.Tools = append(item.Tools, "MCP "+m.Name)
		}
		for _, c := range commands {
			item.Tools = append(item.Tools, "CLI "+c.Slug)
		}
		if len(cfg.RAGIDs) > 0 {
			item.Tools = append(item.Tools, "Knowledge collection")
		}
		if len(cfg.FileFolderIDs) > 0 {
			item.Tools = append(item.Tools, "Project folder")
		}
		slices.Sort(item.Tools)
		item.Tools = slices.Compact(item.Tools)
		p.Agents = append(p.Agents, item)
	}
	for _, f := range flows {
		x := agentpack.Flow{ID: flowIDs[f.ID], Owner: f.AgentID}
		if err = json.Unmarshal([]byte(f.Definition), &x.Definition); err != nil {
			return p, err
		}
		x.Definition.Telegram = ""
		x.Definition.ExampleInput = nil
		p.Workflows = append(p.Workflows, x)
	}
	_, err = p.State()
	return p, err
}

func (s modelConnections) installPack(ctx context.Context, p agentpack.Pack, in packRequest) (uint, error) {
	st, err := p.State()
	if err != nil {
		return 0, err
	}
	token, err := storage.NewProjectToken()
	if err != nil {
		return 0, err
	}
	project := models.Project{Name: p.Name, Description: p.Description, Prompt: p.Rules, Token: token}
	var created []string
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if e := tx.Create(&project).Error; e != nil {
			return e
		}
		for _, n := range p.Memory {
			kind := n.Kind
			if kind == "decision" {
				kind = "proposal"
			}
			if e := tx.Create(&models.TeamEntry{ProjectID: project.ID, Kind: kind, Text: n.Text, Agent: "[pack]"}).Error; e != nil {
				return e
			}
		}
		service := skills.New(tx, filepath.Join(s.dataRoot, "skill_store"))
		ids := map[string]string{}
		refs := packReferences{Skills: map[string]string{}, Flows: map[string]string{}, ModelHints: map[string]string{}}
		for _, k := range p.Skills {
			raw, e := agentpack.Archive("SKILL.md", []byte(k.Markdown))
			if e != nil {
				return e
			}
			item, e := service.ImportPackText(ctx, raw, func(path string) { created = append(created, path) })
			if e != nil {
				return e
			}
			ids[k.ID] = item.ID
			refs.Skills[item.ID] = k.ID
		}
		flows := map[string]string{}
		for _, f := range p.Workflows {
			flows[f.ID] = uuid.NewString()
			refs.Flows[flows[f.ID]] = f.ID
			raw, _ := json.Marshal(f.Definition)
			if e := tx.Create(&models.AgentWorkflow{ID: flows[f.ID], ProjectID: project.ID, AgentID: f.Owner, Definition: string(raw), Version: 1}).Error; e != nil {
				return e
			}
		}
		needs := map[string][]string{}
		for i, a := range p.Agents {
			needs[a.ID] = a.Tools
			refs.ModelHints[a.ID] = a.Model
			dest := &st.Agents[i]
			cfg := &dest.Settings
			cfg.WorkflowID = flows[a.Workflow]
			for _, k := range a.Skills {
				cfg.SkillIDs = append(cfg.SkillIDs, ids[k])
			}
			if b, ok := in.Bindings[a.ID]; ok {
				cid, e := strconv.ParseUint(b.Connection, 10, 32)
				if e != nil || cid == 0 || b.Model == "" || len(b.Model) > 256 || tx.First(&ModelConnection{}, cid).Error != nil {
					return errors.New("invalid model binding")
				}
				cfg.APIConnection, cfg.APIModel = b.Connection, b.Model
				dest.Chats[0].Connection, dest.Chats[0].Model = b.Connection, b.Model
			}
		}
		if e := models.ValidateAgentWorkspace(st); e != nil {
			return e
		}
		raw, _ := json.Marshal(st)
		if e := tx.Create(&models.AgentWorkspace{ProjectID: project.ID, ResourcesMigrated: true, Version: 1, State: string(raw)}).Error; e != nil {
			return e
		}
		req, _ := json.Marshal(needs)
		mappings, _ := json.Marshal(refs)
		return tx.Create(&models.PackOrigin{ProjectID: project.ID, Source: in.Source, Version: p.Version, Author: p.Author, Category: p.Category, License: p.License, Requirements: string(req), References: string(mappings)}).Error
	})
	if err != nil {
		for _, path := range created {
			os.RemoveAll(path)
		}
		return 0, err
	}
	return project.ID, nil
}
func (s modelConnections) packAPI(w http.ResponseWriter, r *http.Request) {
	var in packRequest
	if !readBoundedModelJSON(w, r, &in, 5<<20) {
		return
	}
	ctx := r.Context()
	var p agentpack.Pack
	var err error
	switch {
	case in.Source == "builtin:studio":
		p, err = agentpack.Decode(agentpack.Studio)
	case in.Source != "":
		var b []byte
		b, err = s.fetchPack(ctx, in.Source, false)
		if err == nil {
			p, err = agentpack.Decode(b)
		}
	case len(in.Archive) > 0:
		p, err = agentpack.Decode(in.Archive)
	case in.Plan != nil:
		p, err = agentpack.Parse(in.Plan)
	default:
		p, err = s.packExport(ctx, in.Project)
		if err == nil && in.IncludeMemory {
			var rows []models.TeamEntry
			err = s.db.WithContext(ctx).Where("project_id = ? AND kind IN ?", in.Project, []string{"decision", "progress"}).Order("id desc").Limit(200).Find(&rows).Error
			if err == nil {
				slices.Reverse(rows)
				for _, n := range rows {
					p.Memory = append(p.Memory, agentpack.Note{Kind: n.Kind, Text: n.Text})
				}
				_, err = p.State()
			}
		}
	}
	if err != nil {
		modelError(w, 400, "Cannot read public pack. Check format, references, secrets and paths.")
		return
	}
	hash := digest([]any{p, in.Source})
	switch r.PathValue("action") {
	case "preview":
		proauth.WriteJSON(w, 200, map[string]any{"plan": p, "hash": hash})
	case "download":
		if in.Confirm != hash {
			modelError(w, 409, "review pack first")
			return
		}
		raw, e := agentpack.Encode(p)
		if e != nil {
			modelError(w, 400, "invalid pack")
			return
		}
		w.Header().Set("Content-Type", "application/zip")
		w.Write(raw)
	case "install":
		if in.Confirm != hash {
			modelError(w, 409, "review pack first")
			return
		}
		if !s.checkPackModels(r, p, in.Bindings) {
			modelError(w, 400, "selected model unavailable; refresh model list")
			return
		}
		id, e := s.installPack(ctx, p, in)
		if e != nil {
			modelError(w, 400, "installation rolled back; check models and Skills")
			return
		}
		proauth.WriteJSON(w, 201, map[string]any{"id": id})
	default:
		http.NotFound(w, r)
	}
}

// Bindings come from the administrator, never from the manifest. Resolve
// catalog membership before the write transaction, once per connection.
func (s modelConnections) checkPackModels(r *http.Request, p agentpack.Pack, bindings map[string]packBinding) bool {
	catalogs := map[string][]string{}
	for id, b := range bindings {
		if !slices.ContainsFunc(p.Agents, func(a agentpack.Agent) bool { return a.ID == id }) {
			return false
		}
		cid, err := strconv.ParseUint(b.Connection, 10, 32)
		if err != nil || cid == 0 || len(b.Model) > 256 || b.Model == "" {
			return false
		}
		names, ok := catalogs[b.Connection]
		if !ok {
			if len(catalogs) >= 16 {
				return false
			}
			request := r.Clone(r.Context())
			request.Method = http.MethodGet
			request.SetPathValue("id", b.Connection)
			capture := &workflowCompletionWriter{headers: make(http.Header)}
			s.models(capture, request)
			if capture.status >= 400 || json.Unmarshal(capture.body.Bytes(), &names) != nil {
				return false
			}
			catalogs[b.Connection] = names
		}
		if !slices.Contains(names, b.Model) {
			return false
		}
	}
	return true
}
