package prohttp

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"strings"
)

// Keep the OAuth host inside the adapter. Old explicit hostModel settings remain valid.
func (s modelConnections) imageHostModel(ctx context.Context, connection ModelConnection) (string, error) {
	response, err := s.providerRequest(ctx, connection, http.MethodGet, "/models?client_version=0.159.0", nil)
	if err != nil {
		return "", errors.New("could not discover the Codex image host; reconnect Codex or set an advanced host override")
	}
	defer response.Body.Close()
	var catalog struct {
		Models []struct {
			Slug    string `json:"slug"`
			Default bool   `json:"is_default"`
		} `json:"models"`
	}
	if json.NewDecoder(io.LimitReader(response.Body, 2<<20)).Decode(&catalog) != nil {
		return "", errors.New("invalid Codex model catalog")
	}
	for _, model := range catalog.Models {
		if model.Default && model.Slug != "" {
			return model.Slug, nil
		}
	}
	for _, model := range catalog.Models {
		if model.Slug != "" {
			return model.Slug, nil
		}
	}
	return "", errors.New("no Codex host models available")
}

func googleImageBase(connection ModelConnection) (string, bool) {
	u, err := url.Parse(connection.BaseURL)
	if err != nil || u.Hostname() != "generativelanguage.googleapis.com" {
		return "", false
	}
	return strings.TrimSuffix(strings.TrimRight(connection.BaseURL, "/"), "/openai"), true
}

func (s modelConnections) generateImage(ctx context.Context, connection ModelConnection, host, model, system, prompt, size string, content []map[string]string, refs []string) ([]byte, *agentTokenUsage, []agentUsageComponent, error) {
	if connection.Provider == codexProvider {
		payload, err := json.Marshal(map[string]any{
			"model": host, "stream": true, "store": false,
			"instructions": "Render the requested image using the image generation tool.\n" + system,
			"input":        []any{map[string]any{"role": "user", "content": content}},
			"tools":        []any{map[string]any{"type": "image_generation", "model": model, "size": size, "output_format": "png"}},
			"tool_choice":  map[string]string{"type": "image_generation"},
		})
		if err != nil {
			return nil, nil, nil, err
		}
		response, err := s.providerRequest(ctx, connection, http.MethodPost, "/responses", payload)
		if err != nil {
			return nil, nil, nil, errors.New("Codex rejected the image request or is unreachable")
		}
		defer response.Body.Close()
		return readAgentImageAccounting(response.Body)
	}
	if base, google := googleImageBase(connection); google {
		return s.googleImage(ctx, connection, base, model, system, prompt, size, refs)
	}
	return s.openAIImage(ctx, connection, model, system, prompt, size, refs)
}

func decodeGeneratedImage(encoded string) ([]byte, error) {
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(raw) > 32<<20 {
		return nil, errors.New("invalid image data from provider")
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 8192 || cfg.Height > 8192 || cfg.Width*cfg.Height > 32<<20 {
		return nil, errors.New("invalid image dimensions from provider")
	}
	picture, format, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, errors.New("could not decode provider image")
	}
	if format == "png" {
		return raw, nil
	}
	var output bytes.Buffer
	if err := png.Encode(&output, picture); err != nil {
		return nil, errors.New("could not convert provider image to PNG")
	}
	return output.Bytes(), nil
}

