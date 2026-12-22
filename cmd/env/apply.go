package env

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/fatih/color"

	"github.com/apsdsm/joka/cmd/shared"
	"github.com/apsdsm/joka/internal/domains/envtask/app"
)

// RunApplyCommand handles `joka env apply <environment>`.
type RunApplyCommand struct {
	Target
	AutoConfirm bool
}

// Execute plans, prints the plan, asks once, and applies the tasks with work
// in order, stopping at the first that fails.
//
// It prints text only. The tasks' own output streams through it, so a JSON
// document could not be the only thing on stdout; `joka env plan -o json` is
// the machine-readable plan.
func (r RunApplyCommand) Execute(ctx context.Context) error {
	if r.OutputFormat == shared.OutputJSON {
		return errors.New("joka env apply prints text, because each task's own output streams through it; use joka env plan -o json for the plan")
	}

	project, plan, err := r.plan(ctx)
	if err != nil {
		return err
	}

	report{project: project, plan: plan}.text(os.Stdout)
	fmt.Println()

	if failed := len(plan.Failed()); failed > 0 {
		return fmt.Errorf("%d of the tasks could not be planned; nothing was applied", failed)
	}
	if conflicted := len(plan.Conflicted()); conflicted > 0 {
		return fmt.Errorf("%d of the tasks are in conflict; nothing was applied", conflicted)
	}
	if !plan.HasWork() {
		color.Green("Nothing to do in %s.", plan.Environment.Name)
		return nil
	}

	if !r.AutoConfirm {
		if !shared.Confirm(fmt.Sprintf("Apply the tasks with work in %s? (only 'yes' will apply): ", plan.Environment.Name)) {
			color.Yellow("Apply cancelled. Nothing was changed.")
			return shared.ErrCancelled
		}
	}

	applied, err := app.ApplyAction{Providers: r.Providers}.Execute(ctx, plan, os.Stdout)
	fmt.Println()
	if len(applied) > 0 {
		color.Green("Applied: %s", strings.Join(applied, ", "))
	}

	return err
}
