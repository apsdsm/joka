package app

import (
	"context"
	"fmt"

	"github.com/apsdsm/joka/internal/domains/envtask/domain"
)

// PlanAction plans every task one environment needs, in order.
type PlanAction struct {
	// Providers runs each kind of task, keyed by its provider key. A kind with
	// no entry is one this build of joka cannot run yet.
	Providers map[string]TaskProvider
	Accounts  Accounts
}

// Execute plans the project's tasks for the named environment, limited to one
// phase when phase is not empty.
//
// It refuses before planning anything when a task needs a provider this build
// does not have, or when any session the tasks use is signed in to an account
// other than the one its environment names. Past those checks, a task whose
// plan fails is recorded as StatusError and the rest are still planned, so one
// run reports every problem.
func (a PlanAction) Execute(ctx context.Context, project domain.Project, envName string, phase domain.Phase) (EnvPlan, error) {
	env, err := project.Environment(envName)
	if err != nil {
		return EnvPlan{}, err
	}

	plan := EnvPlan{Environment: env}
	checked := map[string]bool{}

	for _, task := range project.InPhase(phase) {
		if !task.RunsIn(env.Name) {
			plan.Rows = append(plan.Rows, PlannedTask{
				Run:     TaskRun{Task: task, Session: env, ProjectDir: project.Dir},
				Outcome: domain.Outcome{Status: domain.StatusSkipped},
			})
			continue
		}

		if _, ok := a.Providers[task.Kind]; !ok {
			return EnvPlan{}, fmt.Errorf("%s:%d: task %q is a %s task, which this version of joka cannot run yet", project.Path, task.Line, task.Name, task.Kind)
		}

		session, err := project.Environment(task.SessionFor(env.Name))
		if err != nil {
			return EnvPlan{}, err
		}
		if !checked[session.Name] {
			checked[session.Name] = true
			plan.Sessions = append(plan.Sessions, session)
		}

		plan.Rows = append(plan.Rows, PlannedTask{
			Run: TaskRun{Task: task.Expand(env.Name), Session: session, ProjectDir: project.Dir},
		})
	}

	for _, session := range plan.Sessions {
		if err := a.checkAccount(ctx, session); err != nil {
			return EnvPlan{}, err
		}
	}

	for i, row := range plan.Rows {
		if row.Outcome.Status == domain.StatusSkipped {
			continue
		}

		outcome, err := a.Providers[row.Run.Task.Kind].Plan(ctx, row.Run)
		if err != nil {
			plan.Rows[i].Outcome = domain.Outcome{Status: domain.StatusError}
			plan.Rows[i].Err = err
			continue
		}
		plan.Rows[i].Outcome = outcome
	}

	return plan, nil
}

// checkAccount refuses a session signed in to an account other than the one
// its environment names.
func (a PlanAction) checkAccount(ctx context.Context, env domain.Environment) error {
	account, err := a.Accounts.Account(ctx, env)
	if err != nil {
		return fmt.Errorf("environment %s: %w\n  If the session has expired: aws sso login --profile %s", env.Name, err, env.Profile)
	}
	if account != env.Account {
		return fmt.Errorf("environment %s: profile %s is signed in to account %s, but the project file names account %s; nothing was planned", env.Name, env.Profile, account, env.Account)
	}

	return nil
}
