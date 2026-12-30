package agentlsp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/ArturSaleev/Cavitate/internal/agentfiles"
)

const (
	Definition = "textDocument/definition"
	References = "textDocument/references"
	Symbols    = "textDocument/documentSymbol"
)

var processes = make(chan struct{}, 4)

type position struct {
	Line      int `json:"line"`
	Character int `json:"character"`
}

type sourceRange struct {
	Start position `json:"start"`
	End   position `json:"end"`
}

type Hit struct {
	Path   string `json:"path"`
	Line   int    `json:"line"`
	Column int    `json:"column"`
	Name   string `json:"name,omitempty"`
	Kind   int    `json:"kind,omitempty"`
}

type Result struct {
	Items     []Hit `json:"items"`
	Truncated bool  `json:"truncated"`
}

// Query uses one short-lived server per request. No editable buffer or server
// workspace is shared between agents.
func Query(ctx context.Context, root *os.Root, filename, method string, line, column int) (Result, error) {
	if !agentfiles.ValidPath(filename) || filename == "." {
		return Result{}, errors.New("use a relative source file path")
	}
	idx, languageID := languageFor(filename)
	if idx < 0 {
		return Result{}, errors.New("source file language is not supported")
	}
	lang := languages[idx]
	binary, args, err := lang.command()
	if err != nil {
		return Result{}, fmt.Errorf("%s is not available on the Cavitate host", lang.binary)
	}
	initOptions := any(lang.settings)
	if lang.binary == "typescript-language-server" {
		tsserver := typeScriptSDK()
		if tsserver == "" {
			return Result{}, errors.New("host TypeScript SDK is unavailable; install TypeScript alongside the language server")
		}
		initOptions = map[string]any{
			"tsserver":                          map[string]any{"path": tsserver, "useSyntaxServer": "never"},
			"disableAutomaticTypingAcquisition": true, "plugins": []any{},
		}
	}
	text, err := agentfiles.ReadText(root, filename)
	if err != nil {
		return Result{}, err
	}
	switch method {
	case Definition, References:
		if !validPosition(text, line, column) {
			return Result{}, errors.New("line or column is outside the source file; use 1-based UTF-16 coordinates")
		}
	case Symbols:
	default:
		return Result{}, errors.New("unsupported code navigation request")
	}
	dir := lang.workspace(root, filename)
	workspace := filepath.Join(root.Name(), filepath.FromSlash(dir))
	documentURI := fileURI(filepath.Join(root.Name(), filepath.FromSlash(filename)))
	workspaceURI := fileURI(workspace)

	ctx, cancel := context.WithTimeout(ctx, 35*time.Second)
	defer cancel()
	select {
	case processes <- struct{}{}:
		defer func() { <-processes }()
	case <-ctx.Done():
		return Result{}, errors.New("language server is busy or the request was canceled")
	}
	cmd := exec.CommandContext(ctx, binary, args...)
	configureProcess(cmd)
	cmd.Dir = workspace
	cmd.WaitDelay = time.Second
	switch lang.binary {
	case "gopls":
		cmd.Env = append(cmd.Environ(), "GOTOOLCHAIN=local", "GOPROXY=off", "GOSUMDB=off")
	case "rust-analyzer":
		cmd.Env = append(cmd.Environ(), "CARGO_NET_OFFLINE=true", "RUSTC_WRAPPER=", "RUSTC_WORKSPACE_WRAPPER=")
	}
	in, err := cmd.StdinPipe()
	if err != nil {
		return Result{}, errors.New("could not open language server input")
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		in.Close()
		return Result{}, errors.New("could not open language server output")
	}
	if err := cmd.Start(); err != nil {
		in.Close()
		out.Close()
		return Result{}, fmt.Errorf("could not start %s", lang.binary)
	}
	c := client{in: in, out: bufio.NewReader(out), lang: lang,
		folders: []map[string]string{{"uri": workspaceURI, "name": filepath.Base(workspace)}}}
	initialized := false
	defer func() {
		if initialized && ctx.Err() == nil {
			timer := time.AfterFunc(time.Second, cancel)
			if _, err := c.request("shutdown", nil); err == nil {
				_ = c.notify("exit", nil)
			}
			in.Close()
			_ = cmd.Wait()
			timer.Stop()
		} else {
			cancel()
			_ = cmd.Wait()
		}
	}()

	response, err := c.request("initialize", map[string]any{
		"processId": os.Getpid(), "rootUri": workspaceURI, "rootPath": workspace, "workspaceFolders": c.folders,
		"initializationOptions": initOptions,
		"capabilities": map[string]any{
			"experimental": map[string]any{"serverStatusNotification": lang.binary == "rust-analyzer"},
			"general":      map[string]any{"positionEncodings": []string{"utf-16"}},
			"workspace":    map[string]any{"workspaceFolders": true, "configuration": true},
			"textDocument": map[string]any{"documentSymbol": map[string]any{"hierarchicalDocumentSymbolSupport": true}},
		},
	})
	if err != nil {
		return Result{}, serverFailure(ctx, lang, err)
	}
	if !supports(response, method) {
		return Result{}, fmt.Errorf("%s does not advertise this code navigation operation", lang.binary)
	}
	if err := c.notify("initialized", map[string]any{}); err != nil {
		return Result{}, serverFailure(ctx, lang, err)
	}
	initialized = true
	if err := c.notify("textDocument/didOpen", map[string]any{"textDocument": map[string]any{
		"uri": documentURI, "languageId": languageID, "version": 1, "text": text,
	}}); err != nil {
		return Result{}, serverFailure(ctx, lang, err)
	}
	if lang.binary == "rust-analyzer" {
		if err := c.waitForRustIndex(); err != nil {
			return Result{}, serverFailure(ctx, lang, err)
		}
	}
	params := map[string]any{"textDocument": map[string]string{"uri": documentURI}}
	if method != Symbols {
		params["position"] = position{Line: line - 1, Character: column - 1}
	}
	if method == References {
		params["context"] = map[string]bool{"includeDeclaration": false}
	}
	for attempt := 0; ; attempt++ {
		response, err = c.request(method, params)
		if attempt == 3 || !retryable(response, err) {
			break
		}
		select {
		case <-ctx.Done():
			return Result{}, serverFailure(ctx, lang, ctx.Err())
		case <-time.After(time.Duration(attempt+1) * 500 * time.Millisecond):
		}
	}
	if err != nil {
		return Result{}, serverFailure(ctx, lang, err)
	}
	return collect(root, documentURI, response, method)
}

