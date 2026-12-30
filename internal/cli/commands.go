package cli

import (
	"errors"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/dmikalova/tasks/internal/task"
)

// commands are the commands in the order of the help. init fills it in,
// because the help of a command reads it.
var commands []*command

func init() {
	commands = []*command{
		nextCommand, listCommand, showCommand, addCommand, editCommand, statusCommand, noteCommand,
		blockCommand, unblockCommand, refCommand, costCommand, projectsCommand, projectAddCommand,
		projectEditCommand, milestoneCommand,
	}
}

var nextCommand = &command{
	name:    "next",
	args:    "[PROJECT]",
	summary: "Show what waits for the user, what is in work, and what to do next",
	example: "tasks next keyforge --limit 5",
	setup: func(f *flags) func(*run, []string) error {
		limit := f.Int("limit", 10, "show at most `N` next items")

		return func(r *run, args []string) error {
			if err := arguments(args, 0, 1); err != nil {
				return err
			}

			q := url.Values{"limit": {strconv.Itoa(*limit)}}
			if len(args) > 0 {
				q.Set("project", args[0])
			}

			return call(r, http.MethodGet, "/api/next", q, nil, showNext)
		}
	},
}

var listCommand = &command{
	name:    "list",
	args:    "[PROJECT]",
	summary: "List the open items",
	example: "tasks list keyforge -m 1 --status ready,active",
	setup: func(f *flags) func(*run, []string) error {
		project := f.String("project", "", "only the items at and below project `PATH`")
		f.short("p", "project")

		milestone := f.String("milestone", "", "only milestone `N`, or none for the backlog")
		f.short("m", "milestone")

		status := f.String("status", "", "only these statuses, such as `ready,active`")
		all := f.Bool("all", false, "also the done and dropped items")
		query := f.String("query", "", "only the items with `TEXT` in the title or the body")
		limit := f.Int("limit", 200, "show at most `N` items")
		offset := f.Int("offset", 0, "skip the first `N` items")

		return func(r *run, args []string) error {
			if err := arguments(args, 0, 1); err != nil {
				return err
			}

			if len(args) > 0 {
				*project = args[0]
			}

			q := url.Values{
				"limit":  {strconv.Itoa(*limit)},
				"offset": {strconv.Itoa(*offset)},
			}

			for name, value := range map[string]string{
				"project": *project, "milestone": *milestone, "status": *status, "q": *query,
			} {
				if value != "" {
					q.Set(name, value)
				}
			}

			if !*all && *status == "" {
				q.Set("open", "true")
			}

			return call(r, http.MethodGet, "/api/items", q, nil, showList)
		}
	},
}

var showCommand = &command{
	name:    "show",
	args:    "ITEM",
	summary: "Show an item with its subtasks, notes, refs, blockers and costs",
	example: "tasks show T-12",
	setup: func(*flags) func(*run, []string) error {
		return func(r *run, args []string) error {
			if err := arguments(args, 1, 1); err != nil {
				return err
			}

			path, err := itemPath(args[0])
			if err != nil {
				return err
			}

			return call(r, http.MethodGet, path, nil, nil, showDetail)
		}
	},
}

// body holds the two flags that give a long text.
type body struct {
	text, file task.Opt[string]
}

func (b *body) flags(f *flags) {
	setString(f, &b.text, "body", "the Markdown `TEXT`, or - to read the input")
	setString(f, &b.file, "body-file", "a `FILE` with the Markdown text")
}

// read returns the text, or an absent field without the two flags.
func (b *body) read(r *run) (task.Opt[string], error) {
	if b.text.Set && b.file.Set {
		return b.text, usagef("use --body or --body-file, not the two")
	}

	if !b.file.Set {
		text, err := r.text(b.text.Value)
		b.text.Value = text

		return b.text, err
	}

	if b.file.Value == "" {
		return b.file, usagef("--body-file has no name of a file")
	}

	raw, err := os.ReadFile(b.file.Value)
	if err != nil {
		return b.file, &task.Error{
			Message: "the file is not readable: " + err.Error(),
			Hint:    "Check the name in --body-file",
		}
	}

	text, err := notEmpty(string(raw), b.file.Value)

	return task.Some(text), err
}

