# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Project Overview

Joka is a database migration and data management tool written in Go. It supports **PostgreSQL**. It tracks and applies SQL migrations using a `joka_migrations` table, captures schema snapshots after each migration, and syncs seed data from files to database tables.

MySQL was supported until v0.14.0. It was removed because no project using joka ran MySQL, the two drivers had diverged (consolidation was PostgreSQL-only, snapshots were reconstructed differently per driver), and keeping both honest cost more than it returned. `db.Open` rejects a non-PostgreSQL DSN with `db.ErrUnsupportedDriver` so an old config gets a sentence rather than a driver error.

Module path: `github.com/apsdsm/joka`

## Development Commands

```bash
# Build
go build ./...

# Run commands during development
go run . [command] [options]

# Examples
go run . init
go run . migrate new "add_users_table"
go run . migrate up
go run . migrate status
go run . status
go run . migrate verify
go run . migrate consolidate --up-to 250116140000
go run . entity sync
go run . entity diff admin_user.yaml
go run . drop
go run . reset
go run . unlock

# Run tests. -p 1 is required: the integration tests bring up PostgreSQL
# testcontainers, and running packages in parallel overloads them.
go test ./... -p 1

# Run a single test
go test ./internal/domains/migration/app/ -run TestGetMigrationChain -v
```

## Architecture

The codebase follows a domain-driven layered architecture. Domains live under `internal/domains/`.
Two carry a `domain_spec.md` with detail this file does not repeat — `lock/` and `migration/`.
`entity/` does not: it has changed faster than a separate document could track, and what would be in
one is the **Entities**, **Entity state**, **Convergence** and **Identity matching** chapters below.

### Top-level structure

- **`main.go`** — CLI entry point using Cobra. Wires up commands, flags, and DB connection lifecycle.
- **`db/`** — Database utilities (`Open`, `TableExists`).
- **`cmd/`** — Command handlers. Each receives dependencies and calls into domain actions.
- **`internal/domains/`** — Domain logic, organized by bounded context.
- **`internal/status/`** — The read-only inventory behind `joka status`. Sits above the domains
  (they never import each other) and reads from all of them.
- **`internal/textui/`** — Rune-aware terminal table used by `joka entity diff`. Widths are counted in runes, never bytes: `✓` is three bytes and `·` is two, so byte padding misaligns them by different amounts.

### Domains

- **`migration/`** — Migration lifecycle: create files, track applied migrations, apply pending ones, capture schema snapshots.
- **`lock/`** — A PostgreSQL session advisory lock, with `joka_lock` as the visibility row saying who
  holds it. Prevents concurrent mutating operations.
- **`entity/`** — Syncs entity graphs (parent-child seed data) from YAML files with reference
  resolution. The largest domain by a wide margin.
- **`dbtools/`** — `drop` and `reset`: operations on the database as a whole rather than on one kind
  of content.
- **`envtask/`** — `joka env`: the project file, its environments, and the tasks it plans and
  applies per environment. See **`joka env` (environment tasks)**.

### Layer pattern (within each domain)

- **`domain/`** — Pure types, constants, and error sentinels. No infrastructure dependencies.
- **`app/`** — Use-case actions and interfaces (e.g. `DBAdapter`). Depends on domain types, not on specific databases.
- **`infra/`** — PostgreSQL and filesystem implementations. Implements the interfaces defined in `app/`. The database adapter lives in `postgres.go`; helpers shared within the package (the `DBTX` interface, small conversions) live in `shared.go`.
- **`infra/models/`** — Flat structs for DB rows and file representations.

## Skills

`.claude/skills/` holds two, and they have different audiences:

- **`release`** — the release-readiness workflow for this repo. For someone working *on* joka.
- **`joka`** — how to use joka against a project's database: the mental model, the commands, the
  workflows, and the traps. For an agent working *in a consuming project* (tic_main, jjc2, lnc_main),
  which is why it is self-contained and assumes nothing about this repo being present.

The second is the one to keep current when behaviour changes. Every command, flag, error string,
reserved key and template expression it names was checked against the binary when it was written, and
its `removed:` and `moved:` snippets were run verbatim against tic_main. Do the same when editing it:
a skill that documents a flag joka no longer has is worse than no skill.

## Versioning

The version is defined as the `release` constant in `buildinfo.go`, and what joka reports is derived
from it - see **Identifying the build**. When bumping the version:
1. Update the `release` constant in `buildinfo.go`
2. Create a git tag matching the version (e.g. `git tag v0.3.0`)
3. Push the tag (e.g. `git push origin v0.3.0`)

## Key Technical Details

- **Go 1.26+** with `github.com/lib/pq`
- **External binaries**: `migrate consolidate` requires `pg_dump` on `PATH` (PostgreSQL only). No other command shells out. Tests that need it skip when absent (`exec.LookPath`).
- **PostgreSQL only**: `db.IsPostgresDSN` requires the URL to start with `postgres://` or `postgresql://`; `db.Open` refuses anything else with `db.ErrUnsupportedDriver`. `connection.assembleDSN` refuses a `driver:` other than `postgres`/`postgresql`/empty the same way, so a stale `.jokarc.yaml` fails with an explanation instead of a timeout.
- **Multi-statement SQL**: PostgreSQL handles multiple statements natively. `db.SplitSQLStatements` still splits migration files so each statement can be applied and reported individually.
- **Connection**: by default the DSN comes from `DATABASE_URL` (`.env` or environment). The
  `.jokarc.yaml` may instead declare a `connection:` block (`internal/connection`) whose `source`
  is `env`, `literal` (inline `url:`/`password:`), or `aws_secrets_manager` (assemble from parts +
  a secret key, or a whole-URL key). See README for the schema. A top-level (or per-profile)
  `secrets:` map declares named Secrets Manager sources for entity template `asm.` references;
  profile entries override same-named base sources.
  - PostgreSQL: `postgresql://user:pass@host:port/dbname?sslmode=disable`
- **Profiles**: `.jokarc.yaml` may define a `profiles:` map; `--profile <name>` overlays a profile
  (migrations/entities/connection) onto the base config. No `--profile` uses the base.
- **Migration files**: Named `YYMMDDHHMMSS_description.sql` in `devops/migrations/` by default.
- **CLI flags**: `--env` for .env path, `--profile`/`-p` for the config profile, `--migrations` for migrations dir, `--entities` for entities dir, `--auto` for auto-confirm, `--output` / `-o` for output format (`text` or `json`).
- **JSON output**: `--output json` emits a single JSON object per command (no color, no prompts). All responses include a `"status"` field (`"ok"` or `"error"`). When `--output json` is set, confirmations are auto-skipped (like `--auto`).
- **Advisory locking**: `migrate up`, `entity sync`, `drop`, and `reset` acquire a DB lock before running. (`reset` holds one outer lock for the whole pipeline.) Use `joka unlock` if a process crashes without releasing.
- **A declined confirmation exits non-zero** (`shared.ErrCancelled`, returned by all five
  confirmation sites). It used to return nil, so `joka migrate up && joka entity sync` carried on
  into the sync after the migration was declined and failed on a table the pending migration would
  have created. The command prints why it stopped in its own words and main exits 1 without printing
  over it.
- **A command declares the directories it reads** (`joka:needs`), and the root checks they exist
  before opening a connection — see **Root discovery** under the plan/apply section. A path the
  config or a flag named is reported as a plain not-found; only a missing *default* with no
  `.jokarc.yaml` beside it reads as the wrong working directory (`shared.ErrNotJokaDir`).

## Database Tables

All joka-owned tables use the `joka_` prefix:

```sql
-- Migration tracking
CREATE TABLE joka_migrations (
    id SERIAL PRIMARY KEY,
    migration_index VARCHAR(255) NOT NULL UNIQUE,
    applied_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
)

-- Advisory lock visibility row (at most one). The gate is a session-level
-- pg_advisory_lock; this row only records who holds it.
CREATE TABLE joka_lock (
    id INTEGER PRIMARY KEY DEFAULT 1,
    locked_by VARCHAR(255) NOT NULL,
    locked_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    operation VARCHAR(255) NOT NULL
)

-- Schema snapshots (one per migration)
CREATE TABLE joka_snapshots (
    id SERIAL PRIMARY KEY,
    migration_index VARCHAR(255) NOT NULL UNIQUE,
    schema_snapshot TEXT NOT NULL,
    captured_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
)
```

```sql
-- Entity tracking: one jsonb document per key, only 'entities' today
CREATE TABLE joka_state (
    key VARCHAR(64) PRIMARY KEY,
    doc JSONB NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
)
```

`joka_entities` and `joka_entity_rows` held this until tracking version 3 and are dropped by the
upgrade that moves them. The backend still **reads** them, because read-only commands never upgrade
and `entity diff` has to describe a database no mutating command has touched yet. Nothing creates or
writes them.

`joka_lock`, `joka_snapshots`, `joka_state`, and `joka_meta` are auto-created on first use. Only `joka_migrations` requires `joka init`. `entity diff` creates nothing: it is read-only, and a state that has never been written reads as empty.

## Schema drift detection

`joka migrate verify` compares the live database schema against the schema snapshot stored for the most recent applied migration. It reports tables that were added in live but missing from the snapshot, tables present in the snapshot but missing from live, and tables whose CREATE statements differ.

- Useful for catching out-of-band DDL (manual `ALTER TABLE`, columns added without a migration, etc.).
- Statements are compared verbatim. (Until v0.14.0 a MySQL `AUTO_INCREMENT=<n>` counter was stripped first; there is no PostgreSQL equivalent, so the normalisation went with the driver.)
- Exit code is non-zero when drift is detected — suitable for CI gating.

## Schema snapshots

Snapshots cover **base tables only**, and are reconstructed rather than dumped:

- Rebuilt from `pg_catalog` in `reconstructCreateTable`. Column types come from `format_type()`; identity, generated and serial columns are read from `pg_attribute`. `information_schema.columns` is deliberately **not** used: it reports `ARRAY` / `USER-DEFINED` instead of real types and has no way to express identity. Each statement it emits is terminated with `;`, including the index statements appended after the table body. Sequences owned by a `serial` column are recreated by rendering the column as `serial`/`bigserial`.

Views, functions, types, triggers and standalone sequences are **not** captured. Snapshots feed `migrate verify` and the drift line in `joka status` only — **not** consolidation, which dumps the schema with pg_dump precisely because a table snapshot cannot describe a whole schema.

Note: the PostgreSQL reconstruction format changed in v0.13.0. Snapshots captured by v0.12.0 or earlier will show as drift in `migrate verify` until the next migration re-captures them.

## Consolidation

`joka migrate consolidate --up-to <index>` squashes the applied history into one `<index>_consolidated.sql`, produced by shelling out to **pg_dump** (`internal/domains/migration/infra/schema_dump.go`, the `SchemaDumper` interface). Joka generates no schema DDL of its own here — the dump tool is the reference implementation, and hand-rolled reconstruction silently drops whatever it does not model.

- **`--up-to` must be the last applied migration** (`ErrNotLastApplied`). A dump reflects the schema now, so an earlier index would carry a baseline that does not match it. Pending files after the target are untouched. Partial squash is therefore not supported.
- Consolidation does not read `joka_snapshots`, so it works on databases migrated before snapshots existed.
- `pg_dump --schema-only --no-owner --no-privileges --exclude-table=joka_*`. The wildcard also excludes the sequences owned by joka tables. `\restrict` / `\unrestrict` are stripped — psql client directives, not SQL. FKs come back as trailing `ALTER TABLE`s, which is why no FK ordering logic is needed.
- The password goes to pg_dump via `PGPASSWORD`, never in argv.
- `verifyTableCoverage` asserts one `CREATE TABLE` per table in the database before the dump is accepted.
- Order of operations: dump → write file → `RemoveMigrationRecords` (one transaction) → delete old files. Bookkeeping precedes file deletion so a failure there leaves the directory intact. The target's own record is kept — the new file carries its index, and the chain is zipped positionally.

## Wipe and reseed

- **`joka drop`** — drops every table in the current database/schema, including all `joka_*` tracking tables. Confirms unless `--auto`. Uses `DROP TABLE ... CASCADE`.
- **`joka reset`** — wipe-and-reseed pipeline: runs `drop`, then `init`, `migrate up`, `entity sync` in sequence. Acquires one outer advisory lock for the whole flow and confirms once.

## Entities

The `joka entity sync` command syncs entity graphs from YAML files to database tables. Entities support parent-child relationships and cross-row references, and every seeded row joka owns goes through them — it is the only seeding path.

**Directory structure** (`devops/entities/` by default):
```
devops/entities/
├── admin_user.yaml
└── test_data.yaml
```

**Entity YAML format**:
```yaml
entities:
  - _is: users
    _id: admin
    _pk: id              # optional, defaults to "id"
    name: Admin
    email: admin@example.com
    password_hash: "{{ argon2id|admin123 }}"
    _has:
      - _is: profiles
        user_id: "{{ admin.id }}"
        bio: "System administrator"
```

**Reserved keys** (underscore-prefixed, not inserted as columns):
- `_is` (required) — Target table name
- `_id` (optional) — Reference handle for this entity's auto-generated PK
- `_pk` (optional) — Primary key column name, defaults to `"id"`. Used for the `RETURNING` clause when inserting
- `_has` (optional) — List of child entities, inserted after the parent
- `_once` (optional) — List of column names joka seeds on insert and never writes again

```yaml
- _is: users
  _id: admin
  email: admin@example.com
  password_hash: "{{ argon2id|admin123 }}"
  _once:
    - password_hash
```

