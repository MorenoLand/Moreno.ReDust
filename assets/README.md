# Local game assets

ReDust does not distribute DUST's original game data. Supply files from a legally obtained copy in an `assets` folder, preserving the original directory and file names. The folder may sit beside the program, in the current folder or in `bin/`; for another place, pass the folder that holds `assets` with `-work`. Without one, the game asks where the original files are.

The WebAssembly build copies `bin/assets` to `bin/web/assets`. Do not add original art, audio, movies, or executables to this repository.
