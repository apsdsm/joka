// Package domain holds the types of `joka env`: a project file's environments
// and the tasks it runs in each of them.
package domain

import (
	"fmt"
	"sort"
	"strings"
)

// ProjectFileName is the project file's name. joka finds it by walking up from
// the working directory, so `joka env` works from anywhere in the repository.
const ProjectFileName = "joka.yaml"

// Project is a parsed project file.
type Project struct {
	// Path is the project file. Every path a task names is relative to its
	// directory.
	Path string
	// Dir is the directory holding the project file.
	Dir string
	// Environments is every environment the file declares, by name.
	Environments map[string]Environment
	// Tasks is every task in the order it runs: the before_deploy list in file
	// order, then the after_deploy list in file order.
	Tasks []Task
}

// Environment looks up an environment by name. An unknown name is an error
// that lists the names the file declares, since the likely cause is a typo.
func (p Project) Environment(name string) (Environment, error) {
	env, ok := p.Environments[name]
	if !ok {
		names := make([]string, 0, len(p.Environments))
		for n := range p.Environments {
			names = append(names, n)
		}
		sort.Strings(names)
		return Environment{}, fmt.Errorf("%s declares no environment %q (it declares %s)", p.Path, name, strings.Join(names, ", "))
	}

	return env, nil
}

// InPhase returns the tasks of one phase, in order. An empty phase returns
// every task.
func (p Project) InPhase(phase Phase) []Task {
	if phase == "" {
		return p.Tasks
	}

	out := make([]Task, 0, len(p.Tasks))
	for _, t := range p.Tasks {
		if t.Phase == phase {
			out = append(out, t)
		}
	}

	return out
}
