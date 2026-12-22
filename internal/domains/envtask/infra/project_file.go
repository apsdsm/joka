// Package infra reads the project file and runs the kinds of task `joka env`
// knows, against the filesystem, child processes and the cloud.
package infra

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/apsdsm/joka/internal/domains/envtask/domain"
)

// FindProjectFile walks up from start to the first directory holding the
// project file, as git finds its repository. Not finding one is an error that
// names where the search started.
func FindProjectFile(start string) (string, error) {
	dir, err := filepath.Abs(start)
	if err != nil {
		return "", err
	}

	for {
		path := filepath.Join(dir, domain.ProjectFileName)
		if _, err := os.Stat(path); err == nil {
			return path, nil
		} else if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}

		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("no %s in %s or any directory above it", domain.ProjectFileName, start)
		}
		dir = parent
	}
}

// LoadProject reads and validates the project file at path.
//
// It refuses anything the grammar does not define, rather than ignoring it: a
// misspelt key in a file that drives deploys would otherwise drop a task or a
// condition without a word. Keys from later versions of the grammar (`state`,
// `check`, `once`) are refused with that reason.
func LoadProject(path string) (domain.Project, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return domain.Project{}, err
	}

	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		// {env} inside a flow mapping, `{ dir: a/{env} }`, closes the mapping
		// early. It is the likeliest way to write this file wrong, and YAML's
		// message does not point at it.
		if strings.Contains(err.Error(), "did not find expected ',' or '}'") {
			return domain.Project{}, fmt.Errorf("parsing %s: %w\n  A value holding {env} inside { ... } must be quoted: { dir: \"a/{env}\" }", path, err)
		}
		return domain.Project{}, fmt.Errorf("parsing %s: %w", path, err)
	}

	p := projectParser{path: path}
	project, err := p.parse(&doc)
	if err != nil {
		return domain.Project{}, err
	}
	project.Path = path
	project.Dir = filepath.Dir(path)

	return project, nil
}

// projectParser turns the project file's YAML into a Project, naming the file
// and line in every error.
type projectParser struct {
	path string
}

func (p projectParser) errorf(n *yaml.Node, format string, args ...any) error {
	return fmt.Errorf("%s:%d: %s", p.path, n.Line, fmt.Sprintf(format, args...))
}

func (p projectParser) parse(doc *yaml.Node) (domain.Project, error) {
	if doc.Kind != yaml.DocumentNode || len(doc.Content) == 0 {
		return domain.Project{}, fmt.Errorf("%s is empty", p.path)
	}
	root := doc.Content[0]
	if root.Kind != yaml.MappingNode {
		return domain.Project{}, p.errorf(root, "the project file must be a mapping of environments, before_deploy and after_deploy")
	}

	var project domain.Project
	var phases = map[domain.Phase]*yaml.Node{}

	for i := 0; i < len(root.Content); i += 2 {
		key, value := root.Content[i], root.Content[i+1]
		switch key.Value {
		case "environments":
			envs, err := p.environments(value)
			if err != nil {
				return domain.Project{}, err
			}
			project.Environments = envs
		case string(domain.BeforeDeploy), string(domain.AfterDeploy):
			phases[domain.Phase(key.Value)] = value
		case "state":
			return domain.Project{}, p.errorf(key, "the state: block is not in this version of joka; it arrives with shell tasks' once:")
		default:
			return domain.Project{}, p.errorf(key, "unknown key %q (the project file has environments, before_deploy and after_deploy)", key.Value)
		}
	}

	if len(project.Environments) == 0 {
		return domain.Project{}, p.errorf(root, "the project file declares no environments")
	}

	names := map[string]int{}
	for _, phase := range []domain.Phase{domain.BeforeDeploy, domain.AfterDeploy} {
		list, ok := phases[phase]
		if !ok {
			continue
		}
		if list.Kind != yaml.SequenceNode {
			return domain.Project{}, p.errorf(list, "%s must be a list of tasks", phase)
		}
		for _, item := range list.Content {
			task, err := p.task(item, phase, project.Environments)
			if err != nil {
				return domain.Project{}, err
			}
			if line, seen := names[task.Name]; seen {
				return domain.Project{}, p.errorf(item, "task name %q is already used at line %d; names must be unique", task.Name, line)
			}
			names[task.Name] = task.Line
			project.Tasks = append(project.Tasks, task)
		}
	}

	return project, nil
}

