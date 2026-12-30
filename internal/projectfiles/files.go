// Package projectfiles stores project and agent payloads outside the SQL index.
// SQL references immutable revisions, so rollback never exposes a partially written revision.
package projectfiles

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/google/uuid"
)

const Prefix = "cavitate-file:v1:"
const maxBytes = 16 << 20

type Store struct{ root string }

func New(root string) *Store { return &Store{root: root} }
func component(s string) string {
	if s != "" && s != "." && s != ".." && !strings.ContainsAny(s, "/\\:") {
		return s
	}
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}
func (s *Store) write(name string, data []byte) error {
	if !filepath.IsLocal(name) {
		return errors.New("invalid project file path")
	}
	if len(data) > maxBytes {
		return errors.New("project file exceeds size limit")
	}
	if err := os.MkdirAll(s.root, 0700); err != nil {
		return err
	}
	root, err := os.OpenRoot(s.root)
	if err != nil {
		return err
	}
	defer root.Close()
	if err = root.MkdirAll(path.Dir(name), 0700); err != nil {
		return err
	}
	// Revisions have unique names and are never overwritten by application writes.
	f, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	if _, err = f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err = f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return syncParents(root, name)
}
func (s *Store) read(name string) ([]byte, error) {
	if !filepath.IsLocal(name) || strings.Contains(name, "\\") || !strings.HasPrefix(name, "projects/") {
		return nil, errors.New("invalid project file reference")
	}
	root, err := os.OpenRoot(s.root)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	f, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxBytes {
		return nil, errors.New("project file exceeds size limit")
	}
	return data, nil
}
func jsonBytes(v any) ([]byte, error) { return json.MarshalIndent(v, "", "  ") }

// Put always treats value as content, including strings resembling a reference.
// API callers cannot import references to files on the server.
func (s *Store) Put(table, column, projectID, agentID, rowID, value string) (string, error) {
	if projectID == "" || projectID == "0" {
		return "", errors.New("project file owner is missing")
	}
	base := path.Join("projects", component(projectID))
	revision := uuid.NewString()
	var name string
	var data []byte
	switch table {
	case "agent_workspaces":
		return s.putWorkspace(value, path.Join(base, "workspaces", revision))
	case "agent_memories":
		name = path.Join(base, "agents", component(agentID), "memory", component(rowID), revision+".json")
		data, _ = jsonBytes(map[string]string{"text": value})
	case "projects":
		name = path.Join(base, "settings", revision, column+".json")
		data, _ = jsonBytes(map[string]string{column: value})
	case "agent_conversations", "agent_api_sessions", "agent_workflows", "agent_workflow_runs", "agent_delegations", "agent_schedules":
		owner := path.Join(base, "agents", component(agentID))
		if table == "agent_conversations" {
			owner = base
		}
		name = path.Join(owner, strings.TrimPrefix(table, "agent_"), component(rowID), revision, column+".txt")
		data = []byte(value)
	default:
		return "", errors.New("unsupported project file table")
	}
	if err := s.write(name, data); err != nil {
		return "", err
	}
	return Prefix + name, nil
}
func (s *Store) Get(table, column, reference string) (string, error) {
	if !strings.HasPrefix(reference, Prefix) {
		return reference, nil
	}
	name := strings.TrimPrefix(reference, Prefix)
	data, err := s.read(name)
	if err != nil {
		return "", fmt.Errorf("could not read %s.%s project file: %w", table, column, err)
	}
	switch table {
	case "agent_workspaces":
		return s.getWorkspace(name, data)
	case "agent_conversations", "agent_api_sessions", "agent_workflows", "agent_workflow_runs", "agent_delegations", "agent_schedules":
		return string(data), nil
	default:
		var fields map[string]string
		if err = json.Unmarshal(data, &fields); err != nil {
			return "", err
		}
		v, ok := fields[column]
		if !ok {
			return "", errors.New("project file field is missing")
		}
		return v, nil
	}
}
func (s *Store) Root() string { return filepath.Join(s.root, "projects") }
