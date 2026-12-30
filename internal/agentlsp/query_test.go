package agentlsp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ArturSaleev/Cavitate/internal/agentfiles"
)

func TestLocationsStayInsideFolder(t *testing.T) {
	dir := t.TempDir()
	outside := filepath.Join(t.TempDir(), "secret.go")
	for _, file := range []string{filepath.Join(dir, "main.go"), outside} {
		if err := os.WriteFile(file, []byte("package main"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	sources := []string{fileURI(filepath.Join(dir, "main.go")), fileURI(outside), "https://example.invalid/file.go"}
	if err := os.Symlink(outside, filepath.Join(dir, "link.go")); err == nil {
		sources = append(sources, fileURI(filepath.Join(dir, "link.go")))
	}
	var locations []location
	for _, uri := range sources {
		locations = append(locations, location{URI: uri, Range: sourceRange{Start: position{Line: 2, Character: 5}}})
	}
	encoded, _ := json.Marshal(locations)
	result, err := collect(root, sources[0], encoded, Definition)
	if err != nil || len(result.Items) != 1 || result.Items[0] != (Hit{Path: "main.go", Line: 3, Column: 6}) {
		t.Fatalf("unexpected result: %+v (%v)", result, err)
	}
	if validPosition("😀a", 1, 2) || !validPosition("😀a", 1, 3) {
		t.Fatal("UTF-16 coordinate validation is incorrect")
	}
}

func TestInstalledLanguageServers(t *testing.T) {
	if os.Getenv("CAVITATE_TEST_LSP") == "" {
		t.Skip("set CAVITATE_TEST_LSP with the language servers on PATH to run the integration test")
	}
	for _, tc := range []struct {
		name, file, marker, config, source string
	}{
		{"go", "main.go", "go.mod", "module example.test/fixture\n\ngo 1.26\n", "package fixture\nfunc sample() {}\nfunc caller() { sample() }\n"},
		{"php", "main.php", "composer.json", "{}", "<?php\nfunction sample() {}\nfunction caller() { sample(); }\n"},
		{"typescript", "main.ts", "tsconfig.json", "{}", "function sample(): number { return 1 }\nconst caller = sample();\n"},
		{"react-tsx", "main.tsx", "tsconfig.json", `{"compilerOptions":{"jsx":"preserve"}}`, "function sample() { return <div /> }\nconst caller = sample();\n"},
		{"react-jsx", "main.jsx", "jsconfig.json", `{"compilerOptions":{"jsx":"preserve","checkJs":true}}`, "function sample() { return <div /> }\nconst caller = sample();\n"},
		{"javascript", "main.js", "jsconfig.json", "{}", "function sample() { return 1 }\nconst caller = sample();\n"},
		{"rust", "src/lib.rs", "Cargo.toml", "[package]\nname = \"fixture\"\nversion = \"0.1.0\"\nedition = \"2021\"\n", "pub fn sample() {}\npub fn caller() { sample(); }\n"},
		{"python", "main.py", "pyproject.toml", "[project]\nname = \"fixture\"\nversion = \"0.1.0\"\n", "def sample():\n    return 1\n\ncaller = sample()\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			filename := filepath.Join(dir, tc.file)
			if err := os.MkdirAll(filepath.Dir(filename), 0o700); err != nil {
				t.Fatal(err)
			}
			for name, content := range map[string]string{tc.file: tc.source, tc.marker: tc.config} {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			dir, err := agentfiles.CanonicalDirectory(dir)
			if err != nil {
				t.Fatal(err)
			}
			root, err := agentfiles.Open(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer root.Close()
			if !Available(t.Context(), root) {
				t.Fatal("language server was not detected")
			}
			lines := strings.Split(strings.TrimSpace(tc.source), "\n")
			line := len(lines)
			column := strings.Index(lines[line-1], "sample") + 1
			for _, method := range []string{Definition, References, Symbols} {
				lookupLine, lookupColumn := line, column
				if method == References {
					for i, text := range lines {
						if offset := strings.Index(text, "sample"); offset >= 0 {
							lookupLine, lookupColumn = i+1, offset+1
							break
						}
					}
				}
				result, err := Query(t.Context(), root, tc.file, method, lookupLine, lookupColumn)
				if err != nil || len(result.Items) == 0 {
					t.Errorf("%s: %+v (%v)", method, result, err)
					continue
				}
				if result.Items[0].Path != tc.file {
					t.Errorf("%s returned unexpected path: %+v", method, result.Items)
				}
			}
		})
	}
}