func (s modelConnections) googleImage(ctx context.Context, connection ModelConnection, base, model, system, prompt, size string, refs []string) ([]byte, *agentTokenUsage, []agentUsageComponent, error) {
	input := []map[string]string{{"type": "text", "text": strings.TrimSpace(system + "\n\n" + prompt)}}
	for _, ref := range refs {
		mime, data := modelImageData(ref)
		input = append(input, map[string]string{"type": "image", "mime_type": mime, "data": data})
	}
	ratio := "1:1"
	if size == "1536x1024" {
		ratio = "3:2"
	} else if size == "1024x1536" {
		ratio = "2:3"
	}
	payload, _ := json.Marshal(map[string]any{"model": strings.TrimPrefix(model, "models/"), "input": input, "store": false,
		"response_format": []any{map[string]string{"type": "image", "mime_type": "image/png", "delivery": "inline", "aspect_ratio": ratio}}})
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/interactions", bytes.NewReader(payload))
	if err != nil {
		return nil, nil, nil, errors.New("invalid Gemini image endpoint")
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("x-goog-api-key", connection.APIKey)
	request.Header.Set("Api-Revision", "2026-05-20")
	response, err := s.client.Do(request)
	if err != nil {
		return nil, nil, nil, errors.New("Gemini image provider is unreachable")
	}
	defer response.Body.Close()
	if response.StatusCode != 200 {
		return nil, nil, nil, fmt.Errorf("Gemini image request failed (HTTP %d)", response.StatusCode)
	}
	var result struct {
		Status string `json:"status"`
		Steps  []struct {
			Type    string `json:"type"`
			Content []struct {
				Type string `json:"type"`
				Data string `json:"data"`
			} `json:"content"`
		} `json:"steps"`
		Usage *struct {
			Input  *int64 `json:"total_input_tokens"`
			Output *int64 `json:"total_output_tokens"`
			Total  *int64 `json:"total_tokens"`
		} `json:"usage"`
	}
	if json.NewDecoder(io.LimitReader(response.Body, agentImageStreamLimit)).Decode(&result) != nil {
		return nil, nil, nil, errors.New("invalid Gemini image response")
	}
	var usage *agentTokenUsage
	if result.Usage != nil {
		usage = &agentTokenUsage{InputTokens: result.Usage.Input, OutputTokens: result.Usage.Output, TotalTokens: result.Usage.Total}
	}
	components := []agentUsageComponent{{Kind: "image", Model: model, Usage: usage}}
	if result.Status != "completed" {
		return nil, usage, components, errors.New("Gemini did not complete image generation")
	}
	for _, step := range result.Steps {
		if step.Type == "model_output" {
			for _, part := range step.Content {
				if part.Type == "image" && part.Data != "" {
					png, err := decodeGeneratedImage(part.Data)
					return png, usage, components, err
				}
			}
		}
	}
	return nil, usage, components, errors.New("Gemini returned no image")
}

func (s modelConnections) openAIImage(ctx context.Context, connection ModelConnection, model, system, prompt, size string, refs []string) ([]byte, *agentTokenUsage, []agentUsageComponent, error) {
	target := connection.BaseURL + "/images/generations"
	payload, _ := json.Marshal(map[string]any{"model": model, "prompt": strings.TrimSpace(system + "\n\n" + prompt), "size": size, "n": 1, "output_format": "png"})
	contentType := "application/json"
	if len(refs) > 0 {
		target = connection.BaseURL + "/images/edits"
		var buffer bytes.Buffer
		writer := multipart.NewWriter(&buffer)
		for key, value := range map[string]string{"model": model, "prompt": strings.TrimSpace(system + "\n\n" + prompt), "size": size, "n": "1", "output_format": "png"} {
			if err := writer.WriteField(key, value); err != nil {
				return nil, nil, nil, err
			}
		}
		for i, ref := range refs {
			mime, data := modelImageData(ref)
			raw, _ := base64.StdEncoding.DecodeString(data)
			ext := "png"
			if mime == "image/jpeg" {
				ext = "jpg"
			}
			header := textproto.MIMEHeader{}
			header.Set("Content-Disposition", fmt.Sprintf(`form-data; name="image[]"; filename="reference-%d.%s"`, i, ext))
			header.Set("Content-Type", mime)
			part, err := writer.CreatePart(header)
			if err != nil {
				return nil, nil, nil, err
			}
			if _, err = part.Write(raw); err != nil {
				return nil, nil, nil, err
			}
		}
		if err := writer.Close(); err != nil {
			return nil, nil, nil, err
		}
		payload = buffer.Bytes()
		contentType = writer.FormDataContentType()
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(payload))
	if err != nil {
		return nil, nil, nil, errors.New("invalid image endpoint")
	}
	request.Header.Set("Content-Type", contentType)
	if connection.APIKey != "" {
		request.Header.Set("Authorization", "Bearer "+connection.APIKey)
	}
	response, err := s.client.Do(request)
	if err != nil {
		return nil, nil, nil, errors.New("image provider is unreachable")
	}
	defer response.Body.Close()
	if response.StatusCode != 200 {
		return nil, nil, nil, fmt.Errorf("image request failed (HTTP %d)", response.StatusCode)
	}
	var result struct {
		Data []struct {
			Base64 string `json:"b64_json"`
		} `json:"data"`
		Usage *agentTokenUsage `json:"usage"`
	}
	if json.NewDecoder(io.LimitReader(response.Body, agentImageStreamLimit)).Decode(&result) != nil {
		return nil, nil, nil, errors.New("invalid image provider response")
	}
	components := []agentUsageComponent{{Kind: "image", Model: model, Usage: result.Usage}}
	if len(result.Data) == 0 {
		return nil, result.Usage, components, errors.New("image provider returned no image; inline base64 output is required")
	}
	png, err := decodeGeneratedImage(result.Data[0].Base64)
	return png, result.Usage, components, err
}
