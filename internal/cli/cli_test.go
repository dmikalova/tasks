package cli

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// api is a server that records the request and gives a fixed answer.
type api struct {
	*httptest.Server
	request, body, auth string
	status              int
	answer              string
}

func newAPI(t *testing.T, status int, answer string) *api {
	t.Helper()

	a := &api{status: status, answer: answer}
	a.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		a.request, a.body = r.Method+" "+r.URL.String(), string(raw)
		a.auth = r.Header.Get("Authorization")
		w.WriteHeader(a.status)
		_, _ = io.WriteString(w, a.answer)
	}))
	t.Cleanup(a.Close)

	return a
}

type result struct {
	code     int
	out, err string
}

// tasks runs a command line against the server.
func (a *api) tasks(input string, args ...string) result {
	return tasks(map[string]string{urlEnv: a.URL, tokenEnv: "secret"}, input, args...)
}

func tasks(env map[string]string, input string, args ...string) result {
	var out, errs strings.Builder

	code := Run(context.Background(), args, Env{
		Get: func(k string) string { return env[k] },
		In:  strings.NewReader(input),
		Out: &out,
		Err: &errs,
	})

	return result{code, out.String(), errs.String()}
}

func TestRequests(t *testing.T) {
	file := filepath.Join(t.TempDir(), "body.md")
	if err := os.WriteFile(file, []byte("from a file"), 0o600); err != nil {
		t.Fatal(err)
	}

	for name, tc := range map[string]struct {
		args  []string
		input string
		want  string
		body  string
	}{
		"next": {args: []string{"next"}, want: "GET /api/next?limit=10"},
		"next, flag last": {
			args: []string{"next", "keyforge/amasser", "--limit", "3"},
			want: "GET /api/next?limit=3&project=keyforge%2Famasser",
		},
		"list is open": {args: []string{"list"}, want: "GET /api/items?limit=200&offset=0&open=true"},
		"list filters": {
			args: []string{"list", "-p", "den", "-m", "none", "--status=done", "--query", "a b"},
			want: "GET /api/items?limit=200&milestone=none&offset=0&project=den&q=a+b&status=done",
		},
		"show": {args: []string{"show", "12"}, want: "GET /api/items/T-12"},
		"add, flags after the title": {
			args: []string{"add", "A title", "-p", "keyforge/amasser", "-m", "2", "--body", "-", "--priority", "1"},
			want: "POST /api/items", input: "line 1\nline 2\n",
			body: `{"project":"keyforge/amasser","title":"A title","body":"line 1\nline 2","milestone":2,"priority":1}`,
		},
		"add, flags before the title": {
			args: []string{"add", "-p", "den", "--source", "user", "--body-file", file, "A title"},
			want: "POST /api/items",
			body: `{"project":"den","title":"A title","body":"from a file","source":"user"}`,
		},
		"edit": {
			args: []string{"edit", "T-12", "--milestone", "none", "--body", ""},
			want: "PATCH /api/items/T-12", body: `{"body":"","milestone":null}`,
		},
		"add a subtask": {
			args: []string{"add", "A part", "--parent", "T-12"},
			want: "POST /api/items", body: `{"title":"A part","parent":"T-12"}`,
		},
		"edit the parent": {
			args: []string{"edit", "T-13", "--parent", "T-12"},
			want: "PATCH /api/items/T-13", body: `{"parent":"T-12"}`,
		},
		"edit, no parent": {
			args: []string{"edit", "T-13", "--parent", "none"},
			want: "PATCH /api/items/T-13", body: `{"parent":null}`,
		},
		"status": {
			args: []string{"status", "t-12", "active", "--if", "ready"},
			want: "PATCH /api/items/T-12", body: `{"status":"active","if_status":"ready"}`,
		},
		"note": {
			args: []string{"note", "T-12", "--kind", "result", "it works"},
			want: "POST /api/items/T-12/notes", body: `{"kind":"result","body":"it works"}`,
		},
		"note from the input": {
			args: []string{"note", "T-12", "-"}, input: "piped\n",
			want: "POST /api/items/T-12/notes", body: `{"kind":"note","body":"piped"}`,
		},
		"note that looks like a flag": {
			args: []string{"note", "--kind=spec", "--", "T-12", "--limit is wrong"},
			want: "POST /api/items/T-12/notes", body: `{"kind":"spec","body":"--limit is wrong"}`,
		},
		"note that is a list": {
			args: []string{"note", "T-12", "- first point\n- second", "--kind", "spec"},
			want: "POST /api/items/T-12/notes", body: `{"kind":"spec","body":"- first point\n- second"}`,
		},
		"flag value with a dash": {
			args: []string{"edit", "T-12", "--body", "--", "--title", "-5 degrees"},
			want: "PATCH /api/items/T-12", body: `{"title":"-5 degrees","body":"--"}`,
		},
		"block":   {args: []string{"block", "T-12", "--by", "T-9"}, want: "PUT /api/items/T-12/blockers/T-9"},
		"unblock": {args: []string{"unblock", "T-12", "--by", "9"}, want: "DELETE /api/items/T-12/blockers/T-9"},
		"ref": {
			args: []string{"ref", "T-12", "--kind", "commit", "--repo", "den", "--ref", "abc123"},
			want: "POST /api/items/T-12/refs", body: `{"kind":"commit","repo":"den","ref":"abc123"}`,
		},
		"cost": {
			args: []string{
				"cost", "T-12", "--thread", "a", "--provider", "anthropic", "--model", "opus",
				"--input", "10", "--output", "2", "--usd", "0.5",
			},
			want: "PUT /api/items/T-12/costs",
			body: `{"thread":"a","provider":"anthropic","model":"opus","input_tokens":10,"output_tokens":2,"cached_tokens":0,"usd":0.5}`,
		},
		"projects": {args: []string{"projects"}, want: "GET /api/projects?archived=false"},
		"project add": {
			args: []string{"project", "add", "den", "--priority", "2"},
			want: "POST /api/projects", body: `{"path":"den","priority":2}`,
		},
		"project edit": {
			args: []string{"project", "edit", "keyforge/amasser", "--archived"},
			want: "PATCH /api/projects/keyforge/amasser", body: `{"archived":true}`,
		},
		"project restore": {
			args: []string{"project", "edit", "den", "--archived=false", "--path", "home/den"},
			want: "PATCH /api/projects/den", body: `{"path":"home/den","archived":false}`,
		},
		"milestones": {args: []string{"milestone", "den"}, want: "GET /api/milestones?project=den"},
		"milestone": {
			args: []string{"milestone", "den", "1", "--title", "First"},
			want: "PUT /api/milestones", body: `{"project":"den","number":1,"title":"First"}`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			a := newAPI(t, http.StatusOK, `{}`)

			r := a.tasks(tc.input, tc.args...)
			if r.code != exitOK {
				t.Fatalf("exit code %d: %s", r.code, r.err)
			}

			if a.request != tc.want || a.body != tc.body {
				t.Errorf(
					"the request is\n%s\n%s\nwant\n%s\n%s",
					a.request,
					a.body,
					tc.want,
					tc.body,
				)
			}

			if a.auth != "Bearer secret" {
				t.Errorf("the authorization is %q", a.auth)
			}
		})
	}
}

