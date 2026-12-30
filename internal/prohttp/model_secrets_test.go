package prohttp

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestModelCredentialSurvivesServiceRestart(t *testing.T) {
	root := t.TempDir()
	service := modelConnections{dataRoot: root}
	const key = "synthetic-model-key"

	encrypted, err := service.encryptAPIKey(key)
	if err != nil || encrypted == key || encrypted == "" {
		t.Fatalf("failed to encrypt model credential: %v", err)
	}

	restarted := modelConnections{dataRoot: root}
	decrypted, err := restarted.decryptAPIKey(encrypted)
	if err != nil || decrypted != key {
		t.Fatalf("failed to restore model credential: %v", err)
	}

	keyFile := filepath.Join(root, ".cavitate-model-key")
	if err := os.Remove(keyFile); err != nil {
		t.Fatal(err)
	}
	if _, err := restarted.decryptAPIKey(encrypted); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected a missing key error, got %v", err)
	}
	if _, err := os.Stat(keyFile); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("decryption recreated the missing key: %v", err)
	}
}
