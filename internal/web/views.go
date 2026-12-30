package web

import (
	"cmp"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/dmikalova/tasks/internal/task"
)

// HomeView is the data of the overview.
type HomeView struct {
	// Project is the path of the filter, or "" for every project.
	Project  string
	Projects []task.Project
	Waiting  []task.Item
	Active   []task.Item
	Groups   []ProjectGroup
}

// ProjectGroup is one project with its open items by milestone.
type ProjectGroup struct {
	Project    task.Project
	Milestones []MilestoneGroup
}

// MilestoneGroup is the open items of one milestone, or of the backlog.
type MilestoneGroup struct {
	// Number is 0 for the backlog.
	Number int
	Title  string
	Done   int
	Items  []task.Item
}

// Heading names the milestone.
func (m MilestoneGroup) Heading() string {
	switch {
	case m.Number == 0:
		return "Backlog"
	case m.Title == "":
		return "Milestone " + strconv.Itoa(m.Number)
	default:
		return "Milestone " + strconv.Itoa(m.Number) + ": " + m.Title
	}
}

// Counts tells how many items are open and done.
func (m MilestoneGroup) Counts() string {
	text := strconv.Itoa(len(m.Items)) + " open"
	if m.Done > 0 {
		text += ", " + strconv.Itoa(m.Done) + " done"
	}

	return text
}

// Group puts the open items below their project and milestone. The projects
// are in the order of their priority. titles gives the milestones of each
// project by path.
func Group(
	projects []task.Project,
	items []task.Item,
	titles map[string][]task.Milestone,
) []ProjectGroup {
	byProject := map[string][]task.Item{}
	for _, it := range items {
		byProject[it.Project] = append(byProject[it.Project], it)
	}

	var out []ProjectGroup

	for _, p := range projects {
		if own := byProject[p.Path]; len(own) > 0 {
			out = append(out, ProjectGroup{p, byMilestone(own, titles[p.Path])})
		}
	}

	slices.SortStableFunc(out, func(a, b ProjectGroup) int {
		return cmp.Or(
			cmp.Compare(a.Project.Priority, b.Project.Priority),
			cmp.Compare(a.Project.Path, b.Project.Path),
		)
	})

	return out
}

// byMilestone groups items that are in the order of their milestone.
func byMilestone(items []task.Item, titles []task.Milestone) []MilestoneGroup {
	var out []MilestoneGroup

	for _, it := range items {
		number := 0
		if it.Milestone != nil {
			number = *it.Milestone
		}

		if len(out) == 0 || out[len(out)-1].Number != number {
			g := MilestoneGroup{Number: number}

			for _, m := range titles {
				if m.Number == number {
					g.Title, g.Done = m.Title, m.Done
				}
			}

			out = append(out, g)
		}

		last := &out[len(out)-1]
		last.Items = append(last.Items, it)
	}

	return out
}

// statusLabel is the text of a status chip.
func statusLabel(status string) string { return strings.ReplaceAll(status, "_", " ") }

func statusClass(status string) string {
	return "status-" + strings.ReplaceAll(status, "_", "-")
}

func projectURL(path string) string { return "/?project=" + url.QueryEscape(path) }

func itemURL(id string) string { return "/items/" + id }

func day(t time.Time) string { return t.UTC().Format("2006-01-02") }

func stamp(t time.Time) string { return t.UTC().Format("2006-01-02 15:04") + " UTC" }

// milestoneText names the milestone of an item.
func milestoneText(m *int) string {
	if m == nil {
		return "backlog"
	}

	return "milestone " + strconv.Itoa(*m)
}

// subtaskText tells how many subtasks are closed.
func subtaskText(it task.Item) string {
	return fmt.Sprintf(
		"%d of %d subtasks closed",
		it.ClosedSubtasks,
		it.OpenSubtasks+it.ClosedSubtasks,
	)
}

func usd(v float64) string { return fmt.Sprintf("$%.2f", v) }

// tokens shortens a count, such as 1.2M.
func tokens(n int64) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1e6)
	case n >= 1_000:
		return fmt.Sprintf("%.1fk", float64(n)/1e3)
	default:
		return strconv.FormatInt(n, 10)
	}
}

// refText names a ref, such as "den abc123".
func refText(r task.Ref) string {
	name := r.Ref
	if r.Kind == "commit" && len(name) > 12 {
		name = name[:12]
	}

	if r.Kind == "pr" {
		name = "#" + strings.TrimPrefix(name, "#")
	}

	return strings.TrimSpace(r.Repo + " " + name)
}

func authorLabel(author string) string {
	if author == string(task.Owner) {
		return "You"
	}

	return "Agent"
}
