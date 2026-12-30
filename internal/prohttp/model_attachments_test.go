package prohttp

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestChatImagePayloads(t *testing.T) {
	const png = "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+aR9sAAAAASUVORK5CYII="
	if !validModelImage(png) {
		t.Fatal("expected a PNG data URL")
	}
	for _, invalid := range []string{
		"https://example.test/image.png", "data:image/png;base64,bm90IGEgcG5n",
		strings.Replace(png, "image/png", "image/jpeg", 1),
	} {
		if validModelImage(invalid) {
			t.Fatal("accepted an external URL or invalid image")
		}
	}

	input := modelChatInput{Model: "vision", Messages: []modelChatMessage{
		{Role: "user", Content: "Describe the image", Images: []string{png}},
		{Role: "assistant", Content: "A pixel"},
	}}
	compatible, err := json.Marshal(completionPayload(input))
	if err != nil || !strings.Contains(string(compatible), `"type":"image_url"`) ||
		!strings.Contains(string(compatible), `"content":"A pixel"`) {
		t.Fatalf("OpenAI-compatible message did not preserve image and text: %v", err)
	}
	claude, err := json.Marshal(claudeChatMessages(input))
	if err != nil || !strings.Contains(string(claude), `"media_type":"image/png"`) ||
		!strings.Contains(string(claude), `"type":"base64"`) || strings.Contains(string(claude), "data:image/") {
		t.Fatalf("Claude message did not encode image data as a source block: %v", err)
	}
}
