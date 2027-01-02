package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/dmikalova/tasks/internal/task"
)

// maxBody is the largest request body, in bytes. The largest text of a task
// is smaller, also with JSON escapes.
const maxBody = 1 << 20

// The number of next tasks in an answer.
const (
	nextLimit    = 10
	maxNextLimit = 200
)

// call is one request to the API of a known viewer.
type call struct {
	*http.Request
	viewer task.Viewer
}

// endpoint returns the HTTP status and the value of the answer.
type endpoint func(c call) (int, any, error)

func (s *server) apiRoutes() map[string]endpoint {
	return map[string]endpoint{
		"GET /api/projects":                    s.listProjects,
		"POST /api/projects":                   s.addProject,
		"PATCH /api/projects/{path...}":        s.editProject,
		"GET /api/dockets":                     s.listDockets,
		"POST /api/dockets":                    s.addDocket,
		"PATCH /api/dockets/{name}":            s.editDocket,
		"POST /api/dockets/{name}/close-tier":  s.closeTier,
		"GET /api/initiatives":                 s.listInitiatives,
		"POST /api/initiatives":                s.addInitiative,
		"GET /api/initiatives/{id}":            s.getInitiative,
		"PATCH /api/initiatives/{id}":          s.editInitiative,
		"GET /api/next":                        s.next,
		"GET /api/tasks":                       s.listTasks,
		"POST /api/tasks":                      s.addTask,
		"GET /api/tasks/{id}":                  s.getTask,
		"PATCH /api/tasks/{id}":                s.editTask,
		"POST /api/tasks/{id}/notes":           s.addNote,
		"POST /api/tasks/{id}/refs":            s.addRef,
		"PUT /api/tasks/{id}/costs":            s.putCost,
		"PUT /api/tasks/{id}/blockers/{by}":    s.block,
		"DELETE /api/tasks/{id}/blockers/{by}": s.unblock,
		"/api":                                 noRoute,
		"/api/":                                noRoute,
	}
}

func (s *server) api() http.Handler {
	mux := http.NewServeMux()
	for pattern, e := range s.apiRoutes() {
		mux.Handle(pattern, s.serve(e))
	}

	return mux
}

var errNoRoute = &task.Error{
	Kind:    task.NotFound,
	Message: "the API has no such route",
	Hint:    "Read the routes in README.md, or use the CLI: tasks help",
}

func noRoute(call) (int, any, error) { return 0, nil, errNoRoute }

// serve checks the token, and writes the answer or the error as JSON.
func (s *server) serve(e endpoint) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")

		viewer, ok := s.auth.bearer(r)
		if !ok {
			w.Header().Set("WWW-Authenticate", "Bearer")
			writeJSON(w, http.StatusUnauthorized, &task.Error{
				Message: "the token is missing, expired or not valid",
				Hint:    "Set TASKS_TOKEN or TASKS_TOKEN_FILE, or send Authorization: Bearer TOKEN",
			})

			return
		}

		r.Body = http.MaxBytesReader(w, r.Body, maxBody)

		status, v, err := e(call{Request: r, viewer: viewer})
		if err != nil {
			s.writeError(w, r, err)

			return
		}

		writeJSON(w, status, v)
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)

	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

// httpStatus gives the HTTP status of each kind of refusal.
func httpStatus(k task.Kind) int {
	switch k {
	case task.Invalid:
		return http.StatusBadRequest
	case task.Forbidden:
		return http.StatusForbidden
	case task.NotFound:
		return http.StatusNotFound
	case task.Conflict:
		return http.StatusConflict
	default:
		return http.StatusInternalServerError
	}
}

func (s *server) writeError(w http.ResponseWriter, r *http.Request, err error) {
	if e, ok := errors.AsType[*task.Error](err); ok {
		writeJSON(w, httpStatus(e.Kind), e)

		return
	}

	if e, ok := errors.AsType[*http.MaxBytesError](err); ok {
		writeJSON(w, http.StatusRequestEntityTooLarge, &task.Error{
			Message: "the request has more than " + strconv.FormatInt(e.Limit, 10) + " bytes",
			Hint:    "Send a shorter text, or split it into notes",
		})

		return
	}

	s.log.Error("request failed", "method", r.Method, "path", r.URL.Path, "error", err)
	writeJSON(w, http.StatusInternalServerError, &task.Error{
		Message: "the server has a problem",
		Hint:    "Try again in a minute. If it stays, read the logs of the tasks service",
	})
}

