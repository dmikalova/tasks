package server

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/dmikalova/login/client"
	"github.com/dmikalova/project-standards/testdb"
	"github.com/jackc/pgx/v5"

	"github.com/dmikalova/tasks/internal/store"
	"github.com/dmikalova/tasks/internal/task"
)

const (
	databaseEnv = "TASKS_TEST_DATABASE_URL"
)

// The tokens of the account u1 of the tests, and of a second account.
var (
	agentToken  = signed("u1", client.ScopeTasksAgents)
	ownerToken  = signed("u1", client.ScopeTasks)
	secondToken = signed("u2", client.ScopeTasks)
)

func TestMain(m *testing.M) {
	os.Exit(testdb.Main(m, testdb.Options{Schema: "tasks", Root: "../..", Env: databaseEnv}))
}

// site is the whole server on a real database. top is a visible project of
// this test only.
type site struct {
	t       *testing.T
	server  *server
	handler http.Handler
	log     *strings.Builder
	top     string
	// address is the client address of each send, or "" for a new one each time.
	address string
}

func newSite(t *testing.T) *site {
	t.Helper()

	url := os.Getenv(databaseEnv)
	if url == "" {
		t.Skip("no test database")
	}

	db, err := store.Open(t.Context(), url)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(db.Close)

	s := &site{t: t, log: &strings.Builder{}, top: "s-" + strings.ToLower(rand.Text())}
	s.server = newServer(Options{
		Store:     db,
		LoginKeys: client.StaticKeys{"k1": loginPublic},
		Logger:    slog.New(slog.NewTextHandler(s.log, nil)),
	})
	s.handler = s.server.handler()
	s.must(agentToken, "POST /api/projects", `{"path":"`+s.top+`"}`)

	return s
}

// do sends a request such as "GET /api/next" with a token.
func (s *site) do(token, route, body string) *httptest.ResponseRecorder {
	s.t.Helper()

	method, path, _ := strings.Cut(route, " ")
	r := httptest.NewRequest(method, path, strings.NewReader(body))

	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}

	w := httptest.NewRecorder()
	s.handler.ServeHTTP(w, r)

	return w
}

// answer holds the fields of the answers that the tests read.
type answer struct {
	ID         string       `json:"id"`
	Status     string       `json:"status"`
	Visibility string       `json:"visibility"`
	Total      int          `json:"total"`
	Next       []task.Task  `json:"next"`
	Notes      []task.Note  `json:"notes"`
	Refs       []task.Ref   `json:"refs"`
	BlockedBy  []task.Brief `json:"blocked_by"`
	Blocks     []task.Brief `json:"blocks"`
}

// must sends a request that works, and returns its answer.
func (s *site) must(token, route, body string) answer {
	s.t.Helper()

	w := s.do(token, route, body)
	if w.Code > 299 {
		s.t.Fatalf("%s: %d %s", route, w.Code, w.Body)
	}

	var a answer
	if err := json.Unmarshal(w.Body.Bytes(), &a); err != nil {
		s.t.Fatal(err)
	}

	return a
}

// refused sends a request that fails, and returns the error.
func (s *site) refused(token, route, body string, status int) task.Error {
	s.t.Helper()

	w := s.do(token, route, body)
	if w.Code != status {
		s.t.Fatalf("%s: %d %s, want %d", route, w.Code, w.Body, status)
	}

	var e task.Error
	if err := json.Unmarshal(w.Body.Bytes(), &e); err != nil {
		s.t.Fatal(err)
	}

	if e.Message == "" || e.Hint == "" {
		s.t.Errorf("%s: the error is %+v, want a message and a hint", route, e)
	}

	return e
}

// add adds a ready task and returns its ID.
func (s *site) add(token, project, title string) string {
	s.t.Helper()

	return s.must(token, "POST /api/tasks",
		`{"project":"`+project+`","title":"`+title+`","status":"ready"}`).ID
}

func TestTheAPINeedsAToken(t *testing.T) {
	s := newSite(t)

	for _, token := range []string{"", "wrong", agentToken + "x"} {
		for _, route := range []string{"GET /api/next", "GET /api/tasks/T-1", "GET /api/none"} {
			s.refused(token, route, "", http.StatusUnauthorized)
		}
	}

	if e := s.refused(agentToken, "GET /api/none", "", http.StatusNotFound); e.Message == "" {
		t.Error("an unknown route has no message")
	}

	if strings.Contains(s.log.String(), "token-for") {
		t.Error("the log has a token")
	}
}

