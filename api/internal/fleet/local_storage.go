package fleet

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
)

// LocalStorage keeps private files in a folder, for development without Supabase.
type LocalStorage struct {
	root string
}

func NewLocalStorage(root string) *LocalStorage {
	return &LocalStorage{root: root}
}

func (s *LocalStorage) Upload(_ context.Context, objectPath, _ string, data []byte) (string, error) {
	full, err := s.resolve(objectPath)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
		return "", err
	}
	return objectPath, os.WriteFile(full, data, 0o600)
}

func (s *LocalStorage) Download(_ context.Context, objectPath string) ([]byte, string, error) {
	full, err := s.resolve(objectPath)
	if err != nil {
		return nil, "", err
	}
	data, err := os.ReadFile(full)
	if err != nil {
		return nil, "", err
	}
	return data, http.DetectContentType(data), nil
}

func (s *LocalStorage) Delete(_ context.Context, objectPath string) error {
	full, err := s.resolve(objectPath)
	if err != nil {
		return err
	}
	if err := os.Remove(full); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func (s *LocalStorage) resolve(objectPath string) (string, error) {
	local := filepath.FromSlash(objectPath)
	if !filepath.IsLocal(local) {
		return "", errors.New("invalid object path")
	}
	return filepath.Join(s.root, local), nil
}
