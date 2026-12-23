//go:build !js

package save

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// List names the saved games in dir, without their extension.
func List(dir string) (names []string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	for _, entry := range entries {
		if extension := filepath.Ext(entry.Name()); !entry.IsDir() && strings.EqualFold(extension, "."+NativeFileTypeRTD) {
			names = append(names, strings.TrimSuffix(entry.Name(), extension))
		}
	}
	return names
}

func readFile(path string) ([]byte, error) { return os.ReadFile(path) }

// writeFile replaces path only once the whole file is on disk.
func writeFile(path string, data []byte) error {
	directory := filepath.Dir(path)
	if err := os.MkdirAll(directory, 0o755); err != nil {
		return fmt.Errorf("create saves directory: %w", err)
	}
	temporary, err := os.CreateTemp(directory, ".redust-save-*.tmp")
	if err != nil {
		return fmt.Errorf("create temporary save: %w", err)
	}
	_, err = temporary.Write(data)
	if err == nil {
		err = temporary.Sync()
	}
	if closeErr := temporary.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Rename(temporary.Name(), path)
	}
	if err != nil {
		_ = os.Remove(temporary.Name())
		return fmt.Errorf("write saved game: %w", err)
	}
	return nil
}