func TestBadRequests(t *testing.T) {
	s := newSite(t)
	id := s.add(agentToken, s.top, "x")

	for name, tc := range map[string]struct {
		route, body string
		status      int
	}{
		"not JSON":          {"POST /api/tasks", `{`, 400},
		"two values":        {"POST /api/tasks", `{} {}`, 400},
		"unknown field":     {"POST /api/tasks", `{"titel":"x"}`, 400},
		"no project":        {"POST /api/tasks", `{"title":"x"}`, 400},
		"no title":          {"POST /api/tasks", `{"project":"` + s.top + `","title":" "}`, 400},
		"bad status":        {"PATCH /api/tasks/" + id, `{"status":"open"}`, 400},
		"null status":       {"PATCH /api/tasks/" + id, `{"status":null}`, 400},
		"empty if_status":   {"PATCH /api/tasks/" + id, `{"status":"active","if_status":""}`, 400},
		"parent, no task":   {"POST /api/tasks", `{"parent":"x","title":"x"}`, 400},
		"parent, project":   {"POST /api/tasks", `{"parent":"` + id + `","project":"` + s.top + `","title":"x"}`, 400},
		"NUL":               {"POST /api/tasks/" + id + "/notes", `{"body":"a\u0000b"}`, 400},
		"empty note":        {"POST /api/tasks/" + id + "/notes", `{"body":""}`, 400},
		"script URL":        {"POST /api/tasks/" + id + "/refs", `{"kind":"url","url":"javascript:alert(1)"}`, 400},
		"commit, no repo":   {"POST /api/tasks/" + id + "/refs", `{"kind":"commit","ref":"abc"}`, 400},
		"negative cost":     {"PUT /api/tasks/" + id + "/costs", `{"thread":"t","provider":"p","model":"m","usd":-1}`, 400},
		"bad ID":            {"GET /api/tasks/twelve", "", 400},
		"huge ID":           {"GET /api/tasks/T-9223372036854775807", "", 404},
		"bad limit":         {"GET /api/next?limit=x", "", 400},
		"bad list status":   {"GET /api/tasks?status=open", "", 400},
		"NUL in the search": {"GET /api/tasks?q=%00", "", 400},
		"bad project path":  {"POST /api/projects", `{"path":"Bad Path"}`, 400},
		"no project above":  {"POST /api/projects", `{"path":"` + s.top + `/no/such"}`, 404},
		"large body":        {"POST /api/tasks", `{"body":"` + strings.Repeat("a", maxBody) + `"}`, 413},
	} {
		t.Run(name, func(t *testing.T) {
			s.t = t
			s.refused(agentToken, tc.route, tc.body, tc.status)
		})
	}

	if strings.Contains(s.log.String(), "request failed") {
		t.Errorf("a bad request is an error of the server: %s", s.log)
	}
}

func TestClaim(t *testing.T) {
	s := newSite(t)
	route := "PATCH /api/tasks/" + s.add(agentToken, s.top, "x")
	claim := `{"status":"active","if_status":"ready"}`

	if got := s.must(agentToken, route, claim).Status; got != "active" {
		t.Fatalf("the status is %v", got)
	}

	if e := s.refused(agentToken, route, claim, http.StatusConflict); e.Status != "active" {
		t.Errorf("the conflict has the status %q, want active", e.Status)
	}
}

