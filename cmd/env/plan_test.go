package env

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/apsdsm/joka/cmd/shared"
	"github.com/apsdsm/joka/internal/domains/envtask/app"
	"github.com/apsdsm/joka/internal/domains/envtask/domain"
)

// stubProvider answers every plan the same way.
type stubProvider struct {
	outcome domain.Outcome
	err     error
}

func (s stubProvider) Plan(context.Context, app.TaskRun) (domain.Outcome, error) {
	return s.outcome, s.err
}

func (s stubProvider) Apply(context.Context, app.TaskRun, io.Writer) error { return nil }

type stubAccounts struct{}

func (stubAccounts) Account(_ context.Context, env domain.Environment) (string, error) {
	return env.Account, nil
}

func target(t *testing.T, p stubProvider) Target {
	t.Helper()
	dir := t.TempDir()
	body := `environments:
  test: { aws_profile: TEST, account: "111", region: ap-northeast-1 }
before_deploy:
  - name: onc
    db.root: { dir: a }
`
	if err := os.WriteFile(filepath.Join(dir, domain.ProjectFileName), []byte(body), 0644); err != nil {
		t.Fatal(err)
	}

	return Target{
		Environment:  "test",
		Start:        dir,
		OutputFormat: shared.OutputText,
		Providers:    map[string]app.TaskProvider{domain.KindDBRoot: p},
		Accounts:     stubAccounts{},
	}
}

func TestRunPlanCommand(t *testing.T) {
	t.Run("it should exit 0 when every task is clean", func(t *testing.T) {
		err := RunPlanCommand{Target: target(t, stubProvider{outcome: domain.Outcome{Status: domain.StatusClean}})}.Execute(context.Background())
		if shared.ExitCodeFor(err) != shared.ExitOK {
			t.Errorf("expected exit 0, got %v", err)
		}
	})

	t.Run("it should exit 2 when a task has work", func(t *testing.T) {
		err := RunPlanCommand{Target: target(t, stubProvider{outcome: domain.Outcome{Status: domain.StatusChanges}})}.Execute(context.Background())
		if shared.ExitCodeFor(err) != shared.ExitPending {
			t.Errorf("expected exit 2, got %v", err)
		}
	})

	t.Run("it should exit 2 when a task is in conflict", func(t *testing.T) {
		err := RunPlanCommand{Target: target(t, stubProvider{outcome: domain.Outcome{Status: domain.StatusConflict}})}.Execute(context.Background())
		if shared.ExitCodeFor(err) != shared.ExitPending {
			t.Errorf("expected exit 2, got %v", err)
		}
	})

	t.Run("it should exit 1 when a task could not be planned", func(t *testing.T) {
		err := RunPlanCommand{Target: target(t, stubProvider{err: errors.New("tunnel refused")})}.Execute(context.Background())
		if shared.ExitCodeFor(err) != shared.ExitError {
			t.Errorf("expected exit 1, got %v", err)
		}
	})

	t.Run("it should exit 1 under JSON without a second error document", func(t *testing.T) {
		tg := target(t, stubProvider{err: errors.New("tunnel refused")})
		tg.OutputFormat = shared.OutputJSON

		err := RunPlanCommand{Target: tg}.Execute(context.Background())
		if !shared.AlreadyReported(err) || shared.ExitCodeFor(err) != shared.ExitError {
			t.Errorf("expected a reported failure, got %v", err)
		}
	})
}
