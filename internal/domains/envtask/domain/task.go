package domain

import "strings"

// The kinds of task the project file can declare: the provider key of a task.
const (
	KindDBRoot        = "db.root"
	KindTerraformRoot = "terraform.root"
	KindASMSecrets    = "asm.secrets"
	KindShell         = "shell"
)

// Kinds is every provider key the project file's grammar knows, whether or not
// this build of joka can run it yet.
var Kinds = []string{KindDBRoot, KindTerraformRoot, KindASMSecrets, KindShell}

// IsKind says whether key is a provider key the grammar knows.
func IsKind(key string) bool {
	for _, k := range Kinds {
		if k == key {
			return true
		}
	}

	return false
}

// EnvPlaceholder is the one substitution a task's arguments take: the name of
// the environment the task runs for.
const EnvPlaceholder = "{env}"

// Task is one entry in a phase's list.
type Task struct {
	// Name is what the plan prints. It is unique in the project file.
	Name  string
	Phase Phase
	// Kind is the provider key, one of Kinds.
	Kind string
	// Args are the provider's arguments as the file gives them. A provider
	// whose value is a single string, such as shell, has it under "command".
	Args map[string]string
	Tags []string
	// When lists the environments the task runs in. Empty means every one.
	When []string
	// Session names another environment whose profile and account the task
	// uses instead of its own. Empty means the environment being run.
	Session string
	// Line is where the task starts in the project file, for messages.
	Line int
}

// RunsIn says whether the task runs for the named environment.
func (t Task) RunsIn(env string) bool {
	if len(t.When) == 0 {
		return true
	}
	for _, e := range t.When {
		if e == env {
			return true
		}
	}

	return false
}

// SessionFor names the environment whose session the task uses when it runs
// for env.
func (t Task) SessionFor(env string) string {
	if t.Session != "" {
		return t.Session
	}

	return env
}

// Expand returns the task with {env} in its arguments replaced by env.
func (t Task) Expand(env string) Task {
	args := make(map[string]string, len(t.Args))
	for k, v := range t.Args {
		args[k] = strings.ReplaceAll(v, EnvPlaceholder, env)
	}
	t.Args = args

	return t
}
