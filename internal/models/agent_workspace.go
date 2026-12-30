package models

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"
)

const MaxAgentSoulBytes = 16 << 10
const MaxAgentChats = 1000

type AgentImageSettings struct {
	Enabled    bool   `json:"enabled"`
	Connection string `json:"connection"`
	Model      string `json:"model"`
	HostModel  string `json:"hostModel"`
}

type AgentSettings struct {
	Images                *AgentImageSettings    `json:"images,omitempty"`
	ExecutionMode         string                 `json:"executionMode,omitempty"`
	WorkflowID            string                 `json:"workflowId,omitempty"`
	MemorySuggestions     bool                   `json:"memorySuggestions,omitempty"`
	APIConnection         string                 `json:"apiConnection,omitempty"`
	RecordRESTChats       *bool                  `json:"recordRESTChats,omitempty"`
	APIModel              string                 `json:"apiModel,omitempty"`
	PromptProfiles        []ProjectPromptProfile `json:"promptProfiles,omitempty"`
	Soul                  string                 `json:"soul,omitempty"`
	Prompt                string                 `json:"prompt"`
	SkillIDs              []string               `json:"skillIds"`
	CLIIDs                []uint                 `json:"cliIds"`
	FileFolderIDs         []string               `json:"fileFolderIds,omitempty"`
	MCPIDs                []uint                 `json:"mcpIds"`
	RAGIDs                []string               `json:"ragIds"`
	CLIWorkdirMode        string                 `json:"cliWorkdirMode,omitempty"`
	CLIAllowedDirectories []string               `json:"cliAllowedDirectories,omitempty"`
}

func (s AgentSettings) RecordsRESTChats() bool {
	return s.RecordRESTChats == nil || *s.RecordRESTChats
}

type AgentChat struct {
	ID         string `json:"id"`
	Title      string `json:"title"`
	Connection string `json:"connection"`
	Model      string `json:"model"`
}

