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
	// Priority 0 takes the priority of the project above.
	Priority int `json:"priority,omitempty"`
	// Visibility "" takes the default of ADR 0002.
	Visibility string `json:"visibility,omitempty"`
}

// ProjectPatch is the request to change a project.
type ProjectPatch struct {
	// Path moves or renames the project, with every project below it.
	Path        Opt[string] `json:"path,omitzero"`
	Name        Opt[string] `json:"name,omitzero"`
	Description Opt[string] `json:"description,omitzero"`
	Priority    Opt[int]    `json:"priority,omitzero"`
	Visibility  Opt[string] `json:"visibility,omitzero"`
	Archived    Opt[bool]   `json:"archived,omitzero"`
}

// MilestoneText is the request to name a milestone. An absent field keeps
// its value.
type MilestoneText struct {
	Project     string      `json:"project"`
	Number      int         `json:"number"`
	Title       Opt[string] `json:"title,omitzero"`
	Description Opt[string] `json:"description,omitzero"`
}

// NewItem is the request to add an item.
type NewItem struct {
	Project   string `json:"project,omitempty"`
	Title     string `json:"title"`
	Body      string `json:"body,omitempty"`
	Milestone *int   `json:"milestone,omitempty"`
	// Status "" is idea.
	Status string `json:"status,omitempty"`
	// Priority 0 is DefaultPriority.
	Priority int `json:"priority,omitempty"`
	// Source "" is the caller.
	Source string `json:"source,omitempty"`
	// Parent makes the item a subtask, with the project and the milestone of
	// the parent.
	Parent string `json:"parent,omitempty"`
}

// ItemPatch is the request to change an item.
type ItemPatch struct {
	Project   Opt[string] `json:"project,omitzero"`
	Title     Opt[string] `json:"title,omitzero"`
	Body      Opt[string] `json:"body,omitzero"`
	Milestone Opt[int]    `json:"milestone,omitzero"`
	Status    Opt[string] `json:"status,omitzero"`
	Priority  Opt[int]    `json:"priority,omitzero"`
	Source    Opt[string] `json:"source,omitzero"`
	// Parent makes the item a subtask of another one. Null makes it an item of
	// its own.
	Parent Opt[string] `json:"parent,omitzero"`
	// IfStatus makes the change only if the item has this status now, so two
	// threads cannot claim one item.
	IfStatus Opt[string] `json:"if_status,omitzero"`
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

// Filter picks items for a list. An empty field matches every item.
type Filter struct {
	// Project includes every project below it.
	Project   string
	Milestone *int
	// Backlog picks the items without a milestone.
	Backlog  bool
	Statuses []string
	Open     bool
	Text     string
	Limit    int
	Offset   int
}
