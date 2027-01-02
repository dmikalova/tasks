package server

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/dmikalova/tasks/internal/task"
)

// get sends a request that works and returns the answer as a T.
func get[T any](s *site, token, route, body string) T {
	s.t.Helper()

	var out T

	w := s.do(token, route, body)
	if w.Code > 299 {
		s.t.Fatalf("%s: %d %s", route, w.Code, w.Body)
	}

	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		s.t.Fatalf("%s: %v in %s", route, err, w.Body)
	}

	return out
}

type dockets struct {
	Dockets []task.Docket `json:"dockets"`
}

type initiatives struct {
	Initiatives []task.Initiative `json:"initiatives"`
}

// newAccount is a site with an account of its own, so a test can change its
// dockets. The tokens are the owner's and the agent's of that account.
func newAccount(t *testing.T) (*site, string, string) {
	t.Helper()

	s := newSite(t)
	sub := "u-" + strings.ToLower(rand.Text())
	owner, agent := signed(sub, "tasks"), signed(sub, "tasks:agents")
	s.top = "a-" + strings.ToLower(rand.Text())
	s.must(agent, "POST /api/projects", `{"path":"`+s.top+`"}`)

	return s, owner, agent
}

func TestDocketRoutes(t *testing.T) {
	s, ownerToken, agentToken := newAccount(t)

	ds := get[dockets](s, agentToken, "GET /api/dockets", "").Dockets
	if len(ds) != 3 || ds[0].Name != "Code" || ds[1].Name != "Life" || ds[2].Name != "Work" {
		t.Fatalf("the dockets are %+v", ds)
	}

	if tiers := strings.Join(ds[0].Tiers, ","); tiers != "A,B,C,Reserve" {
		t.Errorf("the tiers are %s", tiers)
	}

	if c, ok := ds[0].Counts["A"]; !ok || c != (task.Count{}) {
		t.Errorf("the counts of A are %+v", c)
	}

	// The shape of the JSON: the names of the fields.
	raw := s.do(agentToken, "GET /api/dockets", "").Body.String()
	for _, field := range []string{`"name":"Code"`, `"tiers":["A","B","C","Reserve"]`,
		`"counts":{"A":{"open":0,"done":0,"initiatives":0}`} {
		if !strings.Contains(raw, field) {
			t.Errorf("the JSON has no %s: %s", field, raw)
		}
	}

	// The owner adds, renames and changes the tiers of a docket.
	added := get[task.Docket](s, ownerToken, "POST /api/dockets", `{"name":"Home "}`)
	if added.Name != "Home " {
		t.Errorf("the new docket is %+v", added)
	}

	s.refused(ownerToken, "POST /api/dockets", `{"name":"Home "}`, http.StatusConflict)
	s.refused(ownerToken, "POST /api/dockets", `{"name":""}`, http.StatusBadRequest)
	s.refused(ownerToken, "POST /api/dockets", `{"name":"x","tiers":2}`, http.StatusBadRequest)

	edited := get[task.Docket](s, ownerToken, "PATCH /api/dockets/"+url.PathEscape("Home "),
		`{"name":"Home","tiers":5}`)
	if edited.Name != "Home" || len(edited.Tiers) != 6 {
		t.Errorf("the edited docket is %+v", edited)
	}

	s.refused(ownerToken, "PATCH /api/dockets/Home", `{"tiers":26}`, http.StatusBadRequest)
	s.refused(ownerToken, "PATCH /api/dockets/Home", `{"tiers":null}`, http.StatusBadRequest)
	s.refused(ownerToken, "PATCH /api/dockets/Nowhere", `{"tiers":3}`, http.StatusNotFound)

	// A task in the docket, by the docket and with no project.
	idea := get[task.Task](
		s,
		ownerToken,
		"POST /api/tasks",
		`{"title":"an idea","docket":"Home","tier":"d"}`,
	)
	if idea.Docket != "Home" || idea.Status != "idea" || idea.Tier == nil || *idea.Tier != "D" ||
		idea.EffectiveTier != "D" || idea.Project != "" {
		t.Errorf("the idea is %+v", idea)
	}

	if raw := s.do(
		ownerToken,
		"GET /api/tasks/"+idea.ID,
		"",
	).Body.String(); strings.Contains(raw, `"project"`) ||
		!strings.Contains(raw, `"tier":"D"`) ||
		!strings.Contains(raw, `"initiative":null`) {
		t.Errorf("the JSON of the idea is %s", raw)
	}

	s.refused(ownerToken, "PATCH /api/dockets/Home", `{"tiers":3}`, http.StatusConflict)

	// A project has a docket and an order.
	p := get[task.Project](s, ownerToken, "POST /api/projects",
		`{"path":"`+s.top+`-chores","docket":"Life","order":"random"}`)
	if p.Docket != "Life" || p.Order != "random" {
		t.Errorf("the project is %+v", p)
	}

	moved := get[task.Project](s, ownerToken, "PATCH /api/projects/"+s.top+"-chores",
		`{"docket":"Work","order":"ranked"}`)
	if moved.Docket != "Work" || moved.Order != "ranked" {
		t.Errorf("the moved project is %+v", moved)
	}

	s.refused(
		ownerToken,
		"POST /api/projects",
		`{"path":"`+s.top+`-x","docket":"Nowhere"}`,
		http.StatusNotFound,
	)
	s.refused(
		ownerToken,
		"POST /api/projects",
		`{"path":"`+s.top+`-x","order":"any"}`,
		http.StatusBadRequest,
	)

	tk := get[task.Task](
		s,
		ownerToken,
		"PATCH /api/tasks/"+idea.ID,
		`{"project":"`+s.top+`","tier":null}`,
	)
	if tk.Project != s.top || tk.Docket != "Code" || tk.Tier != nil {
		t.Errorf("the task in a project is %+v", tk)
	}
}

