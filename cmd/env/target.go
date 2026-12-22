// Package env handles `joka env plan` and `joka env apply`: every task one
// environment needs, from the project file, in order.
package env

import (
	"context"

	"github.com/apsdsm/joka/internal/domains/envtask/app"
	"github.com/apsdsm/joka/internal/domains/envtask/domain"
	"github.com/apsdsm/joka/internal/domains/envtask/infra"
)

// Target is what both commands run against: an environment and, when set, one
// phase of it, with the providers and account check that plan it.
type Target struct {
	Environment string
	Phase       domain.Phase
	// Start is the directory the search for the project file begins in.
	Start        string
	OutputFormat string
	Providers    map[string]app.TaskProvider
	Accounts     app.Accounts
}

// plan finds and loads the project file and plans the target's tasks.
func (t Target) plan(ctx context.Context) (domain.Project, app.EnvPlan, error) {
	path, err := infra.FindProjectFile(t.Start)
	if err != nil {
		return domain.Project{}, app.EnvPlan{}, err
	}

	project, err := infra.LoadProject(path)
	if err != nil {
		return domain.Project{}, app.EnvPlan{}, err
	}

	plan, err := app.PlanAction{Providers: t.Providers, Accounts: t.Accounts}.Execute(ctx, project, t.Environment, t.Phase)
	if err != nil {
		return domain.Project{}, app.EnvPlan{}, err
	}

	return project, plan, nil
}
