package prohttp

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
)

// The local encryption key is stored separately from the database so a database
// export alone cannot disclose model credentials.
func modelSecretCipher(dataRoot string, create bool) (cipher.AEAD, error) {
	path := filepath.Join(dataRoot, ".cavitate-model-key")
	key, err := os.ReadFile(path)
	if create && errors.Is(err, os.ErrNotExist) {
		key = make([]byte, 32)
		rand.Read(key)
		file, createErr := os.CreateTemp(dataRoot, ".cavitate-key-*")
		if createErr != nil {
			return nil, createErr
		}
		defer os.Remove(file.Name())
		_, writeErr := file.Write(key)
		if err := errors.Join(writeErr, file.Close()); err != nil {
			return nil, err
		}
		// Publish only the complete key and keep a key created by another process.
		if err := os.Link(file.Name(), path); err != nil && !errors.Is(err, os.ErrExist) {
			return nil, err
		}
		key, err = os.ReadFile(path)
	}
	if err != nil {
		return nil, err
	}
	if len(key) != 32 {
		return nil, errors.New("invalid Cavitate model credential key")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

func (s modelConnections) encryptAPIKey(key string) (string, error) {
	if key == "" {
		return "", nil
	}
	aead, err := modelSecretCipher(s.dataRoot, true)
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(aead.Seal(nil, nil, []byte(key), nil)), nil
}

func (s modelConnections) decryptAPIKey(value string) (string, error) {
	if value == "" {
		return "", nil
	}
	aead, err := modelSecretCipher(s.dataRoot, false)
	if err != nil {
		return "", err
	}
	data, err := base64.StdEncoding.DecodeString(value)
	if err != nil {
		return "", err
	}
	key, err := aead.Open(nil, nil, data, nil)
	return string(key), err
}