func TestCloseATierRoute(t *testing.T) {
	s, ownerToken, agentToken := newAccount(t)

	a := get[task.Task](
		s,
		ownerToken,
		"POST /api/tasks",
		`{"title":"a","project":"`+s.top+`","tier":"a"}`,
	)
	b := get[task.Task](
		s,
		ownerToken,
		"POST /api/tasks",
		`{"title":"b","project":"`+s.top+`","tier":"b"}`,
	)

	e := s.refused(agentToken, "POST /api/dockets/Code/close-tier", "", http.StatusForbidden)
	if !strings.Contains(e.Hint, "user") {
		t.Errorf("the hint is %q", e.Hint)
	}

	s.refused(agentToken, "POST /api/dockets", `{"name":"Home"}`, http.StatusForbidden)
	s.refused(agentToken, "PATCH /api/dockets/Code", `{"tiers":4}`, http.StatusForbidden)
	s.refused(ownerToken, "POST /api/dockets/Nowhere/close-tier", "", http.StatusNotFound)

	got := get[task.Docket](s, ownerToken, "POST /api/dockets/Code/close-tier", "")
	if len(got.Tiers) != 3 {
		t.Errorf("the docket is %+v", got)
	}

	for _, id := range []string{a.ID, b.ID} {
		if d := get[task.Task](s, ownerToken, "GET /api/tasks/"+id, ""); d.EffectiveTier != "A" {
			t.Errorf("%s is in tier %s", id, d.EffectiveTier)
		}
	}

	get[task.Docket](s, ownerToken, "POST /api/dockets/Code/close-tier", "")
	s.refused(ownerToken, "POST /api/dockets/Code/close-tier", "", http.StatusBadRequest)
}

