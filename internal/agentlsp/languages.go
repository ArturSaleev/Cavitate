package agentlsp

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
)

type language struct {
	binary   string
	args     []string
	markers  []string
	settings map[string]any
}

var languages = [...]language{
	{binary: "gopls", args: []string{"serve"}, markers: []string{"go.work", "go.mod"}},
	{binary: "intelephense", args: []string{"--stdio"}, markers: []string{"composer.json"}},
	{binary: "typescript-language-server", args: []string{"--stdio"}, markers: []string{"tsconfig.json", "jsconfig.json", "package.json"}},
	{binary: "rust-analyzer", markers: []string{"Cargo.toml"}, settings: map[string]any{
		"cargo":       map[string]any{"buildScripts": map[string]any{"enable": false}},
		"procMacro":   map[string]any{"enable": false},
		"checkOnSave": false,
	}},
	{binary: "jedi-language-server", markers: []string{"pyproject.toml", "setup.py", "setup.cfg", "requirements.txt"}},
}

func languageFor(name string) (int, string) {
	switch strings.ToLower(path.Ext(name)) {
	case ".go":
		return 0, "go"
	case ".php", ".phtml":
		return 1, "php"
	case ".js", ".mjs", ".cjs":
		return 2, "javascript"
	case ".jsx":
		return 2, "javascriptreact"
	case ".ts", ".mts", ".cts":
		return 2, "typescript"
	case ".tsx":
		return 2, "typescriptreact"
	case ".rs":
		return 3, "rust"
	case ".py", ".pyi":
		return 4, "python"
	default:
		return -1, ""
	}
}

// Available discovers source files or project markers without starting a process.
// Work is bounded and generated/dependency directories are skipped.
func Available(ctx context.Context, root *os.Root) bool {
	var installed [len(languages)]bool
	anyInstalled := false
	for i, language := range languages {
		_, _, err := language.command()
		installed[i] = err == nil && (language.binary != "typescript-language-server" || typeScriptSDK() != "")
		anyInstalled = anyInstalled || installed[i]
	}
	if !anyInstalled {
		return false
	}
	type candidate struct {
		path  string
		depth int
	}
	pending := []candidate{{path: "."}}
	scanned := 0
	for i := 0; i < len(pending) && ctx.Err() == nil; i++ {
		dir := pending[i]
		folder, err := root.OpenRoot(dir.path)
		if err != nil {
			continue
		}
		file, err := folder.Open(".")
		folder.Close()
		if err != nil {
			continue
		}
		found := false
		for ctx.Err() == nil && scanned < 2000 {
			entries, readErr := file.ReadDir(64)
			for _, entry := range entries {
				scanned++
				name := entry.Name()
				if entry.IsDir() && dir.depth < 4 && !skipDirectory(name) {
					pending = append(pending, candidate{path.Join(dir.path, name), dir.depth + 1})
				}
				if !entry.Type().IsRegular() {
					continue
				}
				if idx, _ := languageFor(name); idx >= 0 && installed[idx] {
					found = true
					break
				}
				for idx, language := range languages {
					if !installed[idx] {
						continue
					}
					for _, marker := range language.markers {
						found = found || marker == name
					}
				}
				if found {
					break
				}
			}
			if readErr != nil || found {
				break
			}
		}
		file.Close()
		if found || scanned >= 2000 {
			return found
		}
	}
	return false
}

func skipDirectory(name string) bool {
	switch name {
	case "node_modules", "vendor", "target", "dist", "build", "__pycache__":
		return true
	default:
		return strings.HasPrefix(name, ".")
	}
}

func (lang language) workspace(root *os.Root, filename string) string {
	for dir := path.Dir(filename); dir != "."; dir = path.Dir(dir) {
		for _, marker := range lang.markers {
			if info, err := root.Stat(path.Join(dir, marker)); err == nil && info.Mode().IsRegular() {
				return dir
			}
		}
	}
	return "."
}

func (lang language) configuration(section string) any {
	if section == "" || section == lang.binary {
		return lang.settings
	}
	section = strings.TrimPrefix(section, lang.binary+".")
	var value any = lang.settings
	for _, part := range strings.Split(section, ".") {
		object, ok := value.(map[string]any)
		if !ok {
			return nil
		}
		value = object[part]
	}
	return value
}

func (lang language) command() (string, []string, error) {
	binary, err := exec.LookPath(lang.binary)
	if err != nil || !strings.EqualFold(filepath.Ext(binary), ".cmd") {
		return binary, lang.args, err
	}
	// npm installs .cmd shims on Windows. Launch the installed package entry
	// point with node directly, without invoking a shell in the workspace.
	dir := filepath.Join(filepath.Dir(binary), "node_modules", lang.binary)
	data, err := os.ReadFile(filepath.Join(dir, "package.json"))
	if err != nil {
		return "", nil, err
	}
	var manifest struct{ Bin json.RawMessage }
	if err := json.Unmarshal(data, &manifest); err != nil {
		return "", nil, err
	}
	var entry string
	if json.Unmarshal(manifest.Bin, &entry) != nil {
		var bins map[string]string
		if err := json.Unmarshal(manifest.Bin, &bins); err != nil {
			return "", nil, err
		}
		entry = bins[lang.binary]
	}
	node, err := exec.LookPath("node")
	if err != nil {
		return "", nil, err
	}
	return node, append([]string{filepath.Join(dir, entry)}, lang.args...), nil
}

func typeScriptSDK() string {
	candidate := os.Getenv("CAVITATE_LSP_TSSERVER")
	if candidate != "" {
		return installedTSFile(candidate)
	}
	shim, err := exec.LookPath("tsserver")
	if err != nil {
		return ""
	}
	if resolved, err := filepath.EvalSymlinks(shim); err == nil {
		if candidate := installedTSFile(filepath.Join(filepath.Dir(resolved), "..", "lib", "tsserver.js")); candidate != "" {
			return candidate
		}
	}
	return installedTSFile(filepath.Join(filepath.Dir(shim), "node_modules", "typescript", "lib", "tsserver.js"))
}

func installedTSFile(candidate string) string {
	if !filepath.IsAbs(candidate) || filepath.Base(candidate) != "tsserver.js" {
		return ""
	}
	resolved, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		return ""
	}
	if info, err := os.Stat(resolved); err != nil || !info.Mode().IsRegular() {
		return ""
	}
	return resolved
}
