# AGENTS.md

Guidance for agents working in this repository.

## What this project is

**emdar** is a single-binary Go CLI that runs multiple **Far Horizons** games against one temporal SQLite database (`emdar.db`).
The game engine, domain model, behaviour suite, and temporal world tables were extracted from [github.com/playbymail/fh](https://github.com/playbymail/fh) (commit `062fa0c`).
Legacy single-game stores (`binary`, `json`, `game.db`) and web-server auth/session/audit/job tables were intentionally dropped to keep this proof-of-concept focused on multi-game engine execution and temporal storage.

## Layout

```text
cmd/emdar/            # multi-game CLI (ff/v4, EMDAR_* env vars, .env loading)
internal/db/          # multi-game temporal SQLite database (emdar.db)
internal/engine/      # Engine struct, turn phases, setup, reports, GM views
internal/engine/orders/    # stateless order parser and dispatcher
internal/engine/rng/       # deterministic Algorithm M PRNG + golden vectors
internal/engine/behaviour/ # behaviour test suite running directly on internal/db
internal/data/store/  # minimal Store interface the engine talks to
internal/model/       # domain model (World, Species, System, Planet, Nampla, Ship)
internal/config/      # species configuration reader (.cfg and .json)
internal/cerrs/       # constant sentinel errors
internal/script/      # read-only Starlark host for `emdar script`
docs/scripting.md     # scripting reference (the emdar module, scope, as_of)
docs/temporal-data.md # effective-dated world tables design and settled decision record
testdata/             # species.cfg and scenario orders for the behaviour suite
tools/                # shared assets (e.g. noorders.txt) and reusable scripts
```

## Engine rules

- **No package-level mutable globals.**
  All game state lives on `engine.Engine` and `model.World` and is threaded explicitly.
- A phase run loads the `World` from `store.Store`, mutates it, and persists it back.
- Canonical turn phase order is defined by `engine.PhaseNames()`: `locations`, `combat`, `pre-departure`, `jump`, `production`, `post-arrival`, `strike-locations`, `strike`, `finish`.
- Because `internal/db` scopes event logs (`world_species_log`), transactions (`world_transaction`) and knowledge events (`knowledge_*`) to their `turn_no`, each new turn starts with none of them automatically.
  `engine.CloseTurn` works on a world in memory; never save its result back into the turn it was loaded from.
- Set `model.System.VisitedBy` only through `World.RecordVisit`, and `model.Species.Contact` only through `World.RecordContact`; each records its knowledge event, and the store refuses a world whose bits and events disagree.

## Temporal database (`internal/db`)

- **Driver:** `zombiezen.com/go/sqlite` (CGo-free; builds with `CGO_ENABLED=0`).
  Do not use `database/sql`.
- **Connections:** always take from `*sqlitemigration.Pool` with `conn, err := s.pool.Take(ctx)` and immediately `defer s.pool.Put(conn)`.
  Wrap multi-statement writes in `defer sqlitex.Transaction(conn)(&err)`.
- **Database identity:** persistent databases are always `emdar.db` in an existing, writable directory with SQLite `application_id` `0x454D4452` (`EMDR`).
  `db.Open` never creates directories or files; `db.Create` creates `emdar.db` in an existing directory.
  Tests use `db.OpenMemory("")` for isolated parallel in-memory databases.
- **Migrations:** while emdar is in alpha, change `schemaV1` in `internal/db/schema.go` directly instead of adding a migration, and rebuild existing databases.
  After alpha, migrations are append-only; never edit or reorder a released migration.
- **Schema rules:**
  - Effective-dated point rows keyed by `turn_no` and read with `MAX(turn_no) <= :turn` (settled decision in `docs/temporal-data.md`; do not reopen).
  - No JSON columns; vectors are row-per-element tables and bitfields are relation tables.
  - No `CHECK` constraints; domain validation belongs in Go.
  - Soft deletion via `is_active = 0`; hard deletion is a separate step (`RemoveGame`).
  - Generated IDs use `INTEGER PRIMARY KEY AUTOINCREMENT` so IDs are never reused.
  - Released turns are immutable (`db.ErrTurnReleased`); discarding an open turn deletes only that turn's rows (`db.DiscardTurn`).
  - Never write gamemaster corrections into the open turn's world rows: running the turn discards them.
    Store them in `turn_correction` (`emdar correct`), which every run of the turn applies before its first phase.

## Workflow and tooling

- `@WORKFLOW.md` — priorities, checks (`gofmt -l .`, `go vet ./...`, `go test ./...`), semantic versioning (`version.go` bump on every Go code change), `tmp/` scratch directory rule, and commit-to-`main` Git workflow.
- `@TOOLING.md` — prefer dedicated reusable tools under `tools/` over ad-hoc shell pipelines.
- To inspect game state, use `emdar script` (`docs/scripting.md`) rather than SQL queries against `emdar.db` or parsing turn reports.

## Style

- Go: `gofmt`; stdlib imports first, then external/internal packages; return errors to callers (`os.Exit` only in `cmd/emdar/main.go`).
- Markdown: put every sentence on its own line in files you create or edit.
