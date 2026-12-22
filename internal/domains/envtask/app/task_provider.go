// Package app holds the actions of `joka env`: plan every task an environment
// needs, and apply the ones with work.
package app

import (
	"context"
	"io"

	"github.com/apsdsm/joka/internal/domains/envtask/domain"
)

// TaskProvider plans and applies one kind of task.
//
// Plan reports what applying the task would change. It returns StatusClean,
// StatusChanges or StatusConflict. StatusConflict means Apply would fail on
// something a person has to decide first, and it wins over StatusChanges when
// a task has both. Plan never returns StatusSkipped or StatusError: a task the
// environment excludes is never handed to a provider, and a plan that could
// not tell is returned as the error. Plan changes nothing.
//
// Apply does the work, writing what it does to out. It is called only for a
// task whose plan reported StatusChanges.
type TaskProvider interface {
	Plan(ctx context.Context, run TaskRun) (domain.Outcome, error)
	Apply(ctx context.Context, run TaskRun, out io.Writer) error
}
