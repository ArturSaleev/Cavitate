package agentfiles

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
)

const (
	MaxTextBytes = 64 << 10
	maxEntries   = 100
	maxScanned   = 5000
	tempPrefix   = ".cavitate-file-"
)

func CanonicalDirectory(dir string) (string, error) {
	if !filepath.IsAbs(dir) || len(dir) > 4096 {
		return "", errors.New("enter an absolute directory path on the Cavitate host")
	}
	canonical, err := filepath.EvalSymlinks(filepath.Clean(dir))
	if err != nil {
		return "", errors.New("directory does not exist or is inaccessible")
	}
	root, err := os.OpenRoot(canonical)
	if err != nil {
		return "", errors.New("directory does not exist or is inaccessible")
	}
	root.Close()
	return canonical, nil
}

func Open(dir string) (*os.Root, error) {
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil || resolved != dir {
		return nil, errors.New("configured folder is unavailable")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, errors.New("configured folder is unavailable")
	}
	return root, nil
}

func ValidPath(name string) bool {
	if len(name) > 4096 || !fs.ValidPath(name) || strings.ContainsAny(name, "\\:") || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return false
	}
	for part := range strings.SplitSeq(name, "/") {
		if strings.HasPrefix(strings.ToLower(part), tempPrefix) || (part != "." && strings.TrimRight(part, ". ") != part) {
			return false
		}
	}
	return true
}

type Listing struct {
	Entries   []Entry `json:"entries"`
	Truncated bool    `json:"truncated"`
}

type Entry struct {
	Path string `json:"path"`
	Type string `json:"type"`
}

// List shows immediate children or searches descendants by name when query is set.
func List(ctx context.Context, root *os.Root, dir, query string) (Listing, error) {
	result := Listing{Entries: []Entry{}}
	dirs := []string{dir}
	scanned, outputBytes := 0, 0
	query = strings.ToLower(query)
	for i := 0; i < len(dirs); i++ {
		folder, err := root.OpenRoot(dirs[i])
		if err != nil {
			if i == 0 {
				return result, errors.New("directory is missing or outside the assigned folder")
			}
			continue
		}
		file, err := folder.Open(".")
		folder.Close()
		if err != nil {
			return result, errors.New("could not list directory")
		}
		for {
			if err := ctx.Err(); err != nil {
				file.Close()
				return result, err
			}
			entries, err := file.ReadDir(64)
			if err != nil && !errors.Is(err, io.EOF) {
				file.Close()
				return result, errors.New("could not list directory")
			}
			for _, entry := range entries {
				if scanned == maxScanned || len(result.Entries) == maxEntries {
					file.Close()
					result.Truncated = true
					return result, nil
				}
				scanned++
				name := path.Join(dirs[i], entry.Name())
				if !ValidPath(name) || (!entry.IsDir() && !entry.Type().IsRegular()) {
					continue
				}
				kind := "file"
				if entry.IsDir() {
					kind = "directory"
					if query != "" {
						dirs = append(dirs, name)
					}
				}
				if strings.Contains(strings.ToLower(entry.Name()), query) {
					item := Entry{Path: name, Type: kind}
					encoded, _ := json.Marshal(item)
					outputBytes += len(encoded) + 1
					if outputBytes > 60<<10 {
						file.Close()
						result.Truncated = true
						return result, nil
					}
					result.Entries = append(result.Entries, item)
				}
			}
			if errors.Is(err, io.EOF) {
				break
			}
		}
		file.Close()
	}
	return result, nil
}

func ReadText(root *os.Root, name string) (string, error) {
	info, err := root.Stat(name)
	if err != nil || !info.Mode().IsRegular() {
		return "", errors.New("regular file is missing or outside the assigned folder")
	}
	file, err := root.OpenFile(name, os.O_RDONLY|nonblockingRead, 0)
	if err != nil {
		return "", errors.New("could not open file")
	}
	defer file.Close()
	info, err = file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return "", errors.New("only regular files can be read")
	}
	content, err := io.ReadAll(io.LimitReader(file, MaxTextBytes+1))
	if err != nil {
		return "", errors.New("could not read file")
	}
	if len(content) > MaxTextBytes || !utf8.Valid(content) || strings.ContainsRune(string(content), 0) {
		return "", errors.New("only UTF-8 text files up to 64 KiB can be read")
	}
	return string(content), nil
}

func CreateText(root *os.Root, name, content string) error {
	if len(content) > MaxTextBytes || strings.ContainsRune(content, 0) {
		return errors.New("only UTF-8 text files up to 64 KiB can be created")
	}
	parent, err := root.OpenRoot(path.Dir(name))
	if err != nil {
		return errors.New("destination directory is missing or outside the assigned folder")
	}
	defer parent.Close()
	temp := tempPrefix + uuid.NewString()
	file, err := parent.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return errors.New("could not create file in destination directory")
	}
	defer parent.Remove(temp)
	_, writeErr := io.WriteString(file, content)
	closeErr := file.Close()
	if writeErr != nil || closeErr != nil {
		return errors.New("could not write file")
	}
	// Publish the complete file atomically without replacing an existing entry.
	if err := parent.Link(temp, path.Base(name)); errors.Is(err, fs.ErrExist) {
		return errors.New("destination already exists")
	} else if err != nil {
		return errors.New("could not publish file in destination directory")
	}
	return nil
}
