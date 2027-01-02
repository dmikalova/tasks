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

func section(w io.Writer, title string, tasks []task.Task) {
	write(w, "%s:\n", title)

	if len(tasks) == 0 {
		write(w, "  nothing\n")

		return
	}

	table(w, tasks)
}

func table(w io.Writer, tasks []task.Task) {
	t := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	for _, it := range tasks {
		write(t, "  %s\n", strings.Join(columns(it), "\t"))
	}

	_ = t.Flush()
}

func columns(it task.Task) []string {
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
		it.EffectiveTier,
		it.Docket + projectSuffix(it.Project),
		title,
	}
}

// projectSuffix writes the project after the docket, with a slash.
func projectSuffix(project string) string {
	if project == "" {
		return ""
	}

	return "/" + project
}

func showList(w io.Writer, l task.List) {
	if len(l.Tasks) == 0 {
		write(w, "no tasks (%d in all)\n", l.Total)

		return
	}

	table(w, l.Tasks)

	if len(l.Tasks) < l.Total {
		write(w, "%d of %d tasks. See more with --offset\n", len(l.Tasks), l.Total)
	}
}

func showTask(w io.Writer, it task.Task) {
	write(w, "%s\n", strings.Join(columns(it), "  "))
}

func showDetail(w io.Writer, d task.Detail) {
	write(w, "%s %s\n", d.ID, d.Title)
	write(w, "%s  tier %s  %s  from %s\n",
		d.Status, d.EffectiveTier, d.Docket+projectSuffix(d.Project), d.Source)

	if d.Initiative != nil {
		write(w, "initiative %s\n", *d.Initiative)
	}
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
		p.Path, p.Docket, p.Order, p.Visibility,
		fmt.Sprintf("%d open", p.Open), fmt.Sprintf("%d done", p.Done), name,
	}
}

func showProject(w io.Writer, p task.Project) {
	write(w, "%s\n", strings.Join(projectColumns(p), "  "))
}

func showDockets(w io.Writer, v struct{ Dockets []task.Docket }) {
	for _, d := range v.Dockets {
		showDocket(w, d)
	}

	if len(v.Dockets) == 0 {
		write(w, "no dockets\n")
	}
}

// showDocket prints the name, and then the open tasks and initiatives of each
// tier that has any.
func showDocket(w io.Writer, d task.Docket) {
	write(w, "%s  tiers %s\n", d.Name, strings.Join(d.Tiers, ", "))

	t := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)

	for _, tier := range d.Tiers {
		c := d.Counts[tier]
		write(t, "  %s\t%d open\t%d done\t%d initiatives\n", tier, c.Open, c.Done, c.Initiatives)
	}

	_ = t.Flush()
}

func initiativeColumns(i task.Initiative) []string {
	return []string{
		i.ID, i.Status, i.Tier, i.Docket + projectSuffix(i.Focus), i.Title,
		fmt.Sprintf("(%d open, %d done)", i.Open, i.Done),
	}
}

func showInitiatives(w io.Writer, v struct{ Initiatives []task.Initiative }) {
	if len(v.Initiatives) == 0 {
		write(w, "no initiatives. Add one with: tasks initiative add TITLE --docket DOCKET\n")

		return
	}

	t := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	for _, i := range v.Initiatives {
		write(t, "%s\n", strings.Join(initiativeColumns(i), "\t"))
	}

	_ = t.Flush()
}

func showInitiativeLine(w io.Writer, i task.Initiative) {
	write(w, "%s\n", strings.Join(initiativeColumns(i), "  "))
}

func showInitiative(w io.Writer, i task.Initiative) {
	write(w, "%s %s\n", i.ID, i.Title)
	write(
		w,
		"%s  tier %s  %s  from %s\n",
		i.Status,
		i.Tier,
		i.Docket+projectSuffix(i.Focus),
		i.Source,
	)
	write(w, "added %s%s\n", stamp(i.CreatedAt), when("  closed ", i.ClosedAt))
	write(w, "%d open, %d done\n", i.Open, i.Done)

	if i.Body != "" {
		write(w, "\n%s\n", i.Body)
	}

	if len(i.Tasks) > 0 {
		write(w, "\nTasks:\n")
		table(w, i.Tasks)
	}
}
