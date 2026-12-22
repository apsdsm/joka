package infra

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/apsdsm/joka/config"
	"github.com/apsdsm/joka/internal/domains/envtask/app"
	"github.com/apsdsm/joka/internal/domains/envtask/domain"
)

// DBRoot plans and applies a joka database root: a directory with its own
// .jokarc.yaml, migrations and seeds.
//
// It runs joka in the root's directory as a child process, the way a person
// does, rather than in this process. The per-root commands keep their
// configuration in the closure of one command tree, and a root's tunnel and
// connection belong to that process's lifetime.
type DBRoot struct {
	// Joka is the joka binary to run: this binary in production, a stub in tests.
	Joka string
}

// The exit statuses of `joka apply --dry-run`: nothing to do, could not tell,
// and work to do.
const (
	exitClean   = 0
	exitPending = 2
)

// Plan runs `joka apply --dry-run -o json` in the root and reads what it would
// apply. The exit status says whether there is work, and the JSON counts it.
//
// Any conflict makes the whole root a conflict, whatever else is pending:
// `joka apply --auto` commits the migrations before the seed sync refuses the
// conflict, which would leave the root half applied.
func (d DBRoot) Plan(ctx context.Context, run app.TaskRun) (domain.Outcome, error) {
	dir, err := d.root(run)
	if err != nil {
		return domain.Outcome{}, err
	}

	var stdout, stderr bytes.Buffer
	cmd := d.command(ctx, run, dir, "apply", "--dry-run", "-o", "json")
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	code, err := d.exitCode(cmd.Run())
	if err != nil {
		return domain.Outcome{}, fmt.Errorf("running joka in %s: %w", dir, err)
	}

	var report dryRunReport
	jsonErr := json.Unmarshal(stdout.Bytes(), &report)

	switch code {
	case exitClean:
		return domain.Outcome{Status: domain.StatusClean}, nil
	case exitPending:
		if jsonErr != nil {
			return domain.Outcome{}, fmt.Errorf("joka in %s reported work but its plan could not be read: %w", dir, jsonErr)
		}
		if len(report.Plan.Conflicts) > 0 {
			return domain.Outcome{
				Status:  domain.StatusConflict,
				Summary: report.summary(dir) + "; see joka apply --dry-run in " + dir,
			}, nil
		}
		return domain.Outcome{Status: domain.StatusChanges, Summary: report.summary(dir)}, nil
	}

	if jsonErr == nil && report.Error != "" {
		return domain.Outcome{}, errors.New(report.Error)
	}
	return domain.Outcome{}, fmt.Errorf("joka in %s exited %d: %s", dir, code, d.lastLine(stderr.String()))
}

// Apply runs `joka apply --auto` in the root, streaming its output. Without
// --allow-delete it refuses to delete rows, because the plan this run showed
// counted the changes and did not name the rows.
func (d DBRoot) Apply(ctx context.Context, run app.TaskRun, out io.Writer) error {
	dir, err := d.root(run)
	if err != nil {
		return err
	}

	cmd := d.command(ctx, run, dir, "apply", "--auto")
	cmd.Stdout = out
	cmd.Stderr = out

	if err := cmd.Run(); err != nil {
		return fmt.Errorf("joka apply in %s: %w", dir, err)
	}

	return nil
}

// root resolves the task's dir and refuses a root that is not one, or whose
// configuration names an AWS profile other than the session's.
//
// The second check is because a root names its own profile on its secret,
// tunnel and state, and that profile, not the one joka sets in the child's
// environment, is the one the child uses. A root pointing at prod's profile
// under a test task would be planned and applied against prod.
func (d DBRoot) root(run app.TaskRun) (string, error) {
	for key := range run.Task.Args {
		if key != "dir" {
			return "", fmt.Errorf("db.root has no argument %q (it takes dir)", key)
		}
	}
	rel := run.Task.Args["dir"]
	if rel == "" {
		return "", errors.New("db.root needs dir: the joka root's directory")
	}

	dir := rel
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(run.ProjectDir, rel)
	}
	if _, err := os.Stat(filepath.Join(dir, ".jokarc.yaml")); err != nil {
		return "", fmt.Errorf("%s is not a joka root: %w", rel, err)
	}

	cfg, err := config.LoadFrom(dir, "")
	if err != nil {
		return "", err
	}
	for _, named := range d.profilesIn(cfg) {
		if named.profile != run.Session.Profile {
			return "", fmt.Errorf("%s/.jokarc.yaml names profile %s on its %s, but the task runs in environment %s with profile %s", rel, named.profile, named.where, run.Session.Name, run.Session.Profile)
		}
	}

	return dir, nil
}

