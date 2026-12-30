package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/ArturSaleev/Cavitate/connectruntime"
	"github.com/ArturSaleev/Cavitate/internal/agentfiles"
	"github.com/ArturSaleev/Cavitate/internal/models"
)

func (s *Server) agentFileTools(ctx context.Context, scope agentToolScope, agentID string) ([]connectruntime.AgentTool, error) {
	if len(scope.settings.FileFolderIDs) == 0 {
		return nil, nil
	}
	projectID := scope.project.ID
	var folders []models.ProjectFileFolder
	if err := s.store.DB().WithContext(ctx).Where("project_id = ? AND id IN ?", projectID, scope.settings.FileFolderIDs).
		Order("alias").Find(&folders).Error; err != nil {
		return nil, errors.New("could not load assigned file folders")
	}
	if len(folders) == 0 {
		return nil, nil
	}
	aliases := make([]string, 0, len(folders))
	writable := make([]string, 0, len(folders))
	editable := make([]string, 0, len(folders))
	for _, folder := range folders {
		aliases = append(aliases, folder.Alias)
		if folder.CanEdit {
			editable = append(editable, folder.Alias)
		}
		if folder.CanCreate {
			writable = append(writable, folder.Alias)
		}
	}
	var tools []connectruntime.AgentTool
	for _, definition := range []struct {
		name, description string
		aliases           []string
	}{
		{"files_list", "List files and directories. Set query to recursively search names by substring.", aliases},
		{"files_read_text", "Read a small UTF-8 text file. The result must fit in 64 KiB.", aliases},
		{"files_replace_text", "Replace an existing UTF-8 file (up to 64 KiB). Read it first and provide its expected_sha256. Refuses stale content. Editing requires explicit folder permission.", editable},
		{"files_create_text", "Create a UTF-8 text file up to 64 KiB in an existing directory. Fails if the file already exists.", writable},
	} {
		if len(definition.aliases) == 0 {
			continue
		}
		properties := map[string]any{
			"folder": map[string]any{"type": "string", "enum": definition.aliases, "description": "An assigned folder name."},
			"path":   map[string]any{"type": "string", "description": "Relative path within the folder. Use / as separator."},
		}
		required := []string{"folder", "path"}
		switch definition.name {
		case "files_list":
			properties["path"] = map[string]any{"type": "string", "description": "Relative directory. Use . for the folder root."}
			properties["query"] = map[string]any{"type": "string", "description": "Optional case-insensitive name substring."}
		case "files_create_text", "files_replace_text":
			if definition.name == "files_replace_text" {
				properties["expected_sha256"] = map[string]any{"type": "string"}
				required = append(required, "expected_sha256")
			}
			properties["content"] = map[string]any{"type": "string"}
			required = append(required, "content")
		}
		parameters, _ := json.Marshal(map[string]any{"type": "object", "properties": properties, "required": required, "additionalProperties": false})
		tools = append(tools, connectruntime.AgentTool{
			Kind: "files", Name: definition.name, Label: definition.name, Description: definition.description,
			Parameters: parameters,
			Call: func(ctx context.Context, arguments json.RawMessage) (any, error) {
				return s.callAgentFiles(ctx, projectID, agentID, definition.name, arguments)
			},
		})
	}
	return append(tools, s.agentCodeTools(ctx, folders, projectID, agentID)...), nil
}

func (s *Server) callAgentFiles(ctx context.Context, projectID uint, agentID, name string, arguments json.RawMessage) (any, error) {
	var args struct {
		ExpectedSHA256 string  `json:"expected_sha256"`
		Folder         string  `json:"folder"`
		Path           string  `json:"path"`
		Query          string  `json:"query"`
		Content        *string `json:"content"`
	}
	if len(arguments) > 512<<10 || json.Unmarshal(arguments, &args) != nil || args.Folder == "" ||
		!agentfiles.ValidPath(args.Path) || len(args.Query) > 256 || (args.Path == "." && name != "files_list") {
		return nil, errors.New("use an assigned folder and a valid relative path")
	}
	folder, err := s.assignedAgentFolder(ctx, projectID, agentID, args.Folder)
	if err != nil {
		return nil, err
	}
	if name == "files_replace_text" && !folder.CanEdit {
		return nil, errors.New("folder does not allow editing existing files")
	}
	if name == "files_create_text" && !folder.CanCreate {
		return nil, errors.New("folder allows reading only")
	}
	root, err := agentfiles.Open(folder.Path)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	s.logAudit(ctx, &projectID, nil, "agent_files_call", "agent:"+agentID, name)
	switch name {
	case "files_list":
		return agentfiles.List(ctx, root, args.Path, strings.TrimSpace(args.Query))
	case "files_read_text":
		content, err := agentfiles.ReadText(root, args.Path)
		if err != nil {
			return nil, err
		}
		result, _ := json.Marshal(map[string]string{"text": content, "sha256": agentfiles.TextHash(content)})
		if len(result) > 64<<10 {
			return nil, errors.New("file exceeds the 64 KiB encoded tool result limit")
		}
		return json.RawMessage(result), nil
	case "files_replace_text":
		if args.Content == nil {
			return nil, errors.New("content is required")
		}
		if err := agentfiles.ReplaceText(root, args.Path, *args.Content, args.ExpectedSHA256); err != nil {
			return nil, err
		}
		return map[string]string{"updated": args.Path, "sha256": agentfiles.TextHash(*args.Content)}, nil
	case "files_create_text":
		if args.Content == nil {
			return nil, errors.New("content is required")
		}
		if err := agentfiles.CreateText(root, args.Path, *args.Content); err != nil {
			return nil, err
		}
		return map[string]string{"created": args.Path}, nil
	}
	return nil, errors.New("unknown file operation")
}

func (s *Server) assignedAgentFolder(ctx context.Context, projectID uint, agentID, alias string) (models.ProjectFileFolder, error) {
	scope, err := s.loadAgentToolScope(ctx, projectID, agentID)
	if err != nil {
		return models.ProjectFileFolder{}, err
	}
	var folder models.ProjectFileFolder
	if err := s.store.DB().WithContext(ctx).Take(&folder, "project_id = ? AND alias = ?", projectID, alias).Error; err != nil ||
		!slices.Contains(scope.settings.FileFolderIDs, folder.ID) {
		return models.ProjectFileFolder{}, errors.New("folder is not assigned to the agent")
	}
	return folder, nil
}
