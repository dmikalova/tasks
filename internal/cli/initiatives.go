package cli

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"

	"github.com/dmikalova/tasks/internal/task"
)

var docketsCommand = &command{
	name:    "dockets",
	summary: "List the dockets with their tiers and the open work in each tier",
	example: "tasks dockets",
	setup: func(*flags) func(*run, []string) error {
		return func(r *run, args []string) error {
			if err := arguments(args, 0, 0); err != nil {
				return err
			}

			return call(r, http.MethodGet, "/api/dockets", nil, nil, showDockets)
		}
	},
}

var docketAddCommand = &command{
	name:    "docket add",
	args:    "NAME",
	summary: "Add a docket. Owner token only",
	example: `tasks docket add "Home"`,
	setup: func(*flags) func(*run, []string) error {
		return func(r *run, args []string) error {
			if err := arguments(args, 1, 1); err != nil {
				return err
			}

			req := task.NewDocket{Name: args[0]}

			return call(r, http.MethodPost, "/api/dockets", nil, req, showDocket)
		}
	},
}

var docketEditCommand = &command{
	name:    "docket edit",
	args:    "NAME",
	summary: "Rename a docket, or change the number of its tiers. Owner token only",
	example: "tasks docket edit Code --tiers 4",
	setup: func(f *flags) func(*run, []string) error {
		var req task.DocketPatch

		setString(f, &req.Name, "name", "the new `NAME`")
		f.Func("tiers", "the number `N` of lettered tiers, from 1 to 25", func(s string) error {
			n, err := strconv.Atoi(s)
			if err != nil {
				return errors.New("the number of tiers is not a number")
			}

			req.Tiers = task.Some(n)

			return nil
		})

		return func(r *run, args []string) error {
			if err := arguments(args, 1, 1); err != nil {
				return err
			}

			if req == (task.DocketPatch{}) {
				return usagef("there is nothing to change")
			}

			return call(r, http.MethodPatch, "/api/dockets/"+url.PathEscape(args[0]), nil, req,
				showDocket)
		}
	},
}

var tierCloseCommand = &command{
	name:    "tier close",
	args:    "DOCKET",
	summary: "Close the last lettered tier of a docket. Its work moves to the tier before. Owner token only",
	example: "tasks tier close Code",
	setup: func(*flags) func(*run, []string) error {
		return func(r *run, args []string) error {
			if err := arguments(args, 1, 1); err != nil {
				return err
			}

			path := "/api/dockets/" + url.PathEscape(args[0]) + "/close-tier"

			return call(r, http.MethodPost, path, nil, nil, showDocket)
		}
	},
}

var initiativesCommand = &command{
	name:    "initiatives",
	summary: "List the open initiatives in the order of their tiers",
	example: "tasks initiatives --docket Code",
	setup: func(f *flags) func(*run, []string) error {
		docket := f.String("docket", "", "only the docket `NAME`")
		all := f.Bool("all", false, "also the done and dropped initiatives")

		return func(r *run, args []string) error {
			if err := arguments(args, 0, 0); err != nil {
				return err
			}

			q := url.Values{"all": {strconv.FormatBool(*all)}}
			if *docket != "" {
				q.Set("docket", *docket)
			}

			return call(r, http.MethodGet, "/api/initiatives", q, nil, showInitiatives)
		}
	},
}

// initiativePath returns the API path of the initiative that the argument
// names.
func initiativePath(arg string) (string, error) {
	n, ok := task.ParseInitiativeID(arg)
	if !ok {
		return "", usagef("%q is not an initiative. Give an initiative such as I-3", arg)
	}

	return "/api/initiatives/" + task.InitiativeID(n), nil
}

var initiativeShowCommand = &command{
	name:    "initiative show",
	args:    "INITIATIVE",
	summary: "Show an initiative with its text and its tasks",
	example: "tasks initiative show I-3",
	setup: func(*flags) func(*run, []string) error {
		return func(r *run, args []string) error {
			if err := arguments(args, 1, 1); err != nil {
				return err
			}

			path, err := initiativePath(args[0])
			if err != nil {
				return err
			}

			return call(r, http.MethodGet, path, nil, nil, showInitiative)
		}
	},
}

var initiativeAddCommand = &command{
	name:    "initiative add",
	args:    "TITLE --docket DOCKET",
	summary: "Add an initiative. Owner token only",
	example: `tasks initiative add "Ship the new model" --docket Code --focus tasks --tier A --body -`,
	setup: func(f *flags) func(*run, []string) error {
		var (
			req  task.NewInitiative
			text body
		)

		f.StringVar(&req.Docket, "docket", "", "the `NAME` of the docket")
		f.StringVar(&req.Focus, "focus", "", "the `PATH` of the focus project, in the docket")
		f.StringVar(
			&req.Tier,
			"tier",
			"",
			"the tier `T`: A to Y or reserve. The default is reserve",
		)
		f.StringVar(&req.Source, "source", "",
			"the `SOURCE` that asked for it: user or agent. The default is the owner of the token")
		text.flags(f)

		return func(r *run, args []string) error {
			if err := arguments(args, 1, 1); err != nil {
				return err
			}

			req.Title = args[0]

			if req.Docket == "" {
				return usagef("give the docket with --docket, such as --docket Code")
			}

			if _, ok := task.ParseTier(req.Tier); req.Tier != "" && !ok {
				return usagef("the tier %q is not a letter from A to Y or reserve", req.Tier)
			}

			body, err := text.read(r)
			if err != nil {
				return err
			}

			req.Body = body.Value

			return call(r, http.MethodPost, "/api/initiatives", nil, req, showInitiativeLine)
		}
	},
}

var initiativeEditCommand = &command{
	name:    "initiative edit",
	args:    "INITIATIVE",
	summary: "Change the title, the text, the focus, the tier, the place or the status of an initiative",
	example: "tasks initiative edit I-3 --tier B --before I-2",
	setup: func(f *flags) func(*run, []string) error {
		var (
			req  task.InitiativePatch
			text body
		)

		setString(f, &req.Title, "title", "the new `TITLE`")
		f.Func("focus", "the `PATH` of the focus project, or none", func(s string) error {
			req.Focus = task.Some(s)
			if s == "none" {
				req.Focus = task.Null[string]()
			}

			return nil
		})
		f.Func("tier", "the tier `T`: A to Y or reserve", func(s string) error {
			if _, ok := task.ParseTier(s); !ok {
				return errors.New("the tier is not a letter from A to Y or reserve")
			}

			req.Tier = task.Some(s)

			return nil
		})
		setString(f, &req.Before, "before", "put it just before the task or initiative `ID`")
		setString(f, &req.After, "after", "put it just after the task or initiative `ID`")
		setString(f, &req.Status, "status", "the `STATUS`: open, done or dropped. Owner token only")
		text.flags(f)

		return func(r *run, args []string) error {
			if err := arguments(args, 1, 1); err != nil {
				return err
			}

			var err error
			if req.Body, err = text.read(r); err != nil {
				return err
			}

			if req == (task.InitiativePatch{}) {
				return usagef("there is nothing to change")
			}

			path, err := initiativePath(args[0])
			if err != nil {
				return err
			}

			return call(r, http.MethodPatch, path, nil, req, showInitiativeLine)
		}
	},
}