func TestInitiativeRoutes(t *testing.T) {
	s, ownerToken, agentToken := newAccount(t)

	in := get[task.Initiative](s, ownerToken, "POST /api/initiatives",
		`{"title":"Ship it","body":"the **text**","docket":"Code","focus":"`+s.top+`","tier":"a"}`)

	if !strings.HasPrefix(in.ID, "I-") || in.Docket != "Code" || in.Focus != s.top ||
		in.Tier != "A" || in.Status != "open" || in.Source != "user" || in.Body == "" {
		t.Errorf("the initiative is %+v", in)
	}

	part := get[task.Task](s, agentToken, "POST /api/tasks",
		`{"title":"part","project":"`+s.top+`","initiative":"`+in.ID+`"}`)
	if part.Initiative == nil || *part.Initiative != in.ID || part.EffectiveTier != "A" {
		t.Errorf("the task is %+v", part)
	}

	// An agent sees it through its focus and changes the tier and the order.
	if l := get[initiatives](s, agentToken, "GET /api/initiatives", "").Initiatives; len(l) != 1 {
		t.Errorf("the agent sees %+v", l)
	}

	got := get[task.Initiative](s, agentToken, "GET /api/initiatives/"+in.ID, "")
	if len(got.Tasks) != 1 || got.Open != 1 {
		t.Errorf("the initiative is %+v", got)
	}

	if raw := s.do(
		agentToken,
		"GET /api/initiatives/"+in.ID,
		"",
	).Body.String(); !strings.Contains(
		raw,
		`"tasks":[{`,
	) ||
		!strings.Contains(raw, `"focus":"`+s.top+`"`) {
		t.Errorf("the JSON of the initiative is %s", raw)
	}

	if got := get[task.Initiative](
		s,
		agentToken,
		"PATCH /api/initiatives/"+in.ID,
		`{"tier":"b"}`,
	); got.Tier != "B" {
		t.Errorf("the changed initiative is %+v", got)
	}

	s.refused(
		agentToken,
		"PATCH /api/initiatives/"+in.ID,
		`{"title":"other"}`,
		http.StatusForbidden,
	)
	s.refused(
		agentToken,
		"PATCH /api/initiatives/"+in.ID,
		`{"status":"done"}`,
		http.StatusForbidden,
	)
	s.refused(
		agentToken,
		"POST /api/initiatives",
		`{"title":"x","docket":"Code"}`,
		http.StatusForbidden,
	)

	other := get[task.Initiative](
		s,
		ownerToken,
		"POST /api/initiatives",
		`{"title":"no focus","docket":"Code"}`,
	)
	if other.Tier != "Reserve" {
		t.Errorf("a new initiative is in %v", other.Tier)
	}

	if l := get[initiatives](
		s,
		agentToken,
		"GET /api/initiatives?all=true",
		"",
	).Initiatives; len(
		l,
	) != 1 {
		t.Errorf("the agent sees %+v", l)
	}

	s.refused(agentToken, "GET /api/initiatives/"+other.ID, "", http.StatusNotFound)

	edited := get[task.Initiative](s, ownerToken, "PATCH /api/initiatives/"+in.ID,
		`{"title":"Shipped","status":"done","before":"`+other.ID+`"}`)
	if edited.Title != "Shipped" || edited.Status != "done" || edited.ClosedAt == nil {
		t.Errorf("the edited initiative is %+v", edited)
	}

	if l := get[initiatives](s, ownerToken, "GET /api/initiatives", "").Initiatives; len(l) != 1 {
		t.Errorf("the owner sees %d open initiatives", len(l))
	}

	if l := get[initiatives](
		s,
		ownerToken,
		"GET /api/initiatives?all=true&docket=Code",
		"",
	).Initiatives; len(
		l,
	) != 2 {
		t.Errorf("the owner sees %d initiatives", len(l))
	}

	for route, body := range map[string]string{
		"POST /api/initiatives":      `{"docket":"Code"}`,
		"PATCH /api/initiatives/I-1": `{"before":"T-1","after":"T-2"}`,
		"PATCH /api/initiatives/x":   `{}`,
	} {
		s.refused(ownerToken, route, body, http.StatusBadRequest)
	}

	for _, body := range []string{`{"title":"x"}`, `{"title":"x","docket":"Code","tier":"z"}`,
		`{"title":"x","docket":"Code","unknown":1}`} {
		s.refused(ownerToken, "POST /api/initiatives", body, http.StatusBadRequest)
	}

	s.refused(ownerToken, "GET /api/initiatives/I-999999999", "", http.StatusNotFound)
	s.refused(ownerToken, "GET /api/initiatives/x", "", http.StatusBadRequest)
	s.refused(
		ownerToken,
		"POST /api/initiatives",
		`{"title":"x","docket":"Nowhere"}`,
		http.StatusNotFound,
	)
}

