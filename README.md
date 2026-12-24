# shgterm

`shgterm` is a terminal-based USI-to-CSA bridge for shogi engines. It connects a
local USI engine to a CSA protocol game server and renders the running game in
the terminal.

## Requirements

- Go 1.26 or newer
- A USI-compatible shogi engine
- CSA server credentials

## Build

From the repository root, run:

```bash
go build -o shgterm ./cmd/shgterm
```

## Configuration

Start from the sample configuration:

```bash
cp examples/config.sample.yaml config.yaml
```

Edit `config.yaml` to point at your USI engine and CSA server account.

## Run

```bash
./shgterm config.yaml
```

To list configured servers:

```bash
./shgterm --list-servers config.yaml
```

## Keybindings (TUI)

- `x` — Toggle gentle stop after the current game (if idle between games, stops right away; press `x` again while a game is running to cancel).
- `q` — Quit (asks for `y/N` confirmation).
- `Ctrl-C` — Immediate quit.
- `PgUp` / `PgDn` / `Up` / `Down` / `Home` / `End` — Scroll the log pane.
