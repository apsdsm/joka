# Proposal: environment tasks — secrets, Terraform and hooks beside migrations and seeds

Status: **open**, written 2026-12-04 from a design discussion during onc_main's release 12. Step 1
of the build order is built in joka 0.18.0 (2026-12-10).

**Version:** joka 0.17.0 (`544a17c`) · **First user:** onc_main

## Summary

joka plans and applies one database root at a time. This proposal adds a project file, one per
repository, that lists every task an environment needs before a deploy, in order: secrets in AWS
Secrets Manager, joka's own database roots, Terraform roots, and shell hooks. `joka env plan test`
reports what each task would change; `joka env apply test` runs them in order. The file is
declarative and modelled on an Ansible playbook, kept to a minimal set of fields.

## Why

onc_main declares release steps by hand, one YAML file per ticket under `releases/<N>/`. Release 12
declared 61 steps for test, 46 of them before the deploy. 43 of the 46 describe state a tool can read
for itself:

| Kind | Steps | What a plan can find out |
|---|---|---|
| Migrations and seeds | 23, over 3 joka roots | joka already reports what is pending per root |
| Terraform | 16, over 10 roots | `terraform plan -detailed-exitcode`: clean, changes or error |
| Secrets | 4, which are 2 actions | Which declared keys are missing; which pairs that must match do not |
| Checks and one-off scripts | 3 | Not state: these stay as hooks |

