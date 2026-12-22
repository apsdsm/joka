package domain

// Status is what a task's plan found.
type Status string

const (
	// StatusClean is nothing to do.
	StatusClean Status = "clean"
	// StatusChanges is work to do: apply would run the task.
	StatusChanges Status = "changes"
	// StatusConflict is work that apply would refuse until a person decides it,
	// such as a seeded row somebody changed in the database.
	StatusConflict Status = "conflict"
	// StatusSkipped is a task whose `when` excludes the environment.
	StatusSkipped Status = "skipped"
	// StatusError is a task whose plan could not tell.
	StatusError Status = "error"
)

// Outcome is a provider's answer to "what would this task change?".
type Outcome struct {
	Status Status
	// Summary is one line on what would change, such as "3 migrations, 2 files
	// to update". Empty when there is nothing to say.
	Summary string
}