var agentAPIIdentifier = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,59}$`)

type ProjectAgent struct {
	APIAlias string         `json:"apiAlias,omitempty"`
	ID       string         `json:"id"`
	Name     string         `json:"name"`
	ParentID string         `json:"parentId,omitempty"`
	Role     string         `json:"role"`
	Chats    []AgentChat    `json:"chats"`
	Settings AgentSettings  `json:"settings"`
	Position *AgentPosition `json:"position,omitempty"`
}

func (a ProjectAgent) APIIdentifier() string {
	if a.APIAlias != "" {
		return a.APIAlias
	}
	return a.ID
}

func (a ProjectAgent) MatchesAPIIdentifier(id string) bool {
	return a.ID == id || (a.APIAlias != "" && a.APIAlias == id)
}

type AgentPosition struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}
type AgentLink struct {
	Source string `json:"source"`
	Target string `json:"target"`
}
type AgentWorkspaceState struct {
	Agents        []ProjectAgent `json:"agents"`
	ActiveAgentID string         `json:"activeAgentId"`
	ActiveChatID  string         `json:"activeChatId"`
	Links         []AgentLink    `json:"links"`
}

type AgentWorkspace struct {
	ProjectID         uint   `gorm:"primaryKey;autoIncrement:false"`
	State             string `gorm:"type:text;not null"`
	Version           uint64 `gorm:"not null;default:1"`
	ResourcesMigrated bool   `gorm:"not null;default:false"`
	LegacySource      string
}

type AgentConversation struct {
	ProjectID uint   `gorm:"primaryKey;autoIncrement:false"`
	ChatID    string `gorm:"primaryKey;size:128"`
	History   string `gorm:"type:text;not null"`
	Version   uint64 `gorm:"not null;default:1"`
}

type AgentAPISession struct {
	ProjectID uint   `gorm:"primaryKey;autoIncrement:false"`
	AgentID   string `gorm:"primaryKey;size:128"`
	SessionID string `gorm:"primaryKey;size:128"`
	Messages  string `gorm:"type:text;not null"`
	Version   uint64 `gorm:"not null"`
}

type AgentUsage struct {
	ProjectID     uint      `gorm:"primaryKey;autoIncrement:false"`
	AgentID       string    `gorm:"primaryKey;size:128"`
	Requests      uint64    `json:"requests"`
	LastRequestAt time.Time `json:"last_request_at"`
}

func InitialAgentWorkspace(project Project) AgentWorkspace {
	state := AgentWorkspaceState{
		Agents: []ProjectAgent{{ID: "main", Name: "Main Agent", Role: "main",
			Settings: AgentSettings{Prompt: project.Prompt},
			Chats:    []AgentChat{{ID: "main-chat"}}}},
		ActiveAgentID: "main", ActiveChatID: "main-chat", Links: []AgentLink{},
	}
	data, _ := json.Marshal(state)
	return AgentWorkspace{ProjectID: project.ID, State: string(data), Version: 1}
}

func ValidateAgentWorkspace(state AgentWorkspaceState) error {
	if len(state.Agents) == 0 || len(state.Agents) > 128 {
		return fmt.Errorf("a project requires 1–128 agents")
	}
	agents := make(map[string]ProjectAgent)
	chats := make(map[string]bool)
	mainID := ""
	for _, agent := range state.Agents {
		if agent.ID == "" || len(agent.ID) > 128 || agents[agent.ID].ID != "" ||
			len(agent.Name) == 0 || len(agent.Name) > 240 || len(agent.Settings.Prompt) > 64<<10 ||
			len(agent.Chats) == 0 || len(agent.Chats) > MaxAgentChats {
			return fmt.Errorf("invalid agent or duplicate ID")
		}
		if agent.Settings.ExecutionMode != "" && agent.Settings.ExecutionMode != "normal" && agent.Settings.ExecutionMode != "workflow" {
			return fmt.Errorf("invalid agent execution mode")
		}
		if len(agent.Settings.WorkflowID) > 128 || (agent.Settings.ExecutionMode == "workflow" && agent.Settings.WorkflowID == "") {
			return fmt.Errorf("select a workflow for workflow execution mode")
		}
		if images := agent.Settings.Images; images != nil {
			if len(images.Connection) > 128 || len(images.Model) > 256 || len(images.HostModel) > 256 || (images.Enabled && (strings.TrimSpace(images.Connection) == "" || strings.TrimSpace(images.Model) == "")) {
				return fmt.Errorf("select an image connection and image model")
			}
		}
		if len(agent.Settings.FileFolderIDs) > 64 {
			return fmt.Errorf("too many agent file folders")
		}
		if len(agent.Settings.Soul) > MaxAgentSoulBytes {
			return fmt.Errorf("agent SOUL.md exceeds 16 KiB")
		}
		if len(agent.Settings.PromptProfiles) > 64 {
			return fmt.Errorf("too many agent prompt profiles")
		}
		for _, profile := range agent.Settings.PromptProfiles {
			if len(profile.Prompt) > 64<<10 || len(profile.ResponseSchema) > 64<<10 || len(profile.Name) > 240 {
				return fmt.Errorf("agent prompt profile is too large")
			}
		}
		switch agent.Role {
		case "main":
			if mainID != "" || agent.ParentID != "" {
				return fmt.Errorf("a project requires one root Main Agent")
			}
			mainID = agent.ID
		case "subagent":
			if agent.ParentID == "" {
				return fmt.Errorf("a subagent requires a parent")
			}
		default:
			return fmt.Errorf("invalid agent role")
		}
		agents[agent.ID] = agent
		for _, chat := range agent.Chats {
			if chat.ID == "" || len(chat.ID) > 128 || chats[chat.ID] || len(chat.Title) > 512 ||
				len(chat.Connection) > 128 || len(chat.Model) > 256 {
				return fmt.Errorf("invalid chat or duplicate ID")
			}
			chats[chat.ID] = true
		}
	}
	internalIDs := make(map[string]int, len(agents))
	for id := range agents {
		internalIDs[strings.ToLower(id)]++
	}
	aliases := make(map[string]bool)
	for _, agent := range state.Agents {
		alias := agent.APIAlias
		if alias == "" {
			continue
		}
		if !agentAPIIdentifier.MatchString(alias) {
			return fmt.Errorf("invalid API identifier: use 1–60 lowercase ASCII letters, digits, hyphens or underscores")
		}
		count := internalIDs[alias]
		if strings.ToLower(agent.ID) == alias {
			count--
		}
		if count > 0 || aliases[alias] {
			return fmt.Errorf("API identifier %q is already used in this project", alias)
		}
		aliases[alias] = true
	}
	if mainID == "" || agents[state.ActiveAgentID].ID == "" {
		return fmt.Errorf("invalid main or selected agent")
	}
	selectedChat := false
	for _, chat := range agents[state.ActiveAgentID].Chats {
		selectedChat = selectedChat || chat.ID == state.ActiveChatID
	}
	if !selectedChat {
		return fmt.Errorf("selected chat must belong to the selected agent")
	}
	for _, agent := range state.Agents {
		seen := map[string]bool{}
		for parent := agent.ID; parent != ""; parent = agents[parent].ParentID {
			if seen[parent] || agents[parent].ID == "" {
				return fmt.Errorf("invalid agent hierarchy")
			}
			seen[parent] = true
		}
	}
	if len(state.Links) > 1024 {
		return fmt.Errorf("too many agent connections")
	}
	for _, link := range state.Links {
		if link.Source == link.Target || agents[link.Source].ID == "" || agents[link.Target].ID == "" {
			return fmt.Errorf("invalid agent connection")
		}
	}
	return nil
}
