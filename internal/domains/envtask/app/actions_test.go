package app

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/apsdsm/joka/internal/domains/envtask/domain"
)

// fakeProvider answers Plan from a table keyed by task name and records every
// call, so a test can check what ran and in which order.
type fakeProvider struct {
	outcomes  map[string]domain.Outcome
	planErrs  map[string]error
	applyErrs map[string]error
	planned   []TaskRun
	applied   []string
}

func (f *fakeProvider) Plan(_ context.Context, run TaskRun) (domain.Outcome, error) {
	f.planned = append(f.planned, run)
	if err := f.planErrs[run.Task.Name]; err != nil {
		return domain.Outcome{}, err
	}
	return f.outcomes[run.Task.Name], nil
}

func (f *fakeProvider) Apply(_ context.Context, run TaskRun, out io.Writer) error {
	f.applied = append(f.applied, run.Task.Name)
	io.WriteString(out, "applying "+run.Task.Name+"\n")
	return f.applyErrs[run.Task.Name]
}

// fakeAccounts reports a fixed account per environment name.
type fakeAccounts struct {
	accounts map[string]string
	err      error
	asked    []string
}

func (f *fakeAccounts) Account(_ context.Context, env domain.Environment) (string, error) {
	f.asked = append(f.asked, env.Name)
	return f.accounts[env.Name], f.err
}

func project() domain.Project {
	return domain.Project{
		Path: "/repo/joka.yaml",
		Dir:  "/repo",
		Environments: map[string]domain.Environment{
			"test": {Name: "test", Profile: "TEST", Account: "111", Region: "ap-northeast-1"},
			"prod": {Name: "prod", Profile: "PROD", Account: "222", Region: "ap-northeast-1"},
		},
		Tasks: []domain.Task{
			{Name: "onc database", Phase: domain.BeforeDeploy, Kind: domain.KindDBRoot, Args: map[string]string{"dir": "products/onc/devops/joka/{env}"}},
			{Name: "prod only", Phase: domain.BeforeDeploy, Kind: domain.KindDBRoot, Args: map[string]string{"dir": "x"}, When: []string{"prod"}},
			{Name: "prod session", Phase: domain.BeforeDeploy, Kind: domain.KindDBRoot, Args: map[string]string{"dir": "y"}, Session: "prod"},
			{Name: "after", Phase: domain.AfterDeploy, Kind: domain.KindDBRoot, Args: map[string]string{"dir": "z"}},
		},
	}
}

func signedIn() *fakeAccounts {
	return &fakeAccounts{accounts: map[string]string{"test": "111", "prod": "222"}}
}

func TestPlanAction(t *testing.T) {
	t.Run("it should plan every task in order, before_deploy first", func(t *testing.T) {
		p := &fakeProvider{outcomes: map[string]domain.Outcome{
			"onc database": {Status: domain.StatusChanges, Summary: "2 migrations"},
			"prod session": {Status: domain.StatusClean},
			"after":        {Status: domain.StatusClean},
		}}
		a := PlanAction{Providers: map[string]TaskProvider{domain.KindDBRoot: p}, Accounts: signedIn()}

		plan, err := a.Execute(context.Background(), project(), "test", "")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		var got []string
		for _, row := range plan.Rows {
			got = append(got, row.Run.Task.Name+"="+string(row.Outcome.Status))
		}
		want := "onc database=changes,prod only=skipped,prod session=clean,after=clean"
		if strings.Join(got, ",") != want {
			t.Errorf("expected %s, got %s", want, strings.Join(got, ","))
		}
		if !plan.HasWork() {
			t.Error("expected the plan to have work")
		}
	})

	t.Run("it should expand {env} in a task's arguments", func(t *testing.T) {
		p := &fakeProvider{}
		a := PlanAction{Providers: map[string]TaskProvider{domain.KindDBRoot: p}, Accounts: signedIn()}

		if _, err := a.Execute(context.Background(), project(), "test", ""); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got := p.planned[0].Task.Args["dir"]; got != "products/onc/devops/joka/test" {
			t.Errorf("expected the dir expanded for test, got %q", got)
		}
	})

	t.Run("it should run a task with session: under that environment's profile", func(t *testing.T) {
		p := &fakeProvider{}
		a := PlanAction{Providers: map[string]TaskProvider{domain.KindDBRoot: p}, Accounts: signedIn()}

		plan, err := a.Execute(context.Background(), project(), "test", "")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got := plan.Rows[2].Run.Session.Profile; got != "PROD" {
			t.Errorf("expected the prod session, got %q", got)
		}
		if len(plan.Sessions) != 2 || plan.Sessions[0].Name != "test" || plan.Sessions[1].Name != "prod" {
			t.Errorf("expected test then prod to be checked, got %+v", plan.Sessions)
		}
	})

	t.Run("it should limit the plan to one phase", func(t *testing.T) {
		p := &fakeProvider{}
		a := PlanAction{Providers: map[string]TaskProvider{domain.KindDBRoot: p}, Accounts: signedIn()}

		plan, err := a.Execute(context.Background(), project(), "test", domain.AfterDeploy)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(plan.Rows) != 1 || plan.Rows[0].Run.Task.Name != "after" {
			t.Errorf("expected only the after_deploy task, got %+v", plan.Rows)
		}
	})

	t.Run("it should refuse a session signed in to another account before planning anything", func(t *testing.T) {
		p := &fakeProvider{}
		accounts := &fakeAccounts{accounts: map[string]string{"test": "999", "prod": "222"}}
		a := PlanAction{Providers: map[string]TaskProvider{domain.KindDBRoot: p}, Accounts: accounts}

		_, err := a.Execute(context.Background(), project(), "test", "")
		if err == nil || !strings.Contains(err.Error(), "account 999") {
			t.Fatalf("expected the wrong account to be refused, got: %v", err)
		}
		if len(p.planned) != 0 {
			t.Errorf("expected nothing to be planned, got %d plans", len(p.planned))
		}
	})

	t.Run("it should name the login command when the session cannot be asked", func(t *testing.T) {
		a := PlanAction{Providers: map[string]TaskProvider{domain.KindDBRoot: &fakeProvider{}}, Accounts: &fakeAccounts{err: errors.New("token expired")}}

		_, err := a.Execute(context.Background(), project(), "test", "")
		if err == nil || !strings.Contains(err.Error(), "aws sso login --profile TEST") {
			t.Fatalf("expected the login hint, got: %v", err)
		}
	})

	t.Run("it should refuse a task kind this build cannot run, naming the task", func(t *testing.T) {
		proj := project()
		proj.Tasks = append(proj.Tasks, domain.Task{Name: "scaffold", Phase: domain.BeforeDeploy, Kind: domain.KindTerraformRoot, Line: 12})
		a := PlanAction{Providers: map[string]TaskProvider{domain.KindDBRoot: &fakeProvider{}}, Accounts: signedIn()}

		_, err := a.Execute(context.Background(), proj, "test", "")
		if err == nil || !strings.Contains(err.Error(), `joka.yaml:12: task "scaffold" is a terraform.root task`) {
			t.Fatalf("expected the task to be refused, got: %v", err)
		}
	})

	t.Run("it should record a failed plan and still plan the tasks after it", func(t *testing.T) {
		p := &fakeProvider{planErrs: map[string]error{"onc database": errors.New("tunnel refused")}}
		a := PlanAction{Providers: map[string]TaskProvider{domain.KindDBRoot: p}, Accounts: signedIn()}

		plan, err := a.Execute(context.Background(), project(), "test", "")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(plan.Failed()) != 1 || plan.Failed()[0].Err.Error() != "tunnel refused" {
			t.Errorf("expected one failed row, got %+v", plan.Failed())
		}
		if len(p.planned) != 3 {
			t.Errorf("expected the other tasks to be planned, got %d plans", len(p.planned))
		}
	})

	t.Run("it should refuse an environment the file does not declare, listing the ones it does", func(t *testing.T) {
		a := PlanAction{Providers: map[string]TaskProvider{}, Accounts: signedIn()}

		_, err := a.Execute(context.Background(), project(), "stage", "")
		if err == nil || !strings.Contains(err.Error(), "prod, test") {
			t.Fatalf("expected the declared environments to be listed, got: %v", err)
		}
	})
}

