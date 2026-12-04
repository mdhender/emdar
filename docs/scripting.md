# Scripting reference

`emdar script` runs a read-only [Starlark](https://github.com/google/starlark-go/blob/master/doc/spec.md) script against one game.
A script reads species, colonies, ships, star systems and scans through the predeclared `emdar` module, as of any turn, so it never has to parse reports or query the database.
It cannot change the game: orders, corrections and turn runs stay with the other `emdar` commands.

## Running a script

```sh
emdar script --game ID_OR_NAME [--species N] FILE.star [-- ARG ...]
```

- `--game` names the game.
- `--species N` runs the script in species N's scope; without it the script runs in the gamemaster scope.
- `ARG`s after `--` are the script's `emdar.args`.

What the script `print`s goes to standard output.
An error, including `fail(...)`, stops the script, and the command exits non-zero with a Starlark backtrace.

## Language and sandbox

Scripts are Starlark with top-level `if` and `for`, `while`, recursion, global reassignment and `set` enabled.
There is no file, network, clock or randomness access, and `load()` is disabled.
The predeclared names are `emdar`, `math` and `json` (Starlark's deterministic `math` and `json` modules).
A script may take at most 100,000,000 execution steps; the count is deterministic, so a runaway script fails the same way every time.

## Turns and `as_of`

Every query takes an optional `as_of` turn and reads the world as it stood after that turn ran.
Turn 0 is the world after setup.
The world as of turn T is what players see in their turn T reports and what the orders for turn T+1 are written against.

Without `as_of`, a query reads the last released turn, or the open turn when no turn is released yet (as `emdar view` does).
The gamemaster may read any turn up to the open turn, including an unreleased candidate.
A species may read released turns only.

`as_of` returns the world as of that turn, not a history of scans.
The database records which systems each species has visited, not when it last scanned them, so `emdar.scan(..., as_of = T)` shows the planets as they were at turn T.
Use an earlier `as_of` to see a system as it was earlier.

## Scope

| Scope | Flag | Sees |
| --- | --- | --- |
| Gamemaster | none | every species, colony, ship and system |
| Species N | `--species N` | species N, its own colonies and ships, every system's position and star, and the planets of systems it has visited |

Asking for another species in a species scope, or scanning a system the species has not visited, is an error.

## Values

Queries return Starlark structs (immutable, read with dot notation), lists and dicts.
Numbers are exact integers.
Values the game stores in hundredths stay in hundredths: `gravity` 105 is 1.05 g and `mining_difficulty` 204 is MD 2.04.
Bases are in tenths, as the game stores them: `mi_base` 1058 is a mining base of 105.8.
`items` and `cargo` are dicts from item abbreviation (`"CU"`, `"IU"`, `"AU"`, ...) to quantity, with only non-zero quantities.

## The `emdar` module

### `emdar.game`

The game: `id`, `name`, `seed`, `open_turn` and `released_turn` (`None` when there is none).

### `emdar.scope`

The species number the script runs as, or `None` in the gamemaster scope.

### `emdar.args`

A tuple of the strings given after `--`.

### `emdar.turns()`

A list of `struct(turn, released)` for every turn the scope may read, from 0.

### `emdar.species(no = None, as_of = None)`

With `no`, that species; otherwise a list of every species the scope sees.
A species has:

- `no`, `name`, `govt_name`, `govt_type`;
- `home`: `struct(name, x, y, z, pn)` of the home planet;
- `tech` and `knowledge`: `struct(mi, ma, ml, gv, ls, bi)` of tech levels and tech knowledge;
- `required_gas`: `struct(gas, min, max)`, plus `neutral_gases` and `poison_gases` as lists of gas symbols;
- `econ_units` (banked), `fleet_cost`, `fleet_percent_cost` (in hundredths of a percent);
- `colonies` and `ships`: how many named planets and ships it has.

### `emdar.colonies(species = None, as_of = None)`

The named planets of a species, or of every species the scope sees, home planet first.
A colony has:

- `species`, `name`, `x`, `y`, `z`, `pn`;
- `kind`: `"home"`, `"mining"`, `"resort"`, `"colony"` (populated) or `"planet"` (named but not populated); `populated` and `disbanded` as booleans;
- `shipyards`, `mi_base`, `ma_base`, `pop_units`, `siege_eff`, `hidden`;
- `ius_needed`, `aus_needed`, `auto_ius`, `auto_aus`, `ius_to_install`, `aus_to_install`;
- `items`: the planet's inventory;
- `economy`: for a populated planet, its production for the next turn as the turn report works it out, otherwise `None`.

`economy` has `lsn`, `penalty` (percent), `raw_materials`, `capacity`, `carried_rm`, `available`, `surplus`, `maintenance`, `spendable` and `colony_eus` (what a mining or resort colony generates for the species).
The home planet may also spend the species' banked `econ_units`.

### `emdar.ships(species = None, as_of = None)`

The ships of a species, or of every species the scope sees.
A ship has:

- `species`, `name`, `designation` (as orders name it, such as `"TR10 Hauler"`);
- `ship_class` (`"TR"`, `"BA"`, `"ES"`, ...), `tonnage`, `sublight`, `starbase`;
- `x`, `y`, `z`, `pn` (0 in deep space);
- `status`: `"under construction"`, `"on surface"`, `"in orbit"`, `"deep space"`, `"jumped in combat"` or `"forced jump"`;
- `age`, `remaining_cost`, `just_jumped`;
- `cargo` and `cargo_room` (units of cargo it can still take);
- `loading_point` and `unloading_point`: the colony names a transport loads at and unloads at, or `None`;
- `dest`: `struct(x, y, z)` of its destination, or `None`.

### `emdar.systems(as_of = None)`

Every star system: `x`, `y`, `z`, `star` (type, color and size, such as `"dG6"`), `planets` (how many), `home_system` and `wormhole` (`struct(x, y, z)` of the other end, or `None`).
In the gamemaster scope `visited_by` lists the numbers of the species that have visited it; in a species scope `visited` says whether that species has, and the wormhole shows only once it has.

### `emdar.scan(x, y, z, species = None, as_of = None)`

The planets of the system at `x y z`: `struct(x, y, z, star, planets)`.
Each planet has `pn`, `diameter`, `gravity`, `temperature_class`, `pressure_class`, `mining_difficulty`, `econ_efficiency`, `gases` (a list of `struct(gas, percent)`), `lsn` and `named`.
`lsn` is the life support the species needs on the planet; it is `None` in the gamemaster scope when no `species` is given.
`named` lists `struct(species, name, kind)` for the named planets there that the scope may see.

### `emdar.scans(species = None, as_of = None)`

The scan of every system the species has visited, as `emdar.scan` returns them.
In the gamemaster scope without `species`, every system, without `lsn`.

## Example

```python
# Planets a species has seen, best mining prospects first: the script's
# own species under --species, species 1 for the gamemaster.
no = emdar.scope or 1
sp = emdar.species(no)
found = []
for s in emdar.scans(no):
    for p in s.planets:
        if p.named or p.lsn >= sp.tech.ls:
            continue
        dx, dy, dz = s.x - sp.home.x, s.y - sp.home.y, s.z - sp.home.z
        d2 = dx * dx + dy * dy + dz * dz
        found.append((p.mining_difficulty, p.lsn, d2, s.x, s.y, s.z, p.pn))
for f in sorted(found)[:5]:
    print("MD %d LSN %d dist^2 %d at %d %d %d #%d" % f)
```
