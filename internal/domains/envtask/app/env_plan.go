package app

import "github.com/apsdsm/joka/internal/domains/envtask/domain"

// EnvPlan is what every selected task of one environment would change, in the
// order the tasks run.
type EnvPlan struct {
	Environment domain.Environment
	// Sessions is every environment whose account was checked, in the order
	// the tasks first use them.
	Sessions []domain.Environment
	Rows     []PlannedTask
}

// PlannedTask is one row of the plan.
type PlannedTask struct {
	Run     TaskRun
	Outcome domain.Outcome
	// Err is why the plan could not tell, when Outcome.Status is StatusError.
	Err error
}

// HasWork says whether any task would change something.
func (p EnvPlan) HasWork() bool {
	for _, row := range p.Rows {
		if row.Outcome.Status == domain.StatusChanges {
			return true
		}
	}

	return false
}

// Failed returns the rows whose plan could not tell.
func (p EnvPlan) Failed() []PlannedTask {
	var out []PlannedTask
	for _, row := range p.Rows {
		if row.Outcome.Status == domain.StatusError {
			out = append(out, row)
		}
	}

	return out
}