// command builds a joka invocation in dir with the session's profile and
// region in its environment, replacing any the caller's shell has set.
func (d DBRoot) command(ctx context.Context, run app.TaskRun, dir string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, d.Joka, args...)
	cmd.Dir = dir

	env := make([]string, 0, len(os.Environ())+3)
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "AWS_PROFILE=") || strings.HasPrefix(kv, "AWS_REGION=") || strings.HasPrefix(kv, "AWS_DEFAULT_REGION=") {
			continue
		}
		env = append(env, kv)
	}
	cmd.Env = append(env,
		"AWS_PROFILE="+run.Session.Profile,
		"AWS_REGION="+run.Session.Region,
		"AWS_DEFAULT_REGION="+run.Session.Region,
	)

	return cmd
}

// namedProfile is an AWS profile a root's configuration names, and where.
type namedProfile struct {
	profile string
	where   string
}

// profilesIn lists every AWS profile the root's base configuration names, in a
// stable order. `joka env` runs a root without --profile, so the profiles:
// overlays do not apply.
func (DBRoot) profilesIn(cfg *config.Config) []namedProfile {
	var out []namedProfile
	if c := cfg.Connection; c != nil {
		if c.Secret != nil && c.Secret.Params["profile"] != "" {
			out = append(out, namedProfile{c.Secret.Params["profile"], "connection secret"})
		}
		if c.Tunnel != nil && c.Tunnel.Params["profile"] != "" {
			out = append(out, namedProfile{c.Tunnel.Params["profile"], "tunnel"})
		}
	}
	if cfg.State != nil && cfg.State.Profile != "" {
		out = append(out, namedProfile{cfg.State.Profile, "state"})
	}

	names := make([]string, 0, len(cfg.Secrets))
	for name := range cfg.Secrets {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if profile := cfg.Secrets[name].Params["profile"]; profile != "" {
			out = append(out, namedProfile{profile, "secrets source " + name})
		}
	}

	return out
}

// dryRunReport is the part of `joka apply --dry-run -o json` the plan reads.
type dryRunReport struct {
	Error             string   `json:"error"`
	MigrationsPending []string `json:"migrations_pending"`
	Plan              struct {
		Inserts   []json.RawMessage `json:"inserts"`
		Updates   []json.RawMessage `json:"updates"`
		Conflicts []json.RawMessage `json:"conflicts"`
	} `json:"plan"`
}

// summary counts what the root would apply. joka reports some work, such as a
// claim or a move, only in its text plan; when the counts are all zero the
// summary says where to look.
func (r dryRunReport) summary(dir string) string {
	var parts []string
	if n := len(r.MigrationsPending); n > 0 {
		parts = append(parts, r.plural(n, "migration", "migrations"))
	}
	if n := len(r.Plan.Inserts); n > 0 {
		parts = append(parts, r.plural(n, "file to insert", "files to insert"))
	}
	if n := len(r.Plan.Updates); n > 0 {
		parts = append(parts, r.plural(n, "file to update", "files to update"))
	}
	if n := len(r.Plan.Conflicts); n > 0 {
		parts = append(parts, r.plural(n, "conflict", "conflicts"))
	}
	if len(parts) == 0 {
		return "changes outside migrations and seeds; run joka apply --dry-run in " + dir
	}

	return strings.Join(parts, ", ")
}

func (dryRunReport) plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}

	return fmt.Sprintf("%d %s", n, many)
}

// exitCode reads a child's exit status. An error that is not an exit status,
// such as a binary that could not be started, is returned as one.
func (DBRoot) exitCode(err error) (int, error) {
	if err == nil {
		return 0, nil
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return exit.ExitCode(), nil
	}

	return 0, err
}

// lastLine returns the last non-empty line of a child's stderr, which is where
// joka prints the reason it stopped.
func (DBRoot) lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	if len(lines) == 0 || lines[len(lines)-1] == "" {
		return "no output"
	}

	return lines[len(lines)-1]
}