func TestApplyAction(t *testing.T) {
	plan := func(statuses ...domain.Status) EnvPlan {
		names := []string{"first", "second", "third"}
		var rows []PlannedTask
		for i, s := range statuses {
			rows = append(rows, PlannedTask{
				Run:     TaskRun{Task: domain.Task{Name: names[i], Kind: domain.KindDBRoot, Phase: domain.BeforeDeploy}},
				Outcome: domain.Outcome{Status: s},
			})
		}
		return EnvPlan{Rows: rows}
	}

	t.Run("it should apply only the tasks with changes, in order", func(t *testing.T) {
		p := &fakeProvider{}
		var out bytes.Buffer

		applied, err := ApplyAction{Providers: map[string]TaskProvider{domain.KindDBRoot: p}}.Execute(
			context.Background(), plan(domain.StatusChanges, domain.StatusClean, domain.StatusChanges), &out)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if strings.Join(applied, ",") != "first,third" || strings.Join(p.applied, ",") != "first,third" {
			t.Errorf("expected first and third to be applied, got %v", applied)
		}
		if !strings.Contains(out.String(), "── first (before_deploy) ──") {
			t.Errorf("expected a heading per task, got %q", out.String())
		}
	})

	t.Run("it should stop at the first task that fails", func(t *testing.T) {
		p := &fakeProvider{applyErrs: map[string]error{"first": errors.New("exit status 1")}}

		applied, err := ApplyAction{Providers: map[string]TaskProvider{domain.KindDBRoot: p}}.Execute(
			context.Background(), plan(domain.StatusChanges, domain.StatusChanges), io.Discard)
		if err == nil || !strings.Contains(err.Error(), `task "first" failed`) {
			t.Fatalf("expected the failure to name the task, got: %v", err)
		}
		if len(applied) != 0 || strings.Join(p.applied, ",") != "first" {
			t.Errorf("expected second not to run, got applied=%v calls=%v", applied, p.applied)
		}
	})

	t.Run("it should refuse a plan with a conflict before applying the tasks ahead of it", func(t *testing.T) {
		p := &fakeProvider{}

		_, err := ApplyAction{Providers: map[string]TaskProvider{domain.KindDBRoot: p}}.Execute(
			context.Background(), plan(domain.StatusChanges, domain.StatusConflict), io.Discard)
		if !errors.Is(err, ErrPlanHasConflicts) {
			t.Fatalf("expected ErrPlanHasConflicts, got: %v", err)
		}
		if len(p.applied) != 0 {
			t.Errorf("expected nothing applied, got %v", p.applied)
		}
	})

	t.Run("it should refuse a plan with a task that could not be planned", func(t *testing.T) {
		p := &fakeProvider{}

		_, err := ApplyAction{Providers: map[string]TaskProvider{domain.KindDBRoot: p}}.Execute(
			context.Background(), plan(domain.StatusChanges, domain.StatusError), io.Discard)
		if !errors.Is(err, ErrPlanHasFailures) {
			t.Fatalf("expected ErrPlanHasFailures, got: %v", err)
		}
		if len(p.applied) != 0 {
			t.Errorf("expected nothing applied, got %v", p.applied)
		}
	})
}
