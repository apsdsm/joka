package infra

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/apsdsm/joka/internal/domains/envtask/domain"
)

const environments = `environments:
  test: { aws_profile: TEST, account: "111", region: ap-northeast-1 }
  prod: { aws_profile: PROD, account: 222, region: ap-northeast-1 }
`

// writeProject writes a project file into a new directory and returns its path.
func writeProject(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), domain.ProjectFileName)
	if err := os.WriteFile(path, []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
	return path
}

// loadError loads a project file that must be refused and returns the message.
func loadError(t *testing.T, body string) string {
	t.Helper()
	_, err := LoadProject(writeProject(t, body))
	if err == nil {
		t.Fatal("expected the project file to be refused")
	}
	return err.Error()
}

func TestFindProjectFile(t *testing.T) {
	t.Run("it should find the project file in a directory above the start", func(t *testing.T) {
		path := writeProject(t, environments)
		deep := filepath.Join(filepath.Dir(path), "products", "onc", "devops")
		os.MkdirAll(deep, 0755)

		got, err := FindProjectFile(deep)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got != path {
			t.Errorf("expected %s, got %s", path, got)
		}
	})

	t.Run("it should say where the search started when there is no project file", func(t *testing.T) {
		start := t.TempDir()

		_, err := FindProjectFile(start)
		if err == nil || !strings.Contains(err.Error(), start) {
			t.Fatalf("expected an error naming %s, got: %v", start, err)
		}
	})
}

