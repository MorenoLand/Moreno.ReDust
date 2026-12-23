ReDust is a Go and Ebitengine port of the engine behind the 1995 adventure game DUST. It runs the original game's own scripts, sets, puppets, movies and sounds from a local copy of the game data, from the first night to the five endings and the credits.

## Game data

Original game assets are not included. Place legally obtained files in an `assets` folder, preserving their original relative paths. The game looks for it beside the program, in the current folder and in `bin/`, and keeps saved games in a `saves` folder next to it. If there is none, it asks for the folder with the original files, remembers it, and keeps saved games in your user settings folder under `ReDust`. See [assets/README.md](assets/README.md).

## Run

```powershell
go run .
```

| Flag | Meaning |
| --- | --- |
| `-work=dir` | Use the `assets` and `saves` folders in this folder |
| `-load=file.rtd` | Start from a saved game |
| `-silent-script=file.json` | Run a replay without a window or sound |
| `-debug` | Log diagnostics |

## Playing

Everything works as in the original. The arrow keys or W, A and D walk and turn, and the mouse does the rest. The skull on the main panel opens the options: sound level, SAVE, OPEN, QUIT, HELP, SUBTITLES, the three walking keys and CREDITS. Ctrl+0 to Ctrl+9 set the volume and Ctrl+Q quits. The picture fills the whole window; F1 switches between that and the original 4:3 shape.

SAVE and OPEN use an in-game file chooser in place of the Windows dialogs. Saved games are `.rtd` files. DUST and ReDust cannot read each other's saved games.

## Differences from the original

- The checkers opponent is new. The original move search was in a plugin that is not part of the shipped game data, so ReDust picks moves with its own search over the same rules.
- The mouse cursors are redrawn, with the original click points.
- The original's own script mistakes are kept. For example, pressing HELP on the death screen leaves the screen dark, and the narrator has no line for shooting Marie because the recording is missing from the game data.

## Layout

- `main.go` reads the flags and starts the game.
- `game/` is the engine: the main loop, sets, stages, actors, props, puppets, movies, dialogs, input, drawing and replays.
- `scripts/` is the script interpreter and the statements and functions the game's scripts call. `scripts/native/` holds the original engine's arithmetic: random numbers, projection, paths and timing.
- `assets/`, `render/`, `audio/` and `save/` decode the game files, draw, play sound and store saved games.
- `resources/` holds the Windows icon.
- `tools/` holds the build script, the replays and the tools for inspecting game data.

## Build

```powershell
.\tools\build.ps1 -Target pc
.\tools\build.ps1 -Target wasm
```

`pc` writes `bin/redust.exe`. `wasm` writes the browser bundle to `bin/web/`; serve that directory over HTTP to run it in a browser. `-Target all` builds both.

## Test

```powershell
go run ./tools/replaycheck -work=bin
```

This plays every replay in `tools/replays/` against the local game data, without a window or sound. See [tools/replays/README.md](tools/replays/README.md).