A seed row has three kinds of column: one joka owns, one joka seeds and then lets go of, and one
joka never touches because the file does not declare it. `_once` is the middle kind, and it exists
because a user resetting their password is not a difference to resolve — it is a column the
application owns from then on. Without it every sync of a modified file rewrites the password back,
which is the problem that made `entity sync` skip already-synced files in the first place.

- **The column stays where every other column is**; `_once` only annotates it. A reader sees the
  whole row in one place, and a template in a `_once` column resolves the same way as anywhere else.
- **Naming a column the entity does not declare is refused.** There is nothing to seed, so it is a
  typo, and ignoring it would leave the author believing a column was protected when it was not.
- **The baseline keeps the insert-time hash.** joka applied the column once, and that is still the
  last thing it applied to it, so `baselineAfterUpdate` carries the entry forward rather than
  dropping it.
- **It is not a difference.** `ResolveRowChanges` skips it, so the sync preview and `entity diff`
  never show a change sync would not make. `entity diff` reports the columns once per file in
  `SeededColumns`, the same way it reports `RegeneratedColumns`.

**Template expressions** (resolved at insert time):
- `{{ now }}` — Current UTC timestamp (`2006-01-02 15:04:05`)
- `{{ <ref>.id }}` — Auto-generated PK of a previously inserted entity (looked up by `_id` handle)
- `{{ argon2id|<plaintext> }}` — Argon2id hash of the given plaintext
- `{{ sha256|<value> }}` — SHA-256 hex digest of the given value
- `{{ lookup|table,return_col,where_col=value }}` — Query a value from an existing table row (e.g. `{{ lookup|industry_types,id,code=RESTAURANT }}`). Useful for referencing rows seeded outside the entity file (via templates or migrations)
- `{{ asm.<source>.<key> }}` — Value of JSON key `<key>` in the AWS Secrets Manager secret configured under source name `<source>` in the `.jokarc.yaml` `secrets:` map (`internal/secrets`). Also valid as the argument to `sha256|`/`argon2id|` (e.g. `{{ sha256|asm.seed.admin_key }}` hashes the secret's value); any hash argument not starting with `asm.` stays a literal. Each source is fetched once per command and cached. The planner treats all `asm.` expressions as non-deterministic, so plans/dry-runs show `(generated)`/`(regenerated)` and never fetch or print secret values.

**Insertion behavior**:
- Entities are inserted depth-first: parent first, then children in order
- Each entity's auto-generated PK is stored in a reference map under its `_id` handle
- Children can reference any previously inserted entity via `{{ handle.id }}`
- All inserts within a file run in a single transaction
- Every entity and every row it wrote is recorded in the state document (see **Entity state**)
- An `_id` claimed twice anywhere in the loaded set is rejected before anything is written

**What a sync does** (`joka entity sync`):
- The seed files are the desired state. Every declared entity is compared against the database,
  whether or not its file changed — the content hash decides which files get their hash rewritten,
  not what gets reconciled.
- An entity is matched to its row by `_id`, across the whole set rather than within one file, so it
  can move between files and keep its row. See **Identity matching**.
- An entity joka does not track is looked for by a unique key its declaration fills in. Found, the
  row is claimed; not found, it is inserted. See **Adoption**.
- A tracked entity has each declared column compared three ways — file, database, and what joka last
  applied. Only the file moved: push. The database moved: conflict, and `--on-conflict` decides.
  See **Convergence**.
- Existence is converged too, on the same rule: the declaration is the desired state. See
  **Existence** below.
- Updates preserve primary keys, so external rows referencing them by id stay valid.

**Preview / dry-run** (`joka entity sync --dry-run`):
- Prints the plan without applying anything or acquiring the advisory lock: new files show the rows/columns that would be inserted; modified files show a per-column before/after diff (the "before" is read live from the DB).
- The same plan is printed before the normal confirmation prompt, so an interactive sync always shows exactly what will change before you confirm.
- Non-deterministic template columns (`{{ argon2id|… }}`, `{{ now }}`) are shown as `(regenerated)` rather than a misleading hash-vs-hash diff; insert values that depend on a not-yet-assigned PK show `(ref <handle>)`.
- A `{{ lookup|… }}` whose target row doesn't exist yet shows `(lookup, resolved at apply time)` instead of failing the plan — the row may be inserted by this same sync (e.g. a person file looking up a client file's row on a fresh database; inserts apply before updates). Lookups that resolve at plan time show the concrete value; other lookup errors still fail the plan. In JSON, deferred update columns carry `"deferred": true`.
- `--output json` includes a `plan` object (and `dry_run: true` for `--dry-run`).
- Value comparison normalizes driver types to strings; a column stored as a SQL decimal may show a spurious diff against a YAML float that formats differently (e.g. `3.50` vs `3.5`).

**Entity diff** (`joka entity diff <file>`):
- Lines the declared graph up against the tracked rows and against the live rows, and prints one row
  per alignment line with a `= ≠ + @ - ~ !` gutter (`@` is a row already in the database that sync
  would claim rather than insert). Read-only; takes no lock and creates nothing.
- Was built because sync's structural refusal named the symptom ("48 entities but 38 are tracked")
  without saying which entities were new, and recommended a destructive reimport. The diff showed the
  shape of the change and whether an identity match would be exact, which was the input to the
  `_id`-keyed matching decision in `proposal_entity_identity_20260826.md`. That refusal is gone; the
  diff remains the only command that shows declared, tracked and live side by side.
- **Matching**: `_id` when both sides are fully keyed, otherwise positional, with the unkeyed
  entities and rows named. Sync itself matches on `_id` only and refuses a set with a missing one, so
  the positional fallback describes a set sync would not accept — a database synced before `0c4e64d`,
  or a file not yet given `_id`s. `PositionalBreak` is the 1-based declared position where walking
  both sides in step stops describing the same row. It is diagnostic only (it was where sync would
  have written to the wrong row, back when sync matched positionally) and is computed only when both
  sides are non-empty.
- `DiffLine.Moved` is deliberately **orthogonal** to `Status`: an insert earlier in the file shifts
  every row after it, and those rows may or may not also have been edited. The gutter shows `≠` over
  `~` because the two position columns already make a move visible, while a column change is only
  visible in the notes.
- **Values are compared semantically, not as strings.** `valuesEqual` canonicalises both sides when
  both parse as JSON objects/arrays (keys sorted, whitespace dropped) — PostgreSQL renders `jsonb`
  in its own key order with a space after each colon, so a raw string compare marked every JSON
  column on every row as changed. `alignForDisplay` then renders the two sides in that same
  canonical form so the reader sees what differs rather than a key-order disagreement. Only
  both-sides-JSON is canonicalised; a scalar or a value that is JSON on one side only is compared
  raw. Shared with `entity sync --dry-run`.
- **Regenerated columns are a file property, not a row difference.** A column from a
  non-deterministic template (`{{ now }}`, `{{ argon2id|… }}`, `asm.*`) is rewritten on every sync
  whatever the row holds, so it does not count as a change or promote a row to `≠`. It is collected
  once into `EntityDiff.RegeneratedColumns` and reported in the summary. Without this, one
  `created_at: "{{ now }}"` marks every row in the file changed, forever.
- Column values are compared by default (one `GetRow` per matched live row) via
  `app.ResolveRowChanges`, which `entity sync --dry-run` also uses — so the two can never disagree
  about what a column change is. `--no-values` skips it. A row that is not in the database is never
  compared; `ChangesSkipped` says why rather than leaving an empty list to be misread as "no change".
- **The diff does not report sync's one remaining refusal.** `ErrEntityTableChanged` — an `_id`
  tracked against one table and now declared on another — has no line in the diff. The
  `SyncVerdict` and `TableChanged` fields that were meant to carry it were never assigned and have
  been removed rather than left as a JSON key that could not appear. Adding it back belongs with the
  refusal semantics in `proposal_entity_convergence_20260918.md`.
- **The `_has:` nesting is redrawn as a tree.** Rows are listed in the flat depth-first order they
  are inserted and tracked in, but `DiffLine.Depth` carries each entity's nesting level so the
  renderer can put a child under its parent. `flattenDepths` must walk the graph exactly as
  `flattenEntities` does or every depth attaches to the wrong row —
  `TestDiffEntityDepth/its_depths_line_up_with_the_flattened_order_sync_uses` guards that.
  `cmd/entity.treePrefixes` derives the `├─ │ └─` connectors from the depth sequence alone (the next
  line at the same depth before any shallower line is a following sibling), so the domain carries no
  presentation. A line with no declared side — a delete — has no nesting to report and sits at depth 0.

## Tracking version

`internal/meta` records what wrote a database's bookkeeping, in a `joka_meta` key/value table:

```sql
CREATE TABLE joka_meta (
    key VARCHAR(64) PRIMARY KEY,
    value TEXT NOT NULL,
    updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
)
```

| Key | Meaning |
|---|---|
| `tracking_version` | `meta.TrackingVersion` as a decimal string — the shape and meaning of the `joka_*` tables |
| `joka_version` | The joka release that last wrote. Informational; nothing branches on it |
| `state_root` | The joka root that owns this database. See **Root ownership** below |

**Why it exists.** The tracking tables changed shape three times with no marker: `content_hash` on
`joka_entities`, `ref_id`/`pk_column` on `joka_entity_rows`, and the v0.13.0 snapshot format. Each
was absorbed by sniffing — checking for a column, tolerating an empty value — which works only when
joka is the *newer* of the two. The case sniffing cannot cover is an older joka reading a database a
newer joka already wrote: it has no way to know the format moved. `Check` makes that refusable.

- **A blocker must not block its own remedy.** Version 2 refused a database whose tracked rows had no
`_id` and told the reader to run a mutating command to clear it; those are mutating commands, so
the same refusal stopped them, and `drop` and `reset` with them. Before adding a blocker, check that
something can still be run to clear it.

- **Bump `TrackingVersion`** when the meaning or shape of the tracking tables changes in a way an
  older joka would read wrongly — not for additive changes it ignores harmlessly. Every bump needs a
  line in the constant's doc comment saying what moved.
- **An absent marker reads as the current version.** A database with tracking tables but no
  `joka_meta` predates the marker; it is not from the future. It gets stamped on the next mutating
  command.
- **A database with no joka table at all reads as current, not as pre-marker.** `meta.isBare` probes
  for the tables an older build could have left (`joka_migrations`, `joka_snapshots`,
  `joka_entities`, `joka_entity_rows`, `joka_state` — not `joka_lock`, which says nothing about who
  wrote here). Without the distinction every brand-new database announced both tracking upgrades on
  its first mutating command, for entity tracking that had never existed. The two cases are guarded
  separately: `meta.TestReadOnBareDatabase` for the empty one and
  `upgrade.TestPreMarkerDatabaseIsNotMistakenForCurrent`, which builds a real v1 database, for the
  one that must still upgrade.
- **Check runs on connect; Stamp runs only for commands that write.** `main.go` tags mutating
  commands with the `joka:mutates` annotation and the root `PersistentPreRunE` stamps on that. A
  read-only command must leave a bare database bare, which is what makes a missing tracking table
  reportable — `meta.TestReadCreatesNothing` guards it. (`TestStatusIsReadOnly` guarded the same rule
  from the `joka status` side and went with that command.)
- **A wiping command stamps on the way out, not the way in.** `drop` and `reset` carry
  `joka:wipes` and skip the upgrade gate, and the stamp lives inside it, so they used to leave a
  database this build had just written with no marker on it — and the next mutating command read
  that as pre-marker and announced an upgrade of bookkeeping it had itself written a second ago.
  The root `PersistentPostRunE` stamps on the annotation instead. What the database holds afterwards
  is what this build writes, and that is only true once the command has finished; cobra runs
  `PersistentPostRunE` only on success, so a failed reset leaves the marker alone.
- **An unparseable version is treated as too new.** joka writes a decimal string, so anything else
  came from something this build does not understand.
- `joka status` reports the marker on its database line, with the owning root beside it.
  `meta.Read` is where to get it in code.

## Root ownership

A `.jokarc.yaml` may name the configuration it belongs to, and the database records which
configuration claimed it:

```yaml
root: jjc2-e2e
```

`--root` overrides it and a profile may set its own. The name is stamped into `joka_meta` as
`state_root` the first time a mutating command succeeds, and a different root is refused
(`meta.ErrWrongRoot`).

**It exists because `state_identity` could not cover the case that actually happened.** That
identity lives in `joka_meta` and is compared against a copy in the state file — and the state file
is generally gitignored, so a CI checkout has none, `AuditState` returns `no_file`, and nothing
refuses. Two roots then sync one database and each deletes the other's entities as declared nowhere,
under `--auto`, without a word. jjc2's CI lost 16 rows that way. The root is declared in a committed
file instead, so the comparison survives a checkout with no state file in it.

**It is the environment label too.** In a `devops/joka/{local,test,prod}` layout the root name is
the environment, so a prod root pointed at a test database is the same disagreement and gets the
same refusal. One marker rather than two that could disagree.

| recorded | declared | |
|---|---|---|
| absent | absent | nothing — joka worked this way before roots, and still does |
| absent | declared | the root claims it on the way out |
| present | absent | **refuse** — a claimed database must be named |
| present | same | proceed |
| present | other | **refuse**, naming both |

- **Row three is what makes it hold.** Letting an undeclared root through would mean deleting one
  line from a configuration turns the protection off, and what it protects against is silent and
  destructive.
- **Adoption is opt-in as a consequence.** A database is claimed only once some configuration
  declares a root, so a project that declares none behaves exactly as it did.
- **`drop` and `reset` are gated on this**, which is where it parts company with the upgrade gate and
  the wrong-database refusal. Those skip a wiping command for reasons that do not carry over: a
  blocked upgrade would have no command left to clear it, and `drop` takes `joka_meta` with it so the
  identity check made `drop` followed by `init` fail. Ownership has neither problem — the claim is in
  a committed file rather than one a wipe destroys, and `--adopt-root` says so when a root genuinely
  means to take a database over. Dropping the wrong environment's database is the worst thing joka
  can do, so it is the last command that should skip the check that names the owner.
