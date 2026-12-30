package task

import (
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The size limits in bytes. A unique index row of Postgres holds at most
// about 2700 bytes, so the parts of a ref stay under it together.
const (
	maxTitle  = 300
	maxText   = 200_000
	maxPath   = 200
	maxRepo   = 200
	maxURL    = 2000
	maxName   = 200
	maxTokens = 1_000_000_000_000
	maxUSD    = 100_000
	// MaxMilestone is the highest milestone number.
	MaxMilestone = 999
)

var slugs = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*(/[a-z0-9]+(-[a-z0-9]+)*)*$`)

func quote(s string) string { return strconv.Quote(s) }

func invalid(hint, format string, args ...any) error {
	return &Error{Kind: Invalid, Message: fmt.Sprintf(format, args...), Hint: hint}
}

// first returns the first error that is not nil.
func first(errs ...error) error {
	for _, err := range errs {
		if err != nil {
			return err
		}
	}

	return nil
}

func oneOf(field, value string, allowed []string) error {
	if slices.Contains(allowed, value) {
		return nil
	}

	return invalid(
		"Use one of: "+strings.Join(allowed, ", "),
		"%s %s is not known",
		field,
		quote(value),
	)
}

// text checks a value that Postgres stores: valid UTF-8 without a NUL.
func text(field, value string, limit int) error {
	switch {
	case len(value) > limit:
		return invalid(
			"Make it shorter, or put the rest in a note",
			"%s has %d bytes, and the limit is %d",
			field,
			len(value),
			limit,
		)
	case !utf8.ValidString(value) || strings.ContainsRune(value, 0):
		return invalid("Send plain UTF-8 text", "%s has a character that is not text", field)
	default:
		return nil
	}
}

func line(field, value string, limit int) error {
	switch {
	case strings.TrimSpace(value) == "":
		return invalid("Give a value for "+field, "%s is empty", field)
	case strings.ContainsFunc(value, unicode.IsControl):
		return invalid(
			"Give one line of plain text for "+field,
			"%s has a line break or a control character",
			field,
		)
	default:
		return text(field, value, limit)
	}
}

func priority(p int) error {
	if p < 1 || p > 4 {
		return invalid("Use 1 (highest) to 4 (lowest)", "priority %d is out of range", p)
	}

	return nil
}

func milestone(n int) error {
	if n < 1 || n > MaxMilestone {
		return invalid(
			"Use a number from 1. For the backlog, leave the milestone out or send null",
			"milestone %d is out of range",
			n,
		)
	}

	return nil
}

func noNull[T any](field string, o Opt[T]) error {
	if o.Null {
		return invalid("Leave "+field+" out to keep its value", "%s cannot be null", field)
	}

	return nil
}

func ifSet[T any](field string, o Opt[T], check func(T) error) error {
	if !o.Set {
		return nil
	}

	if o.Null {
		return noNull(field, o)
	}

	return check(o.Value)
}

// CheckPath checks the address of a project.
func CheckPath(path string) error {
	if len(path) > maxPath || !slugs.MatchString(path) {
		return invalid(
			"Use lower case letters, digits and dashes, with / between the levels, such as keyforge/amasser",
			"the project path %s is not valid",
			quote(path),
		)
	}

	return nil
}

// Validate checks the request.
func (n NewProject) Validate() error {
	return first(
		CheckPath(n.Path),
		text("name", n.Name, maxName),
		text("description", n.Description, maxText),
		orZero(n.Priority, 0, priority),
		orZero(n.Visibility, "", visibility),
	)
}

// orZero runs the check unless the value is the zero value.
func orZero[T comparable](value, zero T, check func(T) error) error {
	if value == zero {
		return nil
	}

	return check(value)
}

func visibility(v string) error { return oneOf("visibility", v, Visibilities) }

func status(s string) error { return oneOf("status", s, Statuses) }

func source(s string) error { return oneOf("source", s, Sources) }

func title(s string) error { return line("title", s, maxTitle) }

func longText(field string) func(string) error {
	return func(s string) error { return text(field, s, maxText) }
}

// Validate checks the request.
func (p ProjectPatch) Validate() error {
	return first(
		ifSet("path", p.Path, CheckPath),
		ifSet("name", p.Name, func(s string) error { return line("name", s, maxName) }),
		ifSet("description", p.Description, longText("description")),
		ifSet("priority", p.Priority, priority),
		ifSet("visibility", p.Visibility, visibility),
		noNull("archived", p.Archived),
	)
}

// Validate checks the request.
func (m MilestoneText) Validate() error {
	return first(
		CheckPath(m.Project),
		milestone(m.Number),
		ifSet("title", m.Title, func(s string) error { return text("title", s, maxTitle) }),
		ifSet("description", m.Description, longText("description")),
	)
}

// Validate checks the request.
func (n NewItem) Validate() error {
	if n.Parent != "" {
		if err := n.validateSubtask(); err != nil {
			return err
		}
	} else if n.Project == "" {
		return invalid("Name the project, such as: -p keyforge/amasser", "the item has no project")
	}

	err := first(
		orZero(n.Project, "", CheckPath),
		title(n.Title),
		text("body", n.Body, maxText),
		orZero(n.Status, "", status),
		orZero(n.Priority, 0, priority),
		orZero(n.Source, "", source),
	)
	if err != nil || n.Milestone == nil {
		return err
	}

	return milestone(*n.Milestone)
}

func (n NewItem) validateSubtask() error {
	if n.Project != "" || n.Milestone != nil {
		return ownPlace()
	}

	return itemID(n.Parent)
}

func (p ItemPatch) validateParent() error {
	if !p.Parent.Set || p.Parent.Null {
		return nil
	}

	if p.Project.Set || p.Milestone.Set {
		return ownPlace()
	}

	return itemID(p.Parent.Value)
}

func ownPlace() error {
	return invalid(
		"Leave out the project and the milestone",
		"a subtask has the project and the milestone of its parent",
	)
}

func itemID(s string) error {
	if _, ok := ParseID(s); !ok {
		return invalid("Give an item such as T-12", "the parent %s is not an item", quote(s))
	}

	return nil
}

// Validate checks the request.
func (p ItemPatch) Validate() error {
	err := first(
		ifSet("project", p.Project, CheckPath),
		ifSet("title", p.Title, title),
		ifSet("body", p.Body, longText("body")),
		ifSet("status", p.Status, status),
		ifSet("priority", p.Priority, priority),
		ifSet("source", p.Source, source),
		ifSet("if_status", p.IfStatus, status),
		p.validateParent(),
	)
	if err != nil || !p.Milestone.Set || p.Milestone.Null {
		return err
	}

	return milestone(p.Milestone.Value)
}

// Validate checks the request.
func (n NewNote) Validate() error {
	if strings.TrimSpace(n.Body) == "" {
		return invalid("Give the text of the note in body", "the note is empty")
	}

	return first(orZero(n.Kind, "", func(k string) error { return oneOf("kind", k, NoteKinds) }),
		text("body", n.Body, maxText))
}

// Normalize fills in the ref of a page from its URL.
func (n NewRef) Normalize() NewRef {
	if n.Kind == "url" && n.Ref == "" {
		n.Ref = n.URL
	}

	if n.Kind == "url" && n.URL == "" {
		n.URL = n.Ref
	}

	return n
}

// Validate checks the request.
func (n NewRef) Validate() error {
	if err := oneOf("kind", n.Kind, RefKinds); err != nil {
		return err
	}

	if n.Repo == "" && (n.Kind == "commit" || n.Kind == "pr") {
		return invalid("Name the repository, such as: --repo den", "a %s needs a repo", n.Kind)
	}

	return first(
		line("ref", n.Ref, maxURL),
		text("repo", n.Repo, maxRepo),
		text("url", n.URL, maxURL),
		orZero(n.URL, "", webURL),
	)
}

func webURL(s string) error {
	u, err := url.Parse(s)
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return invalid("Give an absolute https URL", "the url is not a web address")
	}

	return nil
}

// Validate checks the request.
func (c Cost) Validate() error {
	for _, n := range []int64{c.Input, c.Output, c.Cached} {
		if n < 0 || n > maxTokens {
			return invalid(
				"Send the total of the thread, not a change",
				"a token count is out of range",
			)
		}
	}

	if c.USD < 0 || c.USD > maxUSD {
		return invalid(
			"Send the total of the thread in US dollars",
			"usd %g is out of range",
			c.USD,
		)
	}

	return first(
		line("thread", c.Thread, maxName),
		line("provider", c.Provider, maxName),
		line("model", c.Model, maxName),
	)
}

// Validate checks the filter.
func (f Filter) Validate() error {
	for _, s := range f.Statuses {
		if err := status(s); err != nil {
			return err
		}
	}

	if f.Milestone != nil {
		if err := milestone(*f.Milestone); err != nil {
			return err
		}
	}

	return first(orZero(f.Project, "", CheckPath), text("query", f.Text, maxTitle))
}
