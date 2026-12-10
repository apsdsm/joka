package app

import "github.com/apsdsm/joka/internal/domains/envtask/domain"

// TaskRun is one task as a provider receives it: its arguments expanded for
// the environment being run, and the session it runs with.
type TaskRun struct {
	Task domain.Task
	// Session is the environment whose profile, account and region the task
	// uses. It is the environment being run unless the task names another.
	Session domain.Environment
	// ProjectDir is the directory holding the project file. Paths in the
	// task's arguments are relative to it.
	ProjectDir string
}