func TestASecondAccountSeesNoDocketOrInitiative(t *testing.T) {
	s, ownerToken, _ := newAccount(t)
	in := get[task.Initiative](s, ownerToken, "POST /api/initiatives",
		`{"title":"mine","docket":"Code","focus":"`+s.top+`"}`)
	idea := get[task.Task](s, ownerToken, "POST /api/tasks", `{"title":"mine too","docket":"Life"}`)
	sub := "u2-" + strings.ToLower(rand.Text())

	for _, token := range []string{signed(sub, "tasks"), signed(sub, "tasks:agents")} {
		for _, d := range get[dockets](s, token, "GET /api/dockets", "").Dockets {
			for tier, c := range d.Counts {
				if c != (task.Count{}) {
					t.Errorf("the second account counts %+v in %s of %s", c, tier, d.Name)
				}
			}
		}

		if l := get[initiatives](
			s,
			token,
			"GET /api/initiatives?all=true",
			"",
		).Initiatives; len(
			l,
		) != 0 {
			t.Errorf("the second account sees %v", l)
		}

		s.refused(token, "GET /api/initiatives/"+in.ID, "", http.StatusNotFound)
		s.refused(token, "PATCH /api/initiatives/"+in.ID, `{"tier":"a"}`, http.StatusNotFound)
		s.refused(token, "GET /api/tasks/"+idea.ID, "", http.StatusNotFound)
		s.refused(
			token,
			"POST /api/tasks",
			`{"title":"x","docket":"Life","initiative":"`+in.ID+`"}`,
			http.StatusNotFound,
		)
	}

	// Its own dockets are its own.
	get[task.Docket](s, signed(sub, "tasks"), "POST /api/dockets", `{"name":"Mine"}`)

	for _, d := range get[dockets](s, ownerToken, "GET /api/dockets", "").Dockets {
		if d.Name == "Mine" {
			t.Error("a docket of the second account is in the first")
		}
	}
}

