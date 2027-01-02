// Package task holds the model of the tracker: the projects, the items and
// what belongs to them, in the form that the JSON API sends. The server, the
// store and the CLI share it.
package task

import (
	"slices"
	"strconv"
	"strings"
	"time"
)

// Role is what a viewer may see: the owner sees every project of the
// account, an agent only the visible ones.
type Role string

// The roles. Each value is also the author of a note.
const (
	Agent Role = "agent"
	Owner Role = "user"
)

// Viewer is who asks: a role on the data of one account of the login
// service. The store shows only the rows of that account (ADR 0002).
type Viewer struct {
	Role    Role
	Account string
}

// The statuses of an item.
const (
	StatusIdea     = "idea"
	StatusReady    = "ready"
	StatusActive   = "active"
	StatusWaiting  = "waiting"
	StatusInReview = "in_review"
	StatusDone     = "done"
	StatusDropped  = "dropped"
)

// The visibilities of a project.
const (
	Private = "private"
	Agents  = "agents"
)

// The sources of an item: who asked for it.
const (
	SourceUser   = "user"
	SourceAgent  = "agent"
	SourceSystem = "system"
)

// NoteKind and the other kinds of a note.
const (
	NoteKind   = "note"
	SpecKind   = "spec"
	ResultKind = "result"
)

// DefaultPriority is the priority of an item or a project that sets none.
const DefaultPriority = 3

// The values that the API takes, in the order that a message lists them.
var (
	Statuses = []string{
		StatusIdea,
		StatusReady,
		StatusActive,
		StatusWaiting,
		StatusInReview,
		StatusDone,
		StatusDropped,
	}
	Visibilities = []string{Private, Agents}
	Sources      = []string{SourceUser, SourceAgent, SourceSystem}
	NoteKinds    = []string{NoteKind, SpecKind, ResultKind}
	RefKinds     = []string{"commit", "pr", "deploy", "thread", "url"}
)

// Closed reports whether an item with the status needs no more work.
func Closed(status string) bool { return status == StatusDone || status == StatusDropped }

// OpenStatuses lists the statuses of the items that still need work.
func OpenStatuses() []string {
	return slices.DeleteFunc(slices.Clone(Statuses), Closed)
}

// ID formats an item number as people write it, such as "T-12".
func ID(number int64) string { return "T-" + strconv.FormatInt(number, 10) }

// ParseID reads an item number from "T-12", "t-12" or "12".
func ParseID(s string) (int64, bool) {
	digits := strings.TrimPrefix(strings.ToUpper(strings.TrimSpace(s)), "T-")

	n, err := strconv.ParseInt(digits, 10, 64)
	if err != nil || n < 1 || strings.HasPrefix(digits, "+") {
		return 0, false
	}

	return n, true
}

// Project is one project of the tree.
type Project struct {
	Path        string `json:"path"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Priority    int    `json:"priority"`
	// Visibility is private too if a project above is private.
	Visibility string `json:"visibility"`
	// Archived is true too if a project above is archived.
	Archived bool `json:"archived"`
	// Open and Done count the items of the project itself.
	Open int `json:"open"`
	Done int `json:"done"`
}

// Milestone is a milestone of a project with the items of every project
// below it that have the same milestone number.
type Milestone struct {
	Project     string `json:"project"`
	Number      int    `json:"number"`
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
	Open        int    `json:"open"`
	Done        int    `json:"done"`
	// Parts are the projects that the counts come from.
	Parts []MilestonePart `json:"parts,omitempty"`
}

// MilestonePart is the share of one project in a milestone.
type MilestonePart struct {
	Project string `json:"project"`
	Title   string `json:"title,omitempty"`
	Open    int    `json:"open"`
	Done    int    `json:"done"`
}

// Brief names an item in the text of another one.
type Brief struct {
	ID      string `json:"id"`
	Project string `json:"project"`
	Title   string `json:"title"`
	Status  string `json:"status"`
}

// Item is one piece of work.
type Item struct {
	ID      string `json:"id"`
	Number  int64  `json:"number"`
	Project string `json:"project"`
	Title   string `json:"title"`
	// Body is Markdown. A list leaves it out.
	Body string `json:"body,omitempty"`
	// Milestone is nil for the backlog.
	Milestone *int   `json:"milestone"`
	Status    string `json:"status"`
	Priority  int    `json:"priority"`
	Source    string `json:"source"`
	// Parent is the ID of the item that this one is a subtask of, or "".
	Parent string `json:"parent,omitempty"`
	// OpenSubtasks and ClosedSubtasks count the subtasks.
	OpenSubtasks   int `json:"open_subtasks"`
	ClosedSubtasks int `json:"closed_subtasks"`
	// OpenBlockers are the IDs of the items that still block this one.
	OpenBlockers []string   `json:"open_blockers"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
	StartedAt    *time.Time `json:"started_at"`
	ClosedAt     *time.Time `json:"closed_at"`
}

// Detail is an item with everything that belongs to it.
type Detail struct {
	Item
	Subtasks  []Brief `json:"subtasks"`
	BlockedBy []Brief `json:"blocked_by"`
	Blocks    []Brief `json:"blocks"`
	Notes     []Note  `json:"notes"`
	Refs      []Ref   `json:"refs"`
	Costs     Costs   `json:"costs"`
}

// Note is dated text on an item. It never changes.
type Note struct {
	Author    string    `json:"author"`
	Kind      string    `json:"kind"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"created_at"`
}

// Ref links an item to a commit, a pull request, a deploy, a thread or a page.
type Ref struct {
	Kind      string    `json:"kind"`
	Repo      string    `json:"repo,omitempty"`
	Ref       string    `json:"ref"`
	URL       string    `json:"url,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

// Tokens are the counts of a cost.
type Tokens struct {
	Input  int64   `json:"input_tokens"`
	Output int64   `json:"output_tokens"`
	Cached int64   `json:"cached_tokens"`
	USD    float64 `json:"usd"`
}

// Cost is the total of one thread with one model on an item.
type Cost struct {
	Thread   string `json:"thread"`
	Provider string `json:"provider"`
	Model    string `json:"model"`
	Tokens
}

// ModelCost is the total of one model on an item.
type ModelCost struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
	Threads  int    `json:"threads"`
	Tokens
}

// Costs are the totals of an item for each model.
type Costs struct {
	USD    float64     `json:"usd"`
	Models []ModelCost `json:"models"`
}

// Next is what to look at now.
type Next struct {
	// Waiting items wait for the user.
	Waiting []Item `json:"waiting"`
	// Active items are in work or in review.
	Active []Item `json:"active"`
	// Next are the open items that nothing blocks, the first one first.
	Next []Item `json:"next"`
}

// ItemList is a page of a list. Total counts every match.
type ItemList struct {
	Items []Item `json:"items"`
	Total int    `json:"total"`
}
