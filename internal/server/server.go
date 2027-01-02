// Package server holds the routes: the JSON API for the tokens, and the pages
// for a user of the login service.
package server

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"

	"github.com/dmikalova/login/client"
	"github.com/dmikalova/login/idtoken"
	"github.com/dmikalova/mklv-ui/httpx"
	"github.com/dmikalova/mklv-ui/ratelimit"
	"github.com/dmikalova/mklv-ui/robots"
	"github.com/dmikalova/project-standards/web/compress"

	"github.com/dmikalova/tasks/internal/task"
	"github.com/dmikalova/tasks/internal/web"
)

// Store is what the routes need from the database.
type Store interface {
	Projects(ctx context.Context, v task.Viewer, archived bool) ([]task.Project, error)
	AddProject(ctx context.Context, v task.Viewer, p task.NewProject) (task.Project, error)
	EditProject(
		ctx context.Context,
		v task.Viewer,
		path string,
		p task.ProjectPatch,
	) (task.Project, error)
	Tasks(ctx context.Context, v task.Viewer, f task.Filter) (task.List, error)
	Next(ctx context.Context, v task.Viewer, project, docket string, limit int) (task.Next, error)
	Dockets(ctx context.Context, v task.Viewer) ([]task.Docket, error)
	AddDocket(ctx context.Context, v task.Viewer, d task.NewDocket) (task.Docket, error)
	EditDocket(
		ctx context.Context,
		v task.Viewer,
		name string,
		p task.DocketPatch,
	) (task.Docket, error)
	CloseTier(ctx context.Context, v task.Viewer, name string) (task.Docket, error)
	Initiatives(
		ctx context.Context,
		v task.Viewer,
		docket string,
		all bool,
	) ([]task.Initiative, error)
	Initiative(ctx context.Context, v task.Viewer, number int64) (task.Initiative, error)
	AddInitiative(ctx context.Context, v task.Viewer, i task.NewInitiative) (task.Initiative, error)
	EditInitiative(
		ctx context.Context,
		v task.Viewer,
		number int64,
		p task.InitiativePatch,
	) (task.Initiative, error)
	Task(ctx context.Context, v task.Viewer, number int64) (task.Detail, error)
	AddTask(ctx context.Context, v task.Viewer, i task.NewTask) (task.Task, error)
	EditTask(ctx context.Context, v task.Viewer, number int64, p task.Patch) (task.Task, error)
	AddNote(ctx context.Context, v task.Viewer, number int64, n task.NewNote) (task.Note, error)
	AddRef(ctx context.Context, v task.Viewer, number int64, r task.NewRef) (task.Ref, bool, error)
	PutCost(ctx context.Context, v task.Viewer, number int64, c task.Cost) (task.Costs, error)
	Block(ctx context.Context, v task.Viewer, number, blocker int64) (task.Task, error)
	Unblock(ctx context.Context, v task.Viewer, number, blocker int64) (task.Task, error)
	Export(ctx context.Context, account string) (map[string][]json.RawMessage, error)
	DeleteAccount(ctx context.Context, account string) error
}

// Options are the parts of the server.
type Options struct {
	Store Store
	// AccountData checks the calls of the login service to the account data
	// endpoints. Nil turns every call away.
	AccountData *idtoken.Verifier
	// LoginKeys gives the public keys of the login service. Nil fetches them
	// from it. Only a test sets them.
	LoginKeys client.KeySource
	// Login and DevSignIn are set only by the build with the tag devsignin
	// (cmd/tasks-server/devsignin.go): the client of a test sign-in, and its
	// handler, which the server serves at /dev/sign-in. Nil in the shipped build.
	Login     *client.Client
	DevSignIn http.Handler
	Logger    *slog.Logger
}

type server struct {
	store Store
	auth  auth
	log   *slog.Logger
	login *client.Client
	// accountData checks the calls of the login service (accountdata.go).
	accountData *idtoken.Verifier
	// devSignIn is the test sign-in, or nil.
	devSignIn http.Handler
}

// New returns the handler of every route.
func New(o Options) http.Handler { return newServer(o).handler() }

func newServer(o Options) *server {
	if o.AccountData == nil {
		o.AccountData = AccountDataVerifier(nil)
	}

	s := &server{
		store:       o.Store,
		auth:        newAuth(o.LoginKeys),
		log:         o.Logger,
		login:       o.Login,
		devSignIn:   o.DevSignIn,
		accountData: o.AccountData,
	}
	if s.login == nil {
		s.login = client.New(client.Config{Domain: client.MklvTech, Keys: o.LoginKeys})
	}

	return s
}

// devSignInPath is the route of the test sign-in. Only a build with the tag
// devsignin serves it.
const devSignInPath = "/dev/sign-in"

// publicRoutes are the only routes that need no token and no sign-in.
func publicRoutes() map[string]http.Handler {
	return map[string]http.Handler{
		"GET /health":      http.HandlerFunc(health),
		"GET /robots.txt":  robots.Handler(robots.Policy(robots.App)),
		"GET /static/":     web.Site.Files.Handler(),
		"GET /favicon.svg": web.Site.Files.File(web.Site.Theme.DefaultFavicon()),
	}
}

func (s *server) handler() http.Handler {
	mux := http.NewServeMux()
	for pattern, h := range publicRoutes() {
		mux.Handle(pattern, h)
	}

	api := s.api()
	mux.Handle("/api", api)
	mux.Handle("/api/", api)
	s.accountDataRoutes(mux)

	if s.devSignIn != nil {
		mux.Handle("GET "+devSignInPath, s.devSignIn)
	}

	mux.Handle("/", s.pages())

	h := httpx.Headers(
		httpx.TrimSlash(mux),
		httpx.With("X-Robots-Tag", robots.TagNoIndex),
		httpx.With("Content-Security-Policy", web.CSP),
		httpx.WithReferrer("same-origin"),
	)
	h = compress.Wrap(h, compress.Default)

	return s.limit(h)
}

// limit puts the requests without a token of the API or a user with the role
// behind the limit of each address. The agents and the user can share one
// address. Each person can make an account, so an account alone has the limit.
func (s *server) limit(next http.Handler) http.Handler {
	limited := ratelimit.Wrap(next)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, ok := s.auth.bearer(r)
		if !ok {
			u, _ := s.login.Authenticate(r)
			ok = u.HasRole(client.RoleTasksUser)
		}

		if ok {
			next.ServeHTTP(w, r)

			return
		}

		limited.ServeHTTP(w, r)
	})
}

// health does not read the database, so an outage of it does not stop the
// instance that reports the outage.
func health(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = io.WriteString(w, "ok")
}
