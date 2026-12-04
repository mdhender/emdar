#!/usr/bin/env python3
"""Play-test: run emdar games for N turns with the growth plan from plan.star.

usage: tools/growth/drive.py [--new] DBDIR TURNS GAME [GAME ...]

--new rebuilds DBDIR/emdar.db from scratch with two games: alpha (seed
1001, testdata/behaviour/species.cfg) and beta (seed 2002,
tools/growth/beta-species.cfg), both set up and on turn 1. DBDIR belongs
under tmp/.

Each turn, for each game, the driver generates the default orders, one
file per species, and runs plan.star (an emdar script, the only reader of
game state) in each species' own scope to print that species' plan; it
stores the plan's tech corrections, adds
its order lines to the engine's default orders (after dropping the default
jump and scan of the ships it replaces), submits them, and runs and releases
the turn. The orders submitted are kept in DBDIR/orders/GAME/tNN.
"""
import json, os, re, shutil, subprocess, sys

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.abspath(os.path.join(HERE, "..", ".."))
EMDAR = os.path.join(ROOT, "tmp", "emdar")
PLAN = os.path.join(HERE, "plan.star")
GAMES = {
    "alpha": (1001, os.path.join(ROOT, "testdata", "behaviour", "species.cfg")),
    "beta": (2002, os.path.join(HERE, "beta-species.cfg")),
}


def emdar(db, *args):
    r = subprocess.run([EMDAR, "--db-path", db, *map(str, args)], cwd=ROOT, capture_output=True, text=True)
    if r.returncode != 0:
        sys.exit(f"emdar {' '.join(map(str, args))}:\n{r.stderr.strip()}")
    return r.stdout


def rebuild(db):
    path = os.path.join(ROOT, db)
    os.makedirs(path, exist_ok=True)
    for name in os.listdir(path):
        if name.startswith("emdar.db"):
            os.remove(os.path.join(path, name))
    shutil.rmtree(os.path.join(path, "orders"), ignore_errors=True)
    print(emdar(db, "db", "create").strip())
    for name, (seed, cfg) in GAMES.items():
        emdar(db, "game", "create", "--name", name, "--seed", seed)
        print(emdar(db, "setup", "all", "--game", name, "--config", cfg, "--release").strip())


def insert_after(lines, pattern, extra):
    for i, line in enumerate(lines):
        if re.match(pattern, line):
            return lines[:i + 1] + extra + lines[i + 1:]
    raise ValueError(f"no line matching {pattern!r}")


def drop_ship_orders(lines, ship):
    """Drop the default orders' Jump (with its comment lines) and Scan for ship."""
    jump = re.compile(r"^\s*Jump\s+" + re.escape(ship) + r"\s*,", re.I)
    scan = re.compile(r"^\s*Scan\s+" + re.escape(ship) + r"\s*$", re.I)
    out, skipping = [], False
    for line in lines:
        if skipping and re.match(r"^\s*;", line):
            continue
        skipping = False
        if jump.match(line):
            skipping = True
            continue
        if scan.match(line):
            continue
        out.append(line)
    return out


def run_turn(db, game):
    work = os.path.join(ROOT, db, "orders", game, "next")
    shutil.rmtree(work, ignore_errors=True)
    os.makedirs(work)
    emdar(db, "orders", "generate", "--game", game, "--out", work)
    numbers = sorted(int(m.group(1)) for f in os.listdir(work) if (m := re.fullmatch(r"sp(\d+)\.ord", f)))
    plans = [json.loads(emdar(db, "script", "--game", game, "--species", no, PLAN)) for no in numbers]
    turn = plans[0]["turn"]
    species = [sp for p in plans for sp in p["species"]]
    odir = os.path.join(ROOT, db, "orders", game, f"t{turn:02d}")
    shutil.rmtree(odir, ignore_errors=True)
    os.rename(work, odir)
    for sp in species:
        emdar(db, "correct", "species", "--game", game, "--species", sp["no"], *sp["corrections"])
    for sp in species:
        path = os.path.join(odir, f"sp{sp['no']:02d}.ord")
        lines = open(path).read().splitlines()
        for ship in sp["replace"]:
            lines = drop_ship_orders(lines, ship)
        if sp["jump"]:
            lines = insert_after(lines, r"^START JUMPS", sp["jump"])
        if sp["post"]:
            lines = insert_after(lines, r"^START POST-ARRIVAL", sp["post"])
        if sp["pre"]:
            lines = insert_after(lines, r"^START PRE-DEPARTURE", sp["pre"])
        if sp["prod"]:
            lines = insert_after(lines, r"^\s*PRODUCTION PL " + re.escape(sp["home"]) + r"\s*$", sp["prod"])
        open(path, "w").write("\n".join(lines) + "\n")
        for l in sp["log"]:
            print(f"  {game} t{turn} sp{sp['no']}: {l}")
    emdar(db, "orders", "submit-dir", "--game", game, "--dir", odir)
    print(emdar(db, "run", "turn", "--game", game, "--release").strip(), flush=True)


def main():
    args = sys.argv[1:]
    new = "--new" in args
    args = [a for a in args if a != "--new"]
    if len(args) < 3:
        sys.exit(__doc__)
    db, turns, games = args[0], int(args[1]), args[2:]
    subprocess.run(["go", "build", "-o", EMDAR, "./cmd/emdar"], cwd=ROOT, check=True)
    if new:
        rebuild(db)
    for _ in range(turns):
        for g in games:
            run_turn(db, g)


if __name__ == "__main__":
    main()