func TestTheWordsOfTheUser(t *testing.T) {
	s := newSite(t)
	id := s.add(ownerToken, s.top, "words")
	route := "PATCH /api/tasks/" + id

	for _, body := range []string{`{"title":"other"}`, `{"body":"other"}`, `{"status":"ready","body":"x"}`} {
		e := s.refused(agentToken, route, body, http.StatusForbidden)
		if !strings.Contains(e.Hint, "tasks note "+id) {
			t.Errorf("the hint is %q", e.Hint)
		}
	}

	s.refused(agentToken, route, `{"source":"agent"}`, http.StatusForbidden)
	s.must(agentToken, route, `{"status":"waiting","title":"words"}`)
	s.must(agentToken, "POST /api/tasks/"+id+"/notes", `{"body":"a note"}`)
	s.must(ownerToken, route, `{"title":"other","body":"other"}`)

	own := "PATCH /api/tasks/" + s.add(agentToken, s.top, "mine")
	s.must(agentToken, own, `{"title":"other"}`)

	quoted := s.must(agentToken, "POST /api/tasks",
		`{"project":"`+s.top+`","title":"the user said so","source":"user"}`)
	s.refused(agentToken, "PATCH /api/tasks/"+quoted.ID, `{"title":"other"}`,
		http.StatusForbidden)
}

func TestAnAgentCannotChangeWhoSees(t *testing.T) {
	s := newSite(t)

	s.refused(
		agentToken,
		"PATCH /api/projects/"+s.top,
		`{"visibility":"private"}`,
		http.StatusForbidden,
	)
	s.refused(agentToken, "POST /api/projects", `{"path":"`+s.top+`/x","visibility":"private"}`,
		http.StatusForbidden)

	p := s.must(ownerToken, "PATCH /api/projects/"+s.top, `{"visibility":"private"}`)
	if p.Visibility != "private" {
		t.Errorf("the project is %+v", p)
	}

	s.refused(
		agentToken,
		"PATCH /api/projects/"+s.top,
		`{"visibility":"agents"}`,
		http.StatusNotFound,
	)
}

// secret is a text that is only in the private tasks and projects of this run.
var secret = strings.ToLower(rand.Text())

// private is a site with a private project next to the visible one.
type private struct {
	*site
	project string
	// below is a project that is private only because of the one above.
	below string
	// task and child are in project and below. visible is in the visible
	// project. It blocks task, and moved blocks it.
	hidden, child, visible, moved string
}

func newPrivate(t *testing.T) *private {
	t.Helper()

	s := newSite(t)
	p := &private{site: s, project: s.top + "-" + secret, below: s.top + "-" + secret + "/sub"}

	s.must(ownerToken, "POST /api/projects", `{"path":"`+p.project+`","visibility":"agents"}`)
	s.must(ownerToken, "POST /api/projects", `{"path":"`+p.below+`","visibility":"agents"}`)

	p.hidden = s.add(ownerToken, p.project, secret+" task")
	p.child = s.add(ownerToken, p.below, secret+" child")
	p.moved = s.add(ownerToken, p.project, secret+" moved")
	p.visible = s.add(agentToken, s.top, "visible")

	s.must(ownerToken, "PUT /api/tasks/"+p.hidden+"/blockers/"+p.visible, "")
	s.must(ownerToken, "PATCH /api/projects/"+p.project, `{"visibility":"private"}`)
	s.link(p.visible, p.moved)

	return p
}

// link writes a blocker that the API refuses: a private one on a visible
// task. The answers must not show it, also if a row gets there another way.
func (s *site) link(blocked, by string) {
	s.t.Helper()

	db, err := pgx.Connect(s.t.Context(), os.Getenv(databaseEnv))
	if err != nil {
		s.t.Fatal(err)
	}

	defer func() { _ = db.Close(s.t.Context()) }()

	number, _ := task.ParseID(blocked)
	blocker, _ := task.ParseID(by)

	_, err = db.Exec(s.t.Context(),
		`INSERT INTO tasks.item_blockers (item, blocker) VALUES ($1, $2)`, number, blocker)
	if err != nil {
		s.t.Fatal(err)
	}
}