func TestWrongUse(t *testing.T) {
	for name, args := range map[string][]string{
		"no command":        {},
		"unknown command":   {"nope"},
		"half a command":    {"project"},
		"empty --if":        {"status", "T-12", "active", "--if", ""},
		"empty --if=":       {"status", "T-12", "active", "--if="},
		"no name of a file": {"edit", "T-12", "--body-file", ""},
		"add, no file name": {"add", "x", "-p", "den", "--body-file="},
		"unknown flag":      {"next", "--nope"},
		"bad number":        {"next", "--limit", "x"},
		"no item":           {"show"},
		"not an item":       {"show", "twelve"},
		"title in two":      {"add", "A", "title", "-p", "den"},
		"bad milestone":     {"add", "A title", "-p", "den", "-m", "one"},
		"nothing to change": {"edit", "T-12"},
		"no change":         {"project", "edit", "den"},
		"no blocker":        {"block", "T-12"},
		"no text":           {"milestone", "den", "1"},
		"no milestone":      {"milestone", "den", "--title", "x"},
		"two bodies":        {"edit", "T-12", "--body", "a", "--body-file", "b"},
	} {
		t.Run(name, func(t *testing.T) {
			a := newAPI(t, http.StatusOK, `{}`)

			r := a.tasks("", args...)
			if r.code != exitUsage || r.err == "" || r.out != "" {
				t.Errorf("exit code %d, out %q, err %q", r.code, r.out, r.err)
			}

			if a.request != "" {
				t.Errorf("the CLI sent %s", a.request)
			}
		})
	}
}