// parseMilestone reads a milestone flag. "none" is the backlog.
func parseMilestone(s string) (task.Opt[int], error) {
	if s == "none" {
		return task.Null[int](), nil
	}

	n, err := strconv.Atoi(s)
	if err != nil {
		return task.Opt[int]{}, usagef("the milestone %q is not a number or none", s)
	}

	return task.Some(n), nil
}

var addCommand = &command{
	name:    "add",
	args:    "TITLE (-p PROJECT | --parent ITEM)",
	summary: "Add an item",
	example: `tasks add "Retry a failed download" -p keyforge/amasser -m 2 --status ready --body -`,
	setup: func(f *flags) func(*run, []string) error {
		var (
			req  task.NewItem
			text body
		)

		f.StringVar(&req.Project, "project", "", "the `PATH` of the project")
		f.short("p", "project")

		milestone := f.String("milestone", "none", "the milestone `N`, or none for the backlog")
		f.short("m", "milestone")

		f.StringVar(&req.Status, "status", "", "the `STATUS`. The default is idea")
		f.IntVar(
			&req.Priority,
			"priority",
			0,
			"the priority `N`, 1 (highest) to 4. The default is 3",
		)
		f.StringVar(&req.Source, "source", "",
			"the `SOURCE` that asked for it: user or agent. The default is the owner of the token")
		f.StringVar(&req.Parent, "parent", "",
			"make it a subtask of `ITEM`, in the project and the milestone of that item")
		text.flags(f)

		return func(r *run, args []string) error {
			if err := arguments(args, 1, 1); err != nil {
				return err
			}

			req.Title = args[0]

			m, err := parseMilestone(*milestone)
			if err != nil {
				return err
			}

			if !m.Null {
				req.Milestone = &m.Value
			}

			body, err := text.read(r)
			if err != nil {
				return err
			}

			req.Body = body.Value

			return call(r, http.MethodPost, "/api/items", nil, req, showItem)
		}
	},
}

var editCommand = &command{
	name:    "edit",
	args:    "ITEM",
	summary: "Change the title, the text, the place, the priority or the parent of an item",
	example: "tasks edit T-12 --milestone 1 --priority 2",
	setup: func(f *flags) func(*run, []string) error {
		var (
			req  task.ItemPatch
			text body
		)

		setString(f, &req.Title, "title", "the new `TITLE`")
		setString(f, &req.Project, "project", "move the item to the project `PATH`")
		f.short("p", "project")
		f.Func("milestone", "the milestone `N`, or none for the backlog", func(s string) error {
			var err error

			req.Milestone, err = parseMilestone(s)

			return err
		})
		f.short("m", "milestone")
		setInt(f, &req.Priority, "priority", "the priority `N`, 1 (highest) to 4")
		f.Func("parent", "make it a subtask of `ITEM`, or none for an item of its own",
			func(s string) error {
				req.Parent = task.Some(s)
				if s == "none" {
					req.Parent = task.Null[string]()
				}

				return nil
			})
		setString(
			f,
			&req.Source,
			"source",
			"the `SOURCE` that asked for it: user or agent. Owner token only",
		)
		text.flags(f)

		return func(r *run, args []string) error {
			if err := arguments(args, 1, 1); err != nil {
				return err
			}

			var err error
			if req.Body, err = text.read(r); err != nil {
				return err
			}

			if req == (task.ItemPatch{}) {
				return usagef("there is nothing to change")
			}

			return editItem(r, args[0], req)
		}
	},
}

func editItem(r *run, id string, req task.ItemPatch) error {
	path, err := itemPath(id)
	if err != nil {
		return err
	}

	return call(r, http.MethodPatch, path, nil, req, showItem)
}

func setString(f *flags, o *task.Opt[string], name, usage string) {
	f.Func(name, usage, func(s string) error {
		*o = task.Some(s)

		return nil
	})
}

func setInt(f *flags, o *task.Opt[int], name, usage string) {
	f.Func(name, usage, func(s string) error {
		n, err := strconv.Atoi(s)
		*o = task.Some(n)

		return err
	})
}

var statusCommand = &command{
	name:    "status",
	args:    "ITEM STATUS",
	summary: "Change the status of an item, or claim it with --if",
	example: "tasks status T-12 active --if ready",
	setup: func(f *flags) func(*run, []string) error {
		var was task.Opt[string]

		f.Func("if", "only if the status is `STATUS` now. Exit code 3 if it is not",
			func(s string) error {
				if s == "" {
					return errors.New("the status is empty")
				}

				was = task.Some(s)

				return nil
			})

		return func(r *run, args []string) error {
			if err := arguments(args, 2, 2); err != nil {
				return err
			}

			return editItem(r, args[0], task.ItemPatch{Status: task.Some(args[1]), IfStatus: was})
		}
	},
}