// TestAPrivateTaskDoesNotExist sends each request of the API for a private
// task or project, and for one that does not exist. An agent must get the
// same answer.
func TestAPrivateTaskDoesNotExist(t *testing.T) {
	p := newPrivate(t)

	const noTask = "T-999999999"

	noProject := p.top + "-none"

	for _, tc := range []struct{ route, body string }{
		{"GET /api/tasks/TASK", ""},
		{"PATCH /api/tasks/TASK", `{"status":"done"}`},
		{"PATCH /api/tasks/TASK", `{"status":"done","if_status":"ready"}`},
		{"PATCH /api/tasks/TASK", `{"title":"x"}`},
		{"PATCH /api/tasks/TASK", `{"project":"` + p.top + `"}`},
		{"PATCH /api/tasks/" + p.visible, `{"project":"PROJECT"}`},
		{"PATCH /api/tasks/TASK", `{"parent":"` + p.visible + `"}`},
		{"PATCH /api/tasks/" + p.visible, `{"parent":"TASK"}`},
		{"POST /api/tasks", `{"parent":"TASK","title":"x"}`},
		{"POST /api/tasks/TASK/notes", `{"body":"x"}`},
		{"POST /api/tasks/TASK/refs", `{"kind":"deploy","ref":"1"}`},
		{"PUT /api/tasks/TASK/costs", `{"thread":"t","provider":"p","model":"m"}`},
		{"PUT /api/tasks/TASK/blockers/" + p.visible, ""},
		{"PUT /api/tasks/" + p.visible + "/blockers/TASK", ""},
		{"DELETE /api/tasks/TASK/blockers/" + p.visible, ""},
		{"DELETE /api/tasks/" + p.visible + "/blockers/TASK", ""},
		{"GET /api/tasks?project=PROJECT", ""},
		{"GET /api/next?project=PROJECT", ""},
		{"POST /api/tasks", `{"project":"PROJECT","title":"x"}`},
		{"POST /api/projects", `{"path":"PROJECT/new"}`},
		{"PATCH /api/projects/PROJECT", `{"name":"x"}`},
		{"PATCH /api/projects/PROJECT", `{"visibility":"agents"}`},
		{"PATCH /api/projects/PROJECT", `{"path":"` + p.top + `/taken"}`},
		{"PATCH /api/projects/" + p.top, `{"path":"PROJECT/moved"}`},
	} {
		for _, hidden := range []struct{ id, project string }{
			{p.hidden, p.project}, {p.child, p.below}, {p.moved, p.project},
		} {
			ask := func(id, project string) (int, string) {
				in := strings.NewReplacer("TASK", id, "PROJECT", project)
				out := strings.NewReplacer(id, "TASK", project, "PROJECT")
				w := p.do(agentToken, in.Replace(tc.route), in.Replace(tc.body))

				return w.Code, out.Replace(w.Body.String())
			}

			code, body := ask(hidden.id, hidden.project)
			noCode, noBody := ask(noTask, noProject)

			if code != http.StatusNotFound || code != noCode || body != noBody {
				t.Errorf("%s %s\n private: %d %s absent:  %d %s",
					tc.route, tc.body, code, body, noCode, noBody)
			}
		}
	}

	// The requests of the agent changed nothing.
	for _, id := range []string{p.hidden, p.child, p.moved} {
		d := p.must(ownerToken, "GET /api/tasks/"+id, "")
		if d.Status != "ready" || len(d.Notes)+len(d.Refs) > 0 {
			t.Errorf("an agent changed the private task: %v", d)
		}
	}
}

// TestNoAnswerNamesAPrivateTask reads every list as an agent, also from the
// visible task that the private ones are linked to.
func TestNoAnswerNamesAPrivateTask(t *testing.T) {
	p := newPrivate(t)

	for _, route := range []string{
		"GET /api/projects",
		"GET /api/projects?archived=true",
		"GET /api/tasks?limit=1000",
		"GET /api/tasks?q=" + secret,
		"GET /api/tasks?q=" + p.hidden,
		"GET /api/tasks?project=" + p.top,
		"GET /api/next?limit=200",
		"GET /api/next?project=" + p.top,
		"GET /api/tasks/" + p.visible,
	} {
		w := p.do(agentToken, route, "")
		if w.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", route, w.Code, w.Body)
		}

		for _, leak := range []string{
			secret, `"` + p.hidden + `"`, `"` + p.child + `"`, `"` + p.moved + `"`,
		} {
			if bytes.Contains(w.Body.Bytes(), []byte(leak)) {
				t.Errorf("%s has %s: %s", route, leak, w.Body)
			}
		}
	}

	if total := p.must(agentToken, "GET /api/tasks?q="+secret, "").Total; total != 0 {
		t.Errorf("the search counts %v private tasks", total)
	}

	// For an agent the private blocker does not exist, so the task is next.
	next := p.must(agentToken, "GET /api/next?project="+p.top, "").Next
	if len(next) != 1 {
		t.Errorf("the next tasks are %v, want the visible one", next)
	}

	owner := p.must(ownerToken, "GET /api/tasks/"+p.visible, "")
	if len(owner.BlockedBy) != 1 || len(owner.Blocks) != 1 {
		t.Errorf("the owner sees the links %v and %v", owner.BlockedBy, owner.Blocks)
	}
}