func TestAnEmptySourceIsRefused(t *testing.T) {
	file := filepath.Join(t.TempDir(), "empty.md")
	if err := os.WriteFile(file, []byte("\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	for name, args := range map[string][]string{
		"edit, input": {"edit", "T-12", "--body", "-"},
		"edit, file":  {"edit", "T-12", "--body-file", file},
		"add, input":  {"add", "x", "-p", "den", "--body", "-"},
		"add, file":   {"add", "x", "-p", "den", "--body-file", file},
		"note, input": {"note", "T-12", "-"},
	} {
		a := newAPI(t, http.StatusOK, `{}`)

		r := a.tasks("\n", args...)
		if r.code != exitError || !strings.Contains(r.err, "is empty") || a.request != "" {
			t.Errorf("%s: exit code %d, %q, sent %q", name, r.code, r.err, a.request)
		}
	}
}

func TestADashNamesTheWayOut(t *testing.T) {
	r := newAPI(t, http.StatusOK, `{}`).tasks("", "note", "T-12", "-5 degrees")
	if r.code != exitUsage || !strings.Contains(r.err, "Put -- before") {
		t.Errorf("exit code %d, %q", r.code, r.err)
	}

	for _, args := range [][]string{{"help"}, {"note", "--help"}} {
		if r := tasks(nil, "", args...); !strings.Contains(r.out, dashExample) {
			t.Errorf("the help of %v does not name --", args)
		}
	}
}

func TestErrors(t *testing.T) {
	for name, tc := range map[string]struct {
		status int
		answer string
		code   int
		want   string
	}{
		"refusal": {
			403, `{"error":"no","hint":"Add a note"}`, exitError, "tasks: no\nhint: Add a note\n",
		},
		"claimed": {
			409, `{"error":"T-12 is active, not ready","hint":"Read it","status":"active"}`,
			exitClaimed, "tasks: T-12 is active, not ready\nhint: Read it\n",
		},
		"not JSON":         {502, `<html>`, exitError, "502 Bad Gateway"},
		"a page, not JSON": {200, `<html>`, exitError, "did not answer with JSON"},
	} {
		t.Run(name, func(t *testing.T) {
			r := newAPI(
				t,
				tc.status,
				tc.answer,
			).tasks("", "status", "T-12", "active", "--if", "ready")
			if r.code != tc.code || !strings.Contains(r.err, tc.want) || r.out != "" {
				t.Errorf("exit code %d, out %q, err %q", r.code, r.out, r.err)
			}
		})
	}
}

func TestEnvironment(t *testing.T) {
	a := newAPI(t, http.StatusOK, `{}`)

	file := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(file, []byte("from-a-file\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	r := tasks(map[string]string{urlEnv: a.URL + "/", tokenFileEnv: file}, "", "next")
	if r.code != exitOK || a.auth != "Bearer from-a-file" || a.request != "GET /api/next?limit=10" {
		t.Errorf("exit code %d, %q, %s", r.code, a.auth, r.err)
	}

	for name, env := range map[string]map[string]string{
		"no token":      {urlEnv: a.URL},
		"no token file": {urlEnv: a.URL, tokenFileEnv: file + "-none"},
		"plain HTTP":    {urlEnv: "http://tasks.example", tokenEnv: "secret"},
		"no URL":        {urlEnv: "tasks.example", tokenEnv: "secret"},
		"no server":     {urlEnv: "http://127.0.0.1:1", tokenEnv: "secret"},
	} {
		r := tasks(env, "", "next")
		if r.code != exitError || !strings.Contains(r.err, "hint: ") ||
			strings.Contains(r.err, "secret") {
			t.Errorf("%s: exit code %d, %q", name, r.code, r.err)
		}
	}
}

func TestOutput(t *testing.T) {
	const items = `{"total":3,"items":[
		{"id":"T-1","project":"den","title":"First","status":"ready","priority":1,"milestone":2,"open_blockers":[],"open_subtasks":2,"closed_subtasks":1},
		{"id":"T-10","project":"keyforge/amasser","title":"Second","status":"in_review","priority":3,
		 "milestone":null,"open_blockers":["T-1"],"parent":"T-4"}]}`

	a := newAPI(t, http.StatusOK, items)

	want := `  T-1   ready      P1  M2       den               First (1 of 3 subtasks closed)
  T-10  in_review  P3  backlog  keyforge/amasser  Second (subtask of T-4) (blocked by T-1)
2 of 3 items. See more with --offset
`
	if r := a.tasks("", "list"); r.out != want {
		t.Errorf("the list is\n%s\nwant\n%s", r.out, want)
	}

	if r := a.tasks("", "list", "--json"); strings.TrimSpace(r.out) != items {
		t.Errorf("the JSON is %s", r.out)
	}
}

func TestShow(t *testing.T) {
	a := newAPI(
		t,
		http.StatusOK,
		`{"id":"T-12","project":"den","title":"First","status":"active","priority":1,
		"source":"user","body":"The text","created_at":"2026-12-28T10:00:00Z","started_at":"2026-12-28T11:00:00Z",
		"parent":"T-4","subtasks":[{"id":"T-14","title":"Part","status":"ready"}],
		"blocked_by":[{"id":"T-9","title":"Other","status":"done"}],
		"refs":[{"kind":"commit","repo":"den","ref":"abc"}],
		"notes":[{"author":"agent","kind":"result","body":"It works","created_at":"2026-12-28T12:00:00Z"}],
		"costs":{"usd":1.5,"models":[{"provider":"anthropic","model":"opus","threads":1,"usd":1.5}]}}`,
	)

	r := a.tasks("", "show", "T-12")
	for _, text := range []string{
		"T-12 First\n", "from user", "started 2026-12-28 11:00Z", "blocked by T-9 (done) Other",
		"subtask of T-4\n", "subtask T-14 (ready) Part",
		"\nThe text\n", "commit den abc", "result by agent:\nIt works", "Cost: $1.50", "anthropic opus",
	} {
		if !strings.Contains(r.out, text) {
			t.Errorf("the output has no %q:\n%s", text, r.out)
		}
	}
}

func TestHelp(t *testing.T) {
	all := tasks(nil, "", "help")

	for _, c := range commands {
		if !strings.Contains(all.out, "  "+c.name+" ") {
			t.Errorf("the help does not list %s", c.name)
		}

		words := strings.Fields(c.name)

		r := tasks(nil, "", slices.Concat(words, []string{"--help"})...)
		if r.code != exitOK || !strings.Contains(r.out, "Example:\n  tasks "+c.name) ||
			!strings.Contains(r.out, "--json") {
			t.Errorf("the help of %s is %q", c.name, r.out)
		}

		if again := tasks(nil, "", slices.Concat([]string{"help"}, words)...); again != r {
			t.Errorf("tasks help %s and tasks %s --help differ", c.name, c.name)
		}
	}
}
