package server

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/a-h/templ"

	"github.com/dmikalova/tasks/internal/task"
	"github.com/dmikalova/tasks/internal/web"
)

// maxForm is the largest form of a page, in bytes.
const maxForm = 16 << 10

// pages returns the routes for a browser. Each page except the login needs
// the owner, and a post must come from this site.
func (s *server) pages() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /login", s.loginPage)
	mux.HandleFunc("POST /login", s.signIn)
	mux.HandleFunc("POST /logout", s.signOut)
	mux.Handle("GET /{$}", s.ownerOnly(s.home))
	mux.Handle("GET /items/{id}", s.ownerOnly(s.itemPage))
	mux.Handle("/", s.ownerOnly(s.missing))

	return http.NewCrossOriginProtection().Handler(mux)
}

// ownerOnly sends a browser without a session to the login. It does this for
// each path, so the answer does not tell which items exist.
func (s *server) ownerOnly(next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.auth.signedIn(r, time.Now()) {
			next(w, r)

			return
		}

		w.Header().Set("Cache-Control", "no-store")
		http.Redirect(
			w,
			r,
			"/login?next="+url.QueryEscape(r.URL.RequestURI()),
			http.StatusSeeOther,
		)
	})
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

func (s *server) loginPage(w http.ResponseWriter, r *http.Request) {
	next := localPath(r.URL.Query().Get("next"))
	if s.auth.signedIn(r, time.Now()) {
		http.Redirect(w, r, next, http.StatusSeeOther)

		return
	}

	s.render(w, r, http.StatusOK, web.Login(next, ""))
}

func (s *server) signIn(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxForm)
	next := localPath(r.PostFormValue("next"))

	now := time.Now()
	if !s.login.AllowRequest(r, now) {
		w.Header().Set("Retry-After", "60")
		s.render(w, r, http.StatusTooManyRequests,
			web.Login(next, "Too many tries. Wait a minute, then try again."))

		return
	}

	viewer, ok := s.auth.viewer(strings.TrimSpace(r.PostFormValue("token")))
	if !ok || viewer != task.Owner {
		s.render(w, r, http.StatusUnauthorized, web.Login(next, "This is not the owner token."))

		return
	}

	http.SetCookie(w, s.auth.cookie(now))
	http.Redirect(w, r, next, http.StatusSeeOther)
}

func (s *server) signOut(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, noSession())
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

// localPath returns next only if it is a path of this site. A browser reads
// a second slash or a backslash as another host.
func localPath(next string) string {
	u, err := url.Parse(next)
	if err != nil || u.Host != "" || u.Scheme != "" || !strings.HasPrefix(next, "/") ||
		strings.HasPrefix(next, "//") || strings.ContainsRune(next, '\\') {
		return "/"
	}

	return next
}

func (s *server) home(w http.ResponseWriter, r *http.Request) {
	v, err := s.homeView(r.Context(), r.URL.Query().Get("project"))
	if err != nil {
		s.problem(w, r, err)

		return
	}

	s.render(w, r, http.StatusOK, web.Home(v))
}

// homeItems is the most open items that the overview shows.
const homeItems = 1000

func (s *server) homeView(ctx context.Context, project string) (web.HomeView, error) {
	v := web.HomeView{Project: project}

	projects, err := s.store.Projects(ctx, task.Owner, false)
	if err != nil {
		return v, err
	}

	v.Projects = projects

	list, err := s.store.Items(ctx, task.Owner, task.Filter{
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

	titles, err := s.store.OwnMilestones(ctx, task.Owner)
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

	d, err := s.store.Item(r.Context(), task.Owner, number)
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
