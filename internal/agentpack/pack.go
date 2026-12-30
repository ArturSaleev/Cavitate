// Package agentpack defines the public, capability-free interchange format.
package agentpack

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/ArturSaleev/Cavitate/internal/models"
	"github.com/ArturSaleev/Cavitate/internal/skills"
	"github.com/ArturSaleev/Cavitate/internal/workflow"
)

const Limit = 2 << 20

type Note struct{ Kind, Text string }
type Pack struct {
	Memory                                                                      []Note `json:"Memory,omitempty"`
	Format                                                                      int
	Compatibility, Name, Version, Author, Description, License, Category, Rules string
	Agents                                                                      []Agent
	Links                                                                       []models.AgentLink
	Skills                                                                      []Skill
	Workflows                                                                   []Flow
}
type Agent struct {
	Alias                                           string                        `json:"Alias,omitempty"`
	Profiles                                        []models.ProjectPromptProfile `json:"Profiles,omitempty"`
	ID, Parent, Name, Prompt, Soul, Model, Workflow string
	Skills, Tools                                   []string
	Position                                        *models.AgentPosition
}
type Skill struct{ ID, Markdown string }
type Flow struct {
	ID, Owner  string
	Definition workflow.Definition
}

var invalid = errors.New("invalid or unsupported Agent Pack v1")
var id = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,128}$`)
var private = regexp.MustCompile(`(?i)(-----BEGIN [^-]*PRIVATE KEY|(?:mcpbox_|sk-|gh[pousr]_|github_pat_|AIza|AKIA|xox[baprs]-)[a-z0-9_-]{8,}|bearer\s+\S+|(?:secret|password|token|пароль|api[_ -]?key)["'\s]*[:=]\s*\S+|[a-z]+://|(?:^|[^\pL\d._-])(?:/[^/\s]|[a-z]:[\\/]|\\\\|~/)|\b[a-f0-9]{32}\b|[a-z0-9_-]{48,}|[\w.+-]+@[\w.-]+\.\w+)`)

func strict(raw []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if len(raw) > Limit || !utf8.Valid(raw) || d.Decode(v) != nil || d.Decode(new(any)) != io.EOF {
		return invalid
	}
	return nil
}
func Parse(raw []byte) (Pack, error) {
	var p Pack
	if err := strict(raw, &p); err != nil {
		return p, err
	}
	_, err := p.State()
	return p, err
}
func (p Pack) State() (models.AgentWorkspaceState, error) {
	st := models.AgentWorkspaceState{Links: p.Links}
	raw, e := json.Marshal(p)
	if e != nil || len(raw) > Limit || p.Format != 1 || p.Compatibility != "agent-pack-v1" || strings.TrimSpace(p.Name) == "" || len(p.Name) > 255 || p.Version == "" || len(p.Agents) > 128 || len(p.Workflows) > 128 || len(p.Skills) > 128 {
		return st, invalid
	}
	var data any
	if json.Unmarshal(raw, &data) != nil {
		return st, invalid
	}
	var scan func(any) bool
	scan = func(v any) bool {
		switch x := v.(type) {
		case string:
			return private.MatchString(x) || strings.ContainsRune(x, 0)
		case []any:
			for _, i := range x {
				if scan(i) {
					return true
				}
			}
		case map[string]any:
			for k, i := range x {
				if private.MatchString(k+"="+"value") || scan(k) || scan(i) {
					return true
				}
			}
		}
		return false
	}
	if scan(data) {
		return st, errors.New("possible credential, URL or local path in public content")
	}
	if len(p.Memory) > 200 || len(p.Rules) > 64<<10 || len(p.Description) > 64<<10 || len(p.Version) > 128 {
		return st, invalid
	}
	for _, n := range p.Memory {
		if (n.Kind != "decision" && n.Kind != "progress") || len(n.Text) > 2048 || strings.TrimSpace(n.Text) == "" {
			return st, invalid
		}
	}
	known := map[string]bool{}
	for _, s := range p.Skills {
		if !id.MatchString(s.ID) || known[s.ID] || len(s.Markdown) > 32768 || skills.ValidateMarkdown([]byte(s.Markdown)) != nil {
			return st, invalid
		}
		known[s.ID] = true
	}
	parents := map[string]string{}
	for _, a := range p.Agents {
		if !id.MatchString(a.ID) || len(a.Tools) > 64 || len(a.Skills) > 64 || len(a.Model) > 256 {
			return st, invalid
		}
		for _, k := range a.Skills {
			if !known[k] {
				return st, invalid
			}
		}
		parents[a.ID] = a.Parent
		role := "subagent"
		chat := a.ID + "-chat"
		if a.Parent == "" {
			role = "main"
			st.ActiveAgentID = a.ID
			st.ActiveChatID = chat
		}
		settings := models.AgentSettings{PromptProfiles: a.Profiles, Prompt: a.Prompt, Soul: a.Soul}
		if a.Workflow != "" {
			settings.ExecutionMode = "workflow"
			settings.WorkflowID = a.Workflow
		}
		st.Agents = append(st.Agents, models.ProjectAgent{APIAlias: a.Alias, ID: a.ID, ParentID: a.Parent, Name: a.Name, Role: role, Position: a.Position, Settings: settings, Chats: []models.AgentChat{{ID: chat}}})
	}
	if err := models.ValidateAgentWorkspace(st); err != nil {
		return st, err
	}
	owners := map[string]string{}
	for _, f := range p.Workflows {
		if _, ok := parents[f.Owner]; !ok || !id.MatchString(f.ID) || owners[f.ID] != "" || f.Definition.Telegram != "" {
			return st, invalid
		}
		owners[f.ID] = f.Owner
		allowed := map[string]bool{f.Owner: true}
		for k, v := range parents {
			for ; v != ""; v = parents[v] {
				if v == f.Owner {
					allowed[k] = true
					break
				}
			}
		}
		for _, n := range f.Definition.Nodes {
			if n.Plugin != "" || n.Kind == "plugin" {
				return st, invalid
			}
		}
		if err := f.Definition.Validate(allowed); err != nil {
			return st, err
		}
	}
	for _, a := range p.Agents {
		if a.Workflow != "" && owners[a.Workflow] != a.ID {
			return st, invalid
		}
	}
	return st, nil
}
func Archive(name string, raw []byte) ([]byte, error) {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	w, e := z.Create(name)
	if e != nil {
		return nil, e
	}
	if _, e = w.Write(raw); e != nil {
		return nil, e
	}
	if e = z.Close(); e != nil {
		return nil, e
	}
	return b.Bytes(), nil
}
func Encode(p Pack) ([]byte, error) {
	if _, err := p.State(); err != nil {
		return nil, err
	}
	raw, _ := json.Marshal(p)
	return Archive("manifest.json", raw)
}
func Decode(b []byte) (Pack, error) {
	if len(b) > Limit {
		return Pack{}, invalid
	}
	z, e := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if e != nil || len(z.File) != 1 {
		return Pack{}, invalid
	}
	f := z.File[0]
	if f.Name != "manifest.json" || !f.Mode().IsRegular() || f.UncompressedSize64 > Limit {
		return Pack{}, invalid
	}
	r, e := f.Open()
	if e != nil {
		return Pack{}, invalid
	}
	defer r.Close()
	raw, e := io.ReadAll(io.LimitReader(r, Limit+1))
	if e != nil {
		return Pack{}, invalid
	}
	return Parse(raw)
}
