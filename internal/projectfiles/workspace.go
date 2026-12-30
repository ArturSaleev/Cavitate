package projectfiles

import (
	"bytes"
	"encoding/json"
	"errors"
	"path"
)

type workspaceAgentFiles struct {
	Prompt   bool   `json:"prompt"`
	Soul     bool   `json:"soul"`
	Settings string `json:"settings"`
}
type workspaceManifest struct {
	Version int                            `json:"version"`
	State   map[string]json.RawMessage     `json:"state"`
	Agents  map[string]workspaceAgentFiles `json:"agentFiles"`
}

func workspaceAgents(state map[string]json.RawMessage) ([]map[string]json.RawMessage, error) {
	var agents []map[string]json.RawMessage
	if err := json.Unmarshal(state["agents"], &agents); err != nil {
		return nil, err
	}
	if len(agents) == 0 {
		return nil, errors.New("workspace has no agents")
	}
	return agents, nil
}
func workspaceAgentID(a map[string]json.RawMessage) (string, error) {
	var id string
	if err := json.Unmarshal(a["id"], &id); err != nil || id == "" {
		return "", errors.New("workspace agent ID is missing")
	}
	return id, nil
}
func (s *Store) putWorkspace(value, base string) (string, error) {
	manifest := workspaceManifest{Version: 1, Agents: map[string]workspaceAgentFiles{}}
	if err := json.Unmarshal([]byte(value), &manifest.State); err != nil {
		return "", errors.New("invalid workspace JSON")
	}
	agents, err := workspaceAgents(manifest.State)
	if err != nil {
		return "", err
	}
	for _, a := range agents {
		id, err := workspaceAgentID(a)
		if err != nil {
			return "", err
		}
		if _, exists := manifest.Agents[id]; exists {
			return "", errors.New("duplicate workspace agent ID")
		}
		metadata := workspaceAgentFiles{Settings: "object"}
		raw, exists := a["settings"]
		if !exists {
			metadata.Settings = "absent"
		} else if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
			metadata.Settings = "null"
		}
		settings := map[string]json.RawMessage{}
		if exists && metadata.Settings != "null" {
			if err = json.Unmarshal(raw, &settings); err != nil {
				return "", err
			}
		}
		folder := path.Join(base, "agents", component(id))
		for _, field := range []string{"prompt", "soul"} {
			text := ""
			raw, exists := settings[field]
			if exists {
				if err = json.Unmarshal(raw, &text); err != nil {
					return "", err
				}
			}
			if field == "prompt" {
				metadata.Prompt = exists
			} else {
				metadata.Soul = exists
			}
			filename := "PROMPT.md"
			if field == "soul" {
				filename = "SOUL.md"
			}
			if err = s.write(path.Join(folder, filename), []byte(text)); err != nil {
				return "", err
			}
			delete(settings, field)
		}
		b, err := jsonBytes(settings)
		if err != nil {
			return "", err
		}
		if err = s.write(path.Join(folder, "settings.json"), b); err != nil {
			return "", err
		}
		delete(a, "settings")
		manifest.Agents[id] = metadata
	}
	manifest.State["agents"], err = json.Marshal(agents)
	if err != nil {
		return "", err
	}
	b, err := jsonBytes(manifest)
	if err != nil {
		return "", err
	}
	name := path.Join(base, "workspace.json")
	if err = s.write(name, b); err != nil {
		return "", err
	}
	return Prefix + name, nil
}
func (s *Store) getWorkspace(name string, data []byte) (string, error) {
	var manifest workspaceManifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return "", err
	}
	if manifest.Version == 0 {
		// Accept the initial on-disk workspace layout created by earlier builds.
		if err := json.Unmarshal(data, &manifest.State); err != nil {
			return "", err
		}
		legacyAgents, err := workspaceAgents(manifest.State)
		if err != nil {
			return "", err
		}
		manifest.Agents = map[string]workspaceAgentFiles{}
		for _, a := range legacyAgents {
			id, err := workspaceAgentID(a)
			if err != nil {
				return "", err
			}
			manifest.Agents[id] = workspaceAgentFiles{Prompt: true, Soul: true, Settings: "object"}
		}
	} else if manifest.Version != 1 {
		return "", errors.New("unsupported workspace file version")
	}
	agents, err := workspaceAgents(manifest.State)
	if err != nil {
		return "", err
	}
	for _, a := range agents {
		id, err := workspaceAgentID(a)
		if err != nil {
			return "", err
		}
		metadata, ok := manifest.Agents[id]
		if !ok {
			return "", errors.New("workspace agent file manifest is missing")
		}
		folder := path.Join(path.Dir(name), "agents", component(id))
		b, err := s.read(path.Join(folder, "settings.json"))
		if err != nil {
			return "", err
		}
		settings := map[string]json.RawMessage{}
		if err = json.Unmarshal(b, &settings); err != nil {
			return "", err
		}
		if settings == nil {
			return "", errors.New("agent settings must be a JSON object")
		}
		for _, field := range []string{"prompt", "soul"} {
			filename := "PROMPT.md"
			present := metadata.Prompt
			if field == "soul" {
				filename = "SOUL.md"
				present = metadata.Soul
			}
			b, err := s.read(path.Join(folder, filename))
			if err != nil {
				return "", err
			}
			if present || len(b) > 0 {
				settings[field], err = json.Marshal(string(b))
				if err != nil {
					return "", err
				}
			}
		}
		if metadata.Settings == "null" && len(settings) == 0 {
			a["settings"] = json.RawMessage("null")
		} else if metadata.Settings != "absent" || len(settings) > 0 {
			a["settings"], err = json.Marshal(settings)
			if err != nil {
				return "", err
			}
		}
	}
	manifest.State["agents"], err = json.Marshal(agents)
	if err != nil {
		return "", err
	}
	result, err := json.Marshal(manifest.State)
	return string(result), err
}