- **The claim is made on the way out**, in `PersistentPostRunE`, for the same reason the wipe stamp
  is: a root owns a database once it has successfully written to it, and cobra runs
  `PersistentPostRunE` only on success. A wiping command re-claims there too, or a wipe would quietly
  release a database its own root had claimed.
- **`ClaimRoot` is `DO NOTHING`, `AdoptRoot` is `DO UPDATE`.** A second root must not be able to
  overwrite the first even if the check were bypassed; moving a claim is a separate, named act.
- `joka status` prints the owner on its database line, because status is the command you reach for
  after a refusal.

## Provider adapters

`internal/providers` is joka's boundary against the outside world: the vendor services it fetches a
secret from and tunnels a connection through. Every provider implements the same two interfaces and
registers itself under a name, so adding one is adding a directory rather than editing a switch.

```go
type Secrets interface {
    Fetch(ctx context.Context, ref SecretRef) (map[string]string, error)
}

type Tunnel interface {
    Open(ctx context.Context, spec TunnelSpec) (*Session, error)
}
```

joka ships `internal/providers/aws`, which registers both from its `init`. `main.go` imports it for
the side effect, and that import is the only place in joka that names a vendor.

- **The interfaces are vendor-neutral, which they were not.** `Fetch(ctx, secretID, region)` only
  means anything to AWS, and a second provider would have had to widen it or ignore half of it.
  Anything one vendor needs travels in `Params` — a region for AWS, a project for GCP, a vault for
  Azure — which it reads and nothing else has to know about.
- **The JSON-object-or-plain-string convention is joka's, not a vendor's.** A secret holding an
  object yields its fields; one holding a string yields a single entry under `""`, which is what
  whole-URL mode reads. Every provider owes the same shape.
- **`source: aws_secrets_manager` still works.** It is now an alias for `source: secret` with
  `provider: aws`. Configs carrying it outnumber the ones that will ever be rewritten.
- **`{{ secret.<source>.<key> }}` is the name to use; `{{ asm.… }}` is kept for ever.** That prefix
  is written into seed files, and a template prefix is not something a database migration can
  rewrite. Both resolve identically: the provider is a property of the source in `.jokarc.yaml`, not
  of the reference.

### The SSM tunnel

```yaml
connection:
  source: secret
  host: db.private.example.com
  port: 5432
  secret: { secret_id: prod/db, region: ap-northeast-1 }
  tunnel:
    target: i-0123456789abcdef0
```

`cd devops/joka/prod && joka migrate up` then works against a database in a private subnet with no
wrapper script. Every project that needed one had written the same port-forward script, and the
script was the only reason most of them existed.

- **It shells out to `aws`, which crosses a line joka otherwise holds** — `pg_dump` is the only other
  binary it runs. The alternative is reimplementing the Session Manager websocket protocol, which is
  what `session-manager-plugin` exists to do and is not something a migration tool should carry. The
  cost is named rather than hidden: both binaries are checked up front and the missing one is named,
  because "aws: command not found" sends people to the wrong place when it is the plugin that is
  missing.
- **The redirect is applied to the finished DSN**, not to the config. A secret in whole-URL mode
  carries the real host inside the URL, and a `url:` under `literal` does the same; rewriting the
  config would leave both connecting to a real database the tunnel is not forwarding to, which fails
  by succeeding.
- **The database is named once.** `remote_host` and `remote_port` default to the connection's own,
  and then to the host and port in the resolved DSN - which is the only copy there is under
  `source: env`. The DSN is therefore resolved *before* the tunnel opens, which costs nothing: a
  secrets API is reached over the public internet, not through the tunnel being opened for the
  database.
- **`params:` reaches the CLI.** `region` and `profile` travel in the provider-neutral `Params` map
  and become `--region` and `--profile`. They parsed and went nowhere at first: a config naming a
  profile was accepted in full and the session opened against the default one.
- **A session that dies is reported at once, in its own words.** The readiness poll and the process
  are waited on together, so a session that fails in the first second no longer takes the full
  thirty to say so, and the CLI's stderr is captured and carried into the error - it says
  "TargetNotConnected" or "not authorized", where joka can only say nothing came up. A session that
  ends with status zero is still a failure, and says that too.
- **The target may be a tag rather than an id.** `target: { tag: Role=relay }` finds a running
  instance carrying it. The relays are in autoscaling groups, so the id changes on every instance
  refresh and a committed one goes stale - a config that has to be edited whenever the
  infrastructure replaces a machine is a config that will be wrong when somebody needs it. Only
  running instances count, matches are sorted so two runs pick the same one, and no match names the
  tag and the region and profile it looked in, because that is usually the answer.
- **Teardown kills the process group, and Wait is bounded.** `aws ssm start-session` is a launcher:
  session-manager-plugin is the child that holds the port. Killing only the CLI left the plugin
  running - holding the local port, so the next run could not bind it, and holding the inherited
  stderr pipe, which made `cmd.Wait` block for ever. joka finished its work and sat there. `contain`
  puts the command in its own process group and kills the group; `WaitDelay` bounds the wait
  whatever escapes it. Both are load-bearing: without the group kill the hang goes but the orphan
  stays, and `TestCloseDoesNotHangOnASurvivingGrandchild` checks the pid is gone.
- **The local port is chosen, not configured.** A fixed port collides with whatever else is running
  and nothing outside the process needs to predict it. There is a small race between releasing the
  probe port and the session claiming it, accepted against colliding every time.
- **`Open` returns only once something is listening**, because the caller's next act is to connect.
  Same reason `db.OpenWait` exists.
- **The session is closed after `root.Execute`, not in `PersistentPostRunE`**, which cobra runs only
  on success — a failing command would have left the forward and its child process behind.
- **A session that dies early reports its own failure.** The CLI prints why ("instance not found",
  "not authorized") and that is the useful part; the check runs before the cancel, or every failure
  reads as `signal: killed`, and before the closer, which waits on the same channel.
- **Everything except the AWS call itself is tested.** `SessionManager` takes its command builder,
  its `LookPath` and its readiness wait as fields, so the lifecycle — a missing binary, an
  incomplete spec, the document parameters, a session that never opens, one that dies early, a
  double close — is exercised against a real local listener and a fake process.

**The live path has now run.** Against onc's test account on 2026-09-25: the secret was fetched, a
relay was found by tag, the session opened, and PostgreSQL on the far side answered - it rejected
the password, which is the database's business rather than the tunnel's. So the CLI invocation,
the tag lookup and the forward are all confirmed; what has still never been exercised is a
successful migrate or sync through one.

## Commands the convergence work removed

`entity update`, `entity status`, `entity reimport` and `joka status` are gone. Each existed to work
around something sync could not do, and sync does all of it now.

| Removed | Why |
|---|---|
| `entity update` | Skipped tracked `_id`s and inserted the rest. Sync does that for the whole set. Its one distinguishing property — never touching an existing row — meant an edit to an existing entity was silently ignored. |
| `entity status` | Reported per-file `synced`/`modified` from the content hash, which no longer decides what a sync does. `entity sync --dry-run` answers the question it was being asked. The action behind it went with `entity forget`, its last caller. |
| `entity reimport` | Existed for the structural changes sync used to refuse. `--decayed` rewrites every column, `Recreate` puts back a deleted row, and identity matching handles renames and moves. |
| `joka status` | Removed, then rebuilt for a different job — see **Status** below. The first one was visibility work compensating for a sync that could not be trusted; the second reports things nothing else says. |
| `joka migrate snapshot` | Printed the stored `CREATE TABLE` statements for one migration. Its summary (count, latest index, drift) is a status line now, and the statements themselves are a debugging detail for a drift report that has never appeared. |
| `joka data sync` | The template domain, and with it `--templates`, the `templates:`/`tables:`/`ignore_foreign_keys` config keys and reset's fourth step. See below. |
| `joka entity forget` | Four things named it as the remedy. `--orphans` is rule **e** of the existence table, automatic. `ErrEntityTableChanged` already offered "or a different `_id`", which adoption makes work. The duplicate-`_id` upgrade blocker named it and could never run it — forget was a mutating command the blocker gated, and its first step was a state load that the same ambiguity fails. What was left was "keep the rows, stop tracking", reachable only by deleting the file and forgetting *before* the next sync, since a sync after the file is gone deletes the row. A two-step whose wrong order destroys the data it was meant to save. |
| `joka make` | Renamed `joka migrate new`. Creating a migration file is a migration operation, and it was the only verb sitting at the top level. |

**Templates are gone.** `joka data sync` seeded whole tables from CSV/YAML under a `truncate`
strategy — delete every row, insert from files — with `update` and `delete` declared in the config
schema and never implemented. It was removed after a count: across every project on the machine
exactly one `.jokarc.yaml` had ever declared `tables:`, in an archived service, and the only template
file in existence was a six-line CSV holding five industry types.

Folding it into entities was considered and rejected, because there was nothing bulk to fold: five
rows are five ordinary entities, and as entities they gain baselines, conflict detection and
`entity diff`, none of which templates ever had. The argument against folding at the time was that
`truncate` semantics — "this file is the complete contents of the table, delete anything else" —
would have meant reintroducing deletion. Sync has since taken that on for every entity (see
**Existence**), so the gap templates filled is closed rather than merely dropped.

`{{ lookup|… }}` is unaffected: it queries any table regardless of what seeded it.

**Deletion came back, in sync rather than in a command.** `reimport --prune` deleted on a flag whose
output only said "tracked rows to delete: N"; `DBAdapter.DeleteRow` went with it when reimport was
removed, and returned when sync took on the whole existence table. The difference is where the
decision is made: sync deletes only what the plan named and the operator confirmed, one row at a
time, never a whole file at once.

## Status

`joka status` (`internal/status`, `cmd/status`) is an **inventory, not a diff**. It answers "what
is"; a plan answers "what would change". That line is what stops the two being two names for one
thing, and it is the split terraform draws between `plan` and `show`.

```
database   tracking v3 · written by joka 0.14.0
state      the state file and the database agree
           joka.state.json
migrations 29 applied · no drift
entities   6 tracked across 5 files
           devops/entities/local
lock       free
```

**It was built for the orphans.** Most of what it prints was already computed and had nowhere to be
said:

| | Before |
|---|---|
| the state audit | Seven verdicts computed on every write, one acted on. `Describe()` and `NeedsAttention()` had no caller outside the test suite |
| the tracking marker | `meta.Read` was called and the version never shown |
| a held lock | Discoverable only by trying a mutating command and being refused, or by running `joka unlock`, which releases it |
| unkeyed rows | Reported during a sync and no other way |
| snapshots and drift | `migrate snapshot` dumped the DDL; nothing gave the one-line answer |

- **It creates nothing**, which is the rule every other command breaks deliberately. A missing table
  is a finding, not something to fix on the way past. Two reads would create one if called directly
  — `GetLatestSnapshotIndex` ensures `joka_snapshots`, the lock adapter's `GetLock` ensures
  `joka_lock` — so both are gated behind a `TableExists` probe. `TestStatusCreatesNothing` asserts a
  bare database still has no `joka_*` tables after a full report.
- **No `joka:mutates` annotation**, which keeps it out of the upgrade gate, the wrong-database
  refusal and the `joka_meta` stamp. A status that stamped the database would change what it reports
  on, and one refused for describing the wrong database would be refusing the question it exists for.
- **Exit code is always 0** when the report could be built. It is not a gate: `migrate verify` is
  that for schema and `entity sync` for seeds.
- **One unreadable half does not take the other with it.** The reason to run status is usually that
  something is wrong, so each section sets its own `Problem` and the rest still builds. A state
  document that cannot be read — a duplicate `_id` blocking the version 3 upgrade reads exactly this
  way — is itself the finding.
- **Every section always prints**, whether or not it has something to say, so the output reads the
  same shape each time. A missing line is indistinguishable from a section that failed.

Deliberately *not* folded in: `migrate verify`. It is the CI drift gate with a meaningful exit code,
and status must not exit non-zero. Status says "1 table drifted" and names verify for the detail.

## Planned: `joka plan` / `joka apply`

Agreed in design, not built. One command that brings a database up to date with both its
migrations and its seeds, driven by a `joka.yaml` in the directory it runs from — the terraform
shape, which is what joka has been converging on anyway.

**The one hard problem: the data half cannot be planned until the schema half has run.** A migration
that adds a column changes what an entity plan means, because `ResolveRowChanges` reads live rows and
compares columns. Terraform has one dependency graph over homogeneous resources; joka has a hard
phase boundary.

**The approach: speculate and roll back.** Every pending migration already runs in one transaction
(`cmd/migration/up.go`), and PostgreSQL has transactional DDL, so joka can apply the migrations, plan
the entities against the post-migration schema, and roll back. `joka plan` does exactly that and is
read-only overall. `joka apply` speculates, rolls back, prints, confirms, then does the real thing in
a fresh transaction — rather than holding DDL locks on the whole schema while a human reads a prompt.
The advisory lock is held across both passes and the migration set is file-driven, so the plan cannot
go stale in between.

- **Migrations execute twice on an apply.** Rollback is cheap for DDL (it discards rather than
  unwinding), so the cost is the forward pass, and DDL locks are taken for two brief windows rather
  than one.
- **Skip the speculation when nothing is pending**, which is most runs. Plan the entities directly
  against the live schema; the two-pass cost then only lands on runs already doing schema work.
