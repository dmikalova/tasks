package task

import (
	"bytes"
	"encoding/json"
)

// Opt is a field of a patch: absent, null or a value.
type Opt[T any] struct {
	Set   bool
	Null  bool
	Value T
}

// Some returns a field with a value.
func Some[T any](v T) Opt[T] { return Opt[T]{Set: true, Value: v} }

// Null returns a field that clears the value.
func Null[T any]() Opt[T] { return Opt[T]{Set: true, Null: true} }

// IsZero reports whether the field is absent, for the omitzero option.
func (o Opt[T]) IsZero() bool { return !o.Set }

// MarshalJSON writes the value or null.
func (o Opt[T]) MarshalJSON() ([]byte, error) {
	if o.Null || !o.Set {
		return []byte("null"), nil
	}

	return json.Marshal(o.Value)
}

// UnmarshalJSON reads the value or null.
func (o *Opt[T]) UnmarshalJSON(b []byte) error {
	o.Set = true

	if bytes.Equal(b, []byte("null")) {
		o.Null = true

		return nil
	}

	return json.Unmarshal(b, &o.Value)
}

// NewProject is the request to add a project.
type NewProject struct {
	Path        string `json:"path"`
	Name        string `json:"name,omitempty"`
	Description string `json:"description,omitempty"`
	// Visibility "" takes the default of ADR 0002.
	Visibility string `json:"visibility,omitempty"`
	// Docket "" takes the docket of the project above, or Code.
	Docket string `json:"docket,omitempty"`
	// Order "" is ranked.
	Order string `json:"order,omitempty"`
}

// ProjectPatch is the request to change a project.
type ProjectPatch struct {
	// Path moves or renames the project, with every project below it.
	Path        Opt[string] `json:"path,omitzero"`
	Name        Opt[string] `json:"name,omitzero"`
	Description Opt[string] `json:"description,omitzero"`
	Visibility  Opt[string] `json:"visibility,omitzero"`
	Archived    Opt[bool]   `json:"archived,omitzero"`
	// Docket moves a top project, with every project below it, to a docket.
	Docket Opt[string] `json:"docket,omitzero"`
	Order  Opt[string] `json:"order,omitzero"`
}

// NewDocket is the request to add a docket.
type NewDocket struct {
	Name string `json:"name"`
}

// DocketPatch is the request to change a docket.
type DocketPatch struct {
	Name Opt[string] `json:"name,omitzero"`
	// Tiers is the number of lettered tiers.
	Tiers Opt[int] `json:"tiers,omitzero"`
}

// NewTask is the request to add a task.
type NewTask struct {
	// Project and Docket place the task. Use one of them, or Parent.
	Project string `json:"project,omitempty"`
	Docket  string `json:"docket,omitempty"`
	Title   string `json:"title"`
	Body    string `json:"body,omitempty"`
	// Status "" is idea.
	Status string `json:"status,omitempty"`
	// Source "" is the caller.
	Source string `json:"source,omitempty"`
	// Parent makes the task a subtask, in the place of its top task.
	Parent string `json:"parent,omitempty"`
	// Tier is "A" to "Y" or "reserve". "" inherits the tier.
	Tier string `json:"tier,omitempty"`
	// Initiative is the ID of an initiative, such as "I-3".
	Initiative string `json:"initiative,omitempty"`
}

// Patch is the request to change a task.
type Patch struct {
	// Project moves the task, and every subtask, to a project. Null takes the
	// task out of its project, into its docket.
	Project Opt[string] `json:"project,omitzero"`
	// Docket moves a task without a project to another docket.
	Docket Opt[string] `json:"docket,omitzero"`
	Title  Opt[string] `json:"title,omitzero"`
	Body   Opt[string] `json:"body,omitzero"`
	Status Opt[string] `json:"status,omitzero"`
	Source Opt[string] `json:"source,omitzero"`
	// Parent makes the task a subtask of another one. Null makes it a task of
	// its own.
	Parent Opt[string] `json:"parent,omitzero"`
	// Tier is "A" to "Y", "reserve", or null to inherit.
	Tier Opt[string] `json:"tier,omitzero"`
	// Initiative is the ID of an initiative, or null.
	Initiative Opt[string] `json:"initiative,omitzero"`
	// Before and After put the task just before or after another entry, a task
	// such as "T-12" or an initiative such as "I-3".
	Before Opt[string] `json:"before,omitzero"`
	After  Opt[string] `json:"after,omitzero"`
	// IfStatus makes the change only if the task has this status now, so two
	// threads cannot claim one task.
	IfStatus Opt[string] `json:"if_status,omitzero"`
}

// NewInitiative is the request to add an initiative.
type NewInitiative struct {
	Title  string `json:"title"`
	Body   string `json:"body,omitempty"`
	Docket string `json:"docket"`
	// Focus is the path of the focus project, in the docket.
	Focus string `json:"focus,omitempty"`
	// Tier is "A" to "Y" or "reserve". "" puts it in the Reserve.
	Tier string `json:"tier,omitempty"`
	// Source "" is the caller.
	Source string `json:"source,omitempty"`
}

// InitiativePatch is the request to change an initiative.
type InitiativePatch struct {
	Title  Opt[string] `json:"title,omitzero"`
	Body   Opt[string] `json:"body,omitzero"`
	Focus  Opt[string] `json:"focus,omitzero"`
	Tier   Opt[string] `json:"tier,omitzero"`
	Status Opt[string] `json:"status,omitzero"`
	Before Opt[string] `json:"before,omitzero"`
	After  Opt[string] `json:"after,omitzero"`
}

// NewNote is the request to add a note.
type NewNote struct {
	// Kind "" is note.
	Kind string `json:"kind,omitempty"`
	Body string `json:"body"`
}

// NewRef is the request to add a ref.
type NewRef struct {
	Kind string `json:"kind"`
	Repo string `json:"repo,omitempty"`
	Ref  string `json:"ref,omitempty"`
	URL  string `json:"url,omitempty"`
}

// Filter picks tasks for a list. An empty field matches every task.
type Filter struct {
	// Project includes every project below it.
	Project string
	// Docket is the name of a docket.
	Docket string
	// Tier is the effective tier: "A" to "Y" or "reserve".
	Tier string
	// Initiative is an ID such as "I-3". It matches the tasks of the
	// initiative, subtasks included.
	Initiative string
	Statuses   []string
	Open       bool
	Text       string
	Limit      int
	Offset     int
}