// decode reads the JSON body. It refuses a field that the request does not
// have, so a wrong name is not silently lost.
func decode[T any](c call) (T, error) {
	var v T

	dec := json.NewDecoder(c.Body)
	dec.DisallowUnknownFields()

	err := dec.Decode(&v)
	if err == nil {
		_, err = dec.Token()
		if errors.Is(err, io.EOF) {
			return v, nil
		}

		if err == nil {
			err = errors.New("there is text after the object")
		}
	}

	if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
		return v, err
	}

	return v, &task.Error{
		Kind:    task.Invalid,
		Message: "the body is not a valid request: " + strings.TrimPrefix(err.Error(), "json: "),
		Hint:    "Send one JSON object with the fields in README.md",
	}
}

// number reads a task ID from the path.
func (c call) number(name string) (int64, error) {
	return parseID(c.PathValue(name))
}

func parseID(s string) (int64, error) {
	n, ok := task.ParseID(s)
	if !ok {
		return 0, &task.Error{
			Kind:    task.Invalid,
			Message: strconv.Quote(s) + " is not a task",
			Hint:    "Give a task such as T-12",
		}
	}

	return n, nil
}

// integer reads a number of the query. Without it, the answer is def.
func (c call) integer(name string, def int) (int, error) {
	raw := c.URL.Query().Get(name)
	if raw == "" {
		return def, nil
	}

	n, err := strconv.Atoi(raw)
	if err != nil || n < 0 {
		return 0, &task.Error{
			Kind:    task.Invalid,
			Message: name + " " + strconv.Quote(raw) + " is not a number",
			Hint:    "Give a number from 0",
		}
	}

	return n, nil
}

// flag reads a true or false of the query.
func (c call) flag(name string) bool {
	on, err := strconv.ParseBool(c.URL.Query().Get(name))

	return err == nil && on
}

func (s *server) listProjects(c call) (int, any, error) {
	ps, err := s.store.Projects(c.Context(), c.viewer, c.flag("archived"))

	return http.StatusOK, map[string]any{"projects": ps}, err
}

func (s *server) addProject(c call) (int, any, error) {
	req, err := decode[task.NewProject](c)
	if err != nil {
		return 0, nil, err
	}

	p, err := s.store.AddProject(c.Context(), c.viewer, req)

	return http.StatusCreated, p, err
}

func (s *server) editProject(c call) (int, any, error) {
	req, err := decode[task.ProjectPatch](c)
	if err != nil {
		return 0, nil, err
	}

	p, err := s.store.EditProject(c.Context(), c.viewer, c.PathValue("path"), req)

	return http.StatusOK, p, err
}

func (s *server) next(c call) (int, any, error) {
	limit, err := c.integer("limit", nextLimit)
	if err != nil {
		return 0, nil, err
	}

	n, err := s.store.Next(
		c.Context(),
		c.viewer,
		c.URL.Query().Get("project"),
		c.URL.Query().Get("docket"),
		min(limit, maxNextLimit),
	)

	return http.StatusOK, n, err
}

func (s *server) listTasks(c call) (int, any, error) {
	f, err := c.filter()
	if err != nil {
		return 0, nil, err
	}

	l, err := s.store.Tasks(c.Context(), c.viewer, f)

	return http.StatusOK, l, err
}

// filter reads the filter of a list from the query.
func (c call) filter() (task.Filter, error) {
	q := c.URL.Query()
	f := task.Filter{
		Project: q.Get("project"), Docket: q.Get("docket"), Tier: q.Get("tier"),
		Initiative: q.Get("initiative"), Open: c.flag("open"), Text: q.Get("q"),
	}

	if s := q.Get("status"); s != "" {
		f.Statuses = strings.Split(s, ",")
	}

	var err error

	if f.Limit, err = c.integer("limit", 0); err != nil {
		return f, err
	}

	if f.Offset, err = c.integer("offset", 0); err != nil {
		return f, err
	}

	return f, nil
}

func (s *server) addTask(c call) (int, any, error) {
	req, err := decode[task.NewTask](c)
	if err != nil {
		return 0, nil, err
	}

	it, err := s.store.AddTask(c.Context(), c.viewer, req)

	return http.StatusCreated, it, err
}

func (s *server) getTask(c call) (int, any, error) {
	n, err := c.number("id")
	if err != nil {
		return 0, nil, err
	}

	d, err := s.store.Task(c.Context(), c.viewer, n)

	return http.StatusOK, d, err
}

func (s *server) editTask(c call) (int, any, error) {
	n, req, err := change[task.Patch](c)
	if err != nil {
		return 0, nil, err
	}

	it, err := s.store.EditTask(c.Context(), c.viewer, n, req)

	return http.StatusOK, it, err
}

