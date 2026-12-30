package httpapi

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/ArturSaleev/Cavitate/connectruntime"
	"github.com/ArturSaleev/Cavitate/internal/agentfiles"
	"github.com/ArturSaleev/Cavitate/internal/agentlsp"
	"github.com/ArturSaleev/Cavitate/internal/models"
)

func (s *Server) agentCodeTools(ctx context.Context, folders []models.ProjectFileFolder, projectID uint, agentID string) []connectruntime.AgentTool {
	var aliases []string
	for _, folder := range folders {
		if !folder.LSPEnabled {
			continue
		}
		root, err := agentfiles.Open(folder.Path)
		if err != nil {
			continue
		}
		available := agentlsp.Available(ctx, root)
		root.Close()
		if available {
			aliases = append(aliases, folder.Alias)
		}
	}
	if len(aliases) == 0 {
		return nil
	}
	var tools []connectruntime.AgentTool
	for _, definition := range []struct{ name, description, method string }{
		{"code_definition", "Find the definition of the symbol at a source position.", agentlsp.Definition},
		{"code_references", "Find uses of the symbol at a source position within the assigned folder.", agentlsp.References},
		{"code_file_symbols", "List functions, classes and other symbols in a source file.", agentlsp.Symbols},
	} {
		properties := map[string]any{
			"folder": map[string]any{"type": "string", "enum": aliases},
			"path":   map[string]any{"type": "string", "description": "Path to a source file relative to the assigned folder."},
		}
		required := []string{"folder", "path"}
		if definition.method != agentlsp.Symbols {
			properties["line"] = map[string]any{"type": "integer", "minimum": 1, "description": "1-based source line."}
			properties["column"] = map[string]any{"type": "integer", "minimum": 1, "description": "1-based UTF-16 column."}
			required = append(required, "line", "column")
		}
		parameters, _ := json.Marshal(map[string]any{"type": "object", "properties": properties, "required": required, "additionalProperties": false})
		tools = append(tools, connectruntime.AgentTool{
			Kind: "lsp", Name: definition.name, Label: definition.name, Description: definition.description,
			Parameters: parameters,
			Call: func(ctx context.Context, arguments json.RawMessage) (any, error) {
				var args struct {
					Folder, Path string
					Line, Column int
				}
				if len(arguments) > 16<<10 || json.Unmarshal(arguments, &args) != nil || args.Folder == "" ||
					!agentfiles.ValidPath(args.Path) || args.Path == "." {
					return nil, errors.New("use an assigned folder and a relative source file path")
				}
				folder, err := s.assignedAgentFolder(ctx, projectID, agentID, args.Folder)
				if err != nil {
					return nil, err
				}
				if !folder.LSPEnabled {
					return nil, errors.New("code analysis is disabled for this folder")
				}
				root, err := agentfiles.Open(folder.Path)
				if err != nil {
					return nil, err
				}
				defer root.Close()
				s.logAudit(ctx, &projectID, nil, "agent_lsp_call", "agent:"+agentID, definition.name)
				return agentlsp.Query(ctx, root, args.Path, definition.method, args.Line, args.Column)
			},
		})
	}
	return tools
}
