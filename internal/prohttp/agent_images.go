package prohttp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/ArturSaleev/Cavitate/internal/models"
)

const agentImageStreamLimit = 48 << 20

func (s modelConnections) agentImage(w http.ResponseWriter, r *http.Request) {
	project, agent, ok := s.resolveAgent(w, r, true)
	if !ok {
		return
	}
	settings := agent.Settings.Images
	if settings == nil || !settings.Enabled {
		modelError(w, 409, "image generation is disabled for this agent")
		return
	}
	if strings.TrimSpace(settings.Connection) == "" || strings.TrimSpace(settings.Model) == "" {
		modelError(w, 409, "configure the image connection and model under Agent model")
		return
	}
	var req struct {
		Prompt string   `json:"prompt"`
		Size   string   `json:"size"`
		Images []string `json:"images"`
	}
	if !readBoundedModelJSON(w, r, &req, 32<<20) {
		return
	}
	size, valid := agentImageSize(req.Size)
	if !valid || strings.TrimSpace(req.Prompt) == "" || len(req.Prompt) > 64<<10 || len(req.Images) > 8 {
		modelError(w, 400, "invalid image prompt, size or reference count")
		return
	}
	content := []map[string]string{{"type": "input_text", "text": req.Prompt}}
	for _, ref := range req.Images {
		prefix, data, found := strings.Cut(ref, ",")
		if !found || (prefix != "data:image/png;base64" && prefix != "data:image/jpeg;base64") || len(data) > 8<<20 {
			modelError(w, 400, "reference must be a PNG or JPEG data URL")
			return
		}
		raw, err := base64.StdEncoding.DecodeString(data)
		cfg, format, imageErr := image.DecodeConfig(bytes.NewReader(raw))
		if err != nil || imageErr != nil || prefix != "data:image/"+format+";base64" ||
			cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 8192 || cfg.Height > 8192 {
			modelError(w, 400, "invalid image reference")
			return
		}
		content = append(content, map[string]string{"type": "input_image", "image_url": ref, "detail": "auto"})
	}
	input := modelChatInput{ProjectID: project.ID, AgentID: agent.ID, DirectAgent: true,
		Messages: []modelChatMessage{{Role: "user", Content: req.Prompt}}}
	if err := s.prepareAgentContext(r, &input); err != nil {
		modelError(w, 400, err.Error())
		return
	}
	r.SetPathValue("id", settings.Connection)
	connection, ok := s.connection(w, r)
	if !ok {
		return
	}
	if connection.Provider != codexProvider && connection.Provider != "" {
		modelError(w, 409, "select an API-key connection or Codex OAuth for images")
		return
	}
	hostModel := settings.HostModel
	if connection.Provider == codexProvider && hostModel == "" {
		// OAuth requires a Responses host internally; it is a connection detail.
		var err error
		hostModel, err = s.imageHostModel(r.Context(), connection)
		if err != nil {
			modelError(w, 502, err.Error())
			return
		}
	}
	input.RunSource = "image"
	ctx, cancel := context.WithTimeout(r.Context(), agentRunTimeout)
	defer cancel()
	run, err := s.startAgentRun(ctx, input)
	if err != nil {
		modelError(w, 500, "could not start image run")
		return
	}
	run.Steps = []models.AgentRunStep{{Kind: "image", Name: settings.Model + " · " + size, Status: "running"}}
	s.saveAgentRun(ctx, &run)
	w.Header().Set(agentRunHeader, run.ID)
	run.Status, run.Summary = "failed", "image_failed"
	defer func() {
		switch ctx.Err() {
		case context.Canceled:
			run.Status, run.Summary = "canceled", "canceled"
		case context.DeadlineExceeded:
			run.Status, run.Summary = "failed", "timeout"
		}
		run.DurationMS = time.Since(run.CreatedAt).Milliseconds()
		run.Steps[0].Status, run.Steps[0].DurationMS = run.Status, run.DurationMS
		s.saveAgentRun(ctx, &run)
	}()
	s.recordAgentRequest(ctx, input)
	png, usage, components, err := s.generateImage(ctx, connection, hostModel, settings.Model, input.SystemPrompt, req.Prompt, size, content, req.Images)
	// Separate host and image-tool counters: never charge host tokens at image rates.
	for i := range components {
		if components[i].Kind == "host" {
			components[i].Model = hostModel
		} else {
			components[i].Model = settings.Model
		}
	}
	if len(components) > 0 {
		encoded, _ := json.Marshal(components)
		if len(encoded) <= 12000 {
			w.Header().Set("X-Cavitate-Usage-Components", string(encoded))
		}
	}
	accountingModel := hostModel
	if connection.Provider != codexProvider {
		accountingModel = settings.Model
	}
	w.Header().Set("X-Cavitate-Model", accountingModel)
	w.Header().Set("X-Cavitate-Image-Model", settings.Model)
	writeAgentUsage(w.Header(), usage)
	if err != nil {
		modelError(w, 502, err.Error())
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Cavitate-Image-Model", settings.Model)
	if _, err := w.Write(png); err == nil {
		run.Status, run.Summary = "completed", ""
	}
}

func agentImageSize(size string) (string, bool) {
	if size == "" {
		return "1024x1024", true
	}
	width, height, ok := strings.Cut(size, "x")
	x, errX := strconv.Atoi(width)
	y, errY := strconv.Atoi(height)
	if !ok || errX != nil || errY != nil || x < 256 || y < 256 || x > 2048 || y > 2048 {
		return "", false
	}
	if x*5 > y*6 {
		return "1536x1024", true
	}
	if y*5 > x*6 {
		return "1024x1536", true
	}
	return "1024x1024", true
}

type agentImageItem struct {
	ID     string           `json:"id"`
	Usage  *agentTokenUsage `json:"usage,omitempty"`
	Type   string           `json:"type"`
	Result string           `json:"result"`
}

type agentUsageComponent struct {
	Kind  string           `json:"kind"`
	Model string           `json:"model"`
	Usage *agentTokenUsage `json:"usage"`
}

func readAgentImage(body io.Reader) ([]byte, *agentTokenUsage, error) {
	raw, usage, _, err := readAgentImageAccounting(body)
	return raw, usage, err
}

func readAgentImageAccounting(body io.Reader) ([]byte, *agentTokenUsage, []agentUsageComponent, error) {
	scanner := bufio.NewScanner(io.LimitReader(body, agentImageStreamLimit))
	scanner.Buffer(make([]byte, 16<<10), 32<<20)
	var result string
	items := map[string]*agentTokenUsage{}
	components := func(host *agentTokenUsage) []agentUsageComponent {
		result := []agentUsageComponent{{Kind: "host", Usage: host}}
		for _, usage := range items {
			result = append(result, agentUsageComponent{Kind: "image", Usage: usage})
		}
		if len(items) == 0 {
			result = append(result, agentUsageComponent{Kind: "image"})
		}
		return result
	}
	saveUsage := func(item agentImageItem) {
		if item.Type == "image_generation_call" {
			key := item.ID
			if key == "" {
				key = "single"
			}
			if item.Usage != nil || items[key] == nil {
				items[key] = item.Usage
			}
		}
	}
	for scanner.Scan() {
		data, ok := strings.CutPrefix(scanner.Text(), "data:")
		if !ok {
			continue
		}
		var event struct {
			Type     string         `json:"type"`
			Item     agentImageItem `json:"item"`
			Response struct {
				Status string           `json:"status"`
				Usage  *agentTokenUsage `json:"usage"`
				Output []agentImageItem `json:"output"`
			} `json:"response"`
		}
		if json.Unmarshal([]byte(data), &event) != nil {
			continue
		}
		saveUsage(event.Item)
		for _, item := range event.Response.Output {
			saveUsage(item)
		}
		switch event.Type {
		case "error", "response.failed", "response.incomplete":
			return nil, event.Response.Usage, components(event.Response.Usage), errors.New("Codex could not complete image generation")
		case "response.output_item.done":
			if event.Item.Type == "image_generation_call" && event.Item.Result != "" {
				result = event.Item.Result
			}
		case "response.completed":
			if event.Response.Status != "" && event.Response.Status != "completed" {
				return nil, event.Response.Usage, components(event.Response.Usage), errors.New("Codex could not complete image generation")
			}
			for _, item := range event.Response.Output {
				if item.Type == "image_generation_call" && item.Result != "" {
					result = item.Result
					break
				}
			}
			raw, err := base64.StdEncoding.DecodeString(result)
			cfg, format, imageErr := image.DecodeConfig(bytes.NewReader(raw))
			if err != nil || imageErr != nil || format != "png" || cfg.Width > 4096 || cfg.Height > 4096 {
				return nil, event.Response.Usage, components(event.Response.Usage), errors.New("Codex completed without a valid PNG")
			}
			return raw, event.Response.Usage, components(event.Response.Usage), nil
		}
	}
	return nil, nil, components(nil), errors.New("Codex image response ended before completion")
}
