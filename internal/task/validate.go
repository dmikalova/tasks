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
		orZero(n.Visibility, "", visibility),
		orZero(n.Docket, "", docketName),
		orZero(n.Order, "", order),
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

func docketName(s string) error { return line("docket", s, maxName) }

func order(s string) error { return oneOf("order", s, Orders) }

func initiativeStatus(s string) error { return oneOf("status", s, InitiativeStatuses) }

// Validate checks the request.
func (p ProjectPatch) Validate() error {
	return first(
		ifSet("path", p.Path, CheckPath),
		ifSet("name", p.Name, func(s string) error { return line("name", s, maxName) }),
		ifSet("description", p.Description, longText("description")),
		ifSet("visibility", p.Visibility, visibility),
		noNull("archived", p.Archived),
		ifSet("docket", p.Docket, docketName),
		ifSet("order", p.Order, order),
	)
}

// Validate checks the request.
func (n NewDocket) Validate() error { return docketName(n.Name) }

// Validate checks the request.
func (p DocketPatch) Validate() error {
	return first(
		ifSet("name", p.Name, docketName),
		ifSet("tiers", p.Tiers, func(n int) error {
			if n < 1 || n > MaxTiers {
				return invalid("Use a number from 1 to 25", "%d tiers is out of range", n)
			}

			return nil
		}),
	)
}

func tier(s string) error {
	if _, ok := ParseTier(s); !ok {
		return invalid(
			"Use a letter from A to Y, or reserve",
			"the tier %s is not known",
			quote(s),
		)
	}

	return nil
}

// tierPatch checks a tier that can also be cleared with null or "none".
func tierPatch(o Opt[string]) error {
	if !o.Set || o.Null || IsNoTier(o.Value) {
		return nil
	}

	return tier(o.Value)
}

// ResolveTier reads the tier of a patch. Set is false if the field is
// absent. A nil tier clears the value.
func ResolveTier(o Opt[string]) (set bool, tier *int, err error) {
	if err := tierPatch(o); err != nil || !o.Set {
		return false, nil, err
	}

	if o.Null || IsNoTier(o.Value) {
		return true, nil, nil
	}

	t, _ := ParseTier(o.Value)

	return true, &t, nil
}

func initiativeRef(s string) error {
	if _, ok := ParseInitiativeID(s); !ok || !hasPrefixFold(s, "I-") {
		return invalid("Give an initiative such as I-3", "%s is not an initiative", quote(s))
	}

	return nil
}

func entryRef(field string) func(string) error {
	return func(s string) error {
		if _, ok := ParseEntry(s); !ok {
			return invalid(
				"Give a task such as T-12 or an initiative such as I-3",
				"%s %s is not a task or an initiative",
				field,
				quote(s),
			)
		}

		return nil
	}
}

// checkPlace checks before and after: one of them at most.
func checkPlace(before, after Opt[string]) error {
	if before.Set && after.Set {
		return invalid("Use before or after, not both", "before and after are both set")
	}

	return first(
		ifSet("before", before, entryRef("before")),
		ifSet("after", after, entryRef("after")),
	)
}

// Validate checks the request.
func (n NewTask) Validate() error {
	places := 0

	for _, s := range []string{n.Project, n.Docket, n.Parent} {
		if s != "" {
			places++
		}
	}

	switch {
	case places == 0:
		return invalid(
			"Name the project, such as: -p keyforge/amasser, or the docket: --docket Life",
			"the task has no project and no docket",
		)
	case n.Parent != "" && places > 1:
		return ownPlace()
	case places > 1:
		return invalid(
			"Give the project or the docket. A project has a docket",
			"the task has a project and a docket",
		)
	}

	return first(
		orZero(n.Project, "", CheckPath),
		orZero(n.Docket, "", docketName),
		orZero(n.Parent, "", taskID),
		title(n.Title),
		text("body", n.Body, maxText),
		orZero(n.Status, "", status),
		orZero(n.Source, "", source),
		orZero(n.Tier, "", tier),
		orZero(n.Initiative, "", initiativeRef),
	)
}

func ownPlace() error {
	return invalid(
		"Leave out the project and the docket",
		"a subtask has the project and the docket of its top task",
	)
}

func taskID(s string) error {
	if _, ok := ParseID(s); !ok || hasPrefixFold(s, "I-") {
		return invalid("Give a task such as T-12", "the parent %s is not a task", quote(s))
	}

	return nil
}

func (p Patch) validatePlace() error {
	newProject := p.Project.Set && !p.Project.Null

	switch {
	case p.Parent.Set && !p.Parent.Null && (p.Project.Set || p.Docket.Set):
		return ownPlace()
	case newProject && p.Docket.Set:
		return invalid(
			"Give the project or the docket. A project has a docket",
			"the task gets a project and a docket",
		)
	}

	return first(
		ifSetOrNull("project", p.Project, CheckPath),
		ifSet("docket", p.Docket, docketName),
		ifSetOrNull("parent", p.Parent, taskID),
	)
}

// ifSetOrNull is ifSet for a field that null clears.
func ifSetOrNull[T any](_ string, o Opt[T], check func(T) error) error {
	if !o.Set || o.Null {
		return nil
	}

	return check(o.Value)
}

// Validate checks the request.
func (p Patch) Validate() error {
	return first(
		p.validatePlace(),
		ifSet("title", p.Title, title),
		ifSet("body", p.Body, longText("body")),
		ifSet("status", p.Status, status),
		ifSet("source", p.Source, source),
		ifSet("if_status", p.IfStatus, status),
		tierPatch(p.Tier),
		ifSetOrNull("initiative", p.Initiative, initiativeRef),
		checkPlace(p.Before, p.After),
	)
}

// Validate checks the request.
func (n NewInitiative) Validate() error {
	return first(
		title(n.Title),
		text("body", n.Body, maxText),
		docketName(n.Docket),
		orZero(n.Focus, "", CheckPath),
		orZero(n.Tier, "", tier),
		orZero(n.Source, "", source),
	)
}

// Validate checks the request.
func (p InitiativePatch) Validate() error {
	return first(
		ifSet("title", p.Title, title),
		ifSet("body", p.Body, longText("body")),
		ifSetOrNull("focus", p.Focus, CheckPath),
		tierPatch(p.Tier),
		ifSet("status", p.Status, initiativeStatus),
		checkPlace(p.Before, p.After),
	)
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

	return first(
		orZero(f.Project, "", CheckPath),
		orZero(f.Docket, "", docketName),
		orZero(f.Tier, "", tier),
		orZero(f.Initiative, "", initiativeRef),
		text("query", f.Text, maxTitle),
	)
}
