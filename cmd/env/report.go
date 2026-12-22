package env

import (
	"fmt"
	"io"
	"strings"

	"github.com/fatih/color"

	"github.com/apsdsm/joka/internal/domains/envtask/app"
	"github.com/apsdsm/joka/internal/domains/envtask/domain"
	"github.com/apsdsm/joka/internal/textui"
)

// report prints a plan, as a table or as one JSON document.
type report struct {
	project domain.Project
	plan    app.EnvPlan
}

// text writes the project file, the accounts checked, and one row per task.
// A task whose plan failed has the reason on the line under it.
func (r report) text(w io.Writer) {
	fmt.Fprintf(w, "Project file  %s\n", r.project.Path)
	for _, s := range r.plan.Sessions {
		fmt.Fprintf(w, "Signed in     %s: account %s, profile %s\n", s.Name, s.Account, s.Profile)
	}
	fmt.Fprintln(w)

	table := textui.NewTable("PHASE", "TASK", "RESULT", "DETAIL")
	for _, row := range r.plan.Rows {
		task := row.Run.Task
		var notes []string
		if row.Err != nil {
			notes = []string{row.Err.Error()}
		}
		table.Add(r.style(row.Outcome.Status), notes, string(task.Phase), task.Name, string(row.Outcome.Status), r.detail(row))
	}
	table.Render(w)
}

func (r report) style(s domain.Status) *color.Color {
	switch s {
	case domain.StatusChanges:
		return color.New(color.FgYellow)
	case domain.StatusConflict, domain.StatusError:
		return color.New(color.FgRed)
	case domain.StatusSkipped:
		return color.New(color.Faint)
	}

	return nil
}

func (r report) detail(row app.PlannedTask) string {
	task := row.Run.Task
	switch row.Outcome.Status {
	case domain.StatusSkipped:
		return "runs in " + strings.Join(task.When, ", ") + " only"
	case domain.StatusClean:
		return "nothing to do"
	}

	detail := row.Outcome.Summary
	if row.Run.Session.Name != r.plan.Environment.Name {
		detail += fmt.Sprintf(" (as %s)", row.Run.Session.Name)
	}

	return detail
}

// json returns the plan as one document: the environment, and a row per task
// with its status, summary and error.
func (r report) json() map[string]any {
	tasks := make([]map[string]any, 0, len(r.plan.Rows))
	for _, row := range r.plan.Rows {
		task := row.Run.Task
		entry := map[string]any{
			"phase":   task.Phase,
			"name":    task.Name,
			"kind":    task.Kind,
			"session": row.Run.Session.Name,
			"status":  row.Outcome.Status,
			"summary": row.Outcome.Summary,
		}
		if row.Err != nil {
			entry["error"] = row.Err.Error()
		}
		tasks = append(tasks, entry)
	}

	status := "ok"
	if len(r.plan.Failed()) > 0 {
		status = "error"
	}

	return map[string]any{
		"status":       status,
		"project_file": r.project.Path,
		"environment":  r.plan.Environment.Name,
		"tasks":        tasks,
	}
}
