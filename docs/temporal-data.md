# Temporal data: effective-dated world tables

How `emdar.db` keeps every turn of every game without copying the world for each turn.
The first half is background on temporal tables in general.
The second half covers how this project uses them, in `internal/db/schema.go` (`schemaV1`) and the temporal store in `internal/db/world.go`, with their tests in `internal/db`.
The last section records why rows carry one `turn_no` and are read with `MAX(turn_no)` instead of a `from_turn`/`end_turn` interval.
That decision is settled.

The design and the decision record come from [playbymail/fh](https://github.com/playbymail/fh), where they were made for its server database (fh#62).
Issue numbers written `fh#N` refer to that repository; a bare `#N` is an emdar issue.

## Background: temporal and effective-dated tables

### The problem

An ordinary table holds the current state.
An update overwrites the old value, so the table cannot answer "what was true at time T?".
A turn-based game has to answer that question all the time: a player reads their turn 8 report after turn 12 is out, compares turns, and sees when they first met a species.
A gamemaster discards a bad turn run and goes back to the state that was released.

There are two broad answers:

- **Snapshots.** Copy the whole state at each point in time.
  Reads are trivial, but storage grows with the size of the state times the number of points, even when almost nothing changed.
  Separate copies also have no shared identity, so "the same ship in turn 3 and turn 4" is a join you have to build yourself.
- **Temporal (dated) rows.** Store each fact once per change, tagged with the time it applies.
  Storage grows with the amount of change, and the state at any time can be rebuilt by a query.

The literature on the second answer is large and settled.
Richard Snodgrass, *Developing Time-Oriented Database Applications in SQL* (1999), is the standard reference.
Johnston and Weis, *Managing Time in Relational Databases* (2010), and Date, Darwen and Lorentzos, *Time and Relational Theory* (2nd ed., 2014), cover the same ground.
SQL:2011 added `PERIOD FOR` and system-versioned tables to the standard.
Data warehouses call the pattern a "type 2 slowly changing dimension".
ERP systems such as PeopleSoft have used `EFFDT` ("effective date") tables for decades.

### Valid time and transaction time

The literature separates two time axes:

- **Valid time** (also called application time or effective time): when a fact is true in the world being modelled.
  "The ship was at 4 5 6 from turn 7."
- **Transaction time** (also called system time): when the database recorded the fact.
  "We stored that row on 2026-12-03 at 14:00."

A table with one axis is *uni-temporal*, and a table with both is *bi-temporal*.
Bi-temporal tables can answer "what did we believe on date D about time T?", which matters when the past gets corrected after the fact (back-dated payroll, for example).

### Two ways to date a row

A valid-time row needs to say when it applies.
There are two common representations.

1. **Interval (period) rows.** Each row has a start and an end, usually half-open, `[from, to)`, with an open end (`NULL` or a far-future sentinel) for the current version:

   ```sql
   -- the state as of T
   SELECT * FROM ship
   WHERE from_turn <= :t AND (end_turn IS NULL OR :t < end_turn)
   ```

   Recording a change takes two writes: update the current row to set its end, then insert the new row.
   The table has to stay free of overlaps (two rows for one entity at one time) and, usually, gaps.
   Plain keys cannot express those rules, so they need temporal constraints (`WITHOUT OVERLAPS` in SQL:2011), triggers, or discipline in application code.

2. **Point (effective-date) rows.** Each row has only the time it took effect.
   The version in effect at T is the one with the greatest effective time that is not after T, and a row's end is the start of the next row for the same entity:

   ```sql
   -- the state as of T
   SELECT * FROM ship s
   WHERE s.eff = (SELECT MAX(eff) FROM ship
                  WHERE key = s.key AND eff <= :t)
   ```

   Recording a change takes one insert, and no existing row is touched.
   A unique key on (entity, effective time) is enough to make every as-of answer unique.
   Overlaps cannot happen, and neither can gaps after an entity's first row.
   Ending an entity is a new row that says so: a status, an active flag, or a zero value.
   This is PeopleSoft's `EFFDT` with `EFF_STATUS` pattern.

Both representations hold the same information: the end of a point row is derivable, and the start of an interval row is the point.
They differ in which writes they need, which invariants they leave to the application, and how the as-of query reads.

### Common pitfalls

- Updating a row "in place" for a correction destroys history; corrections must be new rows.
- Interval tables drift: an end that was never set, or one set twice, gives two current rows or none.
- Undoing a change in an interval table means deleting the new row *and* reopening the row it closed.
  Forgetting the second step leaves a gap.
- Foreign keys into a dated table are awkward, because the referenced key is not unique on its own.
  The usual fix is a stable, undated "anchor" row that carries the identity, with the dated rows hanging off it.

## How this project does it

### The unit of time is the turn

Far Horizons time is discrete: nothing happens between turns.
Every dated row carries `turn_no`, the turn of the game in which the fact took effect.
It is the same column as the key of `turn (game_id, turn_no)`, and every dated table has a foreign key `(game_id, turn_no) REFERENCES turn(game_id, turn_no) ON DELETE CASCADE`.
Following the schema's naming rule, a `*_no` column counts within its parent, so `turn_no` counts within a game.

The model is **uni-temporal, valid time only**.
There is no transaction-time axis on the world rows, for the following reasons:

- A released turn's rows are never written again, so what the database said about turn T once T was released is what it says now.
  Valid time and "what we believed" cannot diverge for released turns.
- The open turn's rows are working data that nobody has been shown as fact, so replacing them needs no history.
- When something did happen to a turn, the record is kept in other tables: `turn.released_at`, and `turn_run`, `turn_run_step` and `turn_run_orders` (with `is_active = 0` on a discarded run).
- A correction to the game state is a `turn_correction` row for the open turn, never an edit to a released one.
  Every run of the open turn applies the turn's active corrections before its first phase, so they become part of the candidate and, once the turn is released, part of its history (see [Gamemaster corrections](#gamemaster-corrections)).

### The as-of query

The comment on `schema` in `internal/db/schema.go` states the rule: the row in effect at turn T is the one with the greatest `turn_no` that is not after T.

```sql
SELECT * FROM world_ship s
WHERE s.game_id = :game AND s.turn_no =
  (SELECT MAX(turn_no) FROM world_ship
   WHERE game_id = s.game_id AND species_id = s.species_id AND idx = s.idx
     AND turn_no <= :turn)
```

Every dated table's primary key is the entity key followed by `turn_no`, for example `world_ship (game_id, species_id, idx, turn_no)`.
Each table is created `WITHOUT ROWID`, so the rows are stored in primary-key order.
The correlated subquery is therefore a seek on the primary key and not a scan.
On SQLite 3.46, `EXPLAIN QUERY PLAN` reports `SEARCH ... USING PRIMARY KEY (game_id=? AND species_id=? AND idx=? AND turn_no<?)` for it.
The same primary key makes "one row per entity per turn" a uniqueness rule the database enforces, so the as-of answer is never ambiguous.

The store builds this query generically.
`worldTable.asOfQuery` in `internal/db/world.go` generates it from a table's key and correlates on every key column but `turn_no`.
New code should do the same, either with that helper or with a `ROW_NUMBER()`/`LEAD()` form for bulk loads.
It should not hand-write a variant for each table.

Players read as of the **last released turn**.
A gamemaster may read as of the open turn to preview a run's candidate.

### The four kinds of world table

The world tables hold a game's `model.World`.
The schema comment sorts each one into one of four kinds:

| Kind           | Key ends in                 | Meaning | Tables |
|----------------|-----------------------------|---|---|
| Fixed          | (no `turn_no`)              | Made in turn 0 and the same at every turn | `world_system`, `world_template_planet`, `world_template_planet_gas` |
| Dated          | `turn_no`                   | One row per change, read as of a turn | `world_galaxy`, `world_planet`, `world_planet_gas`, `world_species`, `world_species_neutral_gas`, `world_species_poison_gas`, `world_species_tech`, `world_nampla`, `world_nampla_item`, `world_ship`, `world_ship_item` |
| Dated relation | `turn_no`, with `is_active` | A pair that holds or stops holding from a turn on | `world_species_ally`, `world_species_enemy` |
| Of one turn    | `turn_no` is not last       | Belongs to its turn alone; not carried forward | `world_species_log`, `world_transaction`, `world_location`, `world_report`, `knowledge_system_scan`, `knowledge_planet_scan`, `knowledge_planet_scan_gas`, `knowledge_wormhole_dest`, `knowledge_system_visit`, `knowledge_species_contact`, `knowledge_alien_colony`, `knowledge_alien_ship`, `knowledge_telescope_notice`, `knowledge_message_received` |

The four `knowledge_*` tables record typed, turn-scoped observations disclosed to a species during a turn: system scans (with their planets and atmospheric gases) and wormhole destination disclosures.
Each observation is keyed by `(game_id, species_id, x, y, z, turn_no, seq)` so multiple disclosures in the same turn preserve order and capture exact values at the moment of disclosure before later phases mutate the world.
Species-scoped queries read the latest observation with `turn_no <= :turn` ordered by `(turn_no DESC, seq DESC)`.
Because all four tables are part of `worldTurnTables`, `DiscardTurn` removes candidate observations and `ReleaseTurn` freezes them atomically with the turn's world rows.
They are the only record of what a species has scanned and which wormhole destinations it has learned: there is no world relation table for either, and `model.System` carries no per-species scan or wormhole bits (#17).

`knowledge_system_visit` records the turn a species first visited a system, and how (`model.VisitSource`: setup, jump, mishap, move, wormhole, a `VISITED` order, or naming a colony) (#19).
A species visits a system at most once, so its key is `(game_id, species_id, x, y, z)`, without `turn_no` or `seq`, and the database refuses a second first visit; a later arrival records nothing.
It is the only record of visits: there is no `world_system_visit`.
The engine still reads `model.System.VisitedBy` while a turn runs, so the store derives it on load from the events with `turn_no <= T`, and loads the open turn's own events into `World.SystemVisits` so later phases keep them.
The engine sets a bit only through `World.RecordVisit`, which also appends the event.
On save the store checks that the bits and the events agree and refuses the world if they do not, so a visit marked without an event fails loudly instead of being lost on the next load.
The default-order and report code that marks stars visited to spread scouts out works on worlds that are never saved.

`knowledge_species_contact` records the turn a species first met another, and how (`model.ContactSource`: sharing a sector at the end of a turn, or an enmity declared in combat) (#20).
It follows the visit pattern exactly: the key is `(game_id, species_id, contact_id)`, so a pair meets once, in one direction; `model.Species.Contact` is derived from the events on load; the engine sets a bit only through `World.RecordContact`; and the store refuses a world whose bits and events disagree.
There is no `world_species_contact`.
Alliances and enmities are the species' own declarations, not knowledge of others, and stay dated relations in `world_species_ally` and `world_species_enemy`.

`knowledge_alien_colony` and `knowledge_alien_ship` record the alien colonies and ships a species observed during a turn, holding only what the observation disclosed (#21).
`source` says how: `sector` for what the species saw at the end of the turn in a sector it occupied, recorded in `finish` right after it rebuilds the locations index, and `telescope` for a TELESCOPE order's results, recorded in post-arrival where the order rolls for each one.
A turn's colony and ship observations share one `seq`, so the turn report renders its "Aliens at" sections from them in the original order, and the report and `emdar.sightings` cannot disagree.
`knowledge_telescope_notice` records the notice a species gets when one of its ships detects an alien telescope: where it operated, not whose.
Unlike scans, these are not "latest wins": a read returns the observations of the turn asked for only, because what a species no longer sees is information too.
`alien_id` is kept for the gamemaster; a species scope shows it only once the species has met the alien.

`world_message` has a `turn_no` but is keyed by message number alone.
A message is written once, in the turn it was sent, and its number is never reused.
The messages known at turn T are the ones with `turn_no <= T`.
Who sent a message to whom is only in its turn's `MessageToSpecies` transaction, so `world_message` alone cannot say what a species received.

`knowledge_message_received` records each message a species received, keyed by `(game_id, species_id, turn_no, seq)` (#23).
`finish` records it when it delivers the message and prints the log text from the event, so the log and `emdar.messages` cannot disagree.
It holds the sender (`sender_id`, and `sender_name` as the log gives it) and the text delivered, which is empty when the C engine's message file was missing.
Like the alien observations, a read returns the messages of the turn asked for only, and a species scope shows `sender_id` only once the species has met the sender.
Messages a species sent are not recorded as events: they are its own MESSAGE orders.

Outside the world tables, the undated `species` row is the anchor that orders and world rows refer to.
SQLite cannot point a foreign key at a dated row, which is why the anchor table exists.

### Writing a turn: only what changed

A turn's rows are only what changed in it.
A planet nobody mines keeps its turn 0 row for the whole game.
A species' scalars change most turns (economic units), so `world_species` has a row for most turns.
The writer compares the world before and after the turn per key and inserts a row for each key whose value changed.

Ending something is never a delete and never an update of an older row:

- **Vector elements** (gases, tech levels, items) are a row per element.
  An element that becomes zero gets a row holding zero, such as a ship item with `quantity 0` or a gas slot with `gas 0, percent 0`.
  An element with no row in effect is zero.
- **Slots** (`world_nampla`, `world_ship`) follow the engine: it only appends positions and marks one it no longer uses with `pn 99`, so a destroyed ship is a new row with `pn 99`.
- **Relations** get a row with `is_active = 0` from the turn they stop holding.
  The turn a relation first held is its least `turn_no` with `is_active = 1` among released turns.

Turn 0 is setup: its rows are the full initial world, and every later turn writes only changes relative to it.

### The open turn, discarding and releasing

A game has at most one open turn (`idx_turn_open`, a unique index on `turn(game_id) WHERE released_at IS NULL`).
The open turn's world rows are working data: what setup builds during turn 0, and later the candidate of a turn run.
`emdar setup all` builds turn 0 in a private in-memory database with the same engine steps as `setup galaxy`, `templates` and `species`, and `DB.SaveSetup` then writes the species anchors, the fixed tables and turn 0's rows in one transaction (#1).
A setup that fails leaves the game as `game create` made it, and one that succeeds replaces any earlier setup of the open turn 0, removing species anchors it no longer has.

- **Discarding a candidate** (`DB.DiscardTurn`) deletes the open turn's rows from every world table that has a `turn_no` (`worldTurnTables`): `DELETE FROM <table> WHERE game_id = ? AND turn_no = ?`.
  Nothing else changes, because no earlier row was touched when the candidate was written.
  The as-of state at that turn falls back to the state as released.
  The run's record stays, with `turn_run.is_active = 0`.
  `TestMultiGameTemporalLifecycle` checks that the as-of state falls back to the released turn afterwards.
- **Releasing** (`DB.ReleaseTurn`) sets `turn.released_at`.
  From then on nothing writes to that turn's rows: the store refuses with `ErrTurnReleased`.
  This is a rule in Go code: the schema has no trigger for it.

Because a run of the open turn starts by discarding the previous candidate, anything written straight into the open turn's world rows is lost when the turn runs.
That is why gamemaster corrections are not world rows.

### Gamemaster corrections

A gamemaster's change to the game state is stored in `turn_correction`, apart from the world tables (#2).
A row sets one field of one species for one turn, with the fields `engine.UpdateSpecies` takes: the tech levels `mi ma ml gv ls bi`, banked economic units `eu`, the home planet's original economic base `hp`, and `govt-type`.

- **Adding** (`emdar correct species`) is allowed only for the open turn, and not for turn 0, which no run applies corrections to.
  Each new field is checked by applying it, after the turn's corrections already stored, to the world as released; one the engine refuses is not stored.
- **Applying.** `runFullTurn` discards the candidate, loads the world as of the open turn, applies the turn's active corrections in `id` order, and saves the world before it reads orders or runs a phase.
  Default orders and every phase therefore see the corrected state.
  The run records what changed as a `corrections` step in `turn_run_step`.
  A discard does not touch `turn_correction`, so every rerun applies the same corrections again.
- **Withdrawing** (`emdar correct withdraw`) sets `is_active = 0`; the row stays as a record.
  A candidate already run keeps the correction until the turn runs again.
- **Releasing** the turn freezes its corrections: they can no longer be added to or withdrawn, and they are the record of what the gamemaster changed and when.
  The corrected values are in the released world rows like any other change of that turn.

Running single phases (`emdar run <phase>`) works on the existing candidate and does not apply corrections; run the whole turn to apply them.

### Rules this builds on

Those rules are in `AGENTS.md` and the comments in `internal/db/schema.go`, and every schema change follows them:

- **Effective dating, not copies.** State that changes over a game's turns is dated rows keyed by `turn_no`, never a snapshot per turn.
- **No JSON columns.** A vector is a table with a row per element, and a bitfield is a table with a row per related pair.
  This is what lets each element be dated on its own.
- **No `CHECK` constraints.** The database holds keys, uniqueness and references, and valid values are the Go code's business.
- **Soft deletion** with `is_active = 0`.
- **IDs are never reused** (`AUTOINCREMENT`).

### Status

The store reads and writes a world: `internal/db/world.go` is the temporal-store adapter.
`DB.WorldStore(gameID, turnNo)` returns the engine's store (`store.Store`) for one game at one turn.
`LoadWorld` reads the state as of that turn, with one as-of query built from each table's key (`worldTable.asOfQuery`).
`IngestWorld` deletes the open turn's rows and writes them again as what differs from the state as of the turn before, and refuses a released turn (`ErrTurnReleased`).
It does not make `species` rows: every species of the world must already have one with its `species_no`.
The behaviour suite (`internal/engine/behaviour`) plays its games through this store on an in-memory database (`db.OpenMemory`).

Two things to know about what a turn writes:

- Setup leaves every planet's economic efficiency at zero and turn 1 sets it, so turn 1 has a `world_planet` row for every planet.
  From turn 2 a planet has a row only when it changed.
- The logs and the transactions belong to their turn, so a world loaded for a new turn has neither.
  The same holds for knowledge events.
  That is the close-the-turn step (fh#78); `engine.CloseTurn` does the same to a world in memory, and its result must never be saved back into the turn it was loaded from.

Games, species, stored orders, turn runs with their records, release and stored reports are all in place (`internal/db/games.go`, `world.go` and `cmd/emdar`).
Discarding a candidate is `deleteTurnRows`, which `DiscardTurn` and every save of the open turn call.

## Decision record: `turn_no` with `MAX(...)`, not `from_turn`/`end_turn`

**Status: decided and settled (2026-12-01, fh commit `30f73d1`, fh#62).
Do not reopen it.**

The owner asked for "effective dated tables with turns instead of whole world copies".
Both representations described above meet that request and give the same answers.
This section records why the schema uses the point form and why the choice is closed.

### Decision

Each dated row has one turn column, `turn_no`: the turn the fact took effect.
There is no `from_turn`, `end_turn`, `to_turn`, `valid_until` or `as_of_turn` column.
The row in effect at turn T is found with `MAX(turn_no) ... WHERE turn_no <= T` over the entity key, or an equivalent window-function form.
A row's end is implied by the next row for the same key.
Ending an entity is a new row (`is_active = 0`, `pn 99`, or a zero value), never an update.

### Alternatives considered

- **Interval rows, `from_turn` plus `end_turn`** (end `NULL` while current), read with `from_turn <= :as_of_turn AND (end_turn IS NULL OR :as_of_turn < end_turn)`.
  This was the first design sketched, and it was dropped for the reasons below.
- **Interval rows without an explicit end** (end inferred from the next row).
  This is the chosen design under another name.
- **A column named `as_of_turn` or `from_turn`** for the same single value.
  "As of" names the query's parameter, not a property of the row: a row is not "as of" a turn, it took effect in one.
  `turn_no` is also the key of `turn`, follows the `*_no` naming rule, and is the same name in dated, relation and one-turn tables.
  That shared name is what makes "every world table with a `turn_no`" one well-defined set for discard (`worldTurnTables`).
- **Whole-world copies per turn.** This was the design before the owner's request, and the request rejected it.

### Reasons

1. **Released turns are never written again.** With intervals, a change in the open turn has to set `end_turn` on the previous row, and that row usually belongs to a released turn.
   Every run, and every rerun of a run, would edit history that players have already been shown.
   With point rows a turn only inserts its own rows, so "nothing writes to a released turn" is a rule the writer cannot break by accident.
2. **Discarding a candidate is one delete per table.** With point rows a discard is `DELETE ... WHERE turn_no = :open`, and the released state is back exactly as it was.
   With intervals a discard also has to find and reopen every row the candidate closed (`UPDATE ... SET end_turn = NULL WHERE end_turn = :open`).
   If one table is missed, the history has a gap.
   Runs are expected to be discarded and rerun (fh#95), so this path is not rare.
3. **The cascade is safe.** Every dated table's `(game_id, turn_no)` cascades from `turn`.
   With an `end_turn` foreign key, deleting an open turn would either cascade into the released row it closed (deleting history) or need `SET NULL` to reopen it silently.
   Point rows have one turn reference with one obvious meaning.
4. **One source of truth, no interval invariants.** An interval table stores each boundary twice (the end of one row and the start of the next).
   That needs no-overlap and no-gap rules that SQLite cannot declare.
   The schema also forbids `CHECK` constraints, so triggers or application code would be the only guard.
   With point rows, the primary key `(entity..., turn_no)` is the whole integrity rule, and SQLite enforces it.
5. **The writer is simple.** Saving a turn is "insert a row for each key whose value changed", with no read-modify-write of older rows and no ordering between closing and inserting.
6. **The read cost is small and indexed.** The `MAX` subquery is a primary-key seek on `WITHOUT ROWID` tables, as checked with `EXPLAIN QUERY PLAN`.
   A whole world is a few thousand rows, and a turn writes only the part that changed.
   The query is wordier than a range test, and the remedy is one shared helper that builds it from the table's key (`worldTable.asOfQuery`), not a second column.
7. **It matches the rest of the schema.** The relation tables with `is_active`, and soft deletion, use the same "a later row supersedes an earlier one" rule.

### What this costs, accepted

- Reading "until when" a row held needs the next row (`LEAD(turn_no) OVER (PARTITION BY key ORDER BY turn_no)`) instead of a stored column.
  Historical reads compute it (fh#97, fh#103).
- An ended entity still takes a row that carries the entity's columns (a tombstone).
  The rows are small, and they are rare.
- The as-of query is verbose.
  Hide it behind one helper.

### What does not reopen this decision

- Saying the interval form "also works".
  It does, and both forms give the same answers.
  That was known when the decision was made and is not a reason to switch.
- Readability of the as-of query, or preference for `BETWEEN`-style reads.
  Use the shared helper.
- Performance worries without a measurement.
  If a measured read is too slow, add an index, a covering index, or a derived current-state cache that is rebuilt from the dated rows.
  Keep `turn_no` as the source of truth.
- Wanting an "end" in a query result.
  Derive it with `LEAD`.

Changing this representation would be a migration of every world table, a rewrite of the discard and release logic, and an owner decision.
Agents should not propose it.
