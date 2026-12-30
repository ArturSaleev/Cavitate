package prohttp

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"

	"github.com/ArturSaleev/Cavitate/internal/models"
	"github.com/ArturSaleev/Cavitate/internal/proauth"
	"gorm.io/gorm"
)

type roleEdit struct{ ID, Name, Prompt, Soul string }
type rolePlan struct {
	Project uint
	Version uint64
	Roles   []roleEdit
	Confirm string
}

func (s modelConnections) roles(w http.ResponseWriter, r *http.Request) {
	var in rolePlan
	if !readBoundedModelJSON(w, r, &in, 2<<20) {
		return
	}
	var before, after rolePlan
	hash := ""
	err := s.db.WithContext(r.Context()).Transaction(func(tx *gorm.DB) error {
		var row models.AgentWorkspace
		if e := lockAgentWorkspace(tx, in.Project, &row); e != nil {
			return e
		}
		st, e := readAgentState(row)
		if e != nil {
			return e
		}
		before = rolePlan{Project: in.Project, Version: row.Version}
		for _, a := range st.Agents {
			before.Roles = append(before.Roles, roleEdit{a.ID, a.Name, a.Settings.Prompt, a.Settings.Soul})
		}
		if in.Roles == nil {
			return nil
		}
		if in.Version != row.Version || len(in.Roles) != len(st.Agents) {
			return errors.New("stale")
		}
		for i, x := range in.Roles {
			a := &st.Agents[i]
			if x.ID != a.ID {
				return errors.New("changed IDs")
			}
			a.Name, a.Settings.Prompt, a.Settings.Soul = x.Name, x.Prompt, x.Soul
		}
		if e = models.ValidateAgentWorkspace(st); e != nil {
			return e
		}
		after = in
		after.Confirm = ""
		hash = digest([]rolePlan{before, after})
		if in.Confirm == "" {
			return nil
		}
		if in.Confirm != hash {
			return errors.New("review required")
		}
		raw, _ := json.Marshal(st)
		result := tx.Model(&models.AgentWorkspace{}).Where("project_id = ? AND version = ?", in.Project, in.Version).Updates(map[string]any{"version": in.Version + 1, "state": string(raw)})
		if result.Error != nil || result.RowsAffected != 1 {
			return errors.New("conflict")
		}
		before.Version++
		after.Version++
		return nil
	})
	if err != nil {
		modelError(w, 409, "invalid roles or workspace changed; reload")
		return
	}
	proauth.WriteJSON(w, 200, map[string]any{"before": before, "after": after, "hash": hash})
}

func (s modelConnections) packInventory(w http.ResponseWriter, r *http.Request) {
	var in struct{ Project uint }
	if !readModelJSON(w, r, &in) {
		return
	}
	db := s.db.WithContext(r.Context())
	var names []string
	var servers, commands []string
	var origin models.PackOrigin
	if db.Model(&models.CLI{}).Where("is_enabled = ?", true).Pluck("slug", &commands).Error != nil ||
		db.Model(&models.MCPServer{}).Where("project_id = ? AND is_enabled = ?", in.Project, true).Pluck("name", &servers).Error != nil ||
		db.Where("project_id = ?", in.Project).Find(&origin).Error != nil {
		modelError(w, 500, "inventory unavailable")
		return
	}
	for _, x := range commands {
		names = append(names, "CLI "+x)
	}
	for _, x := range servers {
		names = append(names, "MCP "+x)
	}
	slices.Sort(names)
	proauth.WriteJSON(w, 200, map[string]any{"tools": names, "source": origin.Source, "version": origin.Version})
}