Because each step is written per ticket, one Terraform root appeared up to four times and one joka
root up to eighteen. The order between steps was written in prose inside each step ("after
ENJJC2INT-199's seed", "before the onlinecrew root"), and nothing read it. A person switched AWS
profiles and directories by hand for every Terraform root. The copy of release 12's manifest and the
problems found with it are in `onc_deployer/docs/manifest-review/`.

## Decisions

All made by Nick on 2026-12-04.

| # | Decision | Reason |
|---|---|---|
| 1 | The order is an ordered list of tasks in the project file. joka runs the tasks top to bottom, and the items inside a task in the order they are listed | The order changes little within a project. Release 12's constraints all hold under `secrets → databases → hook → terraform`, with the Terraform roots listed in their own order |
| 2 | Tasks are declared in the style of an Ansible playbook: each task has a name, one provider with its arguments, and optional fields | A bare list of providers cannot name a step, run one only in prod, or put a one-off script between two providers |
| 3 | The fields are kept minimal: `name`, the provider and its arguments, `tags`, `when` (environment only), `session`, and for `shell` tasks `check` and `once`. `{env}` is the only substitution | Ansible playbooks grow into a programming language through templates, loops and passed variables. Each of those waits for a real case |
| 4 | An `environments` block names each environment's AWS profile, account and region. joka checks the session's account (`sts get-caller-identity`) before any task runs and refuses a mismatch | The scripts do this today, each its own way (`targets.sh`, `standup-secrets.sh`, Terraform's `allowed_account_ids`) |
| 5 | joka runs Terraform as a command: it changes to the root's directory, sets the environment's session, and runs init, plan and apply. No deeper integration to start | What a person does by hand today is the directory and session switching, not reading the plan's contents |
| 6 | The command line can run a subset: one task by name, or the tasks with a tag | For the cases outside the normal order, such as re-applying one Terraform root |
| 7 | Providers stay behind joka's vendor-neutral interfaces (`internal/providers`). The first version ships AWS Secrets Manager and Terraform | Another secrets store or IaC tool is then a new package, not a change to the task runner |

Made by Nick on 2026-12-09, before building step 1.

| # | Decision | Reason |
|---|---|---|
| 8 | The commands are `joka env plan <environment>` and `joka env apply <environment>`, with the environment as an argument. They replace the per-root `joka apply` later; until then both exist | `--env` is already joka's flag for the `.env` file path, and `joka apply` is already the per-root command. A subcommand changes neither while the features are built |
| 9 | The project file is `joka.yaml` at the repository root. joka finds it by walking up from the working directory, as git does | `.jokarc.yaml` configures one database root; the project file is a different file. Answers open question 1 |
| 10 | The file has two task lists from the first version, `before_deploy:` and `after_deploy:`, and the commands take `--phase` | Every project splits its work at the deploy, and adding the split later would change the file's shape under step 5. Answers open question 2 |

## The project file

```yaml
# joka.yaml, at the repository root
environments:
  test: { aws_profile: ONC_onlineCREW_TEST, account: "452838989044", region: ap-northeast-1 }
  prod: { aws_profile: ONC_onlineCREW_PROD, account: "088668668557", region: ap-northeast-1 }

state:                                   # where `once` records go; the v0.17.0 state block
  backend: s3
  bucket: onc-joka-state-{env}

before_deploy:
  - name: Service secrets
    asm.secrets: { file: infra/secrets.yaml }

  - name: OnlineCREW database
    db.root: { dir: "products/onc/devops/joka/{env}" }
    tags: [db]

  - name: nyusha database
    db.root: { dir: "products/nyusha/devops/joka/{env}" }
    tags: [db]

  - name: Copy CREW ID's identity data into OnlineCREW
    shell: products/onc/scripts/copy-crewid-identity.sh {env} --apply
    check: products/onc/scripts/copy-crewid-identity.sh {env}
    once: true

  - name: Prod scaffold (prod's ECR repositories must exist before the test build)
    terraform.root: { dir: infra/techcrew/prod/scaffold }
    session: prod
    when: { env: test }
    tags: [terraform]

  - name: Test scaffold
    terraform.root: { dir: "infra/techcrew/{env}/scaffold" }
    tags: [terraform]

  - name: OnlineCREW product
    terraform.root: { dir: "infra/techcrew/{env}/products/onlinecrew" }
    tags: [terraform]

after_deploy:
  - name: Every approver group has a member with a seat
    shell: scripts/checks/approver-seats.sh {env}   # illustrative: release 12 ran this check by hand
```

A value holding `{env}` inside a flow mapping `{ ... }` is quoted: unquoted, its `}` closes the
mapping and the file does not parse (found while building step 1, 2026-12-10).

### Task fields

| Field | Meaning |
|---|---|
| `name` | What the plan and the deployer's checklist print. Required, unique in the file |
| provider key | Exactly one of `asm.secrets`, `db.root`, `terraform.root`, `shell`, with its arguments |
| `tags` | Labels for `--tags` |
| `when` | `{ env: <name> }` or `{ env: [<names>] }`. A task whose condition does not hold is reported as skipped |
| `session` | Another environment's name, whose profile and account this task uses instead |
| `check` | `shell` only: the command `joka env plan` runs. Exit 0 means nothing to do, 2 means work to do, anything else is an error. A `shell` task with no `check` is always reported as "will run" |
| `once` | `shell` only: after a successful apply, joka records the task's name for the environment in the state document and reports it as done from then on |

### Providers in the first version

| Provider | Arguments | Plan | Apply |
|---|---|---|---|
| `db.root` | `dir`: a joka root, with its own `.jokarc.yaml` | `joka apply --dry-run` in that directory: pending migrations and seed changes | `joka apply --auto` in that directory |
| `asm.secrets` | `file`: the declaration of every secret, its keys, how a missing key is made, and which keys must hold one value | Missing secrets, missing keys, pairs that differ. Values are never printed | Creates missing secrets and adds missing keys. Never changes a key that exists |
| `terraform.root` | `dir`; optional `init`, the command that initialises the root (onc_main's roots use `scripts/init`) | init, then `terraform plan -detailed-exitcode -out=<file>`: 0 clean, 2 changes, 1 error. The change counts are printed | `terraform apply <file>`, the plan just shown |
| `shell` | the command | `check`, if given | the command |

The secrets declaration is the logic `infra/techcrew/scripts/runbooks/standup-secrets.sh` holds today,
written as data: each key is `generate: random_base64_32`, `copy_from: <secret>.<key>`, or
`by_hand: true` (reported when missing, never made).

## Commands

| Command | Does |
|---|---|
| `joka env plan <environment>` | Runs every task's plan and prints one row per task: clean, N changes, skipped, done (once), or error. Exits 2 when any task has work |
| `joka env apply <environment>` | Plans, prints the plan, asks once, then applies the tasks with work in order. Stops at the first failure |
| `--phase before_deploy\|after_deploy` | Limits either command to one list. Without it, both run, `before_deploy` first |
| `--task <name>`, `--tags <a,b>` | Limits either command to those tasks |
| `--auto` | Answers the question, for the deployer and CI |

The deployer's checklist becomes `joka env plan` for the environment, with one row per task, and the
"run" key becomes `joka env apply <environment> --task <name>`.

## What joka does today that the runner must work around

Found on 2026-12-09 while reading the code at `544a17c`.

1. **Every command goes through `PersistentPreRunE`**, which loads `.jokarc.yaml` and opens a
   connection (`main.go`). `joka env` runs from the repository root, where neither exists, so its
   commands skip that pre-run.
2. **A remote root's `.jokarc.yaml` names its own AWS profile** (`params: { profile: ... }` on its
   secret and tunnel). The `environments` block names another. `db.root` runs the root with the
   environment's profile and refuses a root whose `.jokarc.yaml` names a different one, so the two
   cannot drift apart without a word.
3. **`db.root` runs joka as a child process** (`os.Executable()`) in the root's directory, as
   `scripts/release/joka-plan.sh` does. Running the root in the same process would need the wiring in
   `main.go`, which keeps its state in the closure of one command tree.

## Gaps in the secrets declaration

`standup-secrets.sh` does four things that `generate`, `copy_from` and `by_hand` cannot declare.
They are settled before step 4 is built.

1. **Literal values**: `db_user` is the role's name, such as `onc`.
2. **Composed values**: `shinsei/service/<env>/api.database_url` is built from the RDS host in
   `infra/techcrew/<env>/output/scaffold.json` and the secret's own `db_pass`.
3. **Order on first standup**: the scaffold reads `onc/database/db1` at plan time, so that secret
   comes before Terraform, but `database_url` needs the scaffold's output, so it comes after. One
   `asm.secrets` task before every Terraform root cannot hold both.
4. **Keys in one environment only**: `lnc_client_secret` and `lnc_api_key` are added to test's CREW
   ID seed secret only. `when` applies to a task, not to a key.

`infra/techcrew/scripts/runbooks/check-secrets.sh` holds the pairs that must match; the port covers
those too.

## Open questions

1. **The file's name and place.** Decided 2026-12-09: decision 9.
2. **Before and after the deploy.** Decided 2026-12-09: decision 10.
3. **Where a release's one-off hooks live.** The identity copy runs once per environment and is then
   dead. Recommendation: in the project file with `once: true`, deleted in the release after prod
   has run it. The alternative is a file per release that the project file includes, which brings
   back part of today's manifest.
4. **Whether `asm.secrets` may generate in prod.** Generating a key in prod is the same as in test,
   but a key that must be copied from outside (CREW ID's `lnc_*` keys today) is `by_hand`.
   Recommendation: generate in every environment; `by_hand` keys are never made.
5. **Terraform output files.** onc_main's scaffolds rewrite `output/scaffold.json`, which later
   roots read and which is committed. joka should report that the file changed after an apply and
   leave the commit to the person, as with today's `joka.state.json`.

## Not in the first version

Loops, variables, passing results between tasks, templates beyond `{env}`, running tasks in
parallel, providers other than AWS Secrets Manager and Terraform, and a read-only AWS role for
`joka env plan` (a later step: a role allowed only to read secrets, state and the Terraform backend).

## Build order

Each step is usable on its own.

1. The project file with both phases, `environments` with the account check, and `db.root`:
   `joka env plan test` over onc_main's three database roots. Replaces
   `scripts/release/joka-plan.sh`.
2. `terraform.root` and `--task`/`--tags`.
3. `shell` with `check` and `once`, recorded in the state document.
4. `asm.secrets`, porting `standup-secrets.sh`'s declarations.
5. The deployer reading `joka env plan` instead of `releases/<N>/`, and `joka env` replacing the
   per-root `joka apply`.