func serverFailure(ctx context.Context, lang language, err error) error {
	if ctx.Err() != nil {
		return fmt.Errorf("%s request timed out or was canceled", lang.binary)
	}
	var rejected *rpcError
	if errors.As(err, &rejected) {
		return fmt.Errorf("%s: %w", lang.binary, rejected)
	}
	return fmt.Errorf("%s did not complete the LSP request; check its installation and workspace dependencies", lang.binary)
}

func retryable(result json.RawMessage, err error) bool {
	var rejected *rpcError
	if errors.As(err, &rejected) {
		return rejected.Code == -32802 || rejected.Code == -32801 || rejected.Code == -32800
	}
	return err == nil && (string(result) == "null" || string(result) == "[]")
}

func supports(result json.RawMessage, method string) bool {
	var init struct {
		Capabilities map[string]json.RawMessage
	}
	if json.Unmarshal(result, &init) != nil {
		return false
	}
	key := map[string]string{Definition: "definitionProvider", References: "referencesProvider", Symbols: "documentSymbolProvider"}[method]
	value := string(init.Capabilities[key])
	return value == "true" || strings.HasPrefix(value, "{")
}

func validPosition(text string, line, column int) bool {
	if line < 1 || column < 1 {
		return false
	}
	for n, value := range strings.Split(text, "\n") {
		if n+1 != line {
			continue
		}
		units := 0
		for _, r := range strings.TrimSuffix(value, "\r") {
			if units == column-1 {
				return true
			}
			units += utf16.RuneLen(r)
		}
		return units == column-1
	}
	return false
}