- **The entity plan must read through the same transaction handle**, or it sees the pre-migration
  schema and the whole exercise is pointless. `infra.NewPostgresTxDBAdapter` exists; this is the part
  most likely to be got subtly wrong.
- **Non-transactional DDL fails rather than persisting** — `CREATE INDEX CONCURRENTLY` and friends
  error inside a transaction block. That is not new exposure: `migrate up` already wraps everything
  in one transaction, so such a migration fails today too. Speculation moves the failure from
  apply-time to plan-time, which is earlier and therefore better.
- **Sequences are not rolled back**, so speculation burns primary keys. Deliberately accepted; see
  **Primary key gaps** in the README. The way around it is a throwaway shadow database to migrate
  against, as Atlas does — rejected, because it means provisioning and maintaining a second database
  to make ids look neater.

**Why it is worth doing at all**, beyond presenting one plan: `joka migrate up && joka entity sync`
commits the schema change and *then* discovers the seeds are wrong. The speculative plan is the first
time joka can report that a migration and its seeds disagree without having already applied the
migration.

Still open before building:

1. **`--on-conflict=ask` under `apply`.** The entity half can stop and ask which side wins, and that
   prompt lands after the migration plan is already approved. Either `ask` is refused under `apply`
   (as it already is under `--auto`), or an apply has two interaction points, which undercuts one
   plan and one confirmation.
2. ~~**Root discovery.**~~ Half done, and the destructive half is the done half. A command declares
   the directories it reads (`joka:needs`) and `shared.RequireDir` checks them **before the
   connection is opened** — running `entity sync` from a directory that was not a joka root used to
   open one, run the tracking upgrade, and create `joka_lock`, `joka_meta` and `joka_state` in
   whatever `DATABASE_URL` pointed at, and only then fail on the missing directory. What is still
   open is discovery proper: joka reads `.jokarc.yaml` from the working directory only and never
   searches upward, so a subdirectory of a root is refused rather than resolved. That is the safe
   failure, and `apply` may want the search.
3. **`joka.yaml` vs `.jokarc.yaml`.** The existing file already declares everything needed. Read
   both, prefer the new name, never print the old one.
4. **Detailed exit codes** (0 no changes, 1 error, 2 changes pending), which is what a CI drift gate
   wants and what joka currently overloads onto the conflict exit.
5. **`migrate verify` overlaps `plan`** — verify compares against a snapshot, plan against the files.
   Different questions that will read as the same one.

Build order: `plan` first (read-only, useful alone in CI), then root discovery and `joka.yaml`, then
`apply`, then a `--wait` for the container case (`db.Open` pings and fails immediately, so there is
no retry today).

## `joka apply`

One command that brings a database up to date with both halves of what a root declares: one lock,
one plan, one confirmation.

```
Migrations to apply:
  250202000000  add_tier

Entity files to update (modified):
  w.yaml
    ~ widgets (id=1)
        tier:
          - standard
          + premium
```

**The seeds are planned against the schema the migrations will leave.** That is the whole reason it
is one command rather than two. `joka migrate up && joka entity sync` commits the schema change and
*then* discovers the seeds are wrong; and `entity sync --dry-run` on the same pair fails outright —
`column "tier" does not exist` — because it reads the live row and the column is not there yet.

- **Speculate and roll back.** With migrations pending, joka applies them inside a transaction,
  plans the entities through the same handle, and rolls back. PostgreSQL has transactional DDL, so
  the cost is one forward pass and the rest is discarded. `TestApply/a_dry_run_applies_nothing…`
  asserts the table the migration creates is not there afterwards.
- **Skipped when nothing is pending**, which is most runs, so the two-pass cost only lands on runs
  already doing schema work.
- **The speculative pass captures no schema snapshots** (`ApplyAction.SkipSnapshot`). Capturing one
  reconstructs every table from `pg_catalog` with a query per table, after every migration - for
  onc's 29 migrations that is about 464 round trips, and `apply` was paying it twice for snapshots
  the rollback then discarded. Over a tunnel to another region that is a couple of minutes. Nothing
  in a plan reads a snapshot: they feed `migrate verify` and the drift line in `joka status`, both
  of which read what the real pass wrote.
- **It says what it is doing.** Planning is minutes of work on a remote database, and silence is
  indistinguishable from a hang - which is exactly how it was first reported. Progress goes to
  stderr, so `--output json` still emits one document and a redirected stdout still gets the plan.
- **The entity plan reads through the transaction handle** — `entityinfra.NewPostgresTxDBAdapter`
  and `NewPostgresTxStateBackend` — or it sees the pre-migration schema and the exercise is
  pointless. This was named in the design as the part most likely to be got subtly wrong;
  `TestApply/it_plans_seeds_against_the_schema_the_migrations_will_leave` is the guard.
- **`joka_state` is created outside the speculation.** It is joka's own bookkeeping rather than
  anything the plan describes, and creating it inside a transaction about to roll back would leave
  the real pass to create it again.
- **The real pass is two ordinary transactions**, not the speculative one held open: migrations
  commit, then the sync runs. Holding DDL locks on the whole schema while a human reads a prompt is
  what the rollback exists to avoid.
- **`joka init` is folded in.** Creating the migrations table is idempotent, and making the caller
  run it first defeats the point of one command.
- **One confirmation authorises the deletions in the plan.** Deletions lead the plan, so an
  interactive `apply` has shown them before it asks. `--auto` and `--output json` still need
  `--allow-delete`, because nobody read it.
- **`--dry-run` takes no lock and exits 2 when there is work**, so it is a CI gate for both halves
  at once.

**`ask` is refused under `apply`**, as it already is under `--auto`: the prompt would land after the
plan was approved, giving one command two interaction points. That was open question 1 of the
design; this is the answer. Resolve conflicts with `entity sync --on-conflict=ask`, then apply.

Still not done from the design: a `joka.yaml` distinct from `.jokarc.yaml` (question 3), and root
discovery by searching upward (question 2). Neither blocks the command.

## `joka env` (environment tasks)

Added in 0.18.0. `joka env plan <environment>` and `joka env apply <environment>` run every task an
environment needs, in the order a project file lists them. The design, its decisions and the build
order are in `proposal_environment_tasks_20261204.md`; this chapter describes what is built.

**The project file is `joka.yaml`**, found by walking up from the working directory
(`envtask/infra.FindProjectFile`). It is a different file from `.jokarc.yaml`, which configures one
database root. Its top-level keys are `environments`, `before_deploy` and `after_deploy`, and
nothing else: `LoadProject` refuses an unknown key with its line rather than ignoring it, because a
misspelt key in a file that drives deploys would drop a task or a condition without a word. Keys from
later build steps (`state`, `check`, `once`) are refused as "not in this version".

**`{env}` inside a flow mapping breaks the YAML.** `db.root: { dir: a/{env} }` closes the mapping at
the first `}`. The value must be quoted (`{ dir: "a/{env}" }`) or written in block style. The loader
adds that hint to YAML's own message, which does not point at it.

**Commands run without `.jokarc.yaml` or a connection.** They carry the `joka:project` annotation,
and `PersistentPreRunE` returns before loading configuration for it. `--env` (the dotenv path) does
not apply to them, and the environment is an argument, not a flag, because `--env` was taken.

**The account check comes before any plan.** `PlanAction` collects every environment the selected
tasks use (the one being run, plus any named by `session:`), asks the `Identity` provider which
account each profile is signed in to (`providers/aws.STSIdentity`, `sts get-caller-identity`), and
refuses a mismatch or an unreachable session before it plans anything.

**`db.root` runs joka as a child process** in the root's directory (`envtask/infra.DBRoot`), with
`AWS_PROFILE`, `AWS_REGION` and `AWS_DEFAULT_REGION` replaced by the session's. Plan is
`joka apply --dry-run -o json`; the exit status says whether there is work (0 or 2), and the JSON
counts it. Any conflict makes the root `conflict` rather than `changes`, whatever else is pending:
`joka apply --auto` commits the migrations before the seed sync refuses the conflict, which would
leave the root half applied. Apply is `joka apply --auto` with its output streamed, and without `--allow-delete`: the
environment's plan counted changes and did not name rows, so nobody approved a deletion.

Before running, `DBRoot` reads the root's `.jokarc.yaml` (`config.LoadFrom`) and refuses it when any
profile it names (connection secret, tunnel, state, a secrets source) differs from the session's. A
root names its own profile, and that profile is the one the child uses; without the check, a root
pointing at prod's profile under a test task would be planned and applied against prod.

`joka apply --dry-run` carries the mutating annotation, so planning a root can write to its
bookkeeping in two cases: the root is behind this build's tracking version, which upgrades and
stamps it, or nobody has claimed it yet, which claims it. A claimed root at the current tracking
version is not written to. Plan a remote environment with a released build when the build adds a
tracking upgrade.

**Exit statuses** follow the per-root contract. `plan` exits 0 when nothing is to do, 2 when a task
has work or a conflict, and 1 when a task could not be planned, which wins over 2 because the plan is incomplete.
Under `-o json` a failure returns `shared.ErrFailureReported`, so main adds no second document.
`apply` refuses `-o json`: each task's output streams through it. `apply` refuses to run at all when
any task could not be planned (`app.ErrPlanHasFailures`) or is in conflict
(`app.ErrPlanHasConflicts`), and stops at the first task that fails.

**Providers are keyed by their provider key** in `envtask/app.PlanAction.Providers`. A task whose
kind has no entry (`terraform.root`, `asm.secrets`, `shell` in 0.18.0) is refused with its line
before anything is planned. Adding a kind is a new `TaskProvider` in `envtask/infra` and one map
entry in `main.go`.

## The Go library (`github.com/apsdsm/joka/jokalib`)

`joka.Init`, `joka.MigrateUp` and `joka.EntitySync` run joka's operations from Go, so a consuming
project can migrate and seed in its own tests without shelling out to the binary and without
reimplementing what the binary does.

**Reimplementing it went wrong in practice**, which is why this exists. jjc2's test helpers wrote
their own migration splitter; it disagreed with `db.SplitSQLStatements` about a semicolon inside a
comment, so a migration the tool applied cleanly failed under test — and the rule the team wrote
down, "no `;` in migration comments", described their splitter rather than joka's.
`TestMigrateUp/it_splits_statements_the_way_the_tool_does` is that exact file.

- **It lives one level down, and it is not called `joka`.** The root is `package main`, and moving
  it to `cmd/joka` would change `go install github.com/apsdsm/joka@latest`, which jjc2's
  `test/docker/go-apis.Dockerfile` already runs. A directory named `joka/` was the first attempt and
  broke `go build .`: that command writes a binary called `joka` into the repo root and cannot when
  a directory of that name is there. `.gitignore` swallowed the new package for the same reason —
  its `/joka` entry is the built binary. Callers who want the short name alias it, which is what the
  test file does:

  ```go
  import joka "github.com/apsdsm/joka/jokalib"
  ```
- **Silent by default.** `WithOutput(w)` sends progress somewhere; nothing goes to the process
  stdout otherwise. `RunMigrateUpCommand` and `RunInitCommand` grew an `Output io.Writer` for it,
  nil meaning `os.Stdout` so the CLI is unchanged.
- **The lock is on by default**, and `WithoutLock()` turns it off. It costs nothing against a
  container one test owns and matters against a shared database, so the caller who knows it is
  private is the one who says so.
- **A conflict is an error.** `EntitySync` runs `--on-conflict=fail`. Deciding which side wins is a
  judgement, and a library making it for the caller is how a test helper silently overwrites a
  database somebody was looking at.
- **`EntitySync` deletes rows no file declares**, because there is nobody to confirm with — it passes
  `AllowDelete`, the same bargain `joka reset` makes.

Two things it does not do yet:

- **`EntitySync` ignores `WithOutput`** and writes its plan to stdout. The sync command prints from
  88 places against migrate up's 9, so threading a writer through it is its own change. Under
  `go test` the output is buffered and shown only for a failing test, which is why this shipped
  rather than waiting.
- **The surface is three functions.** It becomes API the moment anyone imports it, so it grows when
  something needs it rather than in anticipation.

Already public and worth knowing before adding to this: `db` and `config` are not under `internal/`,
so `db.SplitSQLStatements`, `db.Open` and the config schema are importable today. So are the
`cmd/*` command structs, which is what this package calls — it exists to fix their defaults, not to
reach anything that was locked away.

## Saying what it is doing

`shared.Activity` reports the phase joka is in while it works. A remote run is minutes of round
trips with nothing on the screen, and silence is indistinguishable from a hang — which is how
`joka apply` against a database in another region was first reported. The work was fine; the absence
of output was not.

| | |
|---|---|
| a terminal | one line, animated in place, cleared before anything else prints |
| a pipe, a file, a CI log | one plain line per phase, no carriage returns |
| `--output json` | nothing at all |

- **It goes to stderr.** A redirected stdout still receives only the command's own output, and
  `--output json` still emits exactly one document — `shared.Progress(jsonOut)` discards it outright
  rather than relying on the stream split.
- **A log is not a terminal.** A spinner rewriting itself with carriage returns turns a CI log into
  one unreadable line, so the animation is off for anything that is not a character device. That
  test needs no dependency and is right for the cases that matter.
- **The line is cleared on Stop**, or the plan that prints next starts over a half-drawn spinner. The
  clear writes spaces, because a shorter message after a longer one would otherwise leave the tail
  of the old one behind.
- **Every order is harmless.** It is held across error paths, so Stop without Start, Stop twice and a
  nil writer all do nothing.

Where it is used: `apply`'s speculative pass (per migration, then the seed plan) and `entity sync`'s
plan, which is a round trip or three per entity and the other place a couple of hundred entities on a
remote database is a wait with nothing to look at.

## Exit codes

