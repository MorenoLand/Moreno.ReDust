//go:build !js || !wasm

package assets

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/ncruces/zenity"
)

// FindWorkspace opens work, or when it is empty the assets folder beside the program, in the current folder or in its bin folder.
// If none holds the game it uses the folder chosen on an earlier run, or asks for one when ask is set.
func FindWorkspace(work string, ask bool) (Workspace, error) {
	if work != "" {
		return NewWorkspace(work)
	}
	places := []string{".", "bin"}
	if program, err := os.Executable(); err == nil {
		places = append([]string{filepath.Dir(program)}, places...)
	}
	for _, place := range places {
		if holdsGame(filepath.Join(place, "assets")) {
			return NewWorkspace(place)
		}
	}
	config, err := os.UserConfigDir()
	if err != nil {
		return Workspace{}, fmt.Errorf("find the settings folder: %w", err)
	}
	config = filepath.Join(config, "ReDust")
	remembered := filepath.Join(config, "game-folder.txt")
	if chosen, err := os.ReadFile(remembered); err == nil && holdsGame(string(chosen)) {
		return newWorkspace(config, string(chosen)), nil
	}
	if !ask {
		return Workspace{}, errors.New("no assets folder with the original game files was found; choose one with -work")
	}
	chosen, err := askGameFolder()
	if err != nil {
		return Workspace{}, err
	}
	if err := os.MkdirAll(config, 0o755); err != nil {
		return Workspace{}, fmt.Errorf("create the settings folder: %w", err)
	}
	if err := os.WriteFile(remembered, []byte(chosen), 0o644); err != nil {
		return Workspace{}, fmt.Errorf("remember the game folder: %w", err)
	}
	return newWorkspace(config, chosen), nil
}

func holdsGame(folder string) bool {
	info, err := os.Stat(filepath.Join(folder, "BOOTFILE"))
	return err == nil && info.Mode().IsRegular()
}

// askGameFolder asks until the chosen folder, its assets folder or its parent holds the game.
func askGameFolder() (string, error) {
	for {
		chosen, err := zenity.SelectFile(zenity.Directory(), zenity.Title("Choose the folder with the original DUST files"))
		if err != nil {
			return "", fmt.Errorf("choose the game folder: %w", err)
		}
		for _, folder := range []string{chosen, filepath.Join(chosen, "assets"), filepath.Dir(chosen)} {
			if holdsGame(folder) {
				return folder, nil
			}
		}
		if err := zenity.Error("That folder does not hold the original game files. Choose the one with BOOTFILE in it.", zenity.Title("ReDust"), zenity.ErrorIcon); err != nil {
			return "", fmt.Errorf("choose the game folder: %w", err)
		}
	}
}

// NewWorkspace reads the game from the assets folder in work and keeps saved games in work.
func NewWorkspace(work string) (Workspace, error) {
	root, err := filepath.Abs(work)
	if err != nil {
		return Workspace{}, err
	}
	return newWorkspace(root, filepath.Join(root, "assets")), nil
}

func newWorkspace(root, assetRoot string) Workspace {
	open := func(name string) (AssetFile, int64, error) {
		full := filepath.Join(assetRoot, filepath.FromSlash(name))
		relative, err := filepath.Rel(assetRoot, full)
		if err != nil {
			return nil, 0, err
		}
		if relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
			return nil, 0, fmt.Errorf("asset path escapes the content root")
		}
		file, err := os.Open(full)
		if err != nil {
			return nil, 0, fmt.Errorf("open asset %q: %w", name, err)
		}
		info, err := file.Stat()
		if err != nil {
			file.Close()
			return nil, 0, err
		}
		if !info.Mode().IsRegular() {
			file.Close()
			return nil, 0, fmt.Errorf("asset %q is not a regular file", name)
		}
		return file, info.Size(), nil
	}
	return Workspace{WorkDir: root, AssetRoot: assetRoot, open: open, registry: ProcessResourceCacheRegistry()}
}