// change reads the task and the body of a request that changes a task.
func change[T any](c call) (int64, T, error) {
	var req T

	n, err := c.number("id")
	if err != nil {
		return 0, req, err
	}

	req, err = decode[T](c)

	return n, req, err
}

func (s *server) addNote(c call) (int, any, error) {
	n, req, err := change[task.NewNote](c)
	if err != nil {
		return 0, nil, err
	}

	note, err := s.store.AddNote(c.Context(), c.viewer, n, req)

	return http.StatusCreated, note, err
}

func (s *server) addRef(c call) (int, any, error) {
	n, req, err := change[task.NewRef](c)
	if err != nil {
		return 0, nil, err
	}

	ref, added, err := s.store.AddRef(c.Context(), c.viewer, n, req)
	if added {
		return http.StatusCreated, ref, err
	}

	return http.StatusOK, ref, err
}

func (s *server) putCost(c call) (int, any, error) {
	n, req, err := change[task.Cost](c)
	if err != nil {
		return 0, nil, err
	}

	costs, err := s.store.PutCost(c.Context(), c.viewer, n, req)

	return http.StatusOK, costs, err
}

func (s *server) block(c call) (int, any, error) {
	n, by, err := c.pair()
	if err != nil {
		return 0, nil, err
	}

	it, err := s.store.Block(c.Context(), c.viewer, n, by)

	return http.StatusOK, it, err
}

func (s *server) unblock(c call) (int, any, error) {
	n, by, err := c.pair()
	if err != nil {
		return 0, nil, err
	}

	it, err := s.store.Unblock(c.Context(), c.viewer, n, by)

	return http.StatusOK, it, err
}

// pair reads the task and its blocker from the path.
func (c call) pair() (int64, int64, error) {
	n, err := c.number("id")
	if err != nil {
		return 0, 0, err
	}

	by, err := c.number("by")

	return n, by, err
}

func (s *server) listDockets(c call) (int, any, error) {
	ds, err := s.store.Dockets(c.Context(), c.viewer)

	return http.StatusOK, map[string]any{"dockets": ds}, err
}

func (s *server) addDocket(c call) (int, any, error) {
	req, err := decode[task.NewDocket](c)
	if err != nil {
		return 0, nil, err
	}

	d, err := s.store.AddDocket(c.Context(), c.viewer, req)

	return http.StatusCreated, d, err
}

func (s *server) editDocket(c call) (int, any, error) {
	req, err := decode[task.DocketPatch](c)
	if err != nil {
		return 0, nil, err
	}

	d, err := s.store.EditDocket(c.Context(), c.viewer, c.PathValue("name"), req)

	return http.StatusOK, d, err
}

func (s *server) closeTier(c call) (int, any, error) {
	d, err := s.store.CloseTier(c.Context(), c.viewer, c.PathValue("name"))

	return http.StatusOK, d, err
}

func (s *server) listInitiatives(c call) (int, any, error) {
	list, err := s.store.Initiatives(
		c.Context(), c.viewer, c.URL.Query().Get("docket"), c.flag("all"))

	return http.StatusOK, map[string]any{"initiatives": list}, err
}

func (s *server) addInitiative(c call) (int, any, error) {
	req, err := decode[task.NewInitiative](c)
	if err != nil {
		return 0, nil, err
	}

	in, err := s.store.AddInitiative(c.Context(), c.viewer, req)

	return http.StatusCreated, in, err
}

// initiativeNumber reads an initiative ID from the path.
func (c call) initiativeNumber() (int64, error) {
	raw := c.PathValue("id")

	n, ok := task.ParseInitiativeID(raw)
	if !ok {
		return 0, &task.Error{
			Kind:    task.Invalid,
			Message: strconv.Quote(raw) + " is not an initiative",
			Hint:    "Give an initiative such as I-3",
		}
	}

	return n, nil
}

func (s *server) getInitiative(c call) (int, any, error) {
	n, err := c.initiativeNumber()
	if err != nil {
		return 0, nil, err
	}

	in, err := s.store.Initiative(c.Context(), c.viewer, n)

	return http.StatusOK, in, err
}

func (s *server) editInitiative(c call) (int, any, error) {
	n, err := c.initiativeNumber()
	if err != nil {
		return 0, nil, err
	}

	req, err := decode[task.InitiativePatch](c)
	if err != nil {
		return 0, nil, err
	}

	in, err := s.store.EditInitiative(c.Context(), c.viewer, n, req)

	return http.StatusOK, in, err
}
