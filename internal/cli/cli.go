// Package cli is the tasks command. It talks only to the JSON API.
package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"runtime/debug"
	"slices"
	"strings"
	"text/tabwriter"
	"unicode"
	"unicode/utf8"

	login "github.com/dmikalova/login/client"

	"github.com/dmikalova/tasks/internal/task"
)

// Env is what the command gets from its process.
type Env struct {
	Get      func(string) string
	In       io.Reader
	Out, Err io.Writer
}

// The exit codes.
const (
	exitOK    = 0
	exitError = 1
	exitUsage = 2
	// exitClaimed tells that --if did not match the status of the task.
	exitClaimed = 3
)

// command is one command of the CLI.
type command struct {
	// name can have two words, such as "project add".
	name    string
	args    string
	summary string
	example string
	// setup adds the flags, and returns the function that does the work.
	setup func(f *flags) func(r *run, args []string) error
}

// run is one use of a command.
type run struct {
	context.Context
	env  Env
	json bool
}

// usageError is a wrong use of the command line.
type usageError struct{ message string }

func (e *usageError) Error() string { return e.message }

func usagef(format string, args ...any) error {
	return &usageError{fmt.Sprintf(format, args...)}
}

// flags is a flag set with a short name for some flags.
type flags struct{ *flag.FlagSet }

// short gives a flag a second name.
func (f *flags) short(short, long string) {
	f.Var(f.Lookup(long).Value, short, "short for --"+long)
}

// Run runs the command line and returns the exit code.
func Run(ctx context.Context, args []string, env Env) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(env.Err, Help())

		return exitUsage
	}

	switch args[0] {
	case "help", "-h", "--help", "-help":
		return help(args[1:], env)
	case "version", "--version":
		_, _ = fmt.Fprintln(env.Out, version())

		return exitOK
	}

	c, rest := find(args)
	if c == nil {
		_, _ = fmt.Fprintf(
			env.Err,
			"tasks: there is no command %q\nhint: Run: tasks help\n",
			args[0],
		)

		return exitUsage
	}

	return report(c, env, execute(ctx, c, rest, env))
}

func version() string {
	if info, ok := debug.ReadBuildInfo(); ok {
		return "tasks " + info.Main.Version
	}

	return "tasks (unknown version)"
}

// find returns the command that args starts with, and the other arguments.
// A name with two words wins over one with one word.
func find(args []string) (*command, []string) {
	for words := min(2, len(args)); words > 0; words-- {
		name := strings.Join(args[:words], " ")

		i := slices.IndexFunc(commands, func(c *command) bool { return c.name == name })
		if i >= 0 {
			return commands[i], args[words:]
		}
	}

	return nil, nil
}

func execute(ctx context.Context, c *command, args []string, env Env) error {
	r := &run{Context: ctx, env: env}
	f, do := c.flags(r)

	rest, err := parse(f, args)
	if errors.Is(err, flag.ErrHelp) {
		_, _ = fmt.Fprint(env.Out, c.help())

		return nil
	}

	if err != nil {
		return usagef("%v. Put -- before a text that starts with a dash", err)
	}

	return do(r, rest)
}

// flags makes the flag set of the command.
func (c *command) flags(r *run) (*flags, func(*run, []string) error) {
	f := &flags{flag.NewFlagSet(c.name, flag.ContinueOnError)}
	f.SetOutput(io.Discard)
	f.BoolVar(&r.json, "json", false, "print the answer of the API as JSON")

	return f, c.setup(f)
}

// parse reads the flags before, between and after the arguments. Every word
// after "--" is an argument, and so is a text such as "- a list entry".
func parse(f *flags, args []string) ([]string, error) {
	var out []string

	for len(args) > 0 {
		if args[0] == "--" {
			return append(out, args[1:]...), nil
		}

		if !isFlag(args[0]) {
			out = append(out, args[0])
			args = args[1:]

			continue
		}

		n := min(f.words(args[0]), len(args))
		if err := f.Parse(args[:n]); err != nil {
			return nil, err
		}

		args = args[n:]
	}

	return out, nil
}

// isFlag reports whether the word is a flag. A dash alone is the input, and
// white space after the dashes makes it a text.
func isFlag(word string) bool {
	name := strings.TrimLeft(word, "-")
	first, _ := utf8.DecodeRuneInString(name)

	return name != word && name != "" && !unicode.IsSpace(first)
}

// words returns how many words a flag takes: two with a value of its own.
func (f *flags) words(word string) int {
	name, _, joined := strings.Cut(strings.TrimLeft(word, "-"), "=")

	fl := f.Lookup(name)
	if fl == nil || joined {
		return 1
	}

	if b, ok := fl.Value.(interface{ IsBoolFlag() bool }); ok && b.IsBoolFlag() {
		return 1
	}

	return 2
}

// report prints the error of a command, and returns the exit code.
func report(c *command, env Env, err error) int {
	if err == nil {
		return exitOK
	}

	if u, ok := errors.AsType[*usageError](err); ok {
		_, _ = fmt.Fprintf(env.Err, "tasks %s: %s\nusage: %s\nhint: Run: tasks %s --help\n",
			c.name, u.message, c.usage(), c.name)

		return exitUsage
	}

	e, ok := errors.AsType[*task.Error](err)
	if !ok {
		_, _ = fmt.Fprintf(env.Err, "tasks: %v\n", err)

		return exitError
	}

	_, _ = fmt.Fprintf(env.Err, "tasks: %s\n", e.Message)
	if e.Hint != "" {
		_, _ = fmt.Fprintf(env.Err, "hint: %s\n", e.Hint)
	}

	if e.Status != "" {
		return exitClaimed
	}

	return exitError
}

