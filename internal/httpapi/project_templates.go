package httpapi

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/ArturSaleev/Cavitate/internal/models"
	"github.com/ArturSaleev/Cavitate/internal/workflow"
	"github.com/google/uuid"
)

const maxProjectTemplateBytes = 256 << 10

var projectTemplateFilename = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,79}\.json$`)

type projectTemplate struct {
	Version     int    `json:"version"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Prompt      string `json:"prompt"`
	Skill       struct {
		Name         string `json:"name"`
		Description  string `json:"description"`
		Instructions string `json:"instructions"`
	} `json:"skill"`
	Workflow workflow.Definition `json:"workflow"`
}

func decodeProjectTemplate(data []byte) (projectTemplate, error) {
	var template projectTemplate
	if len(data) > maxProjectTemplateBytes {
		return template, errors.New("project template exceeds 256 KiB")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&template); err != nil {
		return template, errors.New("invalid project template JSON or unsupported fields")
	}
	if decoder.Decode(new(json.RawMessage)) != io.EOF {
		return template, errors.New("project template must contain one JSON object")
	}
	if template.Version != 1 {
		return template, errors.New("unsupported project template version")
	}
	template.Name = strings.TrimSpace(template.Name)
	template.Prompt = strings.TrimSpace(template.Prompt)
	if template.Name == "" || len([]rune(template.Name)) > 120 || len(template.Description) > 2048 ||
		template.Prompt == "" || len(template.Prompt) > 64<<10 {
		return template, errors.New("invalid project template name, description or prompt")
	}
	if strings.TrimSpace(template.Skill.Name) == "" || len([]rune(strings.TrimSpace(template.Skill.Name))) > 120 ||
		strings.TrimSpace(template.Skill.Instructions) == "" || len(template.Skill.Instructions)+len(template.Skill.Description) > 30<<10 {
		return template, errors.New("project template requires a named Skill with instructions")
	}
	if len(template.Workflow.ExampleInput) == 0 || string(template.Workflow.ExampleInput) == "null" {
		return template, errors.New("project template requires workflow.exampleInput")
	}
	return template, template.Workflow.Validate(map[string]bool{"main": true})
}

func readProjectTemplate(root *os.Root, filename string) ([]byte, error) {
	if !projectTemplateFilename.MatchString(filename) {
		return nil, errors.New("invalid project template filename")
	}
	info, err := root.Lstat(filename)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxProjectTemplateBytes {
		return nil, errors.New("project template must be a regular JSON file up to 256 KiB")
	}
	file, err := root.Open(filename)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return io.ReadAll(io.LimitReader(file, maxProjectTemplateBytes+1))
}

func (s *Server) openProjectTemplates() (*os.Root, error) {
	return os.OpenRoot(filepath.Join(s.store.DataRoot(), "project_templates"))
}

func (s *Server) handleProjectTemplates(w http.ResponseWriter, r *http.Request) {
	type option struct {
		Filename string `json:"filename"`
		Name     string `json:"name"`
	}
	options := []option{}
	root, err := s.openProjectTemplates()
	if errors.Is(err, os.ErrNotExist) {
		writeJSON(w, http.StatusOK, options)
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, errors.New("could not open project templates"))
		return
	}
	defer root.Close()
	directory, err := root.Open(".")
	if err != nil {
		writeError(w, http.StatusInternalServerError, errors.New("could not open project templates"))
		return
	}
	defer directory.Close()
	entries, err := directory.ReadDir(-1)
	if err != nil {
		writeError(w, http.StatusInternalServerError, errors.New("could not list project templates"))
		return
	}
	for _, entry := range entries {
		if !entry.Type().IsRegular() || !projectTemplateFilename.MatchString(entry.Name()) {
			continue
		}
		data, err := readProjectTemplate(root, entry.Name())
		if err != nil {
			continue
		}
		template, err := decodeProjectTemplate(data)
		if err == nil {
			options = append(options, option{Filename: entry.Name(), Name: template.Name})
		}
	}
	slices.SortFunc(options, func(a, b option) int { return cmp.Compare(a.Filename, b.Filename) })
	writeJSON(w, http.StatusOK, options)
}

func (s *Server) createProjectFromTemplate(w http.ResponseWriter, r *http.Request, project *models.Project, req createProjectRequest) bool {
	data := []byte(req.Template)
	if req.TemplateFile != "" {
		if len(data) != 0 {
			writeError(w, http.StatusBadRequest, errors.New("select one project template"))
			return false
		}
		root, err := s.openProjectTemplates()
		if err == nil {
			defer root.Close()
			data, err = readProjectTemplate(root, req.TemplateFile)
		}
		if err != nil {
			writeError(w, http.StatusBadRequest, errors.New("selected project template is unavailable"))
			return false
		}
	}
	template, err := decodeProjectTemplate(data)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return false
	}
	item, err := s.skills.CreateText(r.Context(), template.Skill.Name, template.Skill.Description, template.Skill.Instructions)
	if err != nil {
		writeError(w, http.StatusBadRequest, errors.New("could not install the project template Skill"))
		return false
	}
	encoded, err := json.Marshal(template.Workflow)
	if err != nil {
		writeError(w, http.StatusBadRequest, errors.New("could not encode the project template workflow"))
		return false
	}
	row := models.AgentWorkflow{ID: uuid.NewString(), Definition: string(encoded), Version: 1}
	if project.Description == "" {
		project.Description = template.Description
	}
	if err := s.store.CreateProjectFromTemplate(r.Context(), project, template.Prompt, item.ID, row); err != nil {
		writeError(w, http.StatusInternalServerError, errors.New("could not create project from template"))
		return false
	}
	return true
}
