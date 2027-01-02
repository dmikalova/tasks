// Package task holds the model of the tracker: the dockets, the projects, the
// initiatives, the tasks and what belongs to them, in the form that the JSON
// API sends. The server, the store and the CLI share it.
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

// The statuses of a task.
const (
	StatusIdea     = "idea"
	StatusReady    = "ready"
	StatusActive   = "active"
	StatusWaiting  = "waiting"
	StatusInReview = "in_review"
	StatusDone     = "done"
	StatusDropped  = "dropped"
)

// The statuses of an initiative.
const (
	InitiativeOpen    = "open"
	InitiativeDone    = "done"
	InitiativeDropped = "dropped"
)

// The visibilities of a project.
const (
	Private = "private"
	Agents  = "agents"
)

// The orders of the tasks of a project.
const (
	OrderRanked = "ranked"
	OrderRandom = "random"
)

// The sources of a task: who asked for it.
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
	InitiativeStatuses = []string{InitiativeOpen, InitiativeDone, InitiativeDropped}
	Visibilities       = []string{Private, Agents}
	Orders             = []string{OrderRanked, OrderRandom}
	Sources            = []string{SourceUser, SourceAgent, SourceSystem}
	NoteKinds          = []string{NoteKind, SpecKind, ResultKind}
	RefKinds           = []string{"commit", "pr", "deploy", "thread", "url"}
)

// Closed reports whether a task with the status needs no more work.
func Closed(status string) bool { return status == StatusDone || status == StatusDropped }

// OpenStatuses lists the statuses of the tasks that still need work.
func OpenStatuses() []string {
	return slices.DeleteFunc(slices.Clone(Statuses), Closed)
}

// ID formats a task number as people write it, such as "T-12".
func ID(number int64) string { return "T-" + strconv.FormatInt(number, 10) }

// ParseID reads a task number from "T-12", "t-12" or "12".
func ParseID(s string) (int64, bool) {
	return parseNumber(s, "T-")
}

// InitiativeID formats the number of an initiative, such as "I-3".
func InitiativeID(number int64) string { return "I-" + strconv.FormatInt(number, 10) }

// ParseInitiativeID reads the number of an initiative from "I-3", "i-3" or
// "3".
func ParseInitiativeID(s string) (int64, bool) {
	return parseNumber(s, "I-")
}

func parseNumber(s, prefix string) (int64, bool) {
	digits := strings.TrimPrefix(strings.ToUpper(strings.TrimSpace(s)), prefix)

	n, err := strconv.ParseInt(digits, 10, 64)
	if err != nil || n < 1 || strings.HasPrefix(digits, "+") {
		return 0, false
	}

	return n, true
}

// Entry is a task or an initiative: a thing that has a tier and a place in
// the order.
type Entry struct {
	Initiative bool
	Number     int64
}

// ParseEntry reads "T-12" or "I-3". A bare number is a task.
func ParseEntry(s string) (Entry, bool) {
	if hasPrefixFold(s, "I-") {
		n, ok := ParseInitiativeID(s)

		return Entry{Initiative: true, Number: n}, ok
	}

	n, ok := ParseID(s)

	return Entry{Number: n}, ok
}

func hasPrefixFold(s, prefix string) bool {
	return strings.HasPrefix(strings.ToUpper(strings.TrimSpace(s)), prefix)
}

// String formats the entry as "T-12" or "I-3".
func (e Entry) String() string {
	if e.Initiative {
		return InitiativeID(e.Number)
	}

	return ID(e.Number)
}