func TestLoadProject(t *testing.T) {
	t.Run("it should read environments and both phases, before_deploy first", func(t *testing.T) {
		path := writeProject(t, environments+`
after_deploy:
  - name: check
    db.root: { dir: c }
before_deploy:
  - name: onc
    db.root:
      dir: products/onc/devops/joka/{env}
    tags: [db]
  - name: scaffold
    terraform.root: { dir: infra/prod/scaffold }
    session: prod
    when: { env: test }
`)

		p, err := LoadProject(path)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if p.Dir != filepath.Dir(path) {
			t.Errorf("expected dir %s, got %s", filepath.Dir(path), p.Dir)
		}
		if p.Environments["prod"].Account != "222" {
			t.Errorf("expected an unquoted account to read as a string, got %q", p.Environments["prod"].Account)
		}

		var names []string
		for _, task := range p.Tasks {
			names = append(names, task.Name+"/"+string(task.Phase))
		}
		if strings.Join(names, ",") != "onc/before_deploy,scaffold/before_deploy,check/after_deploy" {
			t.Errorf("unexpected task order: %v", names)
		}

		scaffold := p.Tasks[1]
		if scaffold.Kind != domain.KindTerraformRoot || scaffold.Session != "prod" || scaffold.When[0] != "test" {
			t.Errorf("unexpected scaffold task: %+v", scaffold)
		}
		if p.Tasks[0].Args["dir"] != "products/onc/devops/joka/{env}" || p.Tasks[0].Tags[0] != "db" {
			t.Errorf("unexpected onc task: %+v", p.Tasks[0])
		}
	})

	t.Run("it should read {env} in a quoted flow-style argument", func(t *testing.T) {
		p, err := LoadProject(writeProject(t, environments+`
before_deploy:
  - name: onc
    db.root: { dir: "products/onc/devops/joka/{env}" }
`))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if p.Tasks[0].Args["dir"] != "products/onc/devops/joka/{env}" {
			t.Errorf("unexpected args: %v", p.Tasks[0].Args)
		}
	})

	t.Run("it should read a provider given as a single string under command", func(t *testing.T) {
		p, err := LoadProject(writeProject(t, environments+`
before_deploy:
  - name: copy
    shell: scripts/copy.sh {env}
`))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if p.Tasks[0].Args["command"] != "scripts/copy.sh {env}" {
			t.Errorf("unexpected args: %v", p.Tasks[0].Args)
		}
	})

	t.Run("it should say to quote {env} when it breaks a flow mapping", func(t *testing.T) {
		msg := loadError(t, environments+"before_deploy:\n  - name: onc\n    db.root: { dir: a/{env} }\n")
		if !strings.Contains(msg, "must be quoted") {
			t.Errorf("unexpected message: %s", msg)
		}
	})

	t.Run("it should refuse an unknown top-level key, naming the line", func(t *testing.T) {
		msg := loadError(t, environments+"tasks:\n  - name: x\n")
		if !strings.Contains(msg, `joka.yaml:4: unknown key "tasks"`) {
			t.Errorf("unexpected message: %s", msg)
		}
	})

	t.Run("it should refuse the state block as not in this version", func(t *testing.T) {
		msg := loadError(t, environments+"state:\n  backend: s3\n")
		if !strings.Contains(msg, "not in this version") {
			t.Errorf("unexpected message: %s", msg)
		}
	})

	t.Run("it should refuse check and once as not in this version", func(t *testing.T) {
		msg := loadError(t, environments+`
before_deploy:
  - name: copy
    shell: scripts/copy.sh
    once: true
`)
		if !strings.Contains(msg, "once: is not in this version") {
			t.Errorf("unexpected message: %s", msg)
		}
	})

	t.Run("it should refuse a file with no environments", func(t *testing.T) {
		msg := loadError(t, "before_deploy: []\n")
		if !strings.Contains(msg, "declares no environments") {
			t.Errorf("unexpected message: %s", msg)
		}
	})

	t.Run("it should refuse an environment missing its account", func(t *testing.T) {
		msg := loadError(t, "environments:\n  test: { aws_profile: TEST, region: ap-northeast-1 }\n")
		if !strings.Contains(msg, `environment "test" needs aws_profile, account and region`) {
			t.Errorf("unexpected message: %s", msg)
		}
	})

	t.Run("it should refuse a task with two providers", func(t *testing.T) {
		msg := loadError(t, environments+`
before_deploy:
  - name: both
    db.root: { dir: a }
    shell: b
`)
		if !strings.Contains(msg, `task "both" needs exactly one of`) {
			t.Errorf("unexpected message: %s", msg)
		}
	})

	t.Run("it should refuse a task with no provider", func(t *testing.T) {
		msg := loadError(t, environments+"before_deploy:\n  - name: none\n    tags: [x]\n")
		if !strings.Contains(msg, "has 0") {
			t.Errorf("unexpected message: %s", msg)
		}
	})

	t.Run("it should refuse a misspelt task key", func(t *testing.T) {
		msg := loadError(t, environments+"before_deploy:\n  - name: x\n    db.root: { dir: a }\n    wehn: { env: test }\n")
		if !strings.Contains(msg, `unknown key "wehn"`) {
			t.Errorf("unexpected message: %s", msg)
		}
	})

	t.Run("it should refuse a task name used twice, across phases", func(t *testing.T) {
		msg := loadError(t, environments+`
before_deploy:
  - name: same
    db.root: { dir: a }
after_deploy:
  - name: same
    db.root: { dir: b }
`)
		if !strings.Contains(msg, `task name "same" is already used at line`) {
			t.Errorf("unexpected message: %s", msg)
		}
	})

	t.Run("it should refuse when and session naming an undeclared environment", func(t *testing.T) {
		msg := loadError(t, environments+"before_deploy:\n  - name: x\n    db.root: { dir: a }\n    when: { env: [test, stage] }\n")
		if !strings.Contains(msg, `when names "stage"`) {
			t.Errorf("unexpected message for when: %s", msg)
		}

		msg = loadError(t, environments+"before_deploy:\n  - name: x\n    db.root: { dir: a }\n    session: stage\n")
		if !strings.Contains(msg, `session "stage" is not an environment`) {
			t.Errorf("unexpected message for session: %s", msg)
		}
	})
}