| | |
|---|---|
| 0 | nothing to do |
| 1 | joka could not do it, or refused to |
| 2 | there is work: migrations to apply, seeds to change, schema that has drifted |

joka had two, so a pipeline could not tell a database that needs migrating from a joka that could
not reach it — and the only signal for "there are changes" was whichever command happened to refuse,
which is how `entity sync --on-conflict=fail` came to be read as a drift gate rather than as the
refusal it is.

Which commands can return 2: `migrate status` (unapplied migrations), `migrate verify` (drift),
`entity sync --dry-run` (a plan with changes), `entity diff` (a file that disagrees with the
database). `joka status` never does — it is an inventory, not a gate.

- **Both 1 and 2 are non-zero**, so a pipeline testing for failure is unaffected by the split. One
  that wants to tell "the schema moved" from "verify could not tell me" now can.
- **`shared.ErrChangesPending` is what marks the status.** Wrap it when the message is worth
  printing, as `migration.ErrSchemaDrift` does. Return `shared.ErrPendingReported` when the command
  has already printed the plan, the status or the diff — repeating it under `Error:` says it twice,
  and under `--output json` would print an error object after a document that was not an error.
- **`shared.AlreadyReported` is checked before the output format** in `main`, which is what keeps
  that JSON document clean. A dry run with changes prints one plan and exits 2.
- **A declined confirmation is 1, not 2.** Nothing is pending — somebody was asked and said no.
- **`entity diff` does not count moves.** A row that shifted position because something was inserted
  above it is re-recorded without being written to, so counting it would report work pending for a
  file that needs none.

## `--wait`

`--wait 30s` retries the connection until the deadline instead of failing on the first ping.

Every consuming project's container entrypoint had grown its own readiness loop, each against a
different tool — `pg_isready`, `nc`, a `psql` call — with its own idea of how long to allow.
`db.OpenWait` is one of them, in the tool that needs the database.

- **A DSN joka cannot use is refused immediately**, not waited out. Sitting through thirty seconds
  for a URL that can never work is the opposite of helpful.
- **The retry is on the ping**, because `sql.Open` does not connect.
- **A cancelled context stops the wait.** The caller giving up is not the same as the database being
  slow.
- Zero — the default — is one attempt, so nothing changes for anyone not asking for it.

## Several entity roots

`entities:` takes one path or a list, and the list is synced as one desired state.

```yaml
entities:
  - ../shared/entities
  - ./entities
```

`--entities` repeats for the same effect. One entity that differed in two fields per environment was
duplicated whole before this, and every later edit had to be made in each copy or was forgotten in
one.

- **One root keys files exactly as it always did** — relative to the root. Changing that would make
  every file in every existing project read as modified on the next sync, and regenerate every
  `{{ now }}` in them, for nothing. Several roots prefix the key with the root, because two roots may
  each hold an `admin.yaml` and one key cannot mean both. Moving from one root to a list therefore
  re-keys the files once, which costs one hash rewrite and one regeneration.
- **`EntityFile.FullPath` carries where the file actually is.** It is not part of the state. Rebuilt
  by joining a root onto the key, it stops working the moment the key carries a root of its own —
  and the two places that need it, re-reading a file and writing one back under
  `--on-conflict=ask`, are exactly where getting it wrong is silent.
- **The same root twice is refused**, and so is one root inside another: every file in the inner one
  would be found by both walks, so every `_id` in it is declared twice. The nesting check compares
  absolute paths, because `.` and `./entities` clean to `.` and `entities` and share no prefix.
- **A dotfile is not a seed.** `.jokarc.yaml` matches `*.yaml` as readily as anything else and was
  parsed as an entity file. It only needed a root beside a config, or containing one, and listing
  several roots makes that ordinary.
- `joka entity diff <file>` resolves its argument against each root in declared order.

## References resolve across the set

A file declaring an `_id` is ordered before any file referencing it (`app.OrderFilesByReference`).

A `{{ ref.id }}` resolves against a map holding every tracked row plus whatever this run has
inserted, so on a database that already has the target the order never mattered. On a fresh one it
decided everything, and the order was the filename — a seed referencing an entity declared in a file
sorting later died with `not found in reference map`, and the workaround was to rewrite it as a
`{{ lookup| }}`, giving up the identity joka is built on to work around an alphabetical accident.

- **Ordering is stable.** Anything the references do not constrain keeps its original position, so a
  set with no cross-file references is untouched.
- **The planner and the applier order through the same function**, or the plan would describe
  inserts in an order the apply does not use.
- **Files that reference each other are refused, and named.** Two entities each needing the other's
  primary key cannot both be inserted first; that is unsatisfiable rather than merely unordered.
- **Order within a file is left alone.** Depth-first declaration order is what a reader sees and what
  `_has` means, and the recorded position is the insertion position deletes are sequenced by. An
  entity referencing a later one in the same file is still an error — and the fix is visible in the
  file, where a cross-file ordering problem was not.

## `overrides:` — one entity, values per environment

```yaml
overrides:
  - _id: lgc_client
    redirect_uri: https://test.example.com/callback
```

An override sets column values on an entity declared elsewhere in the set. With several roots the
shared declaration lives in one of them and each environment carries only what it changes.

- **The merge is per column.** Replacing the whole entity would mean repeating every column in every
  environment, which is the duplication this removes.
- **It sets column values and nothing else.** `_is`, `_has`, `_pk` and `_once` say what an entity
  *is*, and an entity that is a different thing per environment is two entities. Naming one of them
  is refused rather than half-honoured.
- **It may add a column the entity does not declare**, because "a field only this environment needs"
  is the same request as "a field that differs". A mistyped name fails at the insert, naming it.
- **An override naming nothing is a problem**, the same rule `moved:` has for `to:`. Doing nothing
  quietly would leave the author believing an environment was configured.
- **Two overrides for one `_id` are refused.** They cannot both be the environment's answer, and
  applying them in load order would make the result depend on a filename.
- **They merge at load, before validation**, so the planner, the applier, the diff and the write-back
  all read one merged declaration and there is no second place that has to remember.
- **An override's file counts as a change to the entity it overrides.** A non-deterministic column
  has no signal but whether its file changed, and the override lives in a different file from the
  declaration - so rotating an `{{ argon2id|… }}` in an override did nothing at all, silently, which
  is the worst way for a secret rotation to fail. `ApplyOverrides` returns _id to the file that
  overrode it and `PlanSyncAction.changed` reads both.

## Values that round-trip

A baseline is the hash of what joka *sent*; the comparison is against what the driver *reads back*.
Two column kinds came back spelled differently from what went in, so live-against-baseline said the
database had moved on a row nobody had touched — every run, for ever.

| | Went in | Came back | |
|---|---|---|---|
| any timestamp | `2026-09-24 05:49:13` | `time.Time`, which `%v` renders `2026-09-24 05:49:13 +0000 UTC` | `canonicalTimestamp` |
| `char(n)` | `country` | `country   `, padded by the column | `GetRow` trims it |

- **Timestamps are canonicalised on both sides**, to RFC3339 in UTC, in `normalizeValue` (the driver
  value) and `HashValue` (the declared string), so the hash and the diff cannot disagree. It hit
  literal timestamps as readily as `{{ now }}`, and the only way round it was to mark every timestamp
  column `_once` — which gives up drift detection on it.
- **Two spellings of one instant now compare equal**: `2026-01-01` and `2026-01-01 00:00:00` become
  the same string. That is the intended reading of a column holding an instant, and the cost of
  having no column type to consult in `normalizeValue`.
- **`alignForDisplay` canonicalises timestamps too**, the way it already did JSON, so a reader
  compares two timestamps rather than one against a differently-spelled one.
- **The `char(n)` padding is dropped where it arrives.** `GetRow` uses `QueryContext` rather than
  `QueryRowContext` for one reason — `ColumnTypes()` — and trims a `BPCHAR` value's trailing spaces.
  SQL says trailing spaces are insignificant in a `char` comparison, so nothing above that line has
  to know. Fixing it in `normalizeValue` instead would have meant trimming every string, which would
  hide a real trailing-space change in a `text` column.

## One error, printed once

A command returns its error and `main` renders it. A command that also prints it says everything
twice.

Every command did. `entity sync` had a `fail` closure that called `PrintErrorJSON` and returned the
error; the others wrote `color.Red("Error: %v", err)` and returned it; `main` then printed the same
error again, and under `--output json` printed a second error object after the first. `migrate
verify` on a database with no snapshot is where it was noticed.

- **Nothing in `cmd/` calls `shared.PrintErrorJSON` any more.** `main` chooses the rendering, which
  is also what lets `AlreadyReported` suppress it for a declined step or a reported plan.
- **A friendly line becomes the error, not a print beside it.** `migrate status` on a database with
  no table returns `migrations table does not exist: run 'joka init' first`, where it used to print
  that and then let `main` print the bare sentinel underneath.
- **A warning is not an error.** `migrate consolidate` could not always list the directory afterwards
  and printed a warning — but returned the error under `--output json`, failing a run that had
  already committed and succeeded. It warns in both modes now and returns nil.

## Identifying the build

`joka version` and the `joka_version` stamped into `joka_meta` are `release` for a build made from a
tagged version, and `release+dev.<commit>[.dirty]` for anything else.

A dev binary and the release it was branched from both reported `0.14.0`, so `joka_meta` could not
say which had last written a database, and neither could anyone comparing two environments.

- **From `debug.BuildInfo`, not `-ldflags`.** `go install module@version` — how consuming projects'
  images get joka — accepts no linker flags, and this is exactly the build whose identity matters.
- **Only a clean `vX.Y.Z` tag counts as a release.** `go build` in a tagged repo synthesises a
  pseudo-version (`v0.14.1-0.20260924055729-20c4d2cb850e+dirty`) that names a release which does not
  exist and reads like one that does.
- `release` in `buildinfo.go` is what the versioning procedure bumps.

## Requests from consuming projects

Raised from jjc2 on 2026-09-24, agreed in this order. The order is by damage prevented, not by size.

| | | Status |
|---|---|---|
| Declined step exits non-zero; a fresh database is quiet | | **Done** |
| A database remembers which root owns it, and the root is the environment label | 3, 6 | **Done** — see **Root ownership** |
| Deletion is loud under `--auto` | 4 | **Done** — see **`--allow-delete`** |
| A Go library entry point | 8 | **Done** — see **The Go library** |
| `--wait` for containers | 9 | **Done** — see **`--wait`** |
| Detailed exit codes | 11 | **Done** — see **Exit codes** |
| References resolve across the whole set | 2 | **Done** — see **References resolve across the set** |
| `entities:` accepts a list | 1 | **Done** — see **Several entity roots** |
| Per-environment value overlays | 7 | **Done** — see **`overrides:`** |
| SSM tunnel as a connection source | 5 | **Done** — see **The SSM tunnel**. Three defects from the jjc2 trial are fixed; the live AWS path is still unverified |

**The trial.** jjc2 ran `joka-dev` (20c4d2c) against its real seeds on a throwaway database on
2026-09-24. Eight items worked as built; three had defects, all now fixed:

| | |
|---|---|
| 5 | `params:` never reached the CLI; a dying session took 30s and lost the CLI's message; `source: env` had to repeat the host |
| 7 | a rotated `argon2id` in an override did nothing |
| 11 | `migrate verify` printed its error twice — which turned out to be every command |

It also confirmed what the rows are meant to be: ONC 160/160 and JinjiCrew 9/9, identical to their
assembled pass, so their assembly script and its check can go. And it found the cause of the
timestamp bug, which is now fixed — see **Values that round-trip**.

**Deletion is loud** reverses a rule this file currently states on purpose — that `--auto` and
`--output json` skip the confirmation, so a CI run deletes without being asked. jjc2's CI deleted 16
mappings under exactly that rule. The replacement is `--allow-delete`, required when a
non-interactive run would delete anything, with `reset` exempt. A count cap was considered and
rejected: it invites arguing about N.

**A Go library entry point** is done — see **The Go library** above. One correction to the scoping
note it was written from: the logic was never locked away. `db`, `config` and `cmd/*` are all
outside `internal/`, so jjc2 could have called `db.SplitSQLStatements` all along. What the package
adds is defaults a program wants rather than access it lacked.

**`entities:` accepts a list** was scoped from a worry about `State.Files` being keyed on path. The
answer turned out to be that `DiscoverEntityFiles` returns paths relative to the root, so two roots
would both have produced `admin.yaml`. No tracking version bump was needed in the end: one root keys
files exactly as before, and only a list prefixes them. See **Several entity roots**.

**References resolve across the set** was worth doing whether or not the list landed, and is done.

## Upgrading a database from 0.13

Reproduced against a real 0.13 database built with the 0.13 binary, not a synthetic one. **The
database side migrates cleanly and needs nothing done to it.** What fails is the seed files.

`joka entity sync` runs the tracking upgrade (v1 → v2 → v3) successfully, drops `joka_entities` and
`joka_entity_rows`, stamps `joka_meta` — and *then* refuses:

```
Upgraded tracking to version 2: make _id the identity of a tracked row
Upgraded tracking to version 3: move entity tracking into one joka_state document
entity set is not valid: 5 entities without an _id
```

0.13 matched entities to rows by position, so a 0.13-era project has no reason to have written an
`_id` on anything. 0.14 requires one on every entity. **The whole upgrade is: add an `_id` to each
entity and sync.** Adoption then finds each existing row by its unique key and claims it — no
duplicates, no deletions, no data touched.

Nothing needs wiping. Dropping `joka_migrations` or the tracking tables would be strictly worse: it
throws away the applied-migration history and the snapshots, to fix a problem that is in the YAML.

