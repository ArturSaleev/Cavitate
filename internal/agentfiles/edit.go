package agentfiles

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"hash/fnv"
	"io"
	"os"
	"path"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/google/uuid"
)

var editLocks [256]sync.Mutex

func TextHash(content string) string {
	sum := sha256.Sum256([]byte(content))
	return hex.EncodeToString(sum[:])
}

// ReplaceText publishes a complete replacement, preserving permissions. The hash
// check rejects stale model reads. Locks serialize Cavitate edits across aliases.
// External editors do not participate in these locks.
func ReplaceText(root *os.Root, name, content, expected string) error {
	if !ValidPath(name) || name == "." || len(content) > MaxTextBytes || !utf8.ValidString(content) || strings.ContainsRune(content, 0) {
		return errors.New("use a valid relative path and UTF-8 text up to 64 KiB")
	}
	if len(expected) != 64 {
		return errors.New("read the file and provide its expected_sha256 before editing")
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(root.Name() + "/" + name))
	lock := &editLocks[h.Sum32()%256]
	lock.Lock()
	defer lock.Unlock()
	parent, err := root.OpenRoot(path.Dir(name))
	if err != nil {
		return errors.New("destination directory is missing or outside the assigned folder")
	}
	defer parent.Close()
	base := path.Base(name)
	info, err := parent.Lstat(base)
	if err != nil || !info.Mode().IsRegular() {
		return errors.New("only existing regular files can be edited; symlinks are not supported")
	}
	current, err := ReadText(parent, base)
	if err != nil {
		return err
	}
	if TextHash(current) != expected {
		return errors.New("file changed since it was read; read it again before editing")
	}
	temp := tempPrefix + uuid.NewString()
	file, err := parent.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return errors.New("could not prepare file edit")
	}
	defer parent.Remove(temp)
	_, writeErr := io.WriteString(file, content)
	if writeErr == nil {
		writeErr = file.Chmod(info.Mode().Perm())
	}
	if writeErr == nil {
		writeErr = file.Sync()
	}
	closeErr := file.Close()
	if writeErr != nil || closeErr != nil {
		return errors.New("could not write file edit")
	}
	// Recheck immediately before publishing to catch external changes during write.
	current, err = ReadText(parent, base)
	if err != nil {
		return err
	}
	latest, err := parent.Lstat(base)
	if err != nil || !latest.Mode().IsRegular() || !os.SameFile(info, latest) || TextHash(current) != expected {
		return errors.New("file changed since it was read; read it again before editing")
	}
	if err := parent.Rename(temp, base); err != nil {
		return errors.New("could not publish file edit")
	}
	return nil
}
