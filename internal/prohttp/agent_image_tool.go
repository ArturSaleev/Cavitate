package prohttp

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/ArturSaleev/Cavitate/connectruntime"
	"github.com/google/uuid"
)

// Capture the existing image endpoint so HTTP and agent tools share validation,
// current settings, permission checks, run tracking and provider accounting.
type agentImageResponse struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (w *agentImageResponse) Header() http.Header { return w.header }
func (w *agentImageResponse) WriteHeader(status int) {
	if w.status == 0 {
		w.status = status
	}
}
func (w *agentImageResponse) Write(data []byte) (int, error) {
	if w.status == 0 {
		w.status = 200
	}
	if w.body.Len()+len(data) > agentImageStreamLimit {
		return 0, errors.New("image response exceeds limit")
	}
	return w.body.Write(data)
}

func imageArtifactDir(projectID uint, agentID string) string {
	return filepath.Join("projects", fmt.Sprint(projectID), "generated_images", fmt.Sprintf("%x", sha256.Sum256([]byte(agentID))))
}
func (s modelConnections) imageTool(input modelChatInput) *connectruntime.AgentTool {
	if input.AgentSettings.Images == nil || !input.AgentSettings.Images.Enabled {
		return nil
	}
	return &connectruntime.AgentTool{
		Kind: "image", Name: "generate_image", Label: "generate_image",
		Description: "Generate an image using the agent's configured image provider. You do not need to draw or support image output yourself. For editing, reference_images selects zero-based indices from images attached to this request. On success, include the returned markdown exactly in your answer so the user receives the image. Never claim generation succeeded unless this tool succeeds.",
		Parameters:  json.RawMessage(`{"type":"object","additionalProperties":false,"required":["prompt"],"properties":{"prompt":{"type":"string","maxLength":65536},"size":{"type":"string","enum":["1024x1024","1536x1024","1024x1536"]},"reference_images":{"type":"array","maxItems":8,"items":{"type":"integer","minimum":0}}}}`),
		Call: func(ctx context.Context, args json.RawMessage) (any, error) {
			var params struct {
				Prompt     string `json:"prompt"`
				Size       string `json:"size"`
				References []int  `json:"reference_images"`
			}
			if json.Unmarshal(args, &params) != nil {
				return nil, errors.New("invalid image arguments")
			}
			var attached, refs []string
			for _, message := range input.Messages {
				attached = append(attached, message.Images...)
			}
			for _, index := range params.References {
				if index < 0 || index >= len(attached) {
					return nil, errors.New("reference image index is unavailable")
				}
				refs = append(refs, attached[index])
			}
			payload, _ := json.Marshal(map[string]any{"prompt": params.Prompt, "size": params.Size, "images": refs})
			request, _ := http.NewRequestWithContext(ctx, http.MethodPost, "/", bytes.NewReader(payload))
			request.SetPathValue("projectID", fmt.Sprint(input.ProjectID))
			request.SetPathValue("agentID", input.AgentID)
			response := &agentImageResponse{header: make(http.Header)}
			s.agentImage(response, request)
			if response.status != 200 {
				var failure struct {
					Error string `json:"error"`
				}
				_ = json.Unmarshal(response.body.Bytes(), &failure)
				if failure.Error == "" {
					failure.Error = "image generation failed"
				}
				return nil, errors.New(failure.Error)
			}
			if s.dataRoot == "" {
				return nil, errors.New("image storage is unavailable")
			}
			root, err := os.OpenRoot(s.dataRoot)
			if err != nil {
				return nil, errors.New("could not open image storage")
			}
			defer root.Close()
			dir := imageArtifactDir(input.ProjectID, input.AgentID)
			if root.MkdirAll(dir, 0700) != nil {
				return nil, errors.New("could not create image storage")
			}
			id := uuid.NewString()
			file, err := root.OpenFile(filepath.Join(dir, id+".png"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
			if err != nil {
				return nil, errors.New("could not save generated image")
			}
			_, err = file.Write(response.body.Bytes())
			closeErr := file.Close()
			if err != nil || closeErr != nil {
				_ = root.Remove(filepath.Join(dir, id+".png"))
				return nil, errors.New("could not save generated image")
			}
			link := fmt.Sprintf("/api/pro/ai/projects/%d/agents/%s/images/%s", input.ProjectID, input.AgentID, id)
			return map[string]string{"status": "completed", "url": link, "markdown": "![Generated image](" + link + ")", "run_id": response.header.Get(agentRunHeader)}, nil
		},
	}
}

func (s modelConnections) agentImageArtifact(w http.ResponseWriter, r *http.Request) {
	project, agent, ok := s.resolveAgent(w, r, true)
	if !ok {
		return
	}
	id := r.PathValue("imageID")
	if _, err := uuid.Parse(id); err != nil || strings.ToLower(id) != id {
		http.NotFound(w, r)
		return
	}
	root, err := os.OpenRoot(s.dataRoot)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer root.Close()
	file, err := root.Open(filepath.Join(imageArtifactDir(project.ID, agent.ID), id+".png"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer file.Close()
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = io.Copy(w, io.LimitReader(file, agentImageStreamLimit))
}