**The residue this used to leave, and no longer does.** A 0.13 database tracks rows with no `ref_id`,
which the v3 upgrade carries into `Unkeyed` rather than losing. Once the entities gain an `_id` and
adopt those same rows, the state held each row twice — once keyed, once not. The unkeyed copy named a
row somebody already owned, nothing could act on it, `entity forget` was gone, and `joka status`
reported it as a finding for ever.

`ApplySetAction` now sweeps them: any unkeyed row whose (table, primary key) a keyed entity owns is
dropped (`State.ForgetUnkeyedAt`). It is the same rule that stops a rename deleting the row it
renamed — one database row is represented once. An unkeyed row *nothing* claims is still kept and
reported, because joka genuinely cannot tell whether a file declares it.
`TestAdoptingClearsThePreIDTrackingForTheSameRow` and
`TestAnUnkeyedRowNobodyClaimsIsLeftAlone` guard both halves.

Measured end to end on tic_main's schema seeded by 0.13: 6 tracked rows with 5 unkeyed, in → 6
entities tracked, 0 unkeyed, no duplicate rows, second run a no-op.

## Entity identity (`_id`)

joka identifies every seeded row by its `_id`. This is being moved to gradually; the steps done so
far and the ones still open are recorded here.

### The invariants

- **Every entity declares an `_id`.** An entity without one cannot be matched across an edit, so
  there is no way to say which row it became.
- **No `_id` is claimed twice.** One `_id` identifies one row.
- **Scope is the loaded set, not the filesystem.** Uniqueness is checked across the files the
  resolved `entities:` directory contains. Parallel per-environment trees (jjc2 has `local/`,
  `dev1/` and `e2e/`) deliberately share `_id`s — they are the same logical entity for different
  environments and only one set is ever loaded. Checking any wider scope would reject a correct
  arrangement. It follows that an `_id` is unique *per database*, not universally.

`app.ValidateEntitySet` checks both and returns **every** problem rather than the first: a set that
has never been validated usually has several, and fixing them one error message at a time is
miserable. `EntitySetError` renders them into one error wrapping `domain.ErrEntitySetInvalid`.

It is the only validator. `ValidateRefIDs` (per file, duplicates) and `validateAllHaveRefID` (per
file, missing) checked the same two invariants over one file at a time and are gone, along with
`ErrDuplicateRefID` and `ErrEntityMissingRefID`. Every command that writes loads the whole set
through `cmd/entity.loadSet` and validates it — `reimport` and `update` read one file each until
now, which is how they could write a set sync would refuse and, since the state document keys on
`_id`, quietly take over an `_id` tracked somewhere else.

### Remote state (`state:` block)

`internal/providers` has a third interface, `StateStore` (`Read`/`Write` of bytes against a `StateRef`), beside `Secrets` and `Tunnel`. `internal/providers/aws/state.go` registers it as backend `s3`. `entity/infra.StateStore` is what callers hold: `FileStore` for the local file, `RemoteStore` for a provider, chosen by `infra.NewStateStore(explicit, profile, remote)`. The wrong-database check, `joka status` and the post-commit write all go through it.

- **S3 replaces the local file** rather than adding to it. Two copies could disagree, and the audit would then have to say which one it read.
- **`state:` plus `--statefile` is refused**, not resolved by precedence: both answer where the state lives.
- **A read that fails for any reason other than a missing object fails the command.** `refuseWrongDatabase` runs before a write, and treating "could not look" as "no file" would turn off the check exactly when S3 is unreachable.
- **The write is a plain `PutObject`** with no `If-Match`. The advisory lock serialises mutating commands per database; conditional writes would add a retry path for a race the lock already prevents.
- **`endpoint:`** switches to path-style addressing, for MinIO and for the fake S3 server in `state_test.go`.

### Where it is enforced

- **`entity sync`** validates the whole set before writing anything, and refuses.
- **`entity diff`** names the entities and rows with no `_id` (`UnkeyedDeclared`, `UnkeyedTracked`),
  which is what stops an identity match. Choosing an `_id` is a decision about what the entity is, so
  no command can do it for you.
- Sync now **parses every file**, including ones the content hash says are unchanged: `_id`
  uniqueness is a property of the whole set, so an unchanged file still has to be read to know what
  it claims. The hash decides whether a file is *written*, not whether it is *read*.

### Reserved keys

`_is` (table), `_id` (identity), `_pk` (primary key column, defaults to `id`), `_has` (children),
`_once` (columns seeded on insert and owned by the database after).

`_key` was added and removed in the same session. It named a column that identifies a row in the
database independently of its primary key, for adopting a row joka did not insert. It was never
wired to anything, and shipping an inert reserved key invites someone to write it and expect a
behaviour that is not there. Adoption was built later on the unique constraints already in the
schema instead — see **Adoption** under Convergence — so `_key` is not coming back.

`_pk` is a candidate for the same treatment: it is used 0 times across jjc2's 294 entities, every
seeded table has `PRIMARY KEY (id)`, and joka could read the column from `pg_index` instead of being
told. Not done.

### Still open

1. ~~Validation: `_id` mandatory and unique.~~ Done.
2. ~~Re-key `joka_entity_rows` on `ref_id`.~~ Done — see **Tracking upgrades** below.
3. ~~Identity matching in sync.~~ Done — see **Identity matching** below.
4. ~~Adopting a row joka did not insert.~~ Done — see **Adoption** under Convergence.
5. ~~Bulk action on entities declared nowhere.~~ Done — sync deletes them; see **Existence**.
6. Infer the primary key column and retire `_pk`.

## Tracking upgrades

`internal/upgrade` moves a database's `joka_*` bookkeeping to `meta.TrackingVersion`. One place
records what each bump does, because the alternative — format changes absorbed by sniffing,
scattered across whichever adapter noticed — is how joka got three undocumented format changes with
no way to tell them apart.

```go
var Steps = []Step{
    {To: 2, Describe: "...", Blockers: ..., Apply: ...},
}
```

- **Upgrades run automatically, but only when safe.** Each step's `Blockers` inspects the data first
  and returns what stands in the way; `Run` refuses with that list rather than applying. The common
  case is invisible, the case needing a human is loud. This avoids the boot-blocking stop a
  mandatory `joka upgrade` command would put in every `&&` chain.
- **Only mutating commands upgrade.** Read-only commands work fine against a database that is behind
  or blocked — `entity diff` still works, and the refusal names what stands in the way.
- **A blocked upgrade changes nothing**, including the version stamp, so a retry starts from a state
  that was described. `Apply` must be idempotent.
- **Steps add constraints, never rewrite data.** An upgrade may add an index or a column; it must not
  change what a row means.
- **`meta.PreMarkerVersion`** is what a database with tracking tables but no `joka_meta` reads as.
  It must not default to the current version — that was a real bug in the first draft: every
  un-upgraded database looked upgraded, so no upgrade ever ran.
  `TestPreMarkerDatabaseIsNotMistakenForCurrent` guards it.

### Version 2: _id is the identity of a tracked row

A unique index on `joka_entity_rows.ref_id`, and `ref_id` required. `entity_file` stays on the row
as metadata — where the entity was last declared — and is no longer what identifies it.

Blocked by two things, both real rather than theoretical:

- **Rows with no `ref_id`**, synced before joka recorded one. Nothing removes them automatically:
  sync reports them, because an unkeyed row cannot be matched to a declaration either way.
- **An `_id` claimed by more than one tracked row.** Version 1 allowed this because it keyed on the
  file, so two entity sets seeded into one database (a `dev1/` and a `local/` tree of the same
  seeds) both claim the same `_id`s. One claim has to go.

Nothing writes a row with an empty `_id` any more: `ValidateEntitySet` refuses the whole set before
anything is applied, and the two commands that used to bypass it are gone.

### Version 3: entity tracking is one document

`joka_state`, keyed `entities`, holding the `domain.State` JSON. `joka_entities` and
`joka_entity_rows` are read into it and dropped.

It blocks on **one** thing: an `_id` claimed by more than one tracked row. The document is a map
keyed on `_id`, so two rows under one key is not a hard case, it is an impossible one.

A row with **no** `_id` is deliberately not a blocker, and version 2 no longer blocks on one either.
It used to, and the refusal named mutating commands as the remedy — both of which
the same refusal blocked, along with `drop` and `reset`. A database in that state had no joka command
that could move it; tic_main was found in exactly that state. Those rows go into the document's
`Unkeyed`, where sync reports them and nothing deletes them — joka cannot tell whether a file
declares a row it cannot key.

**`drop` and `reset` are not gated on the upgrade at all** (`joka:wipes`). They destroy the tracking,
so upgrading it first is meaningless, and being unable to reset a database because its bookkeeping
needs attention is the wrong way round.

The step is idempotent by construction: the backend's `Load` prefers the document, so a retry after
a partial run reads what was already written rather than the tables it is in the middle of replacing.

Version 2's unique index now lives for microseconds — step 3 drops the table it is on. It stays
because removing a step renumbers history, which is the one thing the version marker exists to
prevent. Its blockers are what carry the value.

## Entity state (`domain.State`, `app.StateBackend`)

What joka last applied to one database, as one value rather than a set of queries.
`proposal_entity_convergence_20260918.md` is the plan this belongs to; it exists because the tracking
tables were never one artifact — their shape and meaning lived across six commands, each reading the
columns it happened to need, which is how three undocumented format changes got in.

```go
type State struct {
    Version  int                    // domain.StateVersion
    Files    map[string]FileState   // path → content hash
    Entities map[string]EntityState // _id → table, pk, file, position, baseline
    Unkeyed  []TrackedRow           // rows with no _id
}
```

- **`EntityState.Columns` is the baseline**: the SHA-256 of every value joka last applied, keyed by
  column. It is the third point a merge needs — with the declaration and the live row it says which
  side moved, where two points can only say that they differ. Recorded on every insert and on every
  update, because the row was just rewritten.
- **It stores hashes, not values**, for three reasons in order of weight. Secrets: `resolveColumns`
  turns `{{ asm.… }}` into the actual secret before inserting, and the planner goes out of its way
  never to materialize one — storing values would undo that and put Secrets Manager plaintext into
  any state anyone copies. Size: 64 bytes a column whatever it holds, so a large JSON column does
  not bloat the document. And nothing needs the value back, because both sides a prompt would show
  are read live.
- **`app.HashValue` renders through `normalizeValue`**, the same rendering the plan compares with, so
  a baseline and a diff cannot disagree about what a value is.
- **A nil baseline reads as "unknown"** — a row written before it existed — and behaves exactly as
  joka did before: every difference is a conflict.

- **Nothing is keyed on the file.** An entity moves between files, so `EntityState.File` records where
  it was last declared and nothing matches on it. `RowsInFile` exists for the places a file is still
  the unit of work — reimport's deletion order, forget's plan, the diff's alignment.
- **`Order` survives for one reason.** Reimport deletes a file's rows in reverse so children go before
  parents, and a foreign key makes that ordering load-bearing. It is not an identity.
- **Row ordering is total.** `RowsInFile`/`AllRows` sort by file, then position, then `_id`. Position
  is not unique within a file — only a dirty file's rows are re-numbered — so without the last key the
  output moves between runs on the same data.
- **`Unkeyed` carries what cannot be represented.** A row written before joka recorded a `ref_id` has
  no key, and dropping it would lose the row it points at. It is carried so a reader can report it;
  resolving it is the tracking version 2 upgrade's job.
- **A duplicate `_id` is refused** (`ErrStateAmbiguous`). Two rows under one `_id` cannot be one map
  entry, and picking one would be worse than saying so. Unreachable after the version 2 unique index;
  reachable on a database whose upgrade is blocked on exactly this.

`StateBackend` is `Load`/`Save` of the whole document, because that is the access pattern every caller
already has. `infra.PostgresStateBackend` stores it as one jsonb value in `joka_state`, keyed
`entities`. `Save` is one statement, so it is atomic on its own and inside the caller's transaction
it commits with the rows it describes. Dropping tracking happens by removing a map entry, never by
failing to mention one, because a caller saves the document it loaded.

**It reads two layouts.** Version 3 and later store the document; versions 1 and 2 decomposed the
same information across `joka_entities` and `joka_entity_rows`, and a database still on version 2 is
read from those. The document wins when both are present — that is a database mid-upgrade, or one
whose `DROP` did not land, and the document is what the current joka wrote. The legacy reader exists
because **read-only commands never upgrade**, so `entity diff` must describe a database no mutating
command has reached.

Only the database backend can write the document in the same transaction as the rows it describes,
which is why it is the default and the only one implemented.

### The state file

After a write commits, the document is materialized to `joka.state.json` in the directory joka was
run from — `joka.<profile>.state.json` when `--profile` is set. That is the terraform arrangement:
state beside the configuration it applies.

`--statefile`, or `statefile:` in `.jokarc.yaml`, overrides it. An explicit path wins over both
defaults including the profile suffix: naming the file is saying where it goes.

**The profile is in the name because one directory syncs several databases.** Without it,
`--profile dev1` would overwrite the state describing `local`, and the next local sync would find its
entities untracked and insert a second copy of every one of them.

**It is not there for durability.** The database backend is transactional and a file is not. It is
there because state that lives inside the database it describes is always self-consistent, so it can
never report that this is the wrong database, or the right one restored from an older dump. Two
markers in `joka_meta` make that comparison possible:

| Key | |
|---|---|
| `state_identity` | a UUID naming this database, stamped once with `ON CONFLICT DO NOTHING` and never rewritten — it travels with a dump, which is the point |
| `state_version` | incremented in the same transaction as the write, because a count that could commit without the write it counts is worse than no count |

`app.AuditState` reads the pair against the file's and returns one of seven verdicts. `joka status`
prints the verdict on its state line, and the refusal below acts on one of them.

