# Hand-written-order scenarios

Each directory holds the order files of one scenario.
A scenario runs from the post-setup state for one or more turns (each turn is locations, combat, pre-departure, jump, production, post-arrival, locations again, `combat --strike` and finish).
The behaviour suite (`internal/engine/behaviour`) plays every scenario here through `fh` and checks its rules and invariants after every phase.
Until cutover (#61) each scenario was also run through the C engine and `fhc` and every file they wrote matched byte for byte; the scenarios and the tooling that did that are at the `fhc-final` tag.

| Scenario | Turns | What it is for |
|---|---|---|
| `build` | 1 | BUILD of items and ships |
| `jump` | 2 | a plain JUMP |
| `transfer` | 2 | a TRANSFER each way |
| `combat` | 3 | one deep-space battle (#67 lists what combat still needs) |
| `orders-predeparture` | 4 | BASE DEEP DESTROY DISBAND INSTALL LAND NAME ORBIT REPAIR SCAN UNLOAD |
| `orders-jump` | 4 | JUMP MOVE PJUMP VISITED WORMHOLE, and ships that withdraw from combat |
| `orders-production` | 5 | AMBUSH BUILD CONTINUE DEVELOP ESTIMATE HIDE IBUILD ICONTINUE INTERCEPT PRODUCTION RECYCLE RESEARCH SHIPYARD UPGRADE, and interception |
| `orders-postarrival` | 4 | ALLY ENEMY NEUTRAL MESSAGE SEND TEACH TELESCOPE TERRAFORM AUTO |
| `orders-transfer` | 3 | TRANSFER between planets, ships and starbases |
| `orders-hightech` | 5 | the success paths that need high tech levels: BASE REPAIR TELESCOPE TERRAFORM PJUMP IBUILD ICONTINUE, fail-safe jumps |
| `orders-nonewline` | 2 | order files whose last line has no trailing newline, and a line longer than the 1023 bytes `readln` takes at a time (#71); a refused order quoted from such a line is followed by a newline (#74) |
| `combat-orders` | 4 | the combat order loop: every refusal, and BATTLE ENGAGE (options 0–4) ATTACK HIJACK HIDE TARGET SUMMARY WITHDRAW HAVEN (#67) |
| `combat-planets` | 5 | attacks on planets: ENGAGE 4–7 (planet attack, bombardment, germ warfare, siege), a siege's effect on production, and a strike-phase battle (#67) |
| `combat-units` | 5 | forced jump and forced misjump units, ambush, and field-distorted ships in battle (#67) |
| `combat-outcomes` | 6 | a species taken by surprise, a fleet reaching its WITHDRAW percentage, a ship on a disbanded colony, strike battles with ENGAGE 1–3, and attacks by an ally on a species with and without a BATTLE order: betrayal and `auto_enemy` (#67, #73) |

The `orders-*` scenarios are the order-command coverage scenarios of #59; the `combat-*` scenarios are the combat coverage scenarios of #67.
The comment on each one's test in `internal/game/scenario_test.go` at the `fhc-final` tag says what each turn does.

## Layout

- `<name>/sp01.ord` … `sp04.ord`: a one-turn scenario.
- `<name>/t<K>/sp01.ord` … `sp04.ord`: turn K of a longer scenario.
  Every species needs a file every turn.
- `<name>/setup.txt` (optional): `fh update` commands applied to the post-setup state before turn 1, one argument list per line, for example `update species 1 ma 60`.
  Blank lines and lines that start with `#` are skipped.
  `orders-hightech` and the `combat-*` scenarios have one.

The `orders-nonewline` files end without a newline on purpose (all but `t2/sp04.ord`, which holds the long line).
Keep it that way when you edit them; `TestOrdersNoNewlineScenarioMatchesC` fails if a newline is added.

## Adding or changing a scenario

1. Write the order files (and a `setup.txt` if the scenario needs more than the post-setup state).
2. Run `make test-behaviour`; the suite picks the scenario up by itself.
   Add a rule to `rules` in `internal/engine/behaviour/expect_test.go` for each order or outcome the scenario is the first to cover, with its expected value taken from the C engine's rules (`../Far-Horizons/`).
3. Add a row to the table above, then run the checks in `WORKFLOW.md`.

Results depend on the random sequence, which depends on the order of orders within a turn.
Reordering jump orders changes which ships mis-jump; reordering other orders can change telescope detections and combat.

## Coverage at cutover

These figures were measured on `fhc` before it was retired (#61) and are kept as a record of what the scenarios exercise. Statement coverage of each order command in `internal/game`, from `tools/order-coverage.sh` on 2026-11-29 with the scenarios up to `orders-nonewline`; the rows the `combat-*` scenarios moved were updated on 2026-11-30.
Before the `orders-*` scenarios, 32 of these 36 commands had none, and the package as a whole had 34.4%; it had 62.1% after them, and has 69.5% with the `combat-*` scenarios.

| Command | Coverage | Not reached |
|---|---|---|
| ALLY | 95.7% | the "all species" log line, which ALLY cannot produce |
| AMBUSH | 100.0% | |
| BASE | 94.8% | source ship forced to jump in combat; two stars sharing x and y |
| BUILD, CONTINUE, IBUILD, ICONTINUE | 87.1% | some siege branches; the 100-ships-a-turn limit |
| DEEP | 88.9% | ship forced to jump in combat |
| DESTROY | 86.7% | first-pass message |
| DEVELOP | 89.0% | bombed home planet; resort colony |
| DISBAND | 84.0% | besieged planet |
| ENEMY | 100.0% | |
| ESTIMATE | 87.7% | first-pass message |
| HIDE | 68.4% | resort colony; besieged planet; a mining colony short of economic units |
| INSTALL | 93.7% | bombed home planet |
| INTERCEPT | 88.0% | one species with planets in two systems |
| JUMP, PJUMP | 95.3% | ship forced to jump in combat; a ship aged 50 or more |
| LAND | 73.2% | the besieged-planet block; ship forced to jump in combat |
| MESSAGE | 91.3% | first-pass returns |
| MOVE | 93.2% | salvage of a disbanded colony |
| NAME | 94.9% | out of memory |
| NEUTRAL | 100.0% | |
| ORBIT | 93.8% | ship forced to jump in combat |
| PRODUCTION | 61.3% | riots; resort colony; assimilation and the rest of the siege block |
| RECYCLE | 100.0% | |
| REPAIR | 98.8% | two clamps that cannot happen |
| RESEARCH | 94.9% | a tech at level zero |
| SCAN | 70.0% | ship forced to jump in combat; first pass; test mode |
| SEND | 95.8% | first-pass return |
| SHIPYARD | 100.0% | |
| TEACH | 94.4% | first-pass return |
| TECH | 0.0% | everything: see below |
| TELESCOPE | 90.6% | resort and mining colonies in view; first-pass message |
| TERRAFORM | 100.0% | |
| TRANSFER | 78.5% | every siege branch; ship forced to jump in combat; see below |
| UNLOAD | 88.6% | bombed home planet; ship forced to jump in combat |
| UPGRADE | 100.0% | |
| VISITED | 100.0% | |
| WORMHOLE | 93.9% | salvage of a disbanded colony |
| `handle_intercept` | 95.1% | species not in memory |

What is left mostly needs combat first: ships forced to jump, and orders given on a bombed home planet.
The `combat-*` scenarios of #67 create those states but do not yet give the orders.
"First pass" branches run only when the GM gives a phase the `-p` option, which no test does.

### Combat

The combat phase has no order commands of its own, so #67 tracks it by function.
Figures from `tools/order-coverage.sh` on 2026-11-30, after the four `combat-*` scenarios and the betrayal turns of `combat-outcomes` (#73):

| Function | Coverage | Not reached |
|---|---|---|
| `bad_argument`, `bad_coordinates`, `bad_species`, `battle_error` | 100.0% | |
| `combat` (order loop and driver) | 91.9% | hidden planets of a species that gave no orders; the GM prompts |
| `do_battle` | 92.8% | a field-distorted species taken by surprise or named as an attacker; a deep-space defender with the higher military level |
| `do_round` | 84.8% | |
| `fighting_params` | 85.3% | |
| `withdrawal_check` | 97.5% | |
| `do_ambush` | 87.0% | an ambushed ship that arrived by wormhole |
| `do_bombardment` | 85.2% | an uninhabited planet; a ship under construction on a planet that is wiped out |
| `do_germ_warfare` | 92.5% | a ship under construction on the planet |
| `do_siege` | 94.1% | |
| `forced_jump_units_used` | 92.9% | too few units for the target; a starbase as the target |
| `disbanded_species_ship` | 81.2% | a starbase orbiting a disbanded colony |
| `auto_enemy` | 85.7% | the two contact checks, which cannot fail: see below |

Lines of the order loop that no scenario can reach: the loop that gives a species with a `BATTLE` and no `ENGAGE` its default (the `BATTLE` order has already stored defense-in-place as its first option), the "SP abbreviation omitted" branch for a digit, the `MAX_BATTLES` and "Too many enemies" exits, the guards for a species that is not in memory or has no name, a species with no orders file (the harness always supplies one), and the GM prompts.
Reachable but not reached: three `continue` lines in the scans of the locations index, for a species at a battle's x but another y or z.

Things no scenario can cover:

- **TECH** has no coverage and cannot have any.
  The call to `do_TECH_command` is commented out in `postarrival.c`, so a TECH order is refused as "Invalid post-arrival command".
- **"Destination planet must be populated for post-arrival TRANSFERs"** cannot happen: neither engine ever sets `post_arrival_phase`.
- **`auto_enemy`'s contact checks** cannot fail: a species is always in contact with its allies.
  Only ALLY sets an ally bit, and it refuses a species you haven't met; no code clears a contact bit; and `fh update` cannot set either.

Quirks of the C engine that the scenarios pin, the same in `fhc`:

- A message line that reads `start production` makes the production phase start there, because its search for the section does not skip message text (`orders-postarrival`, turn 2).
- A refused `PRODUCTION` order leaves the engine in production on whichever planet its name search stopped at (`orders-production`, turns 1 and 3).
- DEEP's refusal for an unknown ship says "Invalid ship name in ORBIT command."
- `ATTACK` and `HIJACK` take a distorted species number only after `SP` (`ATTACK SP 45`); a bare `ATTACK 45` is refused as "Invalid species name!". The number of a species that does not exist is accepted if some species number up to `MAX_SPECIES` would distort to it, and attacks no one (`combat-orders`, turn 4).
- An `ATTACK` or `HIJACK` that names a species which is not in the battle sector is logged as given and then ignored (`combat-orders`, turn 4).
- A landed ship that was told to `HIDE` is left out of "Units present" but can still be fired on and hijacked (`combat-orders`, turn 4).
- The report phase carries one flag from each species' report into the next: whether ship names ignore field distortion. A species' own field-distorted ship in deep space is therefore listed by its real name or as `???` depending on the last ship the species before it listed (`combat-units`, turn 5).
