package infra

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/apsdsm/joka/internal/domains/envtask/app"
	"github.com/apsdsm/joka/internal/domains/envtask/domain"
)

// stubJoka writes a shell script standing in for joka. It records its
// arguments, working directory and AWS environment to a file beside it, prints
// stdout, and exits with code.
func stubJoka(t *testing.T, stdout string, code int) (binary, record string) {
	t.Helper()
	dir := t.TempDir()
	binary = filepath.Join(dir, "joka")
	record = filepath.Join(dir, "record")
	script := "#!/bin/sh\n" +
		"echo \"args=$*\" > " + record + "\n" +
		"echo \"pwd=$(pwd)\" >> " + record + "\n" +
		"echo \"profile=$AWS_PROFILE region=$AWS_REGION\" >> " + record + "\n" +
		"cat <<'JSON'\n" + stdout + "\nJSON\n" +
		"echo 'stub stderr line' >&2\n" +
		"exit " + string(rune('0'+code)) + "\n"
	if err := os.WriteFile(binary, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	return binary, record
}

// jokaRoot makes a project directory with a joka root at rel, whose
// .jokarc.yaml is body.
func jokaRoot(t *testing.T, rel, body string) string {
	t.Helper()
	project := t.TempDir()
	dir := filepath.Join(project, rel)
	os.MkdirAll(dir, 0755)
	if err := os.WriteFile(filepath.Join(dir, ".jokarc.yaml"), []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
	return project
}

func testRun(project string) app.TaskRun {
	return app.TaskRun{
		Task:       domain.Task{Name: "onc", Kind: domain.KindDBRoot, Args: map[string]string{"dir": "devops/joka/test"}},
		Session:    domain.Environment{Name: "test", Profile: "TEST", Account: "111", Region: "ap-northeast-1"},
		ProjectDir: project,
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestDBRootPlan(t *testing.T) {
	t.Run("it should run a dry run in the root's directory with the session's profile and region", func(t *testing.T) {
		project := jokaRoot(t, "devops/joka/test", "root: onc-test\n")
		binary, record := stubJoka(t, `{"status":"ok","dry_run":true}`, 0)
		t.Setenv("AWS_PROFILE", "SOMETHING_ELSE")

		outcome, err := DBRoot{Joka: binary}.Plan(context.Background(), testRun(project))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if outcome.Status != domain.StatusClean {
			t.Errorf("expected clean, got %+v", outcome)
		}

		got := read(t, record)
		if !strings.Contains(got, "args=apply --dry-run -o json") {
			t.Errorf("unexpected arguments: %s", got)
		}
		if !strings.Contains(got, "pwd="+filepath.Join(project, "devops/joka/test")) {
			t.Errorf("expected to run in the root's directory: %s", got)
		}
		if !strings.Contains(got, "profile=TEST region=ap-northeast-1") {
			t.Errorf("expected the session's profile to replace the shell's: %s", got)
		}
	})

	t.Run("it should count what exit status 2 reports as changes", func(t *testing.T) {
		project := jokaRoot(t, "devops/joka/test", "root: onc-test\n")
		binary, _ := stubJoka(t, `{"status":"ok","migrations_pending":["1","2"],"plan":{"inserts":[{"file":"a"}],"updates":[{"file":"b"},{"file":"c"}],"conflicts":[]}}`, 2)

		outcome, err := DBRoot{Joka: binary}.Plan(context.Background(), testRun(project))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if outcome.Status != domain.StatusChanges || outcome.Summary != "2 migrations, 1 file to insert, 2 files to update" {
			t.Errorf("unexpected outcome: %+v", outcome)
		}
	})

	t.Run("it should report a conflict even when the root has other work", func(t *testing.T) {
		project := jokaRoot(t, "devops/joka/test", "root: onc-test\n")
		binary, _ := stubJoka(t, `{"status":"ok","migrations_pending":["1"],"plan":{"inserts":[],"updates":[],"conflicts":[{"file":"a"},{"file":"b"}]}}`, 2)

		outcome, err := DBRoot{Joka: binary}.Plan(context.Background(), testRun(project))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if outcome.Status != domain.StatusConflict || !strings.HasPrefix(outcome.Summary, "1 migration, 2 conflicts; see joka apply --dry-run in ") {
			t.Errorf("unexpected outcome: %+v", outcome)
		}
	})

	t.Run("it should say where to look when exit status 2 comes with no counts", func(t *testing.T) {
		project := jokaRoot(t, "devops/joka/test", "root: onc-test\n")
		binary, _ := stubJoka(t, `{"status":"ok","migrations_pending":[],"plan":{"inserts":[],"updates":[],"conflicts":[]}}`, 2)

		outcome, err := DBRoot{Joka: binary}.Plan(context.Background(), testRun(project))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.HasPrefix(outcome.Summary, "changes outside migrations and seeds") {
			t.Errorf("unexpected summary: %q", outcome.Summary)
		}
	})

	t.Run("it should report joka's own error when the dry run fails", func(t *testing.T) {
		project := jokaRoot(t, "devops/joka/test", "root: onc-test\n")
		binary, _ := stubJoka(t, `{"status":"error","error":"error connecting to database: refused"}`, 1)

		_, err := DBRoot{Joka: binary}.Plan(context.Background(), testRun(project))
		if err == nil || err.Error() != "error connecting to database: refused" {
			t.Fatalf("expected joka's error, got: %v", err)
		}
	})

	t.Run("it should fall back to the last line of stderr when the failure is not JSON", func(t *testing.T) {
		project := jokaRoot(t, "devops/joka/test", "root: onc-test\n")
		binary, _ := stubJoka(t, "not json", 1)

		_, err := DBRoot{Joka: binary}.Plan(context.Background(), testRun(project))
		if err == nil || !strings.Contains(err.Error(), "exited 1: stub stderr line") {
			t.Fatalf("expected the stderr line, got: %v", err)
		}
	})

	t.Run("it should refuse a directory with no .jokarc.yaml", func(t *testing.T) {
		binary, record := stubJoka(t, "{}", 0)

		_, err := DBRoot{Joka: binary}.Plan(context.Background(), testRun(t.TempDir()))
		if err == nil || !strings.Contains(err.Error(), "is not a joka root") {
			t.Fatalf("expected the directory to be refused, got: %v", err)
		}
		if _, statErr := os.Stat(record); statErr == nil {
			t.Error("expected joka not to be run")
		}
	})

	t.Run("it should refuse a root whose configuration names another profile", func(t *testing.T) {
		project := jokaRoot(t, "devops/joka/test", `root: onc-test
connection:
  secret:
    secret_id: onc/service/test/api
    params: { profile: TEST }
  tunnel:
    target: { tag: Role=relay }
    params: { profile: PROD }
`)
		binary, record := stubJoka(t, "{}", 0)

		_, err := DBRoot{Joka: binary}.Plan(context.Background(), testRun(project))
		if err == nil || !strings.Contains(err.Error(), "names profile PROD on its tunnel") {
			t.Fatalf("expected the profile mismatch to be refused, got: %v", err)
		}
		if _, statErr := os.Stat(record); statErr == nil {
			t.Error("expected joka not to be run")
		}
	})

	t.Run("it should refuse an argument db.root does not take", func(t *testing.T) {
		run := testRun(t.TempDir())
		run.Task.Args["init"] = "scripts/init"

		_, err := DBRoot{Joka: "unused"}.Plan(context.Background(), run)
		if err == nil || !strings.Contains(err.Error(), `no argument "init"`) {
			t.Fatalf("expected the argument to be refused, got: %v", err)
		}
	})
}

func TestDBRootApply(t *testing.T) {
	t.Run("it should run joka apply --auto in the root and stream its output", func(t *testing.T) {
		project := jokaRoot(t, "devops/joka/test", "root: onc-test\n")
		binary, record := stubJoka(t, "Applied 2 migrations.", 0)
		var out bytes.Buffer

		if err := (DBRoot{Joka: binary}).Apply(context.Background(), testRun(project), &out); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.Contains(read(t, record), "args=apply --auto\n") {
			t.Errorf("expected apply --auto and no --allow-delete: %s", read(t, record))
		}
		if !strings.Contains(out.String(), "Applied 2 migrations.") || !strings.Contains(out.String(), "stub stderr line") {
			t.Errorf("expected stdout and stderr streamed, got %q", out.String())
		}
	})

	t.Run("it should return an error naming the root when joka apply fails", func(t *testing.T) {
		project := jokaRoot(t, "devops/joka/test", "root: onc-test\n")
		binary, _ := stubJoka(t, "", 1)

		err := DBRoot{Joka: binary}.Apply(context.Background(), testRun(project), &bytes.Buffer{})
		if err == nil || !strings.Contains(err.Error(), "joka apply in "+filepath.Join(project, "devops/joka/test")) {
			t.Fatalf("expected the failure to name the root, got: %v", err)
		}
	})
}