func TestAPrivateTaskCannotBlockAVisibleOne(t *testing.T) {
	p := newPrivate(t)
	other := p.add(agentToken, p.top, "other")

	p.refused(ownerToken, "PUT /api/tasks/"+other+"/blockers/"+p.hidden, "", http.StatusBadRequest)
	p.must(ownerToken, "PUT /api/tasks/"+p.hidden+"/blockers/"+other, "")
}

// TestACycleDoesNotTellOfAPrivateTask makes a loop through a private task.
// The agent must not learn about it from an error.
func TestACycleDoesNotTellOfAPrivateTask(t *testing.T) {
	p := newPrivate(t)
	first := p.add(agentToken, p.top, "first")

	p.must(ownerToken, "PUT /api/tasks/"+p.moved+"/blockers/"+first, "")
	p.must(agentToken, "PUT /api/tasks/"+first+"/blockers/"+p.visible, "")
}

func TestTheOwnerSeesEverything(t *testing.T) {
	p := newPrivate(t)

	for _, route := range []string{
		"GET /api/tasks/" + p.hidden,
		"GET /api/tasks/" + p.child,
		"GET /api/tasks?project=" + p.project,
		"GET /api/next?project=" + p.below,
	} {
		if w := p.do(ownerToken, route, ""); !bytes.Contains(w.Body.Bytes(), []byte(secret)) {
			t.Errorf("%s: %d %s", route, w.Code, w.Body)
		}
	}
}

func TestATakenPathDoesNotTellWhoHasIt(t *testing.T) {
	p := newPrivate(t)
	other := p.top + "-open"
	p.must(agentToken, "POST /api/projects", `{"path":"`+other+`"}`)

	taken := func(path string) string {
		e := p.refused(agentToken, "POST /api/projects", `{"path":"`+path+`"}`, http.StatusConflict)

		return strings.ReplaceAll(e.Error(), path, "PATH")
	}

	if private, visible := taken(p.project), taken(other); private != visible {
		t.Errorf("a private path says %q, and a visible one %q", private, visible)
	}
}

func TestAnAgentCannotReachAPrivateProjectBelow(t *testing.T) {
	s := newSite(t)
	middle := s.top + "/middle"
	hidden := middle + "/" + secret

	s.must(agentToken, "POST /api/projects", `{"path":"`+middle+`"}`)
	s.must(agentToken, "POST /api/projects", `{"path":"`+s.top+`/plain"}`)
	s.must(ownerToken, "POST /api/projects", `{"path":"`+hidden+`","visibility":"private"}`)

	for _, path := range []string{s.top, middle} {
		for _, body := range []string{`{"archived":true}`, `{"path":"` + path + `-new"}`} {
			e := s.refused(agentToken, "PATCH /api/projects/"+path, body, http.StatusForbidden)
			if strings.Contains(e.Error(), secret) {
				t.Errorf("the error names the private project: %v", e.Error())
			}
		}

		s.must(agentToken, "PATCH /api/projects/"+path, `{"name":"new","archived":false}`)
	}

	s.must(agentToken, "PATCH /api/projects/"+s.top+"/plain", `{"archived":true}`)
	s.must(ownerToken, "PATCH /api/projects/"+middle, `{"archived":true}`)
	s.refused(agentToken, "PATCH /api/projects/"+middle, `{"archived":false}`, http.StatusForbidden)
}

func TestTheRootOfTheAPI(t *testing.T) {
	s := newSite(t)

	s.refused(agentToken, "GET /api", "", http.StatusNotFound)
	s.refused("", "GET /api", "", http.StatusUnauthorized)
	s.refused(agentToken, "POST /api/", "{}", http.StatusNotFound)

	if w := s.do(agentToken, "GET /api/", ""); w.Header().Get("Location") != "/api" {
		t.Errorf("/api/ goes to %q", w.Header().Get("Location"))
	}
}