// TestAPrivateIdeaAndInitiativeDoNotExist asks for a task without a project
// that the user wrote, and for an initiative with a private focus or none, as
// an agent. Each answer is the answer for something that does not exist.
func TestAPrivateIdeaAndInitiativeDoNotExist(t *testing.T) {
	p := newPrivate(t)

	idea := get[task.Task](
		p.site,
		ownerToken,
		"POST /api/tasks",
		`{"title":"`+secret+` idea","docket":"Life"}`,
	).ID
	hidden := get[task.Initiative](p.site, ownerToken, "POST /api/initiatives",
		`{"title":"`+secret+` initiative","docket":"Code","focus":"`+p.project+`"}`).ID
	bare := get[task.Initiative](p.site, ownerToken, "POST /api/initiatives",
		`{"title":"`+secret+` bare","docket":"Code"}`).ID
	mine := get[task.Task](
		p.site,
		agentToken,
		"POST /api/tasks",
		`{"title":"agent idea","docket":"Life"}`,
	).ID

	cases := map[string][]struct{ route, body string }{
		"T-999999999": {
			{"GET /api/tasks/ID", ""},
			{"PATCH /api/tasks/ID", `{"status":"ready"}`},
			{"PATCH /api/tasks/ID", `{"tier":"a"}`},
			{"PATCH /api/tasks/" + mine, `{"before":"ID"}`},
			{"PATCH /api/tasks/" + mine, `{"after":"ID"}`},
			{"PATCH /api/tasks/" + mine, `{"parent":"ID"}`},
			{"POST /api/tasks/ID/notes", `{"body":"x"}`},
			{"POST /api/tasks/ID/refs", `{"kind":"deploy","ref":"1"}`},
			{"POST /api/tasks", `{"title":"x","parent":"ID"}`},
			{"PUT /api/tasks/ID/blockers/" + mine, ""},
			{"PUT /api/tasks/" + mine + "/blockers/ID", ""},
		},
		"I-999999999": {
			{"GET /api/initiatives/ID", ""},
			{"PATCH /api/initiatives/ID", `{"tier":"a"}`},
			{"PATCH /api/tasks/" + mine, `{"before":"ID"}`},
			{"PATCH /api/tasks/" + mine, `{"initiative":"ID"}`},
			{"POST /api/tasks", `{"title":"x","project":"` + p.top + `","initiative":"ID"}`},
		},
	}

	for absent, routes := range cases {
		ids := []string{idea}
		if strings.HasPrefix(absent, "I-") {
			ids = []string{hidden, bare}
		}

		for _, tc := range routes {
			for _, id := range ids {
				ask := func(ref string) (int, string) {
					w := p.do(agentToken, strings.ReplaceAll(tc.route, "ID", ref),
						strings.ReplaceAll(tc.body, "ID", ref))

					return w.Code, strings.ReplaceAll(w.Body.String(), ref, "ID")
				}

				code, body := ask(id)
				noCode, noBody := ask(absent)

				if code != http.StatusNotFound || code != noCode || body != noBody {
					t.Errorf("%s %s with %s\n private: %d %s\n absent:  %d %s",
						tc.route, tc.body, id, code, body, noCode, noBody)
				}
			}
		}
	}

	// No list names them.
	for _, route := range []string{
		"GET /api/tasks?limit=1000",
		"GET /api/tasks?docket=Life",
		"GET /api/tasks?q=" + secret,
		"GET /api/next?docket=Life",
		"GET /api/next",
		"GET /api/initiatives?all=true",
		"GET /api/dockets",
	} {
		w := p.do(agentToken, route, "")
		if w.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", route, w.Code, w.Body)
		}

		for _, leak := range []string{secret, `"` + idea + `"`, `"` + hidden + `"`, `"` + bare + `"`} {
			if bytes.Contains(w.Body.Bytes(), []byte(leak)) {
				t.Errorf("%s has %s: %s", route, leak, w.Body)
			}
		}
	}

	// The agent still sees what it wrote, and the owner sees all.
	if got := get[task.Task](
		p.site,
		agentToken,
		"GET /api/tasks/"+mine,
		"",
	); got.Docket != "Life" ||
		got.Source != "agent" {
		t.Errorf("the agent task is %+v", got)
	}

	for _, route := range []string{"GET /api/tasks/" + idea, "GET /api/initiatives/" + hidden,
		"GET /api/initiatives/" + bare} {
		if w := p.do(ownerToken, route, ""); !bytes.Contains(w.Body.Bytes(), []byte(secret)) {
			t.Errorf("%s: %d %s", route, w.Code, w.Body)
		}
	}

	// An agent cannot put a task without a project under the word of the user.
	p.refused(agentToken, "POST /api/tasks", `{"title":"x","docket":"Life","source":"user"}`,
		http.StatusForbidden)
}

func TestTheDetailKeepsTheShapeOfSubtasks(t *testing.T) {
	s, ownerToken, _ := newAccount(t)
	top := get[task.Task](s, ownerToken, "POST /api/tasks", `{"title":"top","project":"`+s.top+`"}`)
	part := get[task.Task](
		s,
		ownerToken,
		"POST /api/tasks",
		`{"title":"part","parent":"`+top.ID+`"}`,
	)

	raw := s.do(ownerToken, "GET /api/tasks/"+top.ID, "").Body.String()
	want := `"subtasks":[{"id":"` + part.ID + `","project":"` + s.top + `","title":"part","status":"idea"}]`

	if !strings.Contains(raw, want) {
		t.Errorf("the JSON has no %s: %s", want, raw)
	}
}
