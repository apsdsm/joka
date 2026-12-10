package app

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/apsdsm/joka/internal/domains/envtask/domain"
)

// ErrPlanHasFailures is returned by ApplyAction for a plan with a task that
// could not be planned. Applying the others would run a list with a hole in
// it, and the order of the list is the point of it.
var ErrPlanHasFailures = errors.New("a task could not be planned; nothing was applied")

// ApplyAction applies the tasks of a plan that have work, in order.
type ApplyAction struct {
	Providers map[string]TaskProvider
}

// Execute applies every row with StatusChanges, writing a heading for each and
// then the task's own output to out. It stops at the first task that fails and
// returns the names of the tasks it applied before it.
func (a ApplyAction) Execute(ctx context.Context, plan EnvPlan, out io.Writer) ([]string, error) {
	if len(plan.Failed()) > 0 {
		return nil, ErrPlanHasFailures
	}

	var applied []string
	for _, row := range plan.Rows {
		if row.Outcome.Status != domain.StatusChanges {
			continue
		}

		task := row.Run.Task
		fmt.Fprintf(out, "\n── %s (%s) ──\n", task.Name, task.Phase)

		if err := a.Providers[task.Kind].Apply(ctx, row.Run, out); err != nil {
			return applied, fmt.Errorf("task %q failed; the tasks after it were not run: %w", task.Name, err)
		}
		applied = append(applied, task.Name)
	}

	return applied, nil
}