func fileURI(name string) string {
	name = filepath.ToSlash(name)
	if strings.HasPrefix(name, "//") {
		host, file, _ := strings.Cut(strings.TrimPrefix(name, "//"), "/")
		return (&url.URL{Scheme: "file", Host: host, Path: "/" + file}).String()
	}
	if !strings.HasPrefix(name, "/") {
		name = "/" + name
	}
	return (&url.URL{Scheme: "file", Path: name}).String()
}

func relativeFile(root *os.Root, uri string) string {
	parsed, err := url.Parse(uri)
	if err != nil || parsed.Scheme != "file" || parsed.Opaque != "" || parsed.User != nil ||
		parsed.RawQuery != "" || parsed.Fragment != "" {
		return ""
	}
	name := parsed.Path
	if filepath.Separator == '\\' {
		switch {
		case parsed.Host != "" && parsed.Host != "localhost":
			name = "//" + parsed.Host + name
		case len(name) >= 3 && name[0] == '/' && name[2] == ':':
			name = name[1:]
		}
	} else if parsed.Host != "" && parsed.Host != "localhost" {
		return ""
	}
	if !filepath.IsAbs(filepath.FromSlash(name)) {
		return ""
	}
	relative, err := filepath.Rel(root.Name(), filepath.FromSlash(name))
	name = filepath.ToSlash(relative)
	if err != nil || !agentfiles.ValidPath(name) || name == "." {
		return ""
	}
	info, err := root.Stat(name)
	if err != nil || !info.Mode().IsRegular() {
		return ""
	}
	return name
}

type location struct {
	URI   string      `json:"uri"`
	Range sourceRange `json:"range"`
}

type entry struct {
	location
	TargetURI   string       `json:"targetUri"`
	TargetRange *sourceRange `json:"targetSelectionRange"`
	Selection   *sourceRange `json:"selectionRange"`
	Location    *location    `json:"location"`
	Name        string       `json:"name"`
	Kind        int          `json:"kind"`
	Children    []entry      `json:"children"`
}

func collect(root *os.Root, document string, raw json.RawMessage, method string) (Result, error) {
	result := Result{Items: []Hit{}}
	var entries []entry
	switch {
	case string(raw) == "null":
		return result, nil
	case len(raw) > 0 && raw[0] == '{':
		entries = make([]entry, 1)
		if err := json.Unmarshal(raw, &entries[0]); err != nil {
			return result, errors.New("invalid language server location")
		}
	default:
		if err := json.Unmarshal(raw, &entries); err != nil {
			return result, errors.New("invalid language server result")
		}
	}
	outputBytes, scanned := 0, 0
	var walk func([]entry, int)
	walk = func(items []entry, depth int) {
		for _, item := range items {
			if len(result.Items) >= 50 || depth > 20 || scanned >= 500 || outputBytes >= 56<<10 {
				result.Truncated = true
				return
			}
			scanned++
			loc := item.location
			switch {
			case item.TargetURI != "" && item.TargetRange != nil:
				loc = location{URI: item.TargetURI, Range: *item.TargetRange}
			case item.Location != nil:
				loc = *item.Location
			case method == Symbols && item.Selection != nil:
				loc = location{URI: document, Range: *item.Selection}
			}
			if name := relativeFile(root, loc.URI); name != "" && loc.Range.Start.Line >= 0 && loc.Range.Start.Character >= 0 {
				hit := Hit{Path: name, Line: loc.Range.Start.Line + 1, Column: loc.Range.Start.Character + 1}
				if method == Symbols {
					hit.Name, hit.Kind = item.Name, item.Kind
				}
				encoded, _ := json.Marshal(hit)
				outputBytes += len(encoded) + 1
				if outputBytes < 56<<10 {
					result.Items = append(result.Items, hit)
				} else {
					result.Truncated = true
				}
			}
			walk(item.Children, depth+1)
		}
	}
	walk(entries, 0)
	return result, nil
}