func help(args []string, env Env) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(env.Out, Help())

		return exitOK
	}

	c, _ := find(args)
	if c == nil {
		_, _ = fmt.Fprintf(env.Err, "tasks: there is no command %q\nhint: Run: tasks help\n",
			strings.Join(args, " "))

		return exitUsage
	}

	_, _ = fmt.Fprint(env.Out, c.help())

	return exitOK
}

// Help returns the help of the whole CLI.
func Help() string {
	var b strings.Builder

	b.WriteString(`tasks reads and changes the tracker of the user and the agents.

Usage: tasks COMMAND [ARGUMENTS] [FLAGS]

Commands:
`)

	w := tabwriter.NewWriter(&b, 0, 0, 2, ' ', 0)
	for _, c := range commands {
		_, _ = fmt.Fprintf(w, "  %s\t%s\n", c.name, c.summary)
	}

	_ = w.Flush()

	b.WriteString(`
How to work on a task:
  tasks next                        See what to do.
  tasks status T-12 active --if ready
                                    Claim it. Exit code 3: another thread has it.
  tasks note T-12 "..."             Write what you find.
  tasks status T-12 done            Close it after it is merged, deployed and checked.
A task with the status idea is a reminder. Ask the user what it means first.

Statuses: ` + strings.Join(task.Statuses, ", ") + `
Tiers: A (first) to Y, then Reserve. Each docket has its own tiers.

Environment:
  TASKS_TOKEN       A personal token of ` + login.MklvTech.LoginURL() + `/account, or a fixed token.
  TASKS_TOKEN_FILE  A file with the token, if TASKS_TOKEN is not set.
  TASKS_URL         The address of the service. The default is ` + defaultURL + `.
  TASKS_LOGIN_URL   The login service of a personal token.

Put -- before a text that starts with a dash: ` + dashExample + `
Every command takes --json. Run "tasks COMMAND --help" for its flags and an example.
`)

	return b.String()
}

// dashExample shows how to send a text that looks like a flag.
const dashExample = `tasks note T-12 -- "--limit is wrong"`

func (c *command) usage() string {
	return strings.TrimSpace("tasks "+c.name+" "+c.args) + " [FLAGS]"
}

func (c *command) help() string {
	var b strings.Builder

	_, _ = fmt.Fprintf(&b, "%s\n\nUsage: %s\n\nFlags:\n", c.summary, c.usage())

	f, _ := c.flags(&run{})
	w := tabwriter.NewWriter(&b, 0, 0, 2, ' ', 0)

	f.VisitAll(func(fl *flag.Flag) {
		value, usage := flag.UnquoteUsage(fl)

		dash := "--"
		if len(fl.Name) == 1 {
			dash, value = "-", ""
		}

		_, _ = fmt.Fprintf(w, "  %s\t%s\n", strings.TrimSpace(dash+fl.Name+" "+value), usage)
	})

	_ = w.Flush()

	if c.args != "" {
		b.WriteString("\nPut -- before a text that starts with a dash: " + dashExample + "\n")
	}

	_, _ = fmt.Fprintf(&b, "\nExample:\n  %s\n", c.example)

	return b.String()
}

// call sends a request. It prints the JSON with --json, and else gives the
// answer to show.
func call[T any](
	r *run,
	method, path string,
	q url.Values,
	body any,
	show func(io.Writer, T),
) error {
	api, err := newClient(r.env.Get)
	if err != nil {
		return err
	}

	raw, err := api.do(r, method, path, q, body)
	if err != nil {
		return err
	}

	if r.json {
		_, err := r.env.Out.Write(append(bytes.TrimSpace(raw), '\n'))

		return err
	}

	var v T
	if err := json.Unmarshal(raw, &v); err != nil {
		return fmt.Errorf("read the answer: %w", err)
	}

	show(r.env.Out, v)

	return nil
}

// arguments checks the number of arguments.
func arguments(args []string, least, most int) error {
	switch {
	case len(args) < least:
		return usagef("an argument is missing")
	case len(args) > most:
		return usagef("%q is one argument too many. Put a text with spaces in quotes", args[most])
	default:
		return nil
	}
}

// taskPath returns the API path of the task that the argument names.
func taskPath(arg string) (string, error) {
	n, ok := task.ParseID(arg)
	if !ok {
		return "", usagef("%q is not a task. Give a task such as T-12", arg)
	}

	return "/api/tasks/" + task.ID(n), nil
}

// text returns the argument, or the input for "-".
func (r *run) text(arg string) (string, error) {
	if arg != "-" {
		return arg, nil
	}

	raw, err := io.ReadAll(r.env.In)
	if err != nil {
		return "", fmt.Errorf("read the input: %w", err)
	}

	return notEmpty(strings.TrimRight(string(raw), "\n"), "the input")
}

// notEmpty refuses a text from a file or a pipe that has nothing in it, so a
// failed command before it does not erase a text.
func notEmpty(text, from string) (string, error) {
	if strings.TrimSpace(text) == "" {
		return "", &task.Error{
			Message: from + " is empty",
			Hint:    `Check the command that makes the text. To clear a body, use --body ""`,
		}
	}

	return text, nil
}
