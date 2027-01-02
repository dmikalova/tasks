package task

// Kind is the class of an Error. The server gives each one an HTTP status.
type Kind int

// The kinds of an Error.
const (
	Invalid Kind = iota + 1
	Forbidden
	NotFound
	Conflict
)

// Error is a refusal that the caller can act on.
type Error struct {
	Kind    Kind   `json:"-"`
	Message string `json:"error"`
	// Hint tells the next step.
	Hint string `json:"hint,omitempty"`
	// Status is the current status of the task, after a failed if_status.
	Status string `json:"status,omitempty"`
}

// Error returns the message and the hint.
func (e *Error) Error() string {
	if e.Hint == "" {
		return e.Message
	}

	return e.Message + ". " + e.Hint
}

// NoTask is the answer for a task that does not exist or that the caller
// must not know about. Both cases have the same text.
func NoTask(number int64) *Error {
	return &Error{
		Kind:    NotFound,
		Message: ID(number) + " does not exist",
		Hint:    "Find the task with: tasks list --all --query TEXT",
	}
}

// NoProject is the answer for a project that does not exist or that the
// caller must not know about. Both cases have the same text.
func NoProject(path string) *Error {
	return &Error{
		Kind:    NotFound,
		Message: "the project " + quote(path) + " does not exist",
		Hint:    "List the projects with: tasks projects. Add one with: tasks project add " + path,
	}
}

// NoInitiative is the answer for an initiative that does not exist or that the
// caller must not know about. Both cases have the same text.
func NoInitiative(number int64) *Error {
	return &Error{
		Kind:    NotFound,
		Message: InitiativeID(number) + " does not exist",
		Hint:    "List the initiatives with: tasks initiatives --all",
	}
}

// NoDocket is the answer for a docket that does not exist.
func NoDocket(name string) *Error {
	return &Error{
		Kind:    NotFound,
		Message: "the docket " + quote(name) + " does not exist",
		Hint: "List the dockets with: tasks dockets. Add one with: tasks docket add " + quote(
			name,
		),
	}
}
