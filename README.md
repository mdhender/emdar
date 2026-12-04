# emdar

**emdar** is a single-binary command line that runs multiple **Far Horizons** games against one temporal SQLite database (`emdar.db`).
It extracts the `fh` game engine and effective-dated temporal database from [github.com/playbymail/fh](https://github.com/playbymail/fh) to prove out the multi-game engine and storage model before building a browser-based front end.

## Quick start

All scratch databases and generated game data belong under `tmp/` (which is git-ignored).

```sh
mkdir -p tmp/demo

# 1. Create the multi-game temporal database
go run ./cmd/emdar --db-path tmp/demo db create

# 2. Create two independent games in the same database
go run ./cmd/emdar --db-path tmp/demo game create --name alpha --seed 1001
go run ./cmd/emdar --db-path tmp/demo game create --name beta --seed 2002

# 3. Set up each game on turn 0 and release turn 0 (opening turn 1)
go run ./cmd/emdar --db-path tmp/demo setup all --game alpha --config testdata/behaviour/species.cfg --species 9 --release
go run ./cmd/emdar --db-path tmp/demo setup all --game beta --config testdata/behaviour/species.cfg --species 9 --release

# 4. Run turns (with stored orders, --orders DIR, or --default-orders)
go run ./cmd/emdar --db-path tmp/demo orders generate --game alpha --submit
go run ./cmd/emdar --db-path tmp/demo run turn --game alpha              # creates candidate turn 1
go run ./cmd/emdar --db-path tmp/demo turn discard --game alpha          # rolls back candidate to turn 0
go run ./cmd/emdar --db-path tmp/demo run turn --game alpha --release    # re-runs and releases turn 1

go run ./cmd/emdar --db-path tmp/demo run turn --game beta --default-orders --release
go run ./cmd/emdar --db-path tmp/demo run turn --game beta --default-orders --release

# 5. Inspect games, reports, and historical turns
go run ./cmd/emdar --db-path tmp/demo game list
go run ./cmd/emdar --db-path tmp/demo report show --game alpha --species 1 --turn 1
go run ./cmd/emdar --db-path tmp/demo view stats --game beta --turn 0
go run ./cmd/emdar --db-path tmp/demo view stats --game beta --turn 2
```

Every flag can also be set via an environment variable with the `EMDAR_` prefix (for example `EMDAR_DB_PATH=tmp/demo`), and `.env` files are loaded for `EMDAR_ENV` (`development` by default).

## Commands

- `emdar db <create|info>`: initialize or inspect `emdar.db`.
- `emdar game <create|list|show|delete>`: manage games in the database.
- `emdar setup <galaxy|templates|species|all>`: configure a game on turn 0.
  `setup all` builds the whole of turn 0 before saving any of it, so a failure (such as an invalid species config) leaves the game unchanged and a retry replaces an earlier setup completely.
- `emdar orders <submit|submit-dir|generate|list>`: submit, generate, or list orders for a turn.
- `emdar run <turn|locations|combat|pre-departure|jump|production|post-arrival|strike-locations|strike|finish>`: run a full turn or an individual engine phase against the open turn.
- `emdar turn <release|discard|list>`: release the open turn (making it immutable and opening the next turn) or discard an unreleased candidate.
- `emdar correct <species|list|withdraw>`: store gamemaster corrections to a species (tech levels, economic units, home base, government type) that every run of the open turn applies before its first phase.
- `emdar report <show|write>`: read stored turn reports or export them to disk.
- `emdar view <list|scan|stats|show>`: read-only gamemaster views as of any turn (`--turn T`).
- `emdar script --game G [--species N] FILE.star`: run a read-only Starlark script that queries species, colonies, ships, systems and scans as of any turn (see `docs/scripting.md`).
- `emdar version`: print the version from `version.go`.

## Layout

- `cmd/emdar/`: multi-game CLI (`ff/v4`).
- `internal/db/`: temporal SQLite database (`emdar.db`), game/turn/orders/run registry, and `DB.WorldStore(gameID, turnNo)`.
- `internal/engine/`: Far Horizons engine, turn phases, order parser (`orders/`), deterministic PRNG (`rng/`), and behaviour suite (`behaviour/`).
- `internal/model/`: domain model (`World`, `System`, `Planet`, `Species`, `Nampla`, `Ship`, etc.).
- `internal/config/`: species configuration reader (`.cfg` and `.json`).
- `internal/data/store/`: minimal `Store` interface used by the engine.
- `internal/cerrs/`: constant sentinel errors.
- `internal/script/`: sandboxed Starlark host behind `emdar script`.
- `docs/scripting.md`: scripting reference.
- `docs/temporal-data.md`: effective-dated temporal schema design and settled decision record.
- `testdata/`: behaviour suite species config and scenario order files.

## Checks

```sh
gofmt -l .
go vet ./...
go test ./...
```

## Provenance and acknowledgements

The game engine, domain model, behaviour suite, and effective-dated temporal world schema were extracted from [github.com/playbymail/fh](https://github.com/playbymail/fh) at commit `062fa0c` (2026-12-02).
Because those packages live under `internal/` in `fh`, they are extracted directly into `emdar` and trimmed of the legacy single-game stores (`binary`, `json`, `game.db`) and web-server account/session tables.

Far Horizons was originally created by Bruce A. Holloway and maintained by the PBEM community at [github.com/playbymail/Far-Horizons](https://github.com/playbymail/Far-Horizons).
The player manual, by Rick Morneau, is in that repository under [doc/manual](https://github.com/playbymail/Far-Horizons/tree/main/doc/manual), as HTML, PDF and reStructuredText.
See [LICENSE](LICENSE) for license details.
