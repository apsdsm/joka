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

// HasWork says whether any task has changes that apply can make. A conflict is
// not counted: see Conflicted.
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
	return p.withStatus(domain.StatusError)
}

// Conflicted returns the rows a person has to decide something about before
// they can be applied.
func (p EnvPlan) Conflicted() []PlannedTask {
	return p.withStatus(domain.StatusConflict)
}

func (p EnvPlan) withStatus(status domain.Status) []PlannedTask {
	var out []PlannedTask
	for _, row := range p.Rows {
		if row.Outcome.Status == status {
			out = append(out, row)
		}
	}

	return out
}
