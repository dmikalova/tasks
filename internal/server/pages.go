package server

import (
	"context"
	"errors"
	"net/http"

	"github.com/a-h/templ"
	"github.com/dmikalova/login/client"

	"github.com/dmikalova/tasks/internal/task"
	"github.com/dmikalova/tasks/internal/web"
)

// origin is where the page lives. Another site of mklv.tech is another origin.
const origin = "https://tasks.mklv.tech"

// pageRoutes are the routes for a browser. Each one is behind signedIn.
func (s *server) pageRoutes() map[string]http.HandlerFunc {
	return map[string]http.HandlerFunc{
		"GET /{$}":        s.home,
		"GET /items/{id}": s.itemPage,
		"/":               s.missing,
	}
}

func (s *server) pages() http.Handler {
	mux := http.NewServeMux()
	for pattern, h := range s.pageRoutes() {
		mux.Handle(pattern, h)
	}

	return s.signedIn(mux)
}

// signedIn lets only a user with the role of this site through, and only from
// this origin for a request that changes state. It checks before the route, so
// the answer does not tell which items exist.
func (s *server) signedIn(next http.Handler) http.Handler {
	sameOrigin := client.CrossOrigin(client.OriginPolicy{Origins: []string{origin}})

	return sameOrigin(s.login.Middleware(s.login.RequireRole(next, client.RoleTasksUser)))
}

func (s *server) render(w http.ResponseWriter, r *http.Request, status int, c templ.Component) {
	w.Header().Set("Cache-Control", "private, no-store")
	templ.Handler(c, templ.WithStatus(status), templ.WithErrorHandler(
		func(r *http.Request, err error) http.Handler {
			s.log.Error("render the page", "path", r.URL.Path, "error", err)

			return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				http.Error(w, "The page has a problem.", http.StatusInternalServerError)
			})
		})).ServeHTTP(w, r)
}

func (s *server) home(w http.ResponseWriter, r *http.Request) {
	v, err := s.homeView(r.Context(), s.pageViewer(r), r.URL.Query().Get("project"))
	if err != nil {
		s.problem(w, r, err)

		return
	}

	s.render(w, r, http.StatusOK, web.Home(v))
}

// homeItems is the most open items that the overview shows.
const homeItems = 1000

func (s *server) homeView(
	ctx context.Context,
	who task.Viewer,
	project string,
) (web.HomeView, error) {
	v := web.HomeView{Project: project}

	projects, err := s.store.Projects(ctx, who, false)
	if err != nil {
		return v, err
	}

	v.Projects = projects

	list, err := s.store.Items(ctx, who, task.Filter{
		Project: project, Open: true, Limit: homeItems,
	})
	if err != nil {
		return v, err
	}

	for _, it := range list.Items {
		switch it.Status {
		case task.StatusWaiting:
			v.Waiting = append(v.Waiting, it)
		case task.StatusActive, task.StatusInReview:
			v.Active = append(v.Active, it)
		}
	}

	titles, err := s.store.OwnMilestones(ctx, who)
	if err != nil {
		return v, err
	}

	v.Groups = web.Group(projects, list.Items, titles)

	return v, nil
}

func (s *server) itemPage(w http.ResponseWriter, r *http.Request) {
	number, err := parseID(r.PathValue("id"))
	if err != nil {
		s.missing(w, r)

		return
	}

	d, err := s.store.Item(r.Context(), s.pageViewer(r), number)
	if err != nil {
		s.problem(w, r, err)

		return
	}

	s.render(w, r, http.StatusOK, web.Item(d))
}

func (s *server) missing(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, http.StatusNotFound, web.Problem("Page not found", "This page does not exist."))
}

// problem shows an error of the store as a page.
func (s *server) problem(w http.ResponseWriter, r *http.Request, err error) {
	if e, ok := errors.AsType[*task.Error](err); ok {
		s.render(w, r, httpStatus(e.Kind), web.Problem("Not found", e.Message))

		return
	}

	s.log.Error("page failed", "path", r.URL.Path, "error", err)
	s.render(w, r, http.StatusInternalServerError,
		web.Problem("The page has a problem", "Try again in a minute."))
}

// pageViewer is the user of the session, with the whole account in view. The
// route is behind signedIn, so the user has the role.
func (s *server) pageViewer(r *http.Request) task.Viewer {
	id := ""
	if u := client.UserFrom(r.Context()); u != nil {
		id = u.ID
	}

	return task.Viewer{Role: task.Owner, Account: id}
}