| | |
|---|---|
| `agrees` | normal |
| `untracked` | nothing has written state here |
| `no_file` | the database has been synced, but not from this directory |
| `database_untracked` | the database holds no state and a file here describes one — `joka drop`, or a database rebuilt from scratch |
| `database_behind` | restored from a dump, or rolled back — the tracking cannot see this, because it rolled back too |
| `file_behind` | a sync ran elsewhere, or did not finish writing |
| `different_database` | `DATABASE_URL` points somewhere unintended |

**Only `different_database` refuses a write** (`StateAudit.BlocksWrite`), and only because two
identities disagree. `database_untracked` must not: `joka drop` takes `joka_meta` with it, so a
wiped database has no identity while the file beside the checkout still has one, and refusing on
that made `joka drop` followed by `joka init` fail with nothing left to run. `joka reset` hid it,
because its steps are internal calls that never reach the gate.

A database with no state at all is not evidence of anything — it is a fresh one or a just-wiped one,
and syncing into it is the ordinary first run.

**Writing is after the commit and cannot fail the command.** A file cannot join a transaction. The
database is already consistent; an unwritten file is a finding, not a reason to
claim a sync that happened did not. The write goes to a temporary file beside the target and is
renamed, so a reader never sees half a document.

The database copy is still authoritative — the file is a materialized audit copy.
`proposal_entity_convergence_20260918.md` D5 has it becoming a journal that is expunged once the file
is written, which is not done.

### Who loads and who saves

- **Read-only commands** (`entity diff`) load once on the raw connection and pass the value to the
  actions. The actions take a `*domain.State`, not a backend, so they cannot write and cannot create
  a table — which is what keeps the diff read-only.
- **Writing commands** load *twice*: once outside the transaction for the preview, and once inside it
  in the action that writes. `entity sync` previews with `PlanSyncAction` on the outer read and
  applies with `ApplySetAction` on the inner one. Making the apply consume the previewed plan instead
  is `proposal_entity_convergence_20260918.md` D10, and is not done.
- **`app.DBAdapter` carries no tracking at all** — seven methods, all of them operations on the
  seeded tables (`InsertRow`, `UpdateRow`, `DeleteRow`, `GetRow`, `TableExists`, `RowExists`,
  `LookupValue`). Reading or writing what joka tracked goes through the backend, so there is one
  implementation of that SQL rather than two.
- **Reimport and update require an `_id` on every re-inserted row** (`ErrEntitySetInvalid`). The
  PostgreSQL adapter's `RecordEntityRow` used to enforce that and the actions now do, which means the
  unit tests see the same refusal the database gave.

## Convergence (`entity sync`)

The seed files are the desired state. Every declared entity is compared against the database,
whether or not its file changed — that is what makes a row deleted or edited out of band visible at
all, and it is the finding `--force` was added for and never fixed.

`app.ClassifyColumn` compares three points:

| declared vs baseline | live vs baseline | verdict |
|---|---|---|
| same | same | unchanged |
| changed | same | **push** — only the file moved |
| same | changed | **conflict** — the database moved |
| changed | changed | **conflict** — both moved |

- **A nil baseline reads as push, not conflict.** The absence of a record is not evidence that the
  database moved, and treating it as one would make the first sync after the version 3 upgrade a
  wall of conflicts on a database where nothing is wrong. Push is what joka did before the baseline
  existed, so an un-baselined row behaves as it always has and gets a baseline on the way through.
- **`HashValue` canonicalises JSON**, the way `valuesEqual` does. PostgreSQL renders `jsonb` in its
  own key order with a space after each colon, so hashing raw text made every JSON column's baseline
  differ from the value it was taken from.
- **A non-deterministic column gets half the comparison, and it is the important half.**
  `{{ now }}`, `{{ argon2id|… }}` and `asm.*` re-resolve to a new value every run, so
  declared-against-baseline always reads as changed and says nothing. But the baseline holds the
  hash of what joka **actually inserted** — a concrete timestamp, a concrete argon2id digest — so
  live-against-baseline says exactly whether the database moved. A password somebody reset is drift
  joka can see (`appendRegenerated`):

  | live vs baseline | |
  |---|---|
  | same | the database holds what joka wrote — rewrite only when the file changed, or every boot churns every `created_at` |
  | different | the database moved: conflict |
  | no baseline | nothing to compare against; fall back to the file hash |

  Neither side's value is ever shown for these. A fresh hash tells the reader nothing, and an
  `asm.*` secret must not be printed — the planner goes out of its way not to resolve one. The
  conflict names the column and carries `LiveHash` so conceding it can record the right baseline.
- **The content hash no longer gates the comparison.** It decides which files get their hash
  rewritten, and it carries the "did the author change this" signal for the non-deterministic case
  above. A file that is modified with nothing to apply — an edit that makes the declaration match
  what the database already holds — still gets its hash recorded (`refreshHashes`), or it reads as
  modified forever.
- **`--force` is gone.** It existed because the hash was the gate.

### Existence

Column values converge three ways; existence converges on a truth table, because there is no third
point for it to disagree about. The state says joka put a row somewhere, and a row is either there or
not — so unlike a column, existence has no conflict to arbitrate and needs no policy flag. The gate
is the plan and the confirmation, the way terraform does it.

| in the database | declared | tracked | |
|---|---|---|---|
| ✓ | ✓ | ✗ | **adopt** — claim it, record the tracking |
| ✓ | ✗ | ✗ | not joka's concern; it never sees it |
| ✓ | ✗ | ✓ | **delete** the row |
| ✗ | ✓ | ✓ | **insert** it again, re-point the tracking |
| ✗ | ✗ | ✓ | **drop the tracking**, nothing to delete |
| ✓ | ✓ | ✓ | the normal case: converge the columns |
| ✗ | ✓ | ✗ | insert |
| ✗ | ✗ | ✗ | nothing exists |

- **A renamed `_id` is not a delete.** The new `_id` adopts the row by its unique key while the old
  one is declared nowhere, so without a check the adoption and the delete name the same primary key:
  the row is destroyed and the state is left pointing at a row that no longer exists. The plan drops
  any delete whose (table, primary key) an adoption claimed this run, and reports it as a rename
  instead. `TestRenamingAnIDKeepsTheRow` guards it.

  This is the case terraform needs a `moved` block for. joka infers it whenever the natural key stays
  put; a rename that *also* changes the unique key is a delete and an insert, and nothing can tell it
  apart from one without being told.
- **Deleting is the only irreversible thing sync does**, so `ApplySetAction` executes the list the
  plan produced rather than recomputing it — the same reason it executes `ColumnsToWrite`. The plan
  names every row, and names them **first** — see **`--allow-delete`** below, which is also what a
  non-interactive run needs before it may delete at all.
- **Children before parents.** `Order` is the insertion position, and deletes are sorted by file then
  descending order so a foreign key inside the seeded set is satisfied. A foreign key from outside it
  is not something joka can order around: the delete fails with `ErrForeignKeyConflict` and the
  transaction rolls back.
- **A row with no `_id` is never deleted.** joka cannot match it to a declaration at all, so "no file
  declares it" is not something it knows, it is something it cannot tell — and the difference
  matters, because the first sync after a version 1 database's upgrade would otherwise remove every
  row written before joka recorded `_id`s. Those stay in `Undeclared` and are reported.
  `TestApplySetNeverDeletesARowItCannotMatch` guards it.
- **`forgetEmptyFiles` covers deletion too.** It used to return early unless something had moved, so a
  deleted seed file left its record in the state for ever; now any file that declares nothing and
  holds no rows is dropped.

This replaced "nothing is ever deleted, a tracked entity no file declares is reported". That rule
came from the reimport era, when the only thing that deleted took every row in a file with it. It
left joka half-converged: it would insert what the files gained and never remove what they lost, so a
seed set could only ever grow.

### `removed:` and `moved:` — state operations as declarations

An entity file may carry a `removed:` list beside its `entities:`. It is not a declaration of desired
state; it is a state operation, declared so that it happens once per database rather than once per
operator.

```yaml
removed:
  - _id: api_key_web
    keep: true      # drop the tracking, leave the row
  - _id: legacy_grant
                    # no keep: the row is deleted
```

`keep: true` is the only way to stop owning a row without deleting it — the cell the existence table
does not have. Without `keep` the outcome is the same one an undeclared entity gets, said out loud in
the file.

**Why a declaration rather than a command.** `entity forget` could only ever act on whichever
database the person running it was pointed at; every other environment carried on tracking a row
nobody meant to own, and nothing in version control recorded the decision. This is the same move
terraform made from imperative state surgery to `moved` / `import` / `removed` blocks that live in
the configuration: reviewable in a pull request, visible in the plan before it happens, applied by
everyone including CI, idempotent, and deletable once every environment has caught up.

- **An entry that matches nothing does nothing, silently.** It is absent from the plan rather than
  reported as stale. That is what makes it safe to leave in the file until every database has applied
  it, and deciding when that has happened is the author's judgement — joka never suggests deleting
  one. `TestAnAppliedRemovalIsSilentAfterwards` guards it.
- **`keep` needs no tombstone.** Adoption only looks for a *declared* entity, and the premise of a
  removal is that nothing declares it any more, so a released row is never claimed back.
  `TestAKeptRowIsNotAdoptedBackLater` guards it.
- **An `_id` cannot be both declared and removed** (`ProblemRemovedAndDeclared`). The two say opposite
  things about one row, and guessing which the author meant would be worse than refusing.
- The removal path owns its `_id`, so `planUndeclared` skips it: otherwise both would act on the row.

A file may also carry `moved:`, for the rename joka cannot infer:

```yaml
moved:
  - from: api_key_web
    to: api_key_browser
```

Most renames need no declaration. When any unique key survives, adoption finds the row again and sync
reports it as a rename by itself — `api_keys` has two, so changing only `xid` is still inferred. When
*no* unique key survives, the rename is indistinguishable from a delete plus an insert, and joka
cannot tell which it was. That is the case this is for, and it is the same case terraform needs a
`moved` block for.

- **The move runs before anything else reads the state** (`applyMoves`), because a move says what the
  state already was. Reconciliation has to see the post-move world, or the old `_id` reads as declared
  nowhere and the new one as untracked — a delete and an insert, which is what the block exists to
  prevent. The planner applies it to its own copy and the applier to the one inside the transaction,
  through the same function, so the plan cannot describe a move the apply performs differently.
- **`to:` must be declared and `from:` must not** (`ProblemMoveTargetUndeclared`,
  `ProblemMoveSourceDeclared`). The first is what stops a typo being data loss: the move would
  succeed, and the very next rule deletes a tracked entity no file declares. The second is the file
  saying both "this entity exists" and "its record belongs to another name".
- **A move that would collapse two `_id`s into one is refused** (`State.Rekey` returns false). One
  row's tracking would be dropped silently.

Adoption is the remaining piece: it is the `import` case, inferred rather than declared, because the
unique key already says which row an entity is.

### Adoption: claiming a row joka did not insert

An entity with no tracked row may still be in the database — someone seeded it before joka, or
before joka tracked rows by `_id`. `app.adopt` looks for it and claims it instead of inserting a
second copy on top.

Without this, the first sync any existing joka user ran under the `_id` model died on whatever
unique constraint the existing row occupied. tic_main's died on `api_keys_xid_key`, and there was no
way forward short of dropping the data.

- **The row is found by a unique index, read from `pg_index`.** Not by a new reserved key: 17 of the
  18 tables jjc2 seeds already declare `UNIQUE (xid)`, so the schema has already said what identifies
  a row and `_key` would have been a second, weaker copy of that. `UniqueKeys` returns them narrowest
  first, because a single-column natural key is a better statement of "the same row" than a wide
  composite that happens to match. Partial and expression indexes are excluded — neither identifies
  a row by the values an entity declares.
- **Only literal declared values match.** A template resolves to something joka cannot predict
  (`{{ now }}`) or to a primary key that may not exist yet (`{{ ref.id }}`), so a key containing one
  cannot identify an existing row and that index is skipped. Matching on the declared values in
  general would be worse: the case adoption exists for is the row that is there and *differs*, so a
  match on everything would miss exactly the rows it is meant to find.
- **No unique index means an insert**, as before. On a fresh database that is correct, and on a table
  with no unique constraint joka cannot do better than it ever could.
- **An adopted row gets a nil baseline, which reads as push**, so the declaration is written over
  whatever it holds and the plan lists every column it changes. The seed files are the desired state;
  a row joka is being told to own ends up saying what they say. Nothing new implements that — it
  falls out of the three-way comparison.
- **An adoption counts as a change even when every column agrees.** Nothing is written to the row,
  but joka takes ownership of it, and `HasChanges` and the no-transaction early return both have to
  say so or the next run adopts it again.
- **The adopted primary key goes into the plan's `refMap`.** Every parent-child seed on a database
  being claimed for the first time needs it; without it the plan dies with "not found in reference
  map".
- **The claim is printed, not counted.** The rows were put there by something other than joka and are
  about to be written over, so the plan names each one and the column it matched on. At jjc2's scale
  that is 294 lines, which is too many — the list wants the same cap `reportUndeclared` uses.
- **Each table's unique indexes are read once per run** (`keyCache`), not once per entity. Measured at
  jjc2's shape — 294 entities over 18 tables — asking per entity was 294 catalog queries where 18
  would do, 23% of every round trip a first adoption made.

**Measured cost**, 294 entities over 18 tables, counted from `log_statement='all'`:

| | queries | local | @10ms | @30ms |
|---|---|---|---|---|
| first adoption | 944 | 0.32s | 9.8s | 28.6s |
| steady state | 310 | 0.05s | 3.1s | 9.3s |
| `joka status` | 11 | 0.01s | 0.1s | 0.3s |

