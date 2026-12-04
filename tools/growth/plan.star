# plan.star: one turn of a growth strategy for one species.
#
#   emdar script --game G --species N tools/growth/plan.star   (tools/growth/drive.py runs it)
#
# Run in the species' own scope, so it plans only with what the species
# knows: its own colonies and ships, its recorded scans, the wormholes it has
# found and the alien colonies it can see. Reads the world as of the last
# released turn and prints a JSON plan:
#   {"turn": T, "species": [{"no", "home", "corrections", "pre", "prod",
#                            "jump", "post", "replace", "log"}]}
# corrections raise every tech level by one; pre, prod, jump and post are
# order lines to add to the default orders (pre-departure, production at the
# home planet, jumps, and post-arrival); replace lists the ships whose default
# jump and scan orders the driver drops first.

TECHS = ["mi", "ma", "ml", "gv", "ls", "bi"]
MAX_YARDS = 3
MAX_SCOUTS = 5
MAX_HAUL_T = 12
MAX_PENALTY_PCT = 90  # largest life support penalty worth mining under
MAX_MISHAP_PCT = 15   # largest jump mishap chance a hauler may take

turn = emdar.game.released_turn  # orders are for turn + 1

# Every named planet the species knows of, its own and the alien colonies it
# can see: none of them is a target.
named = {}
for c in emdar.colonies():
    named[(c.x, c.y, c.z, c.pn)] = True
for s in emdar.sightings():
    for c in s.colonies:
        named[(s.x, s.y, s.z, c.pn)] = True

def dist2(a, b):
    dx, dy, dz = a[0] - b[0], a[1] - b[1], a[2] - b[2]
    return dx * dx + dy * dy + dz * dz

def unique(prefix, used):
    n = len(used) + 1
    while (prefix + str(n)).upper() in used:
        n += 1
    name = prefix + str(n)
    used[name.upper()] = True
    return name

