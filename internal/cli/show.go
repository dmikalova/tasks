package cli

import (
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/dmikalova/tasks/internal/task"
)

// write prints to the terminal. A closed pipe, as with head, is no error.
func write(w io.Writer, format string, args ...any) {
	_, _ = fmt.Fprintf(w, format, args...)
}

func showNext(w io.Writer, n task.Next) {
	section(w, "Waiting for the user", n.Waiting)
	section(w, "Active", n.Active)
	section(w, "Next", n.Next)
}

func section(w io.Writer, title string, items []task.Item) {
	write(w, "%s:\n", title)

	if len(items) == 0 {
		write(w, "  nothing\n")

		return
	}

	table(w, items)
}

func table(w io.Writer, items []task.Item) {
	t := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	for _, it := range items {
		write(t, "  %s\n", strings.Join(columns(it), "\t"))
	}

	_ = t.Flush()
}

func columns(it task.Item) []string {
	title := it.Title
	if it.Parent != "" {
		title += " (subtask of " + it.Parent + ")"
	}

	if all := it.OpenSubtasks + it.ClosedSubtasks; all > 0 {
		title += fmt.Sprintf(" (%d of %d subtasks closed)", it.ClosedSubtasks, all)
	}

	if len(it.OpenBlockers) > 0 {
		title += " (blocked by " + strings.Join(it.OpenBlockers, ", ") + ")"
	}

	return []string{
		it.ID,
		it.Status,
		fmt.Sprintf("P%d", it.Priority),
		milestone(it.Milestone),
		it.Project,
		title,
	}
}

func milestone(m *int) string {
	if m == nil {
		return "backlog"
	}

	return fmt.Sprintf("M%d", *m)
}

func showList(w io.Writer, l task.ItemList) {
	if len(l.Items) == 0 {
		write(w, "no items (%d in all)\n", l.Total)

		return
	}

	table(w, l.Items)

	if len(l.Items) < l.Total {
		write(w, "%d of %d items. See more with --offset\n", len(l.Items), l.Total)
	}
}

func showItem(w io.Writer, it task.Item) {
	write(w, "%s\n", strings.Join(columns(it), "  "))
}

func showDetail(w io.Writer, d task.Detail) {
	write(w, "%s %s\n", d.ID, d.Title)
	write(w, "%s  %s  P%d  %s  from %s\n",
		d.Status, d.Project, d.Priority, milestone(d.Milestone), d.Source)
	write(w, "added %s%s%s\n",
		stamp(d.CreatedAt), when("  started ", d.StartedAt), when("  closed ", d.ClosedAt))

	if d.Parent != "" {
		write(w, "subtask of %s\n", d.Parent)
	}

	briefs(w, "subtask", d.Subtasks)
	briefs(w, "blocked by", d.BlockedBy)
	briefs(w, "blocks", d.Blocks)

	if d.Body != "" {
		write(w, "\n%s\n", d.Body)
	}

	if len(d.Refs) > 0 {
		write(w, "\nRefs:\n")

		for _, r := range d.Refs {
			write(w, "  ")
			showRef(w, r)
		}
	}

	for _, n := range d.Notes {
		write(w, "\n[%s] %s by %s:\n%s\n", stamp(n.CreatedAt), n.Kind, n.Author, n.Body)
	}

	if len(d.Costs.Models) > 0 {
		write(w, "\n")
		showCosts(w, d.Costs)
	}
}

func stamp(t time.Time) string { return t.UTC().Format("2006-01-02 15:04Z") }

func when(label string, t *time.Time) string {
	if t == nil {
		return ""
	}

	return label + stamp(*t)
}

func briefs(w io.Writer, label string, bs []task.Brief) {
	for _, b := range bs {
		write(w, "%s %s (%s) %s\n", label, b.ID, b.Status, b.Title)
	}
}

func showNote(w io.Writer, n task.Note) {
	write(w, "added the %s at %s\n", n.Kind, stamp(n.CreatedAt))
}

func showRef(w io.Writer, r task.Ref) {
	parts := []string{r.Kind}

	for _, p := range []string{r.Repo, r.Ref, r.URL} {
		if p != "" && p != parts[len(parts)-1] {
			parts = append(parts, p)
		}
	}

	write(w, "%s\n", strings.Join(parts, " "))
}

func showCosts(w io.Writer, c task.Costs) {
	write(w, "Cost: $%.2f\n", c.USD)

	t := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	for _, m := range c.Models {
		write(t, "  %s %s\t$%.2f\t%d in\t%d cached\t%d out\tthreads: %d\n",
			m.Provider, m.Model, m.USD, m.Input, m.Cached, m.Output, m.Threads)
	}

	_ = t.Flush()
}

func showProjects(w io.Writer, v struct{ Projects []task.Project }) {
	t := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	for _, p := range v.Projects {
		write(t, "%s\n", strings.Join(projectColumns(p), "\t"))
	}

	_ = t.Flush()

	if len(v.Projects) == 0 {
		write(w, "no projects. Add one with: tasks project add PATH\n")
	}
}

func projectColumns(p task.Project) []string {
	name := p.Name
	if p.Archived {
		name += " (archived)"
	}

	return []string{
		p.Path, fmt.Sprintf("P%d", p.Priority), p.Visibility,
		fmt.Sprintf("%d open", p.Open), fmt.Sprintf("%d done", p.Done), name,
	}
}

func showProject(w io.Writer, p task.Project) {
	write(w, "%s\n", strings.Join(projectColumns(p), "  "))
}

func showMilestones(w io.Writer, v struct{ Milestones []task.Milestone }) {
	for _, m := range v.Milestones {
		showMilestone(w, m)
	}

	if len(v.Milestones) == 0 {
		write(w, "no milestones\n")
	}
}

func showMilestone(w io.Writer, m task.Milestone) {
	write(w, "%s M%d: %d open, %d done%s\n",
		m.Project, m.Number, m.Open, m.Done, after(m.Title))

	for _, p := range m.Parts {
		if p.Project != m.Project {
			write(w, "  %s: %d open, %d done%s\n", p.Project, p.Open, p.Done, after(p.Title))
		}
	}
}

// after puts a title at the end of a line, if there is one.
func after(title string) string {
	if title == "" {
		return ""
	}

	return "  " + title
}
