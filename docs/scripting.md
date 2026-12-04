# Scripting emdar

`emdar script` runs a [Starlark](https://github.com/google/starlark-go/blob/master/doc/spec.md) script against one game.
The script reads species, colonies, ships, star systems, scans and event logs through the predeclared `emdar` module, as of any turn.
It never parses turn reports or queries `emdar.db`, and it cannot change the game.

This document has four parts:

- [Tutorial](#tutorial-your-first-scripts): write your first scripts against a new game, step by step.
- [How-to guides](#how-to-guides): recipes for common jobs, such as finding colony targets or feeding a plan to another program.
- [Reference](#reference): the command, the sandbox, and every member of the `emdar` module.
- [Explanation](#explanation): why the interface is read-only, what `as_of` means, and how scopes work.

## Tutorial: your first scripts

In this tutorial we will set up a small game, play one turn, and write scripts that read it: the game, its species, a home planet's economy, the same planet across turns, and a star system's planets.
At the end we will run a script as one of the species and watch the game keep the other species' data from it.

The commands run from the repository root, and everything we make goes under `tmp/tutorial`.

### Set up a game

Create a database, a game, and turn 0, then play turn 1 with the engine's default orders:

```sh
mkdir -p tmp/tutorial
go run ./cmd/emdar --db-path tmp/tutorial db create
go run ./cmd/emdar --db-path tmp/tutorial game create --name demo --seed 1001
go run ./cmd/emdar --db-path tmp/tutorial setup all --game demo --config testdata/behaviour/species.cfg --release
go run ./cmd/emdar --db-path tmp/tutorial run turn --game demo --default-orders --release
```

The last command ends with:

```text
emdar: game 1 (demo): ran and released turn 1 (run 1, turn 2 is now open)
```

### Run a first script

Save this as `tmp/tutorial/first.star`:

```python
print("Game", emdar.game.name, "- last released turn", emdar.game.released_turn)
```

Run it:

```sh
go run ./cmd/emdar --db-path tmp/tutorial script --game demo tmp/tutorial/first.star
```

```text
Game demo - last released turn 1
```

Whatever a script prints is its output.

### List the species

Save this as `tmp/tutorial/species.star`:

```python
for sp in emdar.species():
    print(sp.no, sp.name, "home", sp.home.name, "MI", sp.tech.mi, "LS", sp.tech.ls)
```

Run it the same way, with `species.star` in place of `first.star`:

```text
1 Alderaan home Optimus MI 10 LS 1
2 Bantustan home The Nest MI 10 LS 4
3 Charabon home Nexus Eleven MI 10 LS 1
4 Doop'ov-aci home Baar'u'bomba MI 10 LS 12
```

Each species is a struct: we read its fields with a dot, and `sp.tech` is a struct of its own.

### Look at a home planet

Save this as `tmp/tutorial/home.star`:

```python
home = emdar.colonies(1)[0]
print(home.name, home.kind, "at", home.x, home.y, home.z, "planet", home.pn)
print("spendable this turn:", home.economy.spendable)
```

```text
Optimus home at 16 9 14 planet 3
spendable this turn: 518
```

`emdar.colonies(1)` lists species 1's named planets, home planet first.
`economy` holds the production figures the turn report prints for the planet.

### Go back in time

Every query takes an `as_of` turn.
Save this as `tmp/tutorial/released.star`:

```python
for t in emdar.turns():
    if t.released:
        home = emdar.colonies(1, as_of = t.turn)[0]
        print("turn", t.turn, "spendable", home.economy.spendable)
```

```text
turn 0 spendable 0
turn 1 spendable 518
```

As of turn 0, just after setup, the home planet's economic efficiency is still 0, so it shows nothing to spend.

### Scan a star system

Save this as `tmp/tutorial/scan.star`:

```python
sp = emdar.species(1)
scan = emdar.scan(sp.home.x, sp.home.y, sp.home.z, species = 1)
print("star", scan.star)
for p in scan.planets:
    print("planet", p.pn, "MD", p.mining_difficulty, "LSN", p.lsn, [n.name for n in p.named])
```

```text
star gG9
planet 1 MD 60 LSN 36 []
planet 2 MD 38 LSN 27 []
planet 3 MD 204 LSN 0 ["Optimus"]
planet 4 MD 106 LSN 24 []
planet 5 MD 439 LSN 30 []
planet 6 MD 82 LSN 51 []
planet 7 MD 226 LSN 30 []
```

Mining difficulty is in hundredths: 204 is MD 2.04.
LSN is the life support species 1 would need on each planet.

### Run as a species

So far our scripts ran as the gamemaster and could see everything.
Run `species.star` as species 2:

```sh
go run ./cmd/emdar --db-path tmp/tutorial script --game demo --species 2 tmp/tutorial/species.star
```

```text
2 Bantustan home The Nest MI 10 LS 4
```

Only Bantustan is listed.
Now run `home.star` as species 2: it asks for species 1's colonies, and the script stops with an error.

```text
Error in emdar.colonies: emdar.colonies: species 1 is not visible to species 2
```

Save this as `tmp/tutorial/own.star`, which asks for no species by number:

```python
sp = emdar.species()[0]
home = emdar.colonies(sp.no)[0]
print("I am", sp.name, "and", home.name, "can spend", home.economy.spendable)
```

Run it as species 2:

```text
I am Bantustan and The Nest can spend 533
```

We have read a game's species, colonies, scans and history from scripts, and seen a species scope keep other species out.
The [how-to guides](#how-to-guides) build on this, and the [reference](#reference) lists everything a script can read.

## How-to guides

Each guide assumes a game with released turns and the gamemaster scope unless it says otherwise.

### Find colony targets a species has scanned

List the planets a species has seen that nobody has named and where its life support is enough, easiest mining first:

```python
no = emdar.scope or 1  # the script's species, or species 1 for the gamemaster
sp = emdar.species(no)
found = []
for s in emdar.scans(no):
    for p in s.planets:
        if p.named or p.lsn >= sp.tech.ls:
            continue
        dx, dy, dz = s.x - sp.home.x, s.y - sp.home.y, s.z - sp.home.z
        found.append((p.mining_difficulty, p.lsn, dx * dx + dy * dy + dz * dz, s.x, s.y, s.z, p.pn))
for f in sorted(found)[:5]:
    print("MD %d LSN %d dist^2 %d at %d %d %d #%d" % f)
```

Run as the gamemaster, `p.named` lists every species' named planets; run as a species, only its own.

### Follow a value across turns

Loop over `emdar.turns()` and pass each turn as `as_of`:

```python
for t in emdar.turns():
    seen = [s for s in emdar.systems(as_of = t.turn) if 3 in s.visited_by]
    print("turn", t.turn, "species 3 has visited", len(seen), "systems")
```

In the gamemaster scope `emdar.turns()` includes the open turn; skip turns where `t.released` is false to read released turns only.

### Pass arguments to a script

Put them after `--`; the script gets them as strings in `emdar.args`:

```sh
go run ./cmd/emdar --db-path tmp/tutorial script --game demo args.star -- 4
```

```python
if len(emdar.args) != 1:
    fail("usage: emdar script --game G args.star -- SPECIES")
no = int(emdar.args[0])
```

`fail` stops the script, and `emdar script` exits non-zero with the message.

### Hand results to another program

Print one JSON document with `json.encode` and read the command's standard output:

```python
print(json.encode({"species": no, "ships": [s.designation for s in emdar.ships(no)],
                   "colonies": [c.name for c in emdar.colonies(no)]}))
```

```text
{"colonies":["Baar'u'bomba"],"ships":[],"species":4}
```

`tools/growth/plan.star` works this way: it prints a turn's plan as JSON, and `tools/growth/drive.py` turns the plan into orders and corrections.

### Write order lines that name ships and planets

Use the names the game uses in orders:

- a ship's `designation`, such as `TR10 Hauler12`, for `Develop`, `Jump` and the other ship orders;
- a colony's `name` after `PL`;
- a planet's coordinates and `pn` for `Name x y z pn PL name`.

```python
for s in emdar.ships(1):
    if s.ship_class == "TR" and s.tonnage > 1 and s.loading_point == None and len(s.cargo) == 0:
        print("idle hauler:", s.designation, "room", s.cargo_room)
```

### Check a game in a test

Make every check call `fail`, and run the script with `emdar script`: the command fails exactly when a check does.
`cmd/emdar/script_test.go` checks a game this way.

## Reference

### Command

```sh
emdar script --game ID_OR_NAME [--species N] FILE.star [-- ARG ...]
```

| Flag | Meaning |
| --- | --- |
| `--game` | The game, by ID or name. Required. |
| `--species N` | Run in species N's scope. Without it, the script runs in the gamemaster scope. |
| `ARG ...` | Strings after `--`, given to the script as `emdar.args`. |

What the script prints goes to standard output.
An error, including `fail(...)`, stops the script, and the command exits with status 1 and a Starlark backtrace on standard error.

### Language and sandbox

| Property | Value |
| --- | --- |
| Language | Starlark, with top-level `if` and `for`, `while`, recursion, global reassignment and `set` enabled |
| Predeclared names | `emdar`, `math`, `json` (Starlark's `math` and `json` modules) |
| `load()` | Disabled |
| File, network, clock, randomness | None |
| Step limit | 100,000,000 execution steps |

Starlark's `%` formatting has no width or alignment flags, and there is no `**` operator.
`class` is a reserved word, so ships have `ship_class`.

### Turns and `as_of`

| Scope | `as_of` may be | Default `as_of` |
| --- | --- | --- |
| Gamemaster | 0 to the open turn | the last released turn, else the open turn |
| Species | 0 to the last released turn | the last released turn |

`as_of` T reads the world as it stood after turn T ran; turn 0 is the world after setup.

### Scopes

| Scope | Species | Colonies and ships | Systems | Scans | Logs |
| --- | --- | --- | --- | --- | --- |
| Gamemaster | all | all | all, with `visited_by` | any system | any species |
| Species N | N only | N's only | all, with `visited` | systems N has scanned | N's only |

Asking for another species in a species scope, or scanning a system the species has not scanned, is an error.

### Values

Queries return structs (immutable; read with `.field`), lists, and dicts.

| Kind | Unit |
| --- | --- |
| `gravity`, `mining_difficulty` | hundredths: 105 is 1.05 g, 204 is MD 2.04 |
| `mi_base`, `ma_base`, `hp_original_base` | tenths: 1058 is a base of 105.8 |
| `fleet_percent_cost` | hundredths of a percent |
| `penalty`, `econ_efficiency`, gas `percent` | percent |
| `items`, `cargo` | dict of item abbreviation (`"CU"`, `"IU"`, `"AU"`, ...) to quantity; only non-zero quantities |

### `emdar.game`

| Field | Value |
| --- | --- |
| `id` | game ID |
| `name` | game name |
| `seed` | game seed, or `None` in a species scope |
| `open_turn` | the open turn, or `None` |
| `released_turn` | the last released turn, or `None` |

### `emdar.scope`

The species number the script runs as, or `None` in the gamemaster scope.

### `emdar.args`

A tuple of the strings given after `--`.

### `emdar.turns()`

A list of `struct(turn, released)` for every turn the scope may read, from turn 0.

### `emdar.species(no = None, as_of = None)`

With `no`, that species; without it, a list of every species the scope sees.

| Field | Value |
| --- | --- |
| `no` | species number |
| `name`, `govt_name`, `govt_type` | names |
| `home` | `struct(name, x, y, z, pn)` of the home planet |
| `tech` | `struct(mi, ma, ml, gv, ls, bi)` of tech levels |
| `knowledge` | `struct(mi, ma, ml, gv, ls, bi)` of tech knowledge |
| `required_gas` | `struct(gas, min, max)` |
| `neutral_gases`, `poison_gases` | lists of gas symbols |
| `econ_units` | banked economic units |
| `hp_original_base` | original home planet economic base when recovering from bombardment, else 0 |
| `auto_orders` | boolean: whether automatic orders are enabled |
| `fleet_cost` | fleet maintenance cost |
| `fleet_percent_cost` | fleet maintenance cost as a share of production |
| `colonies`, `ships` | how many named planets and ships it has |
| `contacts` | list of `struct(no, name, met_turn)` for the species it has met (`<= as_of`), with the turn they first met |
| `allies`, `enemies` | lists of `struct(no, name)` for met allies and met enemies |

`contacts`, and through them which allies and enemies are listed, come from the species' contact events (`knowledge_species_contact`) in every scope.

### `emdar.colonies(species = None, as_of = None)`

The named planets of a species, home planet first; without `species`, those of every species the scope sees.

| Field | Value |
| --- | --- |
| `species`, `name`, `x`, `y`, `z`, `pn` | owner, name and location |
| `kind` | `"home"`, `"mining"`, `"resort"`, `"colony"` (populated) or `"planet"` (named, not populated) |
| `populated`, `disbanded`, `hidden` | booleans |
| `shipyards`, `mi_base`, `ma_base`, `pop_units`, `siege_eff`, `ambush` | as the game stores them (`ambush` is EUs committed to ambush preparations) |
| `ius_needed`, `aus_needed`, `auto_ius`, `auto_aus`, `ius_to_install`, `aus_to_install` | units awaited, loaded and being installed |
| `items` | inventory |
| `economy` | the planet's production for the next turn, or `None` when it is not populated |

`economy` holds the figures the turn report prints:

| Field | Value |
| --- | --- |
| `lsn` | life support needed |
| `penalty` | production penalty from life support, in percent |
| `raw_materials` | raw material units mined |
| `capacity` | production capacity |
| `carried_rm` | raw material units carried over |
| `available` | the lesser of raw materials (with those carried over) and capacity |
| `surplus` | raw material units left over |
| `maintenance` | fleet maintenance taken from `available` |
| `spendable` | `available` less `maintenance` |
| `colony_eus` | economic units a mining or resort colony generates; 0 for other planets |

The home planet may also spend the species' banked `econ_units`.

### `emdar.ships(species = None, as_of = None)`

The ships of a species; without `species`, those of every species the scope sees.

| Field | Value |
| --- | --- |
| `species`, `name` | owner and name |
| `designation` | the ship as orders name it, such as `"TR10 Hauler"` |
| `ship_class` | `"TR"`, `"BA"`, `"ES"`, ... |
| `tonnage` | tonnage in units of 10,000 tons |
| `sublight`, `starbase` | booleans |
| `x`, `y`, `z`, `pn` | location; `pn` is 0 in deep space; all four are `None` in a species scope when `status` is `"jumped in combat"` or `"forced jump"` |
| `status` | `"under construction"`, `"on surface"`, `"in orbit"`, `"deep space"`, `"jumped in combat"` or `"forced jump"` |
| `age`, `remaining_cost` | as the game stores them |
| `cargo` | cargo carried |
| `cargo_room` | units of cargo it can still take |
| `loading_point`, `unloading_point` | colony names a transport loads and unloads at, or `None` |
| `dest` | `struct(x, y, z)` of its destination, or `None` |

### `emdar.systems(as_of = None, species = None)`

Every star system.
In the gamemaster scope, `species = N` returns the systems as species N sees them, with the species-scope fields below.

| Field | Value |
| --- | --- |
| `x`, `y`, `z` | location |
| `star` | type, color and size, such as `"dG6"` |
| `planets` | how many planets; in a species scope, `None` until the species has scanned the system |
| `home_system` | boolean, or `None` in a species scope |
| `wormhole` | `struct(x, y, z)` of the other end, or `None`; in a species scope, `None` until scanned, `struct(x = None, y = None, z = None)` once scanned, and real coordinates once traversed |
| `visited_by` | gamemaster scope: list of the species numbers that have visited; species scope: `None` |
| `visited` | species scope: whether the species has visited; gamemaster scope: `None` |
| `visited_turn` | species scope: the turn (`<= as_of`) of the species' first visit, or `None` if it has not visited; gamemaster scope: `None` |

In a species scope, `visited` and `visited_turn` come from the species' visit events (`knowledge_system_visit`).

### `emdar.scan(x, y, z, species = None, as_of = None, observed = False)`

The system at `x y z`: `struct(x, y, z, star, scanned_turn, planets)`.
In a species scope, `species` defaults to the script's species, `scanned_turn` is the turn (`<= as_of`) when that species last scanned the system, and physical planet fields come from the exact observation recorded at that scan (even if later phases on the same turn mutated the planet).
`named` and `econ_efficiency` are joined from the species' own `as_of` colony state, so colonizing a previously scanned planet reports its current `named` entry and `econ_efficiency` without altering the earlier scan's physical attributes.
In the gamemaster scope, `planets` come from `as_of`, and `scanned_turn` is the turn the given `species` last scanned the system (or `None` if no species is given or it has not scanned the system).
With `observed = True` and a `species`, the gamemaster reads that species' recorded scan exactly as its own scope does, which is an error if the species has not scanned the system.
`observed` has no effect in a species scope, where scans are always the recorded ones.
`scanned_turn`, in every scope, comes from the species' scan events (the `knowledge_*` tables).

| Planet field | Value |
| --- | --- |
| `pn` | planet number |
| `diameter`, `gravity`, `temperature_class`, `pressure_class` | physical data |
| `mining_difficulty` | mining difficulty |
| `econ_efficiency` | economic efficiency; in a species scope, `None` unless the species has a populated colony on the planet |
| `gases` | list of `struct(gas, percent)` |
| `lsn` | life support the species needs there; `None` when there is no species |
| `named` | list of `struct(species, name, kind)` of the named planets there the scope may see |

### `emdar.scans(species = None, as_of = None, observed = False)`

The scans of every system the species has scanned, as `emdar.scan` returns them, `observed` included.
In the gamemaster scope without `species`: every system, without `lsn`.

### `emdar.log(species = None, as_of = None)`

The species' event log for the turn, as a string (empty when the species had no events that turn).
In a species scope, `species` defaults to the script's species.
In the gamemaster scope, `species` is required.

### `emdar.sightings(species = None, as_of = None)`

The alien colonies and ships a species saw at the end of turn `as_of` in the sectors it occupied, as a list of `struct(x, y, z, colonies, ships)`: its report's "Aliens at" sections.
They come from the species' sighting events (`knowledge_alien_colony` and `knowledge_alien_ship`) of that turn only, so a later turn's call does not repeat them.
Sectors with no visible alien colonies or ships are omitted.
In a species scope, `species` defaults to the script's species.
In the gamemaster scope, `species` is required.

Each entry in `colonies` is a visible populated alien colony (hidden colonies are omitted unless the viewing species has a populated colony on the same planet):

| Field | Value |
| --- | --- |
| `species`, `species_name` | alien species number and name; in a species scope, `species` is `None` until the species has met the alien (as of `as_of`) |
| `name`, `pn` | colony name and planet number |
| `kind` | `"home"`, `"mining"`, `"resort"`, `"colony"` or `"planet"` |
| `econ_base` | rounded approximate economic base in whole units, or 0 |
| `pds`, `shipyards` | planetary defense units and shipyards, or `None` unless sharing the planet |
| `hidden` | boolean: whether the colony is actively hiding; `None` from `emdar.telescope` |

Each entry in `ships` is a visible alien ship (`"on surface"` and `"under construction"` ships are omitted unless the viewing species has a populated colony on the same planet):

| Field | Value |
| --- | --- |
| `species`, `species_name` | alien species number and name; in a species scope, `species` is `None` until the species has met the alien; when `distorted` is true, `species` is the distorted number and `species_name` is `None` |
| `distorted` | boolean: whether field distorters mask the ship's identity |
| `name` | ship name, or `None` when `distorted` is true |
| `designation` | ship designation as seen by the viewer (e.g. `"TR4 ???"` when distorted) |
| `ship_class`, `tonnage`, `starbase` | class abbreviation, tonnage and starbase flag |
| `sublight` | boolean, or `None` when `distorted` is true |
| `pn` | planet number (`0` in deep space), or `None` when `status` is `"jumped in combat"` or `"forced jump"` |
| `status` | `"under construction"`, `"on surface"`, `"in orbit"`, `"deep space"`, `"jumped in combat"` or `"forced jump"` |
| `age` | ship age, or `None` when `distorted` is true or `status` is `"under construction"` |
| `gts` | from `emdar.telescope`, the gravitic telescope units seen on a starbase; otherwise `None` |

### `emdar.telescope(species = None, as_of = None)`

What the species' TELESCOPE orders observed during turn `as_of`, in the same shape as `emdar.sightings`, grouped by the sector observed.
The values are the ones the order printed, captured when it ran: each colony and ship passed a random roll, so they cannot be worked out again later.
A telescope colony's `kind` is never `"planet"`, and its `pds`, `shipyards` and `hidden` are `None`; a telescope never sees ships that are fully field-distorted, landed or under construction.
`species` works as in `emdar.sightings`.

### `emdar.telescope_notices(species = None, as_of = None)`

The notices the species was given during turn `as_of` that one of its ships detected an alien gravitic telescope: a list of `struct(ship, x, y, z)`, where `ship` is the ship's name as the notice gives it and `x y z` is where the telescope operated.
A notice does not say whose telescope it was.
`species` works as in `emdar.sightings`.

### `emdar.messages(species = None, as_of = None)`

The messages the species received during turn `as_of`, in the order its log shows them: a list of `struct(sender, sender_name, text)`.

| Field | Value |
| --- | --- |
| `sender`, `sender_name` | the sending species' number and name; in a species scope, `sender` is `None` until the species has met the sender (as of `as_of`) |
| `text` | the message as delivered, or `""` when its text was lost (the C engine skipped a missing message file) |

Messages the species sent are its own MESSAGE orders and are not listed.
`species` works as in `emdar.sightings`.

## Explanation

### Why scripts instead of reports and SQL

Turn reports are written for players to read.
A program that scrapes them breaks when a heading moves, and a report shows only what happened that turn: a scan from turn 3 is not in the turn 9 report.
The database has the whole history but stores it in effective-dated rows (see [temporal-data.md](temporal-data.md)), which every query has to resolve with `MAX(turn_no) <= :turn`.
`emdar script` loads the world as the engine sees it and hands a script plain values, so an agent or a gamemaster can ask "what does species 4 know, as of turn 9?" in a few lines.

### Why read-only

Changing a game goes through orders, corrections and turn runs, which check what they are given and record what happened.
A script that wrote to the world would bypass all of that.
So scripts read and print, and other commands act on what they print: `tools/growth` plans in Starlark and submits through `emdar orders` and `emdar correct`.

### What `as_of` gives you

`as_of` T is the world after turn T: the state the players' turn T reports describe and their turn T+1 orders are written against.
In the gamemaster scope, every query reflects the true world as of turn T.
In a species scope, the species' own state reflects turn T, while `emdar.scan` and `emdar.scans` return planet data from the turn (`scanned_turn <= T`) when the species last scanned each system.
If a mined planet's mining difficulty rises after turn 3 and the species has not re-scanned it since turn 3, a scan as of turn 9 still returns the turn 3 planet data with `scanned_turn == 3`.

### Why scopes, and why species read released turns only

The same interface serves the gamemaster and the players' agents.
The gamemaster scope sees everything, including a candidate run of the open turn that has not been released.
A species scope sees what that species is entitled to: its own species, colonies and ships, the star list every player has, and the planets of systems it has scanned.
A candidate turn may still be discarded and rerun, so a species may not read it.

A species scope cannot see more than that, because it never loads the game's world.
`emdar script --species N` gives the host only a reader with two things: the species' own view of a turn, and its knowledge events.
The view (`model.World.SpeciesView`) is a copy holding what the species' turn report and its own orders show it:

- its own species row, without its starting tech levels, tech experience points or the engine's scratch fields;
- its own colonies and ships; a ship that jumped in combat or was forced to jump has no known location;
- the current planet of its home planet and of each populated colony, whose efficiency and mining difficulty its report prints;
- the star list, with each system's coordinates and star only;
- its own event log, which also shows the messages it received.

Everything else a species knows comes from its knowledge events: scans, wormholes, visits, contacts, sightings, telescope results and received messages.
The names of species it has met come with its contact events.

### Why Starlark

Starlark is a small dialect of Python built to be embedded.
It has no I/O, clock or randomness unless the host provides them, and its step count is deterministic, so the same script against the same game prints the same result every time, and a runaway loop fails the same way every time.
The `fh` engine went through the same choice and moved its scripting from GopherLua to Starlark for these reasons.

### Why numbers stay in game units

The game stores gravity and mining difficulty in hundredths and bases in tenths, and computes with those integers.
Scripts get the same integers, so a script that copies an engine formula gets the engine's answer, with no rounding from floats.
