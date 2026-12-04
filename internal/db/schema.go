package db

import "zombiezen.com/go/sqlite/sqlitemigration"

// schema is emdar's multi-game temporal SQLite schema. PRAGMA user_version
// records how many migrations have run. Until emdar leaves alpha, schema
// changes go into schemaV1 directly and databases are rebuilt; once it
// leaves alpha, migrations are only ever appended, never edited or
// reordered once released.
//
// The world_* tables hold each game's model.World at every turn using
// effective-dated point rows (turn_no read with MAX(turn_no) <= :turn).
// See docs/temporal-data.md for the design and settled decision record.
var schema = sqlitemigration.Schema{
	AppID: ApplicationID,
	Migrations: []string{
		schemaV1,
	},
}

const schemaV1 = `
-- A hosted game. is_active = 0 is a soft-deleted game; removing its rows is a
-- second step. seed is the engine's seed, a uint64 in decimal.
CREATE TABLE game (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  name        TEXT NOT NULL,
  description TEXT NOT NULL,
  state       TEXT NOT NULL,
  seed        TEXT NOT NULL,
  is_active   INTEGER NOT NULL,
  created_at  TEXT NOT NULL
);
CREATE UNIQUE INDEX idx_game_active_name ON game(name COLLATE NOCASE) WHERE is_active = 1;

-- A turn of a game. Turn 0 is setup; orders are collected from turn 1. A turn
-- is open until released_at is set, and a game has at most one open turn.
CREATE TABLE turn (
  game_id     INTEGER NOT NULL,
  turn_no     INTEGER NOT NULL,
  released_at TEXT,
  PRIMARY KEY (game_id, turn_no),
  FOREIGN KEY (game_id) REFERENCES game(id) ON DELETE CASCADE
) WITHOUT ROWID;
CREATE UNIQUE INDEX idx_turn_open ON turn(game_id) WHERE released_at IS NULL;

-- A species of a game: the anchor that orders and world rows refer to.
-- species_no is the engine's 1-based species number.
CREATE TABLE species (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  game_id    INTEGER NOT NULL,
  species_no INTEGER,
  created_at TEXT NOT NULL,
  UNIQUE (game_id, id),
  UNIQUE (game_id, species_no),
  FOREIGN KEY (game_id) REFERENCES game(id) ON DELETE CASCADE
);

-- Each submit makes a revision, and a revision never changes. The orders in
-- force for a species are its highest revision, unless that one was withdrawn.
CREATE TABLE orders_revision (
  game_id      INTEGER NOT NULL,
  turn_no      INTEGER NOT NULL,
  species_id   INTEGER NOT NULL,
  revision_no  INTEGER NOT NULL,
  body         BLOB NOT NULL,
  submitted_at TEXT NOT NULL,
  withdrawn_at TEXT,
  PRIMARY KEY (game_id, turn_no, species_id, revision_no),
  FOREIGN KEY (game_id, turn_no) REFERENCES turn(game_id, turn_no) ON DELETE CASCADE,
  FOREIGN KEY (game_id, species_id) REFERENCES species(game_id, id)
) WITHOUT ROWID;

-- A processing run of a turn. is_active = 1 while the run's candidate is the
-- turn's rows in the world tables; discarding sets it to 0 and keeps the
-- record.
CREATE TABLE turn_run (
  game_id        INTEGER NOT NULL,
  turn_no        INTEGER NOT NULL,
  run_no         INTEGER NOT NULL,
  seed           TEXT NOT NULL,
  engine_version TEXT NOT NULL,
  is_active      INTEGER NOT NULL,
  started_at     TEXT NOT NULL,
  ended_at       TEXT,
  PRIMARY KEY (game_id, turn_no, run_no),
  FOREIGN KEY (game_id, turn_no) REFERENCES turn(game_id, turn_no) ON DELETE CASCADE
) WITHOUT ROWID;
CREATE UNIQUE INDEX idx_turn_run_running ON turn_run(game_id) WHERE ended_at IS NULL;
CREATE UNIQUE INDEX idx_turn_run_active ON turn_run(game_id, turn_no) WHERE is_active = 1;

-- The orders a run gave the engine for a species: a submitted revision
-- (revision_no), or the default orders the run made (default_body).
CREATE TABLE turn_run_orders (
  game_id      INTEGER NOT NULL,
  turn_no      INTEGER NOT NULL,
  run_no       INTEGER NOT NULL,
  species_id   INTEGER NOT NULL,
  revision_no  INTEGER,
  default_body BLOB,
  PRIMARY KEY (game_id, turn_no, run_no, species_id),
  FOREIGN KEY (game_id, turn_no, run_no) REFERENCES turn_run(game_id, turn_no, run_no) ON DELETE CASCADE,
  FOREIGN KEY (game_id, species_id) REFERENCES species(game_id, id),
  FOREIGN KEY (game_id, turn_no, species_id, revision_no)
    REFERENCES orders_revision(game_id, turn_no, species_id, revision_no)
) WITHOUT ROWID;

-- The steps of a run in order: each engine phase by name, reports, etc.
CREATE TABLE turn_run_step (
  game_id    INTEGER NOT NULL,
  turn_no    INTEGER NOT NULL,
  run_no     INTEGER NOT NULL,
  seq        INTEGER NOT NULL,
  name       TEXT NOT NULL,
  output     BLOB NOT NULL,
  error      TEXT NOT NULL,
  started_at TEXT NOT NULL,
  ended_at   TEXT,
  PRIMARY KEY (game_id, turn_no, run_no, seq),
  FOREIGN KEY (game_id, turn_no, run_no) REFERENCES turn_run(game_id, turn_no, run_no) ON DELETE CASCADE
) WITHOUT ROWID;

-- Fixed: a star system. Setup makes the stars, and no turn changes one.
CREATE TABLE world_system (
  game_id     INTEGER NOT NULL,
  x           INTEGER NOT NULL,
  y           INTEGER NOT NULL,
  z           INTEGER NOT NULL,
  star_type   INTEGER NOT NULL,
  color       INTEGER NOT NULL,
  size        INTEGER NOT NULL,
  home_system INTEGER NOT NULL,
  worm_here   INTEGER NOT NULL,
  worm_x      INTEGER NOT NULL,
  worm_y      INTEGER NOT NULL,
  worm_z      INTEGER NOT NULL,
  message     INTEGER NOT NULL,
  PRIMARY KEY (game_id, x, y, z),
  FOREIGN KEY (game_id) REFERENCES game(id) ON DELETE CASCADE
) WITHOUT ROWID;

-- Fixed: World.HomeSystemTemplates, keyed by their number of planets.
CREATE TABLE world_template_planet (
  game_id           INTEGER NOT NULL,
  num_planets       INTEGER NOT NULL,
  orbit             INTEGER NOT NULL,
  temperature_class INTEGER NOT NULL,
  pressure_class    INTEGER NOT NULL,
  special           INTEGER NOT NULL,
  diameter          INTEGER NOT NULL,
  gravity           INTEGER NOT NULL,
  mining_difficulty INTEGER NOT NULL,
  md_increase       INTEGER NOT NULL,
  econ_efficiency   INTEGER NOT NULL,
  message           INTEGER NOT NULL,
  PRIMARY KEY (game_id, num_planets, orbit),
  FOREIGN KEY (game_id) REFERENCES game(id) ON DELETE CASCADE
) WITHOUT ROWID;

-- Fixed: a gas in a template planet's atmosphere.
CREATE TABLE world_template_planet_gas (
  game_id     INTEGER NOT NULL,
  num_planets INTEGER NOT NULL,
  orbit       INTEGER NOT NULL,
  slot        INTEGER NOT NULL,
  gas         INTEGER NOT NULL,
  percent     INTEGER NOT NULL,
  PRIMARY KEY (game_id, num_planets, orbit, slot),
  FOREIGN KEY (game_id, num_planets, orbit)
    REFERENCES world_template_planet(game_id, num_planets, orbit) ON DELETE CASCADE
) WITHOUT ROWID;

-- Dated: model.Galaxy.
CREATE TABLE world_galaxy (
  game_id       INTEGER NOT NULL,
  turn_no       INTEGER NOT NULL,
  turn_number   INTEGER NOT NULL,
  num_species   INTEGER NOT NULL,
  d_num_species INTEGER NOT NULL,
  radius        INTEGER NOT NULL,
  PRIMARY KEY (game_id, turn_no),
  FOREIGN KEY (game_id, turn_no) REFERENCES turn(game_id, turn_no) ON DELETE CASCADE
) WITHOUT ROWID;

-- Dated: a planet.
CREATE TABLE world_planet (
  game_id           INTEGER NOT NULL,
  x                 INTEGER NOT NULL,
  y                 INTEGER NOT NULL,
  z                 INTEGER NOT NULL,
  orbit             INTEGER NOT NULL,
  turn_no           INTEGER NOT NULL,
  temperature_class INTEGER NOT NULL,
  pressure_class    INTEGER NOT NULL,
  special           INTEGER NOT NULL,
  diameter          INTEGER NOT NULL,
  gravity           INTEGER NOT NULL,
  mining_difficulty INTEGER NOT NULL,
  md_increase       INTEGER NOT NULL,
  econ_efficiency   INTEGER NOT NULL,
  message           INTEGER NOT NULL,
  PRIMARY KEY (game_id, x, y, z, orbit, turn_no),
  FOREIGN KEY (game_id, x, y, z) REFERENCES world_system(game_id, x, y, z) ON DELETE CASCADE,
  FOREIGN KEY (game_id, turn_no) REFERENCES turn(game_id, turn_no) ON DELETE CASCADE
) WITHOUT ROWID;

-- Dated: a gas in a planet's atmosphere.
CREATE TABLE world_planet_gas (
  game_id INTEGER NOT NULL,
  x       INTEGER NOT NULL,
  y       INTEGER NOT NULL,
  z       INTEGER NOT NULL,
  orbit   INTEGER NOT NULL,
  slot    INTEGER NOT NULL,
  turn_no INTEGER NOT NULL,
  gas     INTEGER NOT NULL,
  percent INTEGER NOT NULL,
  PRIMARY KEY (game_id, x, y, z, orbit, slot, turn_no),
  FOREIGN KEY (game_id, x, y, z) REFERENCES world_system(game_id, x, y, z) ON DELETE CASCADE,
  FOREIGN KEY (game_id, turn_no) REFERENCES turn(game_id, turn_no) ON DELETE CASCADE
) WITHOUT ROWID;

-- Dated: the scalars of a model.Species.
CREATE TABLE world_species (
  game_id            INTEGER NOT NULL,
  species_id         INTEGER NOT NULL,
  turn_no            INTEGER NOT NULL,
  name               TEXT NOT NULL,
  govt_name          TEXT NOT NULL,
  govt_type          TEXT NOT NULL,
  x                  INTEGER NOT NULL,
  y                  INTEGER NOT NULL,
  z                  INTEGER NOT NULL,
  pn                 INTEGER NOT NULL,
  required_gas       INTEGER NOT NULL,
  required_gas_min   INTEGER NOT NULL,
  required_gas_max   INTEGER NOT NULL,
  auto_orders        INTEGER NOT NULL,
  hp_original_base   INTEGER NOT NULL,
  econ_units         INTEGER NOT NULL,
  fleet_cost         INTEGER NOT NULL,
  fleet_percent_cost INTEGER NOT NULL,
  num_namplas        INTEGER NOT NULL,
  num_ships          INTEGER NOT NULL,
  PRIMARY KEY (game_id, species_id, turn_no),
  FOREIGN KEY (game_id, species_id) REFERENCES species(game_id, id),
  FOREIGN KEY (game_id, turn_no) REFERENCES turn(game_id, turn_no) ON DELETE CASCADE
) WITHOUT ROWID;

-- Dated: a gas that does a species no harm.
CREATE TABLE world_species_neutral_gas (
  game_id    INTEGER NOT NULL,
  species_id INTEGER NOT NULL,
  slot       INTEGER NOT NULL,
  turn_no    INTEGER NOT NULL,
  gas        INTEGER NOT NULL,
  PRIMARY KEY (game_id, species_id, slot, turn_no),
  FOREIGN KEY (game_id, species_id) REFERENCES species(game_id, id),
  FOREIGN KEY (game_id, turn_no) REFERENCES turn(game_id, turn_no) ON DELETE CASCADE
) WITHOUT ROWID;

-- Dated: a gas that poisons a species.
CREATE TABLE world_species_poison_gas (
  game_id    INTEGER NOT NULL,
  species_id INTEGER NOT NULL,
  slot       INTEGER NOT NULL,
  turn_no    INTEGER NOT NULL,
  gas        INTEGER NOT NULL,
  PRIMARY KEY (game_id, species_id, slot, turn_no),
  FOREIGN KEY (game_id, species_id) REFERENCES species(game_id, id),
  FOREIGN KEY (game_id, turn_no) REFERENCES turn(game_id, turn_no) ON DELETE CASCADE
) WITHOUT ROWID;

-- Dated: a species' standing in one technology.
CREATE TABLE world_species_tech (
  game_id    INTEGER NOT NULL,
  species_id INTEGER NOT NULL,
  tech       INTEGER NOT NULL,
  turn_no    INTEGER NOT NULL,
  level      INTEGER NOT NULL,
  init_level INTEGER NOT NULL,
  knowledge  INTEGER NOT NULL,
  eps        INTEGER NOT NULL,
  PRIMARY KEY (game_id, species_id, tech, turn_no),
  FOREIGN KEY (game_id, species_id) REFERENCES species(game_id, id),
  FOREIGN KEY (game_id, turn_no) REFERENCES turn(game_id, turn_no) ON DELETE CASCADE
) WITHOUT ROWID;

-- Dated relation: species species_id has declared species ally_id an ally.
CREATE TABLE world_species_ally (
  game_id    INTEGER NOT NULL,
  species_id INTEGER NOT NULL,
  ally_id    INTEGER NOT NULL,
  turn_no    INTEGER NOT NULL,
  is_active  INTEGER NOT NULL,
  PRIMARY KEY (game_id, species_id, ally_id, turn_no),
  FOREIGN KEY (game_id, species_id) REFERENCES species(game_id, id),
  FOREIGN KEY (game_id, ally_id) REFERENCES species(game_id, id),
  FOREIGN KEY (game_id, turn_no) REFERENCES turn(game_id, turn_no) ON DELETE CASCADE
) WITHOUT ROWID;

-- Dated relation: species species_id has declared species enemy_id an enemy.
CREATE TABLE world_species_enemy (
  game_id    INTEGER NOT NULL,
  species_id INTEGER NOT NULL,
  enemy_id   INTEGER NOT NULL,
  turn_no    INTEGER NOT NULL,
  is_active  INTEGER NOT NULL,
  PRIMARY KEY (game_id, species_id, enemy_id, turn_no),
  FOREIGN KEY (game_id, species_id) REFERENCES species(game_id, id),
  FOREIGN KEY (game_id, enemy_id) REFERENCES species(game_id, id),
  FOREIGN KEY (game_id, turn_no) REFERENCES turn(game_id, turn_no) ON DELETE CASCADE
) WITHOUT ROWID;

-- Dated: a named planet of a species.
CREATE TABLE world_nampla (
  game_id        INTEGER NOT NULL,
  species_id     INTEGER NOT NULL,
  idx            INTEGER NOT NULL,
  turn_no        INTEGER NOT NULL,
  name           TEXT NOT NULL,
  x              INTEGER NOT NULL,
  y              INTEGER NOT NULL,
  z              INTEGER NOT NULL,
  pn             INTEGER NOT NULL,
  status         INTEGER NOT NULL,
  hiding         INTEGER NOT NULL,
  hidden         INTEGER NOT NULL,
  siege_eff      INTEGER NOT NULL,
  shipyards      INTEGER NOT NULL,
  ius_needed     INTEGER NOT NULL,
  aus_needed     INTEGER NOT NULL,
  auto_ius       INTEGER NOT NULL,
  auto_aus       INTEGER NOT NULL,
  ius_to_install INTEGER NOT NULL,
  aus_to_install INTEGER NOT NULL,
  mi_base        INTEGER NOT NULL,
  ma_base        INTEGER NOT NULL,
  pop_units      INTEGER NOT NULL,
  use_on_ambush  INTEGER NOT NULL,
  message        INTEGER NOT NULL,
  special        INTEGER NOT NULL,
  PRIMARY KEY (game_id, species_id, idx, turn_no),
  FOREIGN KEY (game_id, species_id) REFERENCES species(game_id, id),
  FOREIGN KEY (game_id, turn_no) REFERENCES turn(game_id, turn_no) ON DELETE CASCADE
) WITHOUT ROWID;

-- Dated: an item a nampla holds.
CREATE TABLE world_nampla_item (
  game_id    INTEGER NOT NULL,
  species_id INTEGER NOT NULL,
  idx        INTEGER NOT NULL,
  item       INTEGER NOT NULL,
  turn_no    INTEGER NOT NULL,
  quantity   INTEGER NOT NULL,
  PRIMARY KEY (game_id, species_id, idx, item, turn_no),
  FOREIGN KEY (game_id, species_id) REFERENCES species(game_id, id),
  FOREIGN KEY (game_id, turn_no) REFERENCES turn(game_id, turn_no) ON DELETE CASCADE
) WITHOUT ROWID;

-- Dated: a ship of a species.
CREATE TABLE world_ship (
  game_id              INTEGER NOT NULL,
  species_id           INTEGER NOT NULL,
  idx                  INTEGER NOT NULL,
  turn_no              INTEGER NOT NULL,
  name                 TEXT NOT NULL,
  x                    INTEGER NOT NULL,
  y                    INTEGER NOT NULL,
  z                    INTEGER NOT NULL,
  pn                   INTEGER NOT NULL,
  status               INTEGER NOT NULL,
  ship_type            INTEGER NOT NULL,
  dest_x               INTEGER NOT NULL,
  dest_y               INTEGER NOT NULL,
  dest_z               INTEGER NOT NULL,
  just_jumped          INTEGER NOT NULL,
  arrived_via_wormhole INTEGER NOT NULL,
  class                INTEGER NOT NULL,
  tonnage              INTEGER NOT NULL,
  age                  INTEGER NOT NULL,
  remaining_cost       INTEGER NOT NULL,
  loading_point        INTEGER NOT NULL,
  unloading_point      INTEGER NOT NULL,
  special              INTEGER NOT NULL,
  PRIMARY KEY (game_id, species_id, idx, turn_no),
  FOREIGN KEY (game_id, species_id) REFERENCES species(game_id, id),
  FOREIGN KEY (game_id, turn_no) REFERENCES turn(game_id, turn_no) ON DELETE CASCADE
) WITHOUT ROWID;

-- Dated: an item a ship carries.
CREATE TABLE world_ship_item (
  game_id    INTEGER NOT NULL,
  species_id INTEGER NOT NULL,
  idx        INTEGER NOT NULL,
  item       INTEGER NOT NULL,
  turn_no    INTEGER NOT NULL,
  quantity   INTEGER NOT NULL,
  PRIMARY KEY (game_id, species_id, idx, item, turn_no),
  FOREIGN KEY (game_id, species_id) REFERENCES species(game_id, id),
  FOREIGN KEY (game_id, turn_no) REFERENCES turn(game_id, turn_no) ON DELETE CASCADE
) WITHOUT ROWID;

-- Dated: World.Messages, keyed by message number.
CREATE TABLE world_message (
  game_id INTEGER NOT NULL,
  number  INTEGER NOT NULL,
  turn_no INTEGER NOT NULL,
  text    TEXT NOT NULL,
  PRIMARY KEY (game_id, number),
  FOREIGN KEY (game_id, turn_no) REFERENCES turn(game_id, turn_no) ON DELETE CASCADE
) WITHOUT ROWID;

-- Of one turn: a species' event log for the turn.
CREATE TABLE world_species_log (
  game_id    INTEGER NOT NULL,
  turn_no    INTEGER NOT NULL,
  species_id INTEGER NOT NULL,
  body       BLOB NOT NULL,
  PRIMARY KEY (game_id, turn_no, species_id),
  FOREIGN KEY (game_id, turn_no) REFERENCES turn(game_id, turn_no) ON DELETE CASCADE,
  FOREIGN KEY (game_id, species_id) REFERENCES species(game_id, id)
) WITHOUT ROWID;

-- Of one turn: World.Transactions in order.
CREATE TABLE world_transaction (
  game_id   INTEGER NOT NULL,
  turn_no   INTEGER NOT NULL,
  seq       INTEGER NOT NULL,
  type      INTEGER NOT NULL,
  donor     INTEGER NOT NULL,
  recipient INTEGER NOT NULL,
  value     INTEGER NOT NULL,
  x         INTEGER NOT NULL,
  y         INTEGER NOT NULL,
  z         INTEGER NOT NULL,
  pn        INTEGER NOT NULL,
  number1   INTEGER NOT NULL,
  name1     TEXT NOT NULL,
  number2   INTEGER NOT NULL,
  name2     TEXT NOT NULL,
  number3   INTEGER NOT NULL,
  name3     TEXT NOT NULL,
  PRIMARY KEY (game_id, turn_no, seq),
  FOREIGN KEY (game_id, turn_no) REFERENCES turn(game_id, turn_no) ON DELETE CASCADE
) WITHOUT ROWID;

-- Of one turn: World.Locations in order.
CREATE TABLE world_location (
  game_id    INTEGER NOT NULL,
  turn_no    INTEGER NOT NULL,
  seq        INTEGER NOT NULL,
  species_id INTEGER NOT NULL,
  x          INTEGER NOT NULL,
  y          INTEGER NOT NULL,
  z          INTEGER NOT NULL,
  PRIMARY KEY (game_id, turn_no, seq),
  FOREIGN KEY (game_id, turn_no) REFERENCES turn(game_id, turn_no) ON DELETE CASCADE,
  FOREIGN KEY (game_id, species_id) REFERENCES species(game_id, id)
) WITHOUT ROWID;

-- Of one turn: a species' rendered report for the turn.
CREATE TABLE world_report (
  game_id    INTEGER NOT NULL,
  turn_no    INTEGER NOT NULL,
  species_id INTEGER NOT NULL,
  body       BLOB NOT NULL,
  PRIMARY KEY (game_id, turn_no, species_id),
  FOREIGN KEY (game_id, turn_no) REFERENCES turn(game_id, turn_no) ON DELETE CASCADE,
  FOREIGN KEY (game_id, species_id) REFERENCES species(game_id, id)
) WITHOUT ROWID;

-- Of one turn: a system scan disclosed to a species during a turn.
CREATE TABLE knowledge_system_scan (
  game_id     INTEGER NOT NULL,
  species_id  INTEGER NOT NULL,
  x           INTEGER NOT NULL,
  y           INTEGER NOT NULL,
  z           INTEGER NOT NULL,
  turn_no     INTEGER NOT NULL,
  seq         INTEGER NOT NULL,
  num_planets INTEGER NOT NULL,
  worm_here   INTEGER NOT NULL,
  PRIMARY KEY (game_id, species_id, x, y, z, turn_no, seq),
  FOREIGN KEY (game_id, turn_no) REFERENCES turn(game_id, turn_no) ON DELETE CASCADE,
  FOREIGN KEY (game_id, species_id) REFERENCES species(game_id, id),
  FOREIGN KEY (game_id, x, y, z) REFERENCES world_system(game_id, x, y, z) ON DELETE CASCADE
) WITHOUT ROWID;

-- Of one turn: one planet's attributes observed in a system scan.
CREATE TABLE knowledge_planet_scan (
  game_id           INTEGER NOT NULL,
  species_id        INTEGER NOT NULL,
  x                 INTEGER NOT NULL,
  y                 INTEGER NOT NULL,
  z                 INTEGER NOT NULL,
  turn_no           INTEGER NOT NULL,
  seq               INTEGER NOT NULL,
  orbit             INTEGER NOT NULL,
  diameter          INTEGER NOT NULL,
  gravity           INTEGER NOT NULL,
  temperature_class INTEGER NOT NULL,
  pressure_class    INTEGER NOT NULL,
  mining_difficulty INTEGER NOT NULL,
  PRIMARY KEY (game_id, species_id, x, y, z, turn_no, seq, orbit),
  FOREIGN KEY (game_id, turn_no) REFERENCES turn(game_id, turn_no) ON DELETE CASCADE,
  FOREIGN KEY (game_id, species_id, x, y, z, turn_no, seq)
    REFERENCES knowledge_system_scan(game_id, species_id, x, y, z, turn_no, seq) ON DELETE CASCADE
) WITHOUT ROWID;

-- Of one turn: one gas slot observed in a planet scan.
CREATE TABLE knowledge_planet_scan_gas (
  game_id    INTEGER NOT NULL,
  species_id INTEGER NOT NULL,
  x          INTEGER NOT NULL,
  y          INTEGER NOT NULL,
  z          INTEGER NOT NULL,
  turn_no    INTEGER NOT NULL,
  seq        INTEGER NOT NULL,
  orbit      INTEGER NOT NULL,
  slot       INTEGER NOT NULL,
  gas        INTEGER NOT NULL,
  percent    INTEGER NOT NULL,
  PRIMARY KEY (game_id, species_id, x, y, z, turn_no, seq, orbit, slot),
  FOREIGN KEY (game_id, turn_no) REFERENCES turn(game_id, turn_no) ON DELETE CASCADE,
  FOREIGN KEY (game_id, species_id, x, y, z, turn_no, seq, orbit)
    REFERENCES knowledge_planet_scan(game_id, species_id, x, y, z, turn_no, seq, orbit) ON DELETE CASCADE
) WITHOUT ROWID;

-- Of one turn: a wormhole destination disclosed when a species traverses it.
CREATE TABLE knowledge_wormhole_dest (
  game_id    INTEGER NOT NULL,
  species_id INTEGER NOT NULL,
  x          INTEGER NOT NULL,
  y          INTEGER NOT NULL,
  z          INTEGER NOT NULL,
  turn_no    INTEGER NOT NULL,
  seq        INTEGER NOT NULL,
  dest_x     INTEGER NOT NULL,
  dest_y     INTEGER NOT NULL,
  dest_z     INTEGER NOT NULL,
  PRIMARY KEY (game_id, species_id, x, y, z, turn_no, seq),
  FOREIGN KEY (game_id, turn_no) REFERENCES turn(game_id, turn_no) ON DELETE CASCADE,
  FOREIGN KEY (game_id, species_id) REFERENCES species(game_id, id),
  FOREIGN KEY (game_id, x, y, z) REFERENCES world_system(game_id, x, y, z) ON DELETE CASCADE
) WITHOUT ROWID;

-- Of one turn: a species first visited a system during a turn. A species
-- visits a system at most once, so the key leaves out turn_no and seq; a
-- later arrival records nothing. source says how (model.VisitSource).
-- model.System.VisitedBy is derived from these rows on load.
CREATE TABLE knowledge_system_visit (
  game_id    INTEGER NOT NULL,
  species_id INTEGER NOT NULL,
  x          INTEGER NOT NULL,
  y          INTEGER NOT NULL,
  z          INTEGER NOT NULL,
  turn_no    INTEGER NOT NULL,
  seq        INTEGER NOT NULL,
  source     TEXT NOT NULL,
  PRIMARY KEY (game_id, species_id, x, y, z),
  UNIQUE (game_id, turn_no, seq),
  FOREIGN KEY (game_id, turn_no) REFERENCES turn(game_id, turn_no) ON DELETE CASCADE,
  FOREIGN KEY (game_id, species_id) REFERENCES species(game_id, id),
  FOREIGN KEY (game_id, x, y, z) REFERENCES world_system(game_id, x, y, z) ON DELETE CASCADE
) WITHOUT ROWID;

-- Of one turn: species species_id first met species contact_id during a
-- turn. A species meets another at most once, so the key leaves out turn_no
-- and seq; a later meeting records nothing. source says how
-- (model.ContactSource). model.Species.Contact is derived from these rows on
-- load.
CREATE TABLE knowledge_species_contact (
  game_id    INTEGER NOT NULL,
  species_id INTEGER NOT NULL,
  contact_id INTEGER NOT NULL,
  turn_no    INTEGER NOT NULL,
  seq        INTEGER NOT NULL,
  source     TEXT NOT NULL,
  PRIMARY KEY (game_id, species_id, contact_id),
  UNIQUE (game_id, turn_no, seq),
  FOREIGN KEY (game_id, turn_no) REFERENCES turn(game_id, turn_no) ON DELETE CASCADE,
  FOREIGN KEY (game_id, species_id) REFERENCES species(game_id, id),
  FOREIGN KEY (game_id, contact_id) REFERENCES species(game_id, id)
) WITHOUT ROWID;

-- Of one turn: an alien colony a species observed during a turn, in its
-- sector at the end of the turn (source 'sector') or with a TELESCOPE order
-- ('telescope'), holding only what the observation disclosed. seq orders a
-- turn's colony and ship observations together. alien_id is kept for the
-- gamemaster; species scopes show it only for a species already met.
CREATE TABLE knowledge_alien_colony (
  game_id       INTEGER NOT NULL,
  species_id    INTEGER NOT NULL,
  turn_no       INTEGER NOT NULL,
  seq           INTEGER NOT NULL,
  source        TEXT NOT NULL,
  x             INTEGER NOT NULL,
  y             INTEGER NOT NULL,
  z             INTEGER NOT NULL,
  pn            INTEGER NOT NULL,
  alien_id      INTEGER NOT NULL,
  alien_name    TEXT NOT NULL,
  name          TEXT NOT NULL,
  kind          TEXT NOT NULL,
  econ_base     INTEGER NOT NULL,
  has_econ_base INTEGER NOT NULL,
  shared        INTEGER NOT NULL,
  pds           INTEGER NOT NULL,
  shipyards     INTEGER NOT NULL,
  hidden        INTEGER NOT NULL,
  PRIMARY KEY (game_id, species_id, turn_no, seq),
  FOREIGN KEY (game_id, turn_no) REFERENCES turn(game_id, turn_no) ON DELETE CASCADE,
  FOREIGN KEY (game_id, species_id) REFERENCES species(game_id, id),
  FOREIGN KEY (game_id, alien_id) REFERENCES species(game_id, id),
  FOREIGN KEY (game_id, x, y, z) REFERENCES world_system(game_id, x, y, z) ON DELETE CASCADE
) WITHOUT ROWID;

-- Of one turn: an alien ship a species observed during a turn, as
-- knowledge_alien_colony. A field-distorted ship has distorted = 1, an
-- empty alien_name and name, and distorted_no in place of the species.
CREATE TABLE knowledge_alien_ship (
  game_id      INTEGER NOT NULL,
  species_id   INTEGER NOT NULL,
  turn_no      INTEGER NOT NULL,
  seq          INTEGER NOT NULL,
  source       TEXT NOT NULL,
  x            INTEGER NOT NULL,
  y            INTEGER NOT NULL,
  z            INTEGER NOT NULL,
  alien_id     INTEGER NOT NULL,
  alien_name   TEXT NOT NULL,
  distorted    INTEGER NOT NULL,
  distorted_no INTEGER NOT NULL,
  name         TEXT NOT NULL,
  designation  TEXT NOT NULL,
  class        INTEGER NOT NULL,
  tonnage      INTEGER NOT NULL,
  ship_type    INTEGER NOT NULL,
  status       INTEGER NOT NULL,
  pn           INTEGER NOT NULL,
  age          INTEGER NOT NULL,
  age_known    INTEGER NOT NULL,
  gts          INTEGER NOT NULL,
  PRIMARY KEY (game_id, species_id, turn_no, seq),
  FOREIGN KEY (game_id, turn_no) REFERENCES turn(game_id, turn_no) ON DELETE CASCADE,
  FOREIGN KEY (game_id, species_id) REFERENCES species(game_id, id),
  FOREIGN KEY (game_id, alien_id) REFERENCES species(game_id, id)
) WITHOUT ROWID;

-- Of one turn: a species was told that its ship ship_name detected an alien
-- gravitic telescope operating at x y z; not whose it was.
CREATE TABLE knowledge_telescope_notice (
  game_id    INTEGER NOT NULL,
  species_id INTEGER NOT NULL,
  turn_no    INTEGER NOT NULL,
  seq        INTEGER NOT NULL,
  ship_name  TEXT NOT NULL,
  x          INTEGER NOT NULL,
  y          INTEGER NOT NULL,
  z          INTEGER NOT NULL,
  PRIMARY KEY (game_id, species_id, turn_no, seq),
  FOREIGN KEY (game_id, turn_no) REFERENCES turn(game_id, turn_no) ON DELETE CASCADE,
  FOREIGN KEY (game_id, species_id) REFERENCES species(game_id, id)
) WITHOUT ROWID;

-- Of one turn: a species received a message from sender_id, delivered in
-- finish as its log shows it: sender_name is the sender's species name and
-- text the message, empty when the C engine's message file was missing.
CREATE TABLE knowledge_message_received (
  game_id     INTEGER NOT NULL,
  species_id  INTEGER NOT NULL,
  turn_no     INTEGER NOT NULL,
  seq         INTEGER NOT NULL,
  sender_id   INTEGER NOT NULL,
  sender_name TEXT NOT NULL,
  text        TEXT NOT NULL,
  PRIMARY KEY (game_id, species_id, turn_no, seq),
  FOREIGN KEY (game_id, turn_no) REFERENCES turn(game_id, turn_no) ON DELETE CASCADE,
  FOREIGN KEY (game_id, species_id) REFERENCES species(game_id, id),
  FOREIGN KEY (game_id, sender_id) REFERENCES species(game_id, id)
) WITHOUT ROWID;

-- Gamemaster corrections are kept apart from the world tables so that
-- discarding a candidate does not remove them; every run of their turn
-- applies them to the world before the first phase.
-- A gamemaster's correction to a species for a turn: one field set to one
-- value, as engine.UpdateSpecies takes them (mi ma ml gv ls bi eu hp
-- govt-type). A run of the turn applies the turn's active corrections in id
-- order before its first phase. is_active = 0 is a withdrawn correction; a
-- correction of a released turn is never changed.
CREATE TABLE turn_correction (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  game_id    INTEGER NOT NULL,
  turn_no    INTEGER NOT NULL,
  species_id INTEGER NOT NULL,
  field      TEXT NOT NULL,
  value      TEXT NOT NULL,
  is_active  INTEGER NOT NULL,
  created_at TEXT NOT NULL,
  FOREIGN KEY (game_id, turn_no) REFERENCES turn(game_id, turn_no) ON DELETE CASCADE,
  FOREIGN KEY (game_id, species_id) REFERENCES species(game_id, id)
);
CREATE INDEX idx_turn_correction_turn ON turn_correction(game_id, turn_no);
`
