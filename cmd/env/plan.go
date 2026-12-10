package env

import (
	"context"
	"fmt"
	"os"

	"github.com/fatih/color"

	"github.com/apsdsm/joka/cmd/shared"
)

// RunPlanCommand handles `joka env plan <environment>`.
type RunPlanCommand struct {
	Target
}

// Execute prints what every task would change. The exit status is the same
// three-valued contract as the per-root commands: 0 nothing to do, 2 work to
// do, 1 a task that could not be planned (which beats work to do, since the
// plan is incomplete).
func (r RunPlanCommand) Execute(ctx context.Context) error {
	project, plan, err := r.plan(ctx)
	if err != nil {
		return err
	}

	rep := report{project: project, plan: plan}
	failed := len(plan.Failed())

	if r.OutputFormat == shared.OutputJSON {
		shared.PrintJSON(rep.json())
		switch {
		case failed > 0:
			return shared.ErrFailureReported
		case plan.HasWork():
			return shared.ErrPendingReported
		}
		return nil
	}

	rep.text(os.Stdout)
	fmt.Println()

	switch {
	case failed > 0:
		return fmt.Errorf("%d of the tasks could not be planned", failed)
	case plan.HasWork():
		color.Yellow("Work to do in %s. joka env apply %s runs it.", plan.Environment.Name, plan.Environment.Name)
		return shared.ErrPendingReported
	}

	color.Green("Nothing to do in %s.", plan.Environment.Name)
	return nil
}
