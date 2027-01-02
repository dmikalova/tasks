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
	Waiting  []task.Task
	Active   []task.Task
	Groups   []ProjectGroup
}

// ProjectGroup is one project with its open tasks by tier.
type ProjectGroup struct {
	Project task.Project
	Tiers   []TierGroup
}

// TierGroup is the open tasks of one tier.
type TierGroup struct {
	Name  string
	Tasks []task.Task
}

// Counts tells how many tasks are open.
func (g TierGroup) Counts() string { return strconv.Itoa(len(g.Tasks)) + " open" }

// Group puts the open tasks below their project and tier. The projects are in
// the order of their docket, then their path. The tasks come in the order of
// the docket, so the tasks of one tier are next to each other.
func Group(projects []task.Project, tasks []task.Task) []ProjectGroup {
	byProject := map[string][]task.Task{}
	for _, t := range tasks {
		byProject[t.Project] = append(byProject[t.Project], t)
	}

	var out []ProjectGroup

	for _, p := range projects {
		if own := byProject[p.Path]; len(own) > 0 {
			out = append(out, ProjectGroup{p, byTier(own)})
		}
	}

	// The tasks without a project stand in a group of their docket.
	loose := map[string][]task.Task{}

	for _, t := range tasks {
		if t.Project == "" {
			loose[t.Docket] = append(loose[t.Docket], t)
		}
	}

	for docket, own := range loose {
		out = append(out, ProjectGroup{task.Project{Docket: docket}, byTier(own)})
	}

	slices.SortStableFunc(out, func(a, b ProjectGroup) int {
		return cmp.Or(
			cmp.Compare(a.Project.Docket, b.Project.Docket),
			cmp.Compare(a.Project.Path, b.Project.Path),
		)
	})

	return out
}

// byTier groups tasks that are in the order of their tier.
func byTier(tasks []task.Task) []TierGroup {
	var out []TierGroup

	for _, t := range tasks {
		if len(out) == 0 || out[len(out)-1].Name != t.EffectiveTier {
			out = append(out, TierGroup{Name: t.EffectiveTier})
		}

		last := &out[len(out)-1]
		last.Tasks = append(last.Tasks, t)
	}

	return out
}

// statusLabel is the text of a status chip.
func statusLabel(status string) string { return strings.ReplaceAll(status, "_", " ") }

func statusClass(status string) string {
	return "status-" + strings.ReplaceAll(status, "_", "-")
}

func projectURL(path string) string { return "/?project=" + url.QueryEscape(path) }

func taskURL(id string) string { return "/tasks/" + id }

func day(t time.Time) string { return t.UTC().Format("2006-01-02") }

func stamp(t time.Time) string { return t.UTC().Format("2006-01-02 15:04") + " UTC" }

// subtaskText tells how many subtasks are closed.
func subtaskText(it task.Task) string {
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

// taskWhere names the place of a task: its project, or its docket.
func taskWhere(t task.Task) string {
	if t.Project == "" {
		return t.Docket
	}

	return t.Project
}