def plan(sp, taken):
    no = sp.no
    home = emdar.colonies(no)[0]
    hx = (home.x, home.y, home.z)
    ships = emdar.ships(no)
    tech = sp.tech
    budget = home.economy.spendable + sp.econ_units
    if turn == 0:
        # Economic efficiency is 0 at setup, so the economy shows nothing
        # though turn 1 produces in full: estimate it from the bases.
        md = emdar.scan(home.x, home.y, home.z).planets[home.pn - 1].mining_difficulty
        budget = min(10 * tech.mi * home.mi_base // md, tech.ma * home.ma_base // 10) * 9 // 10
    spent = 0
    pre, prod, log = [], [], []

    def afford(cost):
        if spent + cost > budget:
            return False
        return True

    # Shipyards: each lets the home planet start one more ship a turn.
    if home.shipyards < MAX_YARDS and afford(10 * tech.ma):
        prod.append("\tShipyard")
        spent += 10 * tech.ma

    # Colony targets: planets the species has scanned, nobody's yet, where
    # mining pays after the life support penalty and a hauler can jump.
    gv, ls = max(tech.gv, 1), max(tech.ls, 1)
    targets = []
    for s in emdar.scans(no):
        d2 = dist2((s.x, s.y, s.z), hx)
        mishap = d2 * 100 // gv  # hundredths of a percent, for a new ship
        if mishap > MAX_MISHAP_PCT * 100:
            continue
        for p in s.planets:
            key = (s.x, s.y, s.z, p.pn)
            if key in taken or p.mining_difficulty <= 0:
                continue
            penalty = 100 * p.lsn // ls
            if penalty > MAX_PENALTY_PCT:
                continue
            # Higher is better: yield after the penalty per mining difficulty,
            # discounted by the jump risk.
            score = (100 - penalty) * 1000000 // p.mining_difficulty // (1000 + mishap // 10)
            targets.append((score, key, p.mining_difficulty, p.lsn))
    targets = sorted(targets, reverse = True)

    haul_t = min(tech.ma // 2, MAX_HAUL_T)
    haulers = [s for s in ships if s.ship_class == "TR" and s.tonnage > 1]
    idle = [s for s in haulers if s.status != "under construction" and (s.x, s.y, s.z) == hx and
            s.loading_point == None and len(s.cargo) == 0]
    names = {}
    for c in emdar.colonies(no):
        names[c.name.upper()] = True
    in_sector = 0
    for t in targets:
        key = t[1]
        here = key[:3] == hx
        if here and in_sector >= 2:
            continue
        if not here and not idle:
            continue
        cost = 200 if here else (10 + idle[0].tonnage // 2) * idle[0].tonnage
        if not afford(cost):
            break
        spent += cost
        cname = unique("Col%dx" % no, names)
        pre.append("\tName\t%d %d %d %d PL %s" % (key[0], key[1], key[2], key[3], cname))
        if here:
            prod.append("\tDevelop\t200\tPL %s" % cname)
            in_sector += 1
        else:
            h = idle.pop(0)
            prod.append("\tDevelop\tPL %s, %s" % (cname, h.designation))
        taken[key] = True
        log.append("colonize %s at %d %d %d #%d (MD %d LSN %d)" % (cname, key[0], key[1], key[2], key[3], t[2], t[3]))

    # Idle haulers left over raise mining on colonies outside the home
    # sector (the home planet develops those in its own sector itself).
    # Each goes to the colony where a delivered unit mines the most, shared
    # out by how many haulers already serve each colony; the default orders
    # then keep it shuttling between the home planet and that colony.
    served = {}
    for s in haulers:
        if s.unloading_point != None:
            served[s.unloading_point] = served.get(s.unloading_point, 0) + 1
    boosts = []
    for c in emdar.colonies(no):
        if c.kind == "home" or not c.populated or (c.x, c.y, c.z) == hx:
            continue
        if dist2((c.x, c.y, c.z), hx) * 100 // gv > MAX_MISHAP_PCT * 100:
            continue
        md = emdar.scan(c.x, c.y, c.z).planets[c.pn - 1].mining_difficulty
        boosts.append([(100 - c.economy.penalty) * 1000 // md, c.name])
    while idle and boosts:
        best = sorted(boosts, key = lambda b: b[0] // (1 + served.get(b[1], 0)))[-1]
        h = idle[0]
        cost = (10 + h.tonnage // 2) * h.tonnage
        if not afford(cost):
            break
        idle.pop(0)
        spent += cost
        served[best[1]] = served.get(best[1], 0) + 1
        prod.append("\tDevelop\tPL %s, %s" % (best[1], h.designation))
        log.append("develop %s with %s" % (best[1], h.designation))

    # New ships, one per free shipyard: scouts first, then haulers.
    building = len([s for s in ships if s.status == "under construction"])
    slots = max(home.shipyards - building, 0)
    scouts = len([s for s in ships if s.ship_class == "TR" and s.tonnage == 1])
    nhaul = len(haulers)
    ship_names = {}
    for s in ships:
        ship_names[s.name.upper()] = True
    for _ in range(slots):
        if scouts < MAX_SCOUTS and afford(100):
            prod.append("\tBuild\tTR1 %s" % unique("Scout", ship_names))
            scouts += 1
            spent += 100
        elif haul_t >= 5 and nhaul < 2 + turn // 2 and afford(100 * haul_t):
            prod.append("\tBuild\tTR%d %s" % (haul_t, unique("Hauler", ship_names)))
            nhaul += 1
            spent += 100 * haul_t
        else:
            break

    # Wormhole scout: the first finished scout heads for the nearest wormhole
    # end the species has scanned (a species sees a wormhole only once it has
    # scanned its system), then goes through it every turn, back and forth,
    # and rescans the system it arrives at. Its plan lines replace the
    # default orders' jump and scan for it.
    jump, post, replace = [], [], []
    ends = [(y.x, y.y, y.z) for y in emdar.systems() if y.wormhole != None]
    wscouts = [s for s in ships if s.ship_class == "TR" and s.tonnage == 1 and s.status != "under construction"]
    if ends and wscouts:
        w = wscouts[0]
        at = (w.x, w.y, w.z)
        replace.append(w.designation)
        if at in ends:
            jump.append("\tWormhole\t%s" % w.designation)
            log.append("wormhole %s from %d %d %d" % (w.designation, at[0], at[1], at[2]))
        else:
            end = sorted(ends, key = lambda e: dist2(e, at))[0]
            jump.append("\tJump\t%s, %d %d %d" % (w.designation, end[0], end[1], end[2]))
            log.append("send %s to wormhole at %d %d %d" % (w.designation, end[0], end[1], end[2]))
        post.append("\tScan\t%s" % w.designation)

    corrections = []
    for name in TECHS:
        corrections += [name, getattr(tech, name) + 1]
    log.append("budget %d planned %d colonies %d ships %d targets %d" % (budget, spent, sp.colonies, sp.ships, len(targets)))
    return {"no": no, "home": home.name, "corrections": corrections, "pre": pre, "prod": prod,
            "jump": jump, "post": post, "replace": replace, "log": log}

print(json.encode({"turn": turn + 1, "species": [plan(sp, named) for sp in emdar.species()]}))  # just this species
