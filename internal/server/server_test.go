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
	Next       []task.Item  `json:"next"`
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

// add adds an item and returns its ID.
func (s *site) add(token, project, title string) string {
	s.t.Helper()

	return s.must(token, "POST /api/items",
		`{"project":"`+project+`","title":"`+title+`","milestone":1}`).ID
}

func TestTheAPINeedsAToken(t *testing.T) {
	s := newSite(t)

	for _, token := range []string{"", "wrong", agentToken + "x"} {
		for _, route := range []string{"GET /api/next", "GET /api/items/T-1", "GET /api/none"} {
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
		"not JSON":          {"POST /api/items", `{`, 400},
		"two values":        {"POST /api/items", `{} {}`, 400},
		"unknown field":     {"POST /api/items", `{"titel":"x"}`, 400},
		"no project":        {"POST /api/items", `{"title":"x"}`, 400},
		"no title":          {"POST /api/items", `{"project":"` + s.top + `","title":" "}`, 400},
		"bad status":        {"PATCH /api/items/" + id, `{"status":"open"}`, 400},
		"null status":       {"PATCH /api/items/" + id, `{"status":null}`, 400},
		"empty if_status":   {"PATCH /api/items/" + id, `{"status":"active","if_status":""}`, 400},
		"parent, no item":   {"POST /api/items", `{"parent":"x","title":"x"}`, 400},
		"parent, project":   {"POST /api/items", `{"parent":"` + id + `","project":"` + s.top + `","title":"x"}`, 400},
		"parent, milestone": {"PATCH /api/items/" + id, `{"parent":"T-1","milestone":1}`, 400},
		"bad priority":      {"PATCH /api/items/" + id, `{"priority":5}`, 400},
		"milestone 0":       {"PATCH /api/items/" + id, `{"milestone":0}`, 400},
		"NUL":               {"POST /api/items/" + id + "/notes", `{"body":"a\u0000b"}`, 400},
		"empty note":        {"POST /api/items/" + id + "/notes", `{"body":""}`, 400},
		"script URL":        {"POST /api/items/" + id + "/refs", `{"kind":"url","url":"javascript:alert(1)"}`, 400},
		"commit, no repo":   {"POST /api/items/" + id + "/refs", `{"kind":"commit","ref":"abc"}`, 400},
		"negative cost":     {"PUT /api/items/" + id + "/costs", `{"thread":"t","provider":"p","model":"m","usd":-1}`, 400},
		"bad ID":            {"GET /api/items/twelve", "", 400},
		"huge ID":           {"GET /api/items/T-9223372036854775807", "", 404},
		"bad limit":         {"GET /api/next?limit=x", "", 400},
		"bad list status":   {"GET /api/items?status=open", "", 400},
		"NUL in the search": {"GET /api/items?q=%00", "", 400},
		"bad project path":  {"POST /api/projects", `{"path":"Bad Path"}`, 400},
		"no project above":  {"POST /api/projects", `{"path":"` + s.top + `/no/such"}`, 404},
		"large body":        {"POST /api/items", `{"body":"` + strings.Repeat("a", maxBody) + `"}`, 413},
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
	route := "PATCH /api/items/" + s.add(agentToken, s.top, "x")
	claim := `{"status":"active","if_status":"idea"}`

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
	route := "PATCH /api/items/" + id

	for _, body := range []string{`{"title":"other"}`, `{"body":"other"}`, `{"status":"ready","body":"x"}`} {
		e := s.refused(agentToken, route, body, http.StatusForbidden)
		if !strings.Contains(e.Hint, "tasks note "+id) {
			t.Errorf("the hint is %q", e.Hint)
		}
	}

	s.refused(agentToken, route, `{"source":"agent"}`, http.StatusForbidden)
	s.must(agentToken, route, `{"status":"ready","priority":1,"title":"words"}`)
	s.must(agentToken, "POST /api/items/"+id+"/notes", `{"body":"a note"}`)
	s.must(ownerToken, route, `{"title":"other","body":"other"}`)

	own := "PATCH /api/items/" + s.add(agentToken, s.top, "mine")
	s.must(agentToken, own, `{"title":"other"}`)

	quoted := s.must(agentToken, "POST /api/items",
		`{"project":"`+s.top+`","title":"the user said so","source":"user"}`)
	s.refused(agentToken, "PATCH /api/items/"+quoted.ID, `{"title":"other"}`,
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

// secret is a text that is only in the private items and projects of this run.
var secret = strings.ToLower(rand.Text())

// private is a site with a private project next to the visible one.
type private struct {
	*site
	project string
	// below is a project that is private only because of the one above.
	below string
	// item and child are in project and below. visible is in the visible
	// project. It blocks item, and moved blocks it.
	item, child, visible, moved string
}

func newPrivate(t *testing.T) *private {
	t.Helper()

	s := newSite(t)
	p := &private{site: s, project: s.top + "-" + secret, below: s.top + "-" + secret + "/sub"}

	s.must(ownerToken, "POST /api/projects", `{"path":"`+p.project+`","visibility":"agents"}`)
	s.must(ownerToken, "POST /api/projects", `{"path":"`+p.below+`","visibility":"agents"}`)
	s.must(ownerToken, "PUT /api/milestones",
		`{"project":"`+p.project+`","number":1,"title":"`+secret+`"}`)

	p.item = s.add(ownerToken, p.project, secret+" item")
	p.child = s.add(ownerToken, p.below, secret+" child")
	p.moved = s.add(ownerToken, p.project, secret+" moved")
	p.visible = s.add(agentToken, s.top, "visible")

	s.must(ownerToken, "PUT /api/items/"+p.item+"/blockers/"+p.visible, "")
	s.must(ownerToken, "PATCH /api/projects/"+p.project, `{"visibility":"private"}`)
	s.link(p.visible, p.moved)

	return p
}

// link writes a blocker that the API refuses: a private one on a visible
// item. The answers must not show it, also if a row gets there another way.
func (s *site) link(item, by string) {
	s.t.Helper()

	db, err := pgx.Connect(s.t.Context(), os.Getenv(databaseEnv))
	if err != nil {
		s.t.Fatal(err)
	}

	defer func() { _ = db.Close(s.t.Context()) }()

	number, _ := task.ParseID(item)
	blocker, _ := task.ParseID(by)

	_, err = db.Exec(s.t.Context(),
		`INSERT INTO tasks.item_blockers (item, blocker) VALUES ($1, $2)`, number, blocker)
	if err != nil {
		s.t.Fatal(err)
	}
}

// TestAPrivateItemDoesNotExist sends each request of the API for a private
// item or project, and for one that does not exist. An agent must get the
// same answer.
func TestAPrivateItemDoesNotExist(t *testing.T) {
	p := newPrivate(t)

	const noItem = "T-999999999"

	noProject := p.top + "-none"

	for _, tc := range []struct{ route, body string }{
		{"GET /api/items/ITEM", ""},
		{"PATCH /api/items/ITEM", `{"status":"done"}`},
		{"PATCH /api/items/ITEM", `{"status":"done","if_status":"ready"}`},
		{"PATCH /api/items/ITEM", `{"title":"x"}`},
		{"PATCH /api/items/ITEM", `{"project":"` + p.top + `"}`},
		{"PATCH /api/items/" + p.visible, `{"project":"PROJECT"}`},
		{"PATCH /api/items/ITEM", `{"parent":"` + p.visible + `"}`},
		{"PATCH /api/items/" + p.visible, `{"parent":"ITEM"}`},
		{"POST /api/items", `{"parent":"ITEM","title":"x"}`},
		{"POST /api/items/ITEM/notes", `{"body":"x"}`},
		{"POST /api/items/ITEM/refs", `{"kind":"deploy","ref":"1"}`},
		{"PUT /api/items/ITEM/costs", `{"thread":"t","provider":"p","model":"m"}`},
		{"PUT /api/items/ITEM/blockers/" + p.visible, ""},
		{"PUT /api/items/" + p.visible + "/blockers/ITEM", ""},
		{"DELETE /api/items/ITEM/blockers/" + p.visible, ""},
		{"DELETE /api/items/" + p.visible + "/blockers/ITEM", ""},
		{"GET /api/items?project=PROJECT", ""},
		{"GET /api/next?project=PROJECT", ""},
		{"GET /api/milestones?project=PROJECT", ""},
		{"PUT /api/milestones", `{"project":"PROJECT","number":1,"title":"x"}`},
		{"POST /api/items", `{"project":"PROJECT","title":"x"}`},
		{"POST /api/projects", `{"path":"PROJECT/new"}`},
		{"PATCH /api/projects/PROJECT", `{"name":"x"}`},
		{"PATCH /api/projects/PROJECT", `{"visibility":"agents"}`},
		{"PATCH /api/projects/PROJECT", `{"path":"` + p.top + `/taken"}`},
		{"PATCH /api/projects/" + p.top, `{"path":"PROJECT/moved"}`},
	} {
		for _, hidden := range []struct{ item, project string }{
			{p.item, p.project}, {p.child, p.below}, {p.moved, p.project},
		} {
			ask := func(item, project string) (int, string) {
				in := strings.NewReplacer("ITEM", item, "PROJECT", project)
				out := strings.NewReplacer(item, "ITEM", project, "PROJECT")
				w := p.do(agentToken, in.Replace(tc.route), in.Replace(tc.body))

				return w.Code, out.Replace(w.Body.String())
			}

			code, body := ask(hidden.item, hidden.project)
			noCode, noBody := ask(noItem, noProject)

			if code != http.StatusNotFound || code != noCode || body != noBody {
				t.Errorf("%s %s\n private: %d %s absent:  %d %s",
					tc.route, tc.body, code, body, noCode, noBody)
			}
		}
	}

	// The requests of the agent changed nothing.
	for _, id := range []string{p.item, p.child, p.moved} {
		d := p.must(ownerToken, "GET /api/items/"+id, "")
		if d.Status != "idea" || len(d.Notes)+len(d.Refs) > 0 {
			t.Errorf("an agent changed the private item: %v", d)
		}
	}
}

// TestNoAnswerNamesAPrivateItem reads every list as an agent, also from the
// visible item that the private ones are linked to.
func TestNoAnswerNamesAPrivateItem(t *testing.T) {
	p := newPrivate(t)

	for _, route := range []string{
		"GET /api/projects",
		"GET /api/projects?archived=true",
		"GET /api/items?limit=1000",
		"GET /api/items?q=" + secret,
		"GET /api/items?q=" + p.item,
		"GET /api/items?project=" + p.top,
		"GET /api/next?limit=200",
		"GET /api/next?project=" + p.top,
		"GET /api/milestones?project=" + p.top,
		"GET /api/items/" + p.visible,
	} {
		w := p.do(agentToken, route, "")
		if w.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", route, w.Code, w.Body)
		}

		for _, leak := range []string{
			secret, `"` + p.item + `"`, `"` + p.child + `"`, `"` + p.moved + `"`,
		} {
			if bytes.Contains(w.Body.Bytes(), []byte(leak)) {
				t.Errorf("%s has %s: %s", route, leak, w.Body)
			}
		}
	}

	if total := p.must(agentToken, "GET /api/items?q="+secret, "").Total; total != 0 {
		t.Errorf("the search counts %v private items", total)
	}

	// For an agent the private blocker does not exist, so the item is next.
	next := p.must(agentToken, "GET /api/next?project="+p.top, "").Next
	if len(next) != 1 {
		t.Errorf("the next items are %v, want the visible one", next)
	}

	owner := p.must(ownerToken, "GET /api/items/"+p.visible, "")
	if len(owner.BlockedBy) != 1 || len(owner.Blocks) != 1 {
		t.Errorf("the owner sees the links %v and %v", owner.BlockedBy, owner.Blocks)
	}
}

func TestAPrivateItemCannotBlockAVisibleOne(t *testing.T) {
	p := newPrivate(t)
	other := p.add(agentToken, p.top, "other")

	p.refused(ownerToken, "PUT /api/items/"+other+"/blockers/"+p.item, "", http.StatusBadRequest)
	p.must(ownerToken, "PUT /api/items/"+p.item+"/blockers/"+other, "")
}

// TestACycleDoesNotTellOfAPrivateItem makes a loop through a private item.
// The agent must not learn about it from an error.
func TestACycleDoesNotTellOfAPrivateItem(t *testing.T) {
	p := newPrivate(t)
	first := p.add(agentToken, p.top, "first")

	p.must(ownerToken, "PUT /api/items/"+p.moved+"/blockers/"+first, "")
	p.must(agentToken, "PUT /api/items/"+first+"/blockers/"+p.visible, "")
}

func TestTheOwnerSeesEverything(t *testing.T) {
	p := newPrivate(t)

	for _, route := range []string{
		"GET /api/items/" + p.item,
		"GET /api/items/" + p.child,
		"GET /api/items?project=" + p.project,
		"GET /api/next?project=" + p.below,
		"GET /api/milestones?project=" + p.project,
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
