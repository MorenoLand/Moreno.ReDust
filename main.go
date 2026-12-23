package main

import (
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"

	ebitenaudio "github.com/hajimehoshi/ebiten/v2/audio"

	"redust/assets"
	"redust/audio"
	"redust/game"
	"redust/scripts"
	"redust/scripts/native"
)

const audioRate = 44100

func run() error {
	work := flag.String("work", "bin", "work directory; assets are read from its assets child and games are saved in its saves child")
	debug := flag.Bool("debug", false, "log diagnostics")
	replay := flag.String("silent-script", "", "run a JSON file of actions without a window or sound")
	load := flag.String("load", "", "saved game to start from")
	flag.Parse()
	if *replay != "" {
		native.EnableVirtualTick()
		audio.SetReplayClock(native.NativeTickMilliseconds)
		audio.SetOutputMuted(true)
	}
	workspace, err := assets.NewWorkspace(*work)
	if err != nil {
		return fmt.Errorf("initialize work directory: %w", err)
	}
	workspace.ResourceCacheRegistry().SetMemoryStatus(scripts.HostMemoryStatus)
	boot, err := workspace.OpenResourceCache("BOOTFILE")
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("the original game files are required under %s; BOOTFILE was not found: %w", workspace.AssetRoot, err)
		}
		return fmt.Errorf("open BOOTFILE: %w", err)
	}
	if err := boot.Close(); err != nil {
		return err
	}
	runtime, err := game.New(game.Options{Workspace: workspace, Audio: ebitenaudio.NewContext(audioRate), Saves: filepath.Join(workspace.WorkDir, "saves"), Log: log.Printf, Debug: *debug})
	if err != nil {
		return err
	}
	begin := func() (bool, error) { return *load != "", nil }
	if *load != "" {
		begin = func() (bool, error) { return true, runtime.Load(*load, "") }
	}
	if *replay != "" {
		return runtime.PlaySilent(*replay, begin)
	}
	return runtime.Play(begin)
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
