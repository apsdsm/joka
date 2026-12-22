package domain

import "fmt"

// Phase names one of the project file's two task lists: the work an
// environment needs before a deploy, and the work after it.
type Phase string

const (
	BeforeDeploy Phase = "before_deploy"
	AfterDeploy  Phase = "after_deploy"
)

// ParsePhase reads a phase from the command line. The empty string means both
// phases, and is returned as the empty Phase.
func ParsePhase(s string) (Phase, error) {
	switch Phase(s) {
	case "", BeforeDeploy, AfterDeploy:
		return Phase(s), nil
	}

	return "", fmt.Errorf("unknown phase %q (use %s or %s)", s, BeforeDeploy, AfterDeploy)
}
