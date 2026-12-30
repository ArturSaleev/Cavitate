package prohttp

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/ArturSaleev/Cavitate/internal/proauth"
	"github.com/ArturSaleev/Cavitate/internal/rag"
)

func modelImageData(image string) (mime, data string) {
	header, data, _ := strings.Cut(image, ";base64,")
	return strings.TrimPrefix(header, "data:"), data
}

func validModelImage(image string) bool {
	if !strings.HasPrefix(image, "data:") {
		return false
	}
	mime, encoded := modelImageData(image)
	if mime != "image/png" && mime != "image/jpeg" && mime != "image/webp" {
		return false
	}
	if len(encoded) == 0 || len(encoded) > base64.StdEncoding.EncodedLen(1<<20) {
		return false
	}
	data, err := base64.StdEncoding.DecodeString(encoded)
	return err == nil && len(data) <= 1<<20 && http.DetectContentType(data) == mime
}

func completionPayload(input modelChatInput) map[string]any {
	messages := make([]map[string]any, 0, len(input.Messages))
	if input.SystemPrompt != "" {
		messages = append(messages, map[string]any{"role": "system", "content": input.SystemPrompt})
	}
	for _, message := range input.Messages {
		var content any = message.Content
		if len(message.Images) != 0 {
			parts := []map[string]any{}
			if message.Content != "" {
				parts = append(parts, map[string]any{"type": "text", "text": message.Content})
			}
			for _, image := range message.Images {
				parts = append(parts, map[string]any{"type": "image_url", "image_url": map[string]string{"url": image}})
			}
			content = parts
		}
		messages = append(messages, map[string]any{"role": message.Role, "content": content})
	}
	return map[string]any{"model": input.Model, "messages": messages, "stream": true}
}

func claudeChatMessages(input modelChatInput) []map[string]any {
	messages := make([]map[string]any, 0, len(input.Messages))
	for _, message := range input.Messages {
		var content any = message.Content
		if len(message.Images) != 0 {
			parts := []map[string]any{}
			for _, image := range message.Images {
				mime, data := modelImageData(image)
				parts = append(parts, map[string]any{"type": "image", "source": map[string]string{
					"type": "base64", "media_type": mime, "data": data,
				}})
			}
			if message.Content != "" {
				parts = append(parts, map[string]any{"type": "text", "text": message.Content})
			}
			content = parts
		}
		messages = append(messages, map[string]any{"role": message.Role, "content": content})
	}
	return messages
}

func (s modelConnections) extractChatAttachment(w http.ResponseWriter, r *http.Request) {
	extension := strings.ToLower(filepath.Ext(r.URL.Query().Get("name")))
	switch extension {
	case ".pdf", ".docx", ".xlsx", ".pptx":
	default:
		modelError(w, http.StatusBadRequest, "unsupported document type")
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4<<20))
	if err != nil {
		modelError(w, http.StatusRequestEntityTooLarge, "document exceeds 4 MiB")
		return
	}
	if extension != ".pdf" {
		archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil || len(archive.File) > 512 {
			modelError(w, http.StatusBadRequest, "invalid or oversized Office archive")
			return
		}
		var expanded uint64
		for _, file := range archive.File {
			if file.UncompressedSize64 > (32<<20)-expanded {
				modelError(w, http.StatusBadRequest, "Office archive expands beyond 32 MiB")
				return
			}
			expanded += file.UncompressedSize64
		}
	}
	file, err := os.CreateTemp("", "cavitate-document-*"+extension)
	if err != nil {
		modelError(w, http.StatusInternalServerError, "could not prepare document")
		return
	}
	defer os.Remove(file.Name())
	_, err = file.Write(data)
	if closeErr := file.Close(); err != nil || closeErr != nil {
		modelError(w, http.StatusInternalServerError, "could not prepare document")
		return
	}
	document, err := rag.ExtractDocument(file.Name())
	if err != nil {
		modelError(w, http.StatusUnprocessableEntity, "could not extract text from the document")
		return
	}
	var text strings.Builder
	for _, fragment := range document.Fragments {
		if text.Len()+len(fragment.Content)+len(fragment.Section)+4 > 128<<10 {
			modelError(w, http.StatusRequestEntityTooLarge, "document text exceeds 128 KiB")
			return
		}
		if fragment.Section != "" {
			text.WriteString(fragment.Section)
			text.WriteString("\n")
		}
		text.WriteString(fragment.Content)
		text.WriteString("\n\n")
	}
	proauth.WriteJSON(w, http.StatusOK, map[string]string{"text": strings.TrimSpace(text.String())})
}