These figures predate **Reading in bulk** below. Adoption was 3.2 round trips per entity: one
`FindByUniqueKey`, and two `GetRow` (`liveBaseline` and the plan's own read of the same row). The two
reads are now one; `FindByUniqueKey` is still per entity.

### Reading in bulk

The plan reads each tracked row once, and a read cost one round trip, so planning was one round trip
per entity whether or not anything had changed. Measured on 2,850 entities over three tables, counted
from `log_statement='all'`:

| | before | after |
|---|---|---|
| `entity sync`, nothing changed | 2,868 queries | 21 |
| `entity diff` of one 285-entity file | 578 | 14 |

At 10 ms a round trip the first row is 29 s of waiting for a sync that does nothing.

- **`app.readCache` wraps the adapter for the plan and the diff.** `prefetch` reads each table's
  tracked rows in one `WHERE pk = ANY(...)` query over the union of the columns its entities declare,
  and the per-entity `GetRow` that follows is answered from memory. `prefetchLiveness` does the same
  for the existence check on rows no file declares. A repeated `{{ lookup|… }}` that found its row is
  remembered; one that did not is asked again.
- **It is never given to the apply.** The apply writes, and a cache of what rows held before would
  answer for rows it has just changed. The cache is built inside `PlanSyncAction.Execute` and
  `DiffEntityAction.Execute`, so nothing outside them can hand it on.
- **The bulk methods are optional.** `BulkReader` (`GetRows`, `RowsExist`) is asserted on the adapter,
  and an adapter without it is read a row at a time as before. `DBAdapter` did not change.
- **A failed bulk read is not reported where it happens.** The per-row read that follows asks for the
  same rows and names the one it concerns. Inside the transaction `joka apply` plans in, a failed
  statement aborts every later one, so the cache keeps the first error and returns it in place of
  `current transaction is aborted`.
- **The apply resolves only the columns it writes.** `update` resolved every declared column and then
  discarded the ones the plan had not named, which for an `argon2id` column was a hash computed to be
  thrown away. `writableNames` is the one definition of which columns those are.
- **`argon2id` values are computed ahead, in parallel** (`prehash`). A hash is about 25 ms of wall time
  and was resolved inline between database writes. A first sync containing 950 hashes went from 25 s to
  14.6 s. Four workers is the cap: each holds 64 MiB, and on 16 cores two workers took 18.4 s, four
  16.1 s and eight 19.9 s, so memory bandwidth rather than core count is the limit. Each row still
  gets its own salt.

Not done:

- **Inserts and updates are one statement each.** A first sync of 2,850 entities is about 5,700 round
  trips. Batching inserts changes the order serial keys are assigned in, so it is a decision about what
  a seeded id means rather than an optimisation.
- **`FindByUniqueKey` is per entity**, which only a first adoption pays.

Adoption is what makes the `state_identity` marker load-bearing rather than informational.
Before it, a sync against the wrong database announced itself with a duplicate key; now it would
claim the rows it found. `refuseWrongDatabase` in `main.go` runs on the same annotation as the
upgrade gate and refuses every writing command when the state file's identity disagrees with
`joka_meta` (`StateAudit.BlocksWrite`, `domain.ErrWrongDatabase`). Only the identity refuses — a
version disagreement does not change what a run does, because joka loads what it applies from the
database. `drop` and `reset` skip it, the same way they skip the upgrade.

### `--allow-delete`

A run with nobody watching must be told, once, that it may delete.

The confirmation is what gates deletion on an interactive run, and `--auto` and `--output json` skip
the confirmation — so a CI run deleted whatever the plan named, including rows lost to a mistyped
entities directory or a seed file deleted by accident. jjc2's CI removed 16 mappings that way. The
plan had said so; nothing required anyone to read it.

- **Only rows nothing declares are gated, and the line is whether a human said so in a file.** A
  delete in `plan.Deletes` is caused by *absence* — no file declares the entity any more — which is
  what a mistake looks like. A `removed:` entry is caused by *presence*: somebody wrote the `_id`
  down and a reviewer saw it, which is the whole reason that block exists. Gating the reviewed form
  too would put friction on the path joka wants people to use. `Forgets` drop tracking and delete no
  row.
- **An interactive run needs nothing.** The plan was printed and somebody typed `yes`.
- **`reset` sets it internally.** It dropped every table a moment earlier by design, so there is
  nothing left to protect and a tracked row nothing declares is debris from the database that used
  to be there.
- **Deletions lead the plan.** `printPlan` prints them before inserts, updates and everything else.
  A plan that opens with forty inserts buries the two rows that are about to be gone.
- **The refusal names every row** (`app.DeleteRefusedError`), because the rows are about to be gone
  and the reader is deciding whether that is right — which is not a question a count answers, and a
  count was exactly what jjc2's CI printed. Text output gets `app.DeleteRefusedSummary` instead,
  which counts and points at the list the plan already printed: the same split as `ConflictSummary`
  against `ConflictError`, for the same reason.

While this landed, `entity sync`'s `fail` closure went. It called `shared.PrintErrorJSON` and
returned the error, and `main` prints the same JSON for any error it gets — so every JSON error from
a sync was printed twice. All seventeen call sites were `return fail(err)`, so removing it leaves
`main` as the one place an error is rendered.

### `--decayed`

Treats the seeded data in the database as stale: every declared column of every declared entity is
written, whatever is there, and nothing is reported as a conflict. For the database whose seeds
rotted — hand-edited over a year, or restored from something older than the files — where the answer
is not to resolve the differences one at a time but to declare the files authoritative.

`--on-conflict` has no bearing on it, because under decay there is nothing to have an opinion about.
`_once` is still honoured: it names a column the application owns after seeding, and a stale-seed
sweep is not a reason to reset every password. A column being written whose value is not changing
prints as `(rewritten, unchanged)` rather than as a diff of a string against itself.

### `--on-conflict`

| | |
|---|---|
| `fail` (default) | report, write nothing, exit non-zero — the drift gate, as `migrate verify` is for schema |
| `file` | the declaration wins; write over the database's values |
| `db` | the database wins; leave the column and rewrite the declaration to match |
| `ask` | show each one and decide, rewriting the seed files where the database wins |

`db` and answering `d` to every question are the same run — `app.ResolutionsFor` renders the policy
as the answers it stands for. It did not rewrite the YAML at first, on the reasoning that keeping
the database's value and updating the declaration are different decisions. They are not separable:
without the rewrite the file still disagrees with the database, so the concession had to be recorded
by moving the baseline to the live value, and that reads as "joka applied this" — the next run
called the difference an ordinary push and wrote the file's value back over the value just conceded.
Two runs of the same command gave opposite results. Conceding a column means both things or it does
not converge.

### `ask`, and writing back to the seed files

This is what the model is for. Seeds drift in a dozen places, and the useful question when they do is
"the database says this, did you mean that?" — with joka updating the seed file when the answer is
yes, so the declaration stays true instead of slowly becoming fiction.

- **The bulk question comes first** (`f` / `d` / `r` / `q`). A drifted database usually drifted in one
  direction for one reason, and making someone answer forty times to say so is how a useful prompt
  becomes a thing people pipe `yes` into.
- **Files are rewritten after the confirmation and before the database is touched.** After, because a
  cancel that has already edited the files on disk is not a cancel — the prompt named the files it
  was about to change and then the operator said no. Before, because if the write fails nothing has
  been applied and the seeds are still what they were.
- **`app.SetEntityColumn` edits the parsed `yaml.Node` tree**, not a decoded value, so comments, key
  order, quoting style and `_has:` nesting all survive. These are files a person maintains; a
  write-back that reformatted them would make the diff unreadable and the feature unusable. It does
  not preserve indentation *width* — yaml.v3 re-encodes at a fixed indent, so a four-space file comes
  back with two.
- **`retypeScalar` keeps the author's typing** where the new value still fits it. A zip code declared
  as `"01234"` must not come back as the integer `1234`, and an integer must not come back quoted.
- **A templated column can be kept without being rewritten** (`app.Writable`). Writing a literal over
  `{{ lookup|… }}` would replace the indirection with whatever it resolved to this time, and nothing
  would say so; a regenerated or secret column has no value to write at all. Those are conceded to
  the database — the baseline moves, the declaration does not. That is safe for exactly these
  columns and no others: joka never writes them on the strength of a value comparison, so a baseline
  equal to the live value cannot turn into a push next run.
- **The rewritten files are re-read before the apply.** Their content hash moved, and the copy in
  memory is what joka is about to record; left stale, the next run would report the file modified
  because of an edit joka made itself.
- `ask` needs someone to ask, so it is refused under `--output json` and `--auto`.
- **A file joka rewrote is dirty, and its hash is refreshed with the rest.** Left stale, the state
  keeps the hash of the content from before joka's own edit, so the file reads as modified on every
  run from then on — and a non-deterministic column in it is regenerated every time, because the
  file hash is the only signal joka has for those.
- **One reader for stdin** (`shared.Stdin`). A `bufio.Reader` reads ahead, so a second reader over
  `os.Stdin` finds the bytes the first one already pulled into its buffer. One command asking two
  questions is exactly that case, and the symptom was the confirmation prompt silently taking an
  empty answer and cancelling a run the operator had just agreed to.

`ApplySetAction` takes the decision as `Keep` (`_id` → column → the baseline to record) rather
than a policy enum, so the applier has one concept — "these columns are the database's" — and the
same field carries the per-column answers `ask` produces. The empty string means keep the baseline
the row had: the declaration was rewritten, so the difference is gone from the file and what joka
last applied has not moved. A hash means adopt it, which only a column that could not be rewritten
ever asks for.

**A partial update merges into the baseline, it does not replace it.** The baseline records every
column joka has applied, not the last statement it ran. An update writes only the columns that
differ, so replacing dropped the baseline of every column that happened to agree — and a column with
no baseline is pushed over silently the next time the database moves it, which is the case the
baseline exists to catch. `TestAnUpdateKeepsTheBaselineOfTheColumnsItDidNotWrite` guards it.

### The apply executes the plan

`ApplySetAction` writes exactly what `SyncPlan.ColumnsToWrite` says, per `_id`. It used to decide for
itself: rewrite every column of every entity in a file whose hash had moved. That disagreed with the
plan in three ways, two of them bugs:

- **A clean file was skipped entirely**, so a conflict resolved in the declaration's favour and a row
  somebody had deleted were both planned and then never written.
- **Every column was rewritten**, so a `{{ now }}` moved whenever anything else in its file did.
- The operator answers `ask`'s questions about the plan, so the plan is what has to be executed.

`ColumnsToWrite` includes conflicted columns and lets `Keep` filter them back out. One rule lands all
four policies: under `file` `Keep` is empty so the declaration is written over the drift; under `db`
every conflicted column is kept so none is; under `ask` only the conceded ones are; `fail` never
reaches the apply.

An entity with nothing to write is still **re-tracked** if its position or file moved — an insert
earlier in the file shifts everything after it, and the record of where an entity was last declared
is what error messages and `entity diff` read. Only a file that was actually written gets its content
hash refreshed.

**A tracked row that is no longer in the database is re-created.** `GetRow` reports it as
`ErrRowNotFound`, the plan turns it into an insert and records the `_id` in `Recreate`, and the apply
inserts it and re-points the tracking. The `_id` is the identity; which primary key it holds is not.
Before this the run died reading a row that was not there — the failure `--force` was added for and
never fixed.

## Identity matching (`ApplySetAction`)

`entity sync` matches a declared entity to its tracked row on `_id`, across the whole set. This
replaced matching on (file, position), which is what `AlignTrackedRows` and `ErrStructuralChange`
existed for — both are gone.

What each edit costs now:

| Edit | Before | Now |
|---|---|---|
| add an entity | `ErrStructuralChange` → reimport deleted every row the file owned | one INSERT |
| remove an entity | same | reported as undeclared; nothing deleted |
| reorder entities | refused when keyed, **silently swapped row contents** when not | nothing but re-recorded positions |
| rename a file | orphaned every row, re-inserted duplicates | rows re-pointed; the old record is cleared |
| move an entity between files | same | same |

### Design notes

- **The whole set is read, not one file.** An entity can move between files, so the row it
  corresponds to may be tracked against a file other than the one declaring it. `GetAllTrackedRows`
  is what makes that visible; a per-file read cannot.
- **`refMap` starts pre-populated from every tracked row.** A `{{ ref.id }}` resolves whether its
  target is written this run or was written some previous one — which also makes cross-file
  references work. Files are processed in load order, so a reference resolves when its target's file
  sorts first, the same rule as within a file.
- **An unchanged file is still read.** It contributes its declarations, which is what makes an `_id`
  claimed elsewhere and an entity declared nowhere both visible. Only dirty files are written.
- **An undeclared entity's row is deleted.** See **Existence**. This was the reverse until the
  truth table landed.
- **A table change is refused** (`ErrEntityTableChanged`). An `_id` names one row; the same `_id` on
  a different table is a different thing wearing the same name, and guessing would be worse.
- **`forgetEmptyFiles`** drops the `joka_entities` record of a file that is gone and whose every row
  moved elsewhere. Without it a rename leaves a permanent ghost nothing but a manual forget clears.
- **The plan runs before the early return.** A run with no dirty files can still have something to
  report: deleting a file leaves every other file unchanged, and its entities declared nowhere.
  Found by testing a deletion, not by review.

### Transaction discipline

Identity matching made a latent bug reachable and it is now fixed: `joka_entities` DML and every
tracked-row read run on the adapter's `DBTX` handle, not the raw connection. A run that re-points a
row and then asks which files still hold rows must see its own writes, and a rolled-back sync must
not leave a file recorded as synced with no rows behind it. Only DDL (`Ensure*`) still uses the raw
connection, because DDL cannot run in the transaction.