var noteCommand = &command{
	name:    "note",
	args:    "ITEM TEXT|-",
	summary: "Add a note to an item. Nobody can change a note later",
	example: `tasks note T-12 "The API returns 429 after 100 requests." --kind result`,
	setup: func(f *flags) func(*run, []string) error {
		kind := f.String("kind", task.NoteKind, "the `KIND`: "+strings.Join(task.NoteKinds, ", "))

		return func(r *run, args []string) error {
			if err := arguments(args, 2, 2); err != nil {
				return err
			}

			path, err := itemPath(args[0])
			if err != nil {
				return err
			}

			text, err := r.text(args[1])
			if err != nil {
				return err
			}

			req := task.NewNote{Kind: *kind, Body: text}

			return call(r, http.MethodPost, path+"/notes", nil, req, showNote)
		}
	},
}

var blockCommand = &command{
	name:    "block",
	args:    "ITEM --by ITEM",
	summary: "Make another item block an item",
	example: "tasks block T-12 --by T-9",
	setup:   blockers(http.MethodPut),
}

var unblockCommand = &command{
	name:    "unblock",
	args:    "ITEM --by ITEM",
	summary: "Remove a blocker of an item",
	example: "tasks unblock T-12 --by T-9",
	setup:   blockers(http.MethodDelete),
}

func blockers(method string) func(*flags) func(*run, []string) error {
	return func(f *flags) func(*run, []string) error {
		by := f.String("by", "", "the `ITEM` that must be done first")

		return func(r *run, args []string) error {
			if err := arguments(args, 1, 1); err != nil {
				return err
			}

			path, err := itemPath(args[0])
			if err != nil {
				return err
			}

			n, ok := task.ParseID(*by)
			if !ok {
				return usagef("give the blocker with --by, such as --by T-9")
			}

			return call(r, method, path+"/blockers/"+task.ID(n), nil, nil, showItem)
		}
	}
}

var refCommand = &command{
	name:    "ref",
	args:    "ITEM --kind KIND --ref REF",
	summary: "Link an item to a commit, a pull request, a deploy, a thread or a page",
	example: "tasks ref T-12 --kind commit --repo den --ref abc1234",
	setup: func(f *flags) func(*run, []string) error {
		var req task.NewRef

		f.StringVar(&req.Kind, "kind", "", "the `KIND`: "+strings.Join(task.RefKinds, ", "))
		f.StringVar(&req.Repo, "repo", "", "the `REPO` of a commit or a pull request")
		f.StringVar(&req.Ref, "ref", "", "the `REF`: a hash, a number, a version or a thread ID")
		f.StringVar(&req.URL, "url", "", "the `URL` of the ref")

		return func(r *run, args []string) error {
			if err := arguments(args, 1, 1); err != nil {
				return err
			}

			path, err := itemPath(args[0])
			if err != nil {
				return err
			}

			return call(r, http.MethodPost, path+"/refs", nil, req, showRef)
		}
	},
}

var costCommand = &command{
	name:    "cost",
	args:    "ITEM --thread ID --provider NAME --model NAME",
	summary: "Set the total cost of a thread on an item. A new total replaces the old one",
	example: "tasks cost T-12 --thread 9f3c --provider anthropic --model opus " +
		"--input 120000 --cached 90000 --output 8000 --usd 1.42",
	setup: func(f *flags) func(*run, []string) error {
		var req task.Cost

		f.StringVar(&req.Thread, "thread", "", "the `ID` of the thread")
		f.StringVar(&req.Provider, "provider", "", "the `NAME` of the provider")
		f.StringVar(&req.Model, "model", "", "the `NAME` of the model")
		f.Int64Var(&req.Input, "input", 0, "the total input tokens `N`")
		f.Int64Var(&req.Output, "output", 0, "the total output tokens `N`")
		f.Int64Var(&req.Cached, "cached", 0, "the total cached tokens `N`")
		f.Float64Var(&req.USD, "usd", 0, "the total cost `USD`")

		return func(r *run, args []string) error {
			if err := arguments(args, 1, 1); err != nil {
				return err
			}

			path, err := itemPath(args[0])
			if err != nil {
				return err
			}

			return call(r, http.MethodPut, path+"/costs", nil, req, showCosts)
		}
	},
}

