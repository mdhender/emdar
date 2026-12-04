# Growth play-test

A play-test that runs games for many turns with a simple growth strategy, to exercise the engine, the temporal database and `emdar script`.

```sh
python3 tools/growth/drive.py --new tmp/agent 15 alpha beta
tmp/emdar --db-path tmp/agent script --game alpha tools/growth/summary.star
```

`drive.py --new` rebuilds `tmp/agent/emdar.db` with two games, alpha and beta, and then runs 15 turns of each.
Without `--new` it carries on from the games' open turns.
It builds `tmp/emdar` first.

## Files

- `plan.star` is the strategy.
  It runs once per species, in that species' own scope, so it plans only with what the species knows: its colonies and ships, its recorded scans, the wormholes it has found, and the alien colonies it can see.
  It reads the world only through the `emdar` module and prints the species' plan for one turn as JSON.
- `drive.py` applies the plans each turn.
  It generates the default orders, runs `plan.star` for each species that has an orders file, stores the tech corrections with `emdar correct`, adds the plan's order lines to the engine's default orders, and submits, runs and releases the turn.
  For the ships the plan names in `replace` (the wormhole scout), it first drops the default orders' jump and scan.
  It reads nothing from the database or the reports itself.
- `summary.star` prints each species' colonies, their economy, and their haulers; pass `-- T` to read turn T.
- `beta-species.cfg` holds the beta game's species.

## Strategy

Each turn, for each species:

- every tech level rises by 1, through a gamemaster correction;
- the home planet adds shipyards up to 3, then builds TR1 scouts (up to 5) and haulers as large as manufacturing allows (MA/2 tons, up to TR12);
- the engine's default orders send the scouts to unvisited stars and keep loaded haulers shuttling between the home planet and their colony;
- the best scanned planets that nobody the species knows of has named become colonies: in the home sector the home planet develops them directly, elsewhere an idle hauler is loaded for them;
- idle haulers left over raise mining on existing colonies outside the home sector, best yield first;
- once the species has scanned a wormhole end, its first finished scout flies there and then goes through the wormhole every turn, back and forth, rescanning the system it arrives at.

A planet is a target when its life support penalty is at most 90% and a jump to it has at most a 15% mishap chance.
