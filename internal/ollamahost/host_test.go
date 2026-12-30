package ollamahost

import (
	"bytes"
	"strings"
	"testing"
)

func TestRenderHeaderUsesCavitateBrand(t *testing.T) {
	header := renderHeader()

	if !strings.Contains(header, "Ollama Chat") {
		t.Fatalf("header does not identify Ollama chat: %q", header)
	}
	if !strings.Contains(header, "Cavitate") {
		t.Fatalf("header does not identify Cavitate: %q", header)
	}
}

func TestBufferIsNotInteractiveTerminal(t *testing.T) {
	if isInteractiveTerminal(&bytes.Buffer{}) {
		t.Fatal("buffer must not be treated as an interactive terminal")
	}
}
