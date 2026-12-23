Each file here is a replay: a list of keys, clicks and checks that plays part of the game without a window or sound. Replays run on their own clock, so a replay gives the same result on any machine. They need the original game data in the work directory.

```bash
go run ./tools/replaycheck -work=bin
go run ./tools/replaycheck -work=bin -jobs=2 -run=bank,duel
go run . -work=bin -silent-script=tools/replays/bank-crack.json
```

The first command runs every replay, the second those whose names contain a given text, and the last a single one. Logs go to `bin/replaycheck/`.

## Format

`start` holds script lines that set the scene once the opening movies have been skipped. `actions` then run in order.

| Action | Fields | What it does |
| --- | --- | --- |
| `key` | `key` | Presses a key: a character, or a name such as `ArrowUp`, `Enter` or `Escape` |
| `type` | `text` | Types text |
| `hold`, `release` | `key` | Holds or lets go of a key |
| `menu` | `key` | Uses a menu shortcut |
| `click`, `mouse_down`, `mouse_up`, `mouse_move` | `x`, `y` | Uses the mouse; the point counts from the corner of the play area |
| `choose` | `text`, `milliseconds` | Waits for a line of dialogue that contains the text, then clicks it |
| `script` | `text` | Runs script lines |
| `wait` | `milliseconds` | Lets the game run |
| `wait_until` | `expect`, `milliseconds` | Lets the game run until the state matches |
| `assert` | `expect` | Fails unless the state matches now |
| `snapshot` | `path` | Writes a PNG inside `bin/` |
| `quit` | `milliseconds` | Last action only: fails unless the game ends by itself |

`expect` names parts of the state, such as `set`, `scene`, `direction`, `stage`, `flat`, `puppet`, `movie`, `movieFrame`, `running`, `failures` and `scriptGlobals`. `failures` counts script errors. `tools/setviews` lists the views of a set.

## Replays

| Replay | What it checks |
| --- | --- |
| `actor-hitbox` | Sets and reads back the size of an actor's hit box. |
| `bank-crack` | Clicks the sign in the bank at night on day 3, which opens the safe's dial. |
| `bank-crack-exit` | Leaves the safe's dial by its EXIT button. |
| `bank-crack-solve` | Turns the dial to 08, 23 and 41 and opens the safe. |
| `checkers-reply` | Plays a checkers move and waits for the opponent's reply. |
| `chin-door-exit` | Leaves the restaurant by its door. |
| `courtyard-door` | Leaves the courtyard by its door in the afternoon. |
| `courtyard-night` | Leaves the courtyard at night. |
| `day-two-afternoon` | Walks through the town on day 2 with the boots and the gun until the afternoon starts. |
| `day4-openfight` | Walks into the street on day 4, which starts the gang fight. |
| `ending-desert` | Walks down the street on day 5, says goodbye to everyone, watches the film and the credits, and quits. |
| `ending-trotter` | Does the same with the ranch ending. |
| `flute-puzzle` | Finds the flute room from the hub and plays the five notes in order. |
| `fountain-to-hub` | Opens the courtyard fountain at night on day 4 and reaches the hub. |
| `hub-mine-entry` | Sets the sundial for the mine and finds the way there in the dark. |
| `hub-sundial-chest` | Sets the sundial to 12, 4 and 12, which shows the chest. |
| `kid-duel` | Insults the Kid four times and wins the duel. |
| `kid-duel-lost` | Loses the duel. |
| `last-puzzle` | Turns the tumbler lock to its second answer on the last night, which leads to day 5. |
| `medicine-cure` | Mixes the five right bottles for the prescription. |
| `mine-puzzle` | Walks the mine to the skeleton and gives it the mask. |
| `scorpion-caught` | Takes the matchbox with the scorpion and the pages out of the school desk. |
| `scorpion-sting` | Reaches for the pages with the scorpion still on them. |
| `sheriff-badge` | Accepts the mayor's badge, which starts the night in the jail. |
| `silver-box` | Puts the turquoise stone in the box in the padre's room. |
| `sleep-first-night` | Goes to bed in the hotel on the first night and wakes up on day 2. |
| `snake-puzzle` | Turns the seven wheels of the snake room until they line up. |
| `store-door-exit` | Leaves the general store by its door. |
| `target-exit` | Leaves the target range by its EXIT button. |
| `target-shot` | Fires one shot at the target range. |
| `tbird-puzzle` | Puts the thunderbird in the tumbler lock and turns it to its first answer. |
| `underground-open` | Opens the snake room. |