func (p projectParser) environments(n *yaml.Node) (map[string]domain.Environment, error) {
	if n.Kind != yaml.MappingNode {
		return nil, p.errorf(n, "environments must be a mapping of names to { aws_profile, account, region }")
	}

	envs := map[string]domain.Environment{}
	for i := 0; i < len(n.Content); i += 2 {
		name, body := n.Content[i], n.Content[i+1]
		if body.Kind != yaml.MappingNode {
			return nil, p.errorf(body, "environment %q must be a mapping of aws_profile, account and region", name.Value)
		}

		env := domain.Environment{Name: name.Value}
		for j := 0; j < len(body.Content); j += 2 {
			key, value := body.Content[j], body.Content[j+1]
			if value.Kind != yaml.ScalarNode {
				return nil, p.errorf(value, "environment %q: %s must be a single value", name.Value, key.Value)
			}
			switch key.Value {
			case "aws_profile":
				env.Profile = value.Value
			case "account":
				env.Account = value.Value
			case "region":
				env.Region = value.Value
			default:
				return nil, p.errorf(key, "environment %q: unknown key %q (an environment has aws_profile, account and region)", name.Value, key.Value)
			}
		}

		if env.Profile == "" || env.Account == "" || env.Region == "" {
			return nil, p.errorf(body, "environment %q needs aws_profile, account and region", name.Value)
		}
		envs[env.Name] = env
	}

	return envs, nil
}

func (p projectParser) task(n *yaml.Node, phase domain.Phase, envs map[string]domain.Environment) (domain.Task, error) {
	if n.Kind != yaml.MappingNode {
		return domain.Task{}, p.errorf(n, "a task must be a mapping with a name and one provider")
	}

	task := domain.Task{Phase: phase, Line: n.Line}
	var providerKeys []string

	for i := 0; i < len(n.Content); i += 2 {
		key, value := n.Content[i], n.Content[i+1]
		switch {
		case key.Value == "name":
			task.Name = value.Value
		case key.Value == "tags":
			tags, err := p.scalars(value, "tags")
			if err != nil {
				return domain.Task{}, err
			}
			task.Tags = tags
		case key.Value == "when":
			when, err := p.when(value, envs)
			if err != nil {
				return domain.Task{}, err
			}
			task.When = when
		case key.Value == "session":
			if _, ok := envs[value.Value]; !ok {
				return domain.Task{}, p.errorf(value, "session %q is not an environment the file declares", value.Value)
			}
			task.Session = value.Value
		case key.Value == "check" || key.Value == "once":
			return domain.Task{}, p.errorf(key, "%s: is not in this version of joka; it arrives with shell tasks", key.Value)
		case domain.IsKind(key.Value):
			providerKeys = append(providerKeys, key.Value)
			args, err := p.args(value, key.Value)
			if err != nil {
				return domain.Task{}, err
			}
			task.Kind = key.Value
			task.Args = args
		default:
			return domain.Task{}, p.errorf(key, "unknown key %q (a task has name, one of %s, tags, when and session)", key.Value, strings.Join(domain.Kinds, ", "))
		}
	}

	if task.Name == "" {
		return domain.Task{}, p.errorf(n, "a task needs a name")
	}
	if len(providerKeys) != 1 {
		return domain.Task{}, p.errorf(n, "task %q needs exactly one of %s, and has %d", task.Name, strings.Join(domain.Kinds, ", "), len(providerKeys))
	}

	return task, nil
}

// args reads a provider's arguments: a mapping of strings, or for a provider
// given a single string, that string under "command".
func (p projectParser) args(n *yaml.Node, kind string) (map[string]string, error) {
	switch n.Kind {
	case yaml.ScalarNode:
		return map[string]string{"command": n.Value}, nil
	case yaml.MappingNode:
		args := map[string]string{}
		for i := 0; i < len(n.Content); i += 2 {
			key, value := n.Content[i], n.Content[i+1]
			if value.Kind != yaml.ScalarNode {
				return nil, p.errorf(value, "%s: %s must be a single value", kind, key.Value)
			}
			args[key.Value] = value.Value
		}
		return args, nil
	}

	return nil, p.errorf(n, "%s takes a mapping of arguments", kind)
}

// when reads `{ env: name }` or `{ env: [names] }`.
func (p projectParser) when(n *yaml.Node, envs map[string]domain.Environment) ([]string, error) {
	if n.Kind != yaml.MappingNode || len(n.Content) != 2 || n.Content[0].Value != "env" {
		return nil, p.errorf(n, "when takes { env: <name> } or { env: [<names>] }")
	}

	names, err := p.scalars(n.Content[1], "when.env")
	if err != nil {
		return nil, err
	}
	for _, name := range names {
		if _, ok := envs[name]; !ok {
			return nil, p.errorf(n.Content[1], "when names %q, which is not an environment the file declares", name)
		}
	}

	return names, nil
}

// scalars reads a single string or a list of strings.
func (p projectParser) scalars(n *yaml.Node, what string) ([]string, error) {
	switch n.Kind {
	case yaml.ScalarNode:
		return []string{n.Value}, nil
	case yaml.SequenceNode:
		out := make([]string, 0, len(n.Content))
		for _, item := range n.Content {
			if item.Kind != yaml.ScalarNode {
				return nil, p.errorf(item, "%s must be a list of strings", what)
			}
			out = append(out, item.Value)
		}
		return out, nil
	}

	return nil, p.errorf(n, "%s must be a string or a list of strings", what)
}