var projectsCommand = &command{
	name:    "projects",
	summary: "List the projects",
	example: "tasks projects --archived",
	setup: func(f *flags) func(*run, []string) error {
		archived := f.Bool("archived", false, "also the archived projects")

		return func(r *run, args []string) error {
			if err := arguments(args, 0, 0); err != nil {
				return err
			}

			q := url.Values{"archived": {strconv.FormatBool(*archived)}}

			return call(r, http.MethodGet, "/api/projects", q, nil, showProjects)
		}
	},
}

var projectAddCommand = &command{
	name:    "project add",
	args:    "PATH",
	summary: "Add a project",
	example: `tasks project add keyforge/amasser --name "Amasser" --priority 2`,
	setup: func(f *flags) func(*run, []string) error {
		var req task.NewProject

		f.StringVar(&req.Name, "name", "", "the `NAME`. The default is the end of the path")
		f.StringVar(&req.Description, "description", "", "the description `TEXT`")
		f.IntVar(&req.Priority, "priority", 0,
			"the priority `N`, 1 (highest) to 4. The default is the one of the project above")
		f.StringVar(
			&req.Visibility,
			"visibility",
			"",
			"the `VISIBILITY`: private or agents. Owner token only",
		)

		return func(r *run, args []string) error {
			if err := arguments(args, 1, 1); err != nil {
				return err
			}

			req.Path = args[0]

			return call(r, http.MethodPost, "/api/projects", nil, req, showProject)
		}
	},
}

var projectEditCommand = &command{
	name:    "project edit",
	args:    "PATH",
	summary: "Change, move or archive a project",
	example: "tasks project edit keyforge/amasser --priority 1",
	setup: func(f *flags) func(*run, []string) error {
		var req task.ProjectPatch

		setString(f, &req.Path, "path", "move or rename the project to `PATH`")
		setString(f, &req.Name, "name", "the new `NAME`")
		setString(f, &req.Description, "description", "the new description `TEXT`")
		setInt(f, &req.Priority, "priority", "the priority `N`, 1 (highest) to 4")
		setString(
			f,
			&req.Visibility,
			"visibility",
			"the `VISIBILITY`: private or agents. Owner token only",
		)
		f.BoolFunc("archived", "archive the project, or restore it with --archived=false",
			func(s string) error {
				on, err := strconv.ParseBool(s)
				req.Archived = task.Some(on)

				return err
			})

		return func(r *run, args []string) error {
			if err := arguments(args, 1, 1); err != nil {
				return err
			}

			if req == (task.ProjectPatch{}) {
				return usagef("there is nothing to change")
			}

			if err := task.CheckPath(args[0]); err != nil {
				return err
			}

			return call(r, http.MethodPatch, "/api/projects/"+args[0], nil, req, showProject)
		}
	},
}

var milestoneCommand = &command{
	name:    "milestone",
	args:    "PROJECT [N]",
	summary: "List the milestones of a project, or name milestone N",
	example: `tasks milestone keyforge/amasser 1 --title "Downloads work again"`,
	setup: func(f *flags) func(*run, []string) error {
		var req task.MilestoneText

		setString(f, &req.Title, "title", "the `TITLE` of milestone N")
		setString(f, &req.Description, "description", "the description `TEXT` of milestone N")

		return func(r *run, args []string) error {
			if err := arguments(args, 1, 2); err != nil {
				return err
			}

			named := req.Title.Set || req.Description.Set

			if len(args) == 1 {
				if named {
					return usagef("give the number of the milestone after the project")
				}

				q := url.Values{"project": {args[0]}}

				return call(r, http.MethodGet, "/api/milestones", q, nil, showMilestones)
			}

			n, err := strconv.Atoi(args[1])
			if err != nil {
				return usagef("the milestone %q is not a number", args[1])
			}

			if !named {
				return usagef("give the text of milestone %d with --title or --description", n)
			}

			req.Project, req.Number = args[0], n

			return call(r, http.MethodPut, "/api/milestones", nil, req, showMilestone)
		}
	},
}