// Project is one project of the tree.
type Project struct {
	Path        string `json:"path"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	// Docket is the name of the docket of the project.
	Docket string `json:"docket"`
	// Order is ranked or random.
	Order string `json:"order"`
	// Visibility is private too if a project above is private.
	Visibility string `json:"visibility"`
	// Archived is true too if a project above is archived.
	Archived bool `json:"archived"`
	// Open and Done count the tasks of the project itself.
	Open int `json:"open"`
	Done int `json:"done"`
}

// Brief names a task in the text of another one.
type Brief struct {
	ID      string `json:"id"`
	Project string `json:"project,omitempty"`
	Title   string `json:"title"`
	Status  string `json:"status"`
}

// Task is one piece of work.
type Task struct {
	ID     string `json:"id"`
	Number int64  `json:"number"`
	// Project is "" for a task that has a docket and no project.
	Project string `json:"project,omitempty"`
	// Docket is the docket of the project, or of the task itself.
	Docket string `json:"docket"`
	Title  string `json:"title"`
	// Body is Markdown. A list leaves it out.
	Body   string `json:"body,omitempty"`
	Status string `json:"status"`
	Source string `json:"source"`
	// Tier is the own tier: "A" to "Y", "Reserve" or nil.
	Tier *string `json:"tier"`
	// EffectiveTier is the tier that counts, after the inheritance of ADR 0003.
	EffectiveTier string `json:"effective_tier"`
	// Initiative is the ID of the own initiative, such as "I-3", or nil.
	Initiative *string `json:"initiative"`
	// Parent is the ID of the task that this one is a subtask of, or "".
	Parent string `json:"parent,omitempty"`
	// OpenSubtasks and ClosedSubtasks count the direct subtasks.
	OpenSubtasks   int `json:"open_subtasks"`
	ClosedSubtasks int `json:"closed_subtasks"`
	// OpenBlockers are the IDs of the tasks that still block this one.
	OpenBlockers []string   `json:"open_blockers"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
	StartedAt    *time.Time `json:"started_at"`
	ClosedAt     *time.Time `json:"closed_at"`
}

// Detail is a task with everything that belongs to it.
type Detail struct {
	Task
	Subtasks  []Brief `json:"subtasks"`
	BlockedBy []Brief `json:"blocked_by"`
	Blocks    []Brief `json:"blocks"`
	Notes     []Note  `json:"notes"`
	Refs      []Ref   `json:"refs"`
	Costs     Costs   `json:"costs"`
}

// Count is the number of open tasks and of done tasks.
type Count struct {
	Open int `json:"open"`
	Done int `json:"done"`
	// Initiatives counts the open initiatives.
	Initiatives int `json:"initiatives"`
}

// Docket is a named list of commitments in tiers.
type Docket struct {
	Name string `json:"name"`
	// Tiers lists the letters and the Reserve, such as A, B, C, Reserve.
	Tiers []string `json:"tiers"`
	// Counts has the tasks and the initiatives of each tier, by the effective
	// tier, for what the viewer sees.
	Counts map[string]Count `json:"counts"`
}

// Initiative is one outcome that can use more than one project of a docket.
type Initiative struct {
	ID     string `json:"id"`
	Number int64  `json:"number"`
	Docket string `json:"docket"`
	Title  string `json:"title"`
	// Body is Markdown. A list leaves it out.
	Body string `json:"body,omitempty"`
	// Focus is the path of the focus project, or "".
	Focus string `json:"focus,omitempty"`
	// Tier is "A" to "Y" or "Reserve". An initiative without a tier is in the
	// Reserve.
	Tier   string `json:"tier"`
	Status string `json:"status"`
	Source string `json:"source"`
	// Open and Done count the tasks of the initiative, subtasks included.
	Open      int        `json:"open"`
	Done      int        `json:"done"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
	ClosedAt  *time.Time `json:"closed_at"`
	// Tasks are the tasks of the initiative in order. Only the detail has them.
	Tasks []Task `json:"tasks,omitempty"`
}

// Note is dated text on a task. It never changes.
type Note struct {
	Author    string    `json:"author"`
	Kind      string    `json:"kind"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"created_at"`
}

// Ref links a task to a commit, a pull request, a deploy, a thread or a page.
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

// Cost is the total of one thread with one model on a task.
type Cost struct {
	Thread   string `json:"thread"`
	Provider string `json:"provider"`
	Model    string `json:"model"`
	Tokens
}

// ModelCost is the total of one model on a task.
type ModelCost struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
	Threads  int    `json:"threads"`
	Tokens
}

// Costs are the totals of a task for each model.
type Costs struct {
	USD    float64     `json:"usd"`
	Models []ModelCost `json:"models"`
}

// Next is what to look at now.
type Next struct {
	// Waiting tasks wait for the user.
	Waiting []Task `json:"waiting"`
	// Active tasks are in work or in review.
	Active []Task `json:"active"`
	// Next are the top tasks that nothing blocks, in the order of the docket,
	// the first one first.
	Next []Task `json:"next"`
}

// List is a page of a list. Total counts every match.
type List struct {
	Tasks []Task `json:"tasks"`
	Total int    `json:"total"`
}
