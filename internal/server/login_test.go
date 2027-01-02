package server

import (
	"cmp"
	"crypto/ed25519"
	"crypto/rand"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/dmikalova/login/client"
)

// loginKey signs the tokens of the tests in place of the login service.
var loginPublic, loginKey = newKey()

func newKey() (ed25519.PublicKey, ed25519.PrivateKey) {
	public, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		panic(err)
	}

	return public, key
}

// access returns an access token of a domain. edit changes its claims.
func access(t *testing.T, domain client.Domain, edit func(c *client.Claims)) string {
	t.Helper()

	return accessOf(t, loginKey, domain, edit)
}

func accessOf(
	t *testing.T,
	key ed25519.PrivateKey,
	domain client.Domain,
	edit func(c *client.Claims),
) string {
	t.Helper()

	now := time.Now()
	c := &client.Claims{
		Issuer:   domain.LoginURL(),
		Audience: domain.Audience(),
		Subject:  "u1",
		Session:  "s1",
		IssuedAt: now.Unix(),
		Expires:  now.Add(15 * time.Minute).Unix(),
		AuthTime: now.Unix(),
	}
	edit(c)

	token, err := client.Sign(key, "k1", c)
	if err != nil {
		t.Fatal(err)
	}

	return token
}

func withRoles(roles ...string) func(c *client.Claims) {
	return func(c *client.Claims) { c.Roles = roles }
}

func asAdmin(c *client.Claims) { c.Admin = true }

func session(token string) *http.Cookie {
	return &http.Cookie{Name: client.MklvTech.SessionCookie(), Value: token}
}

// user is the session of a user with the role of this site.
func user(t *testing.T) *http.Cookie {
	t.Helper()

	return session(access(t, client.MklvTech, withRoles(client.RoleTasksUser)))
}

// visitor is a browser or a client that must not open the page.
type visitor struct {
	cookie *http.Cookie
	bearer string
	// status is the answer to a request that is not a navigation.
	status int
	// goes is the page of the login host that a navigation goes to.
	goes string
}

const (
	loginHost = "https://login.mklv.tech"
	signInAt  = loginHost + "/?return="
	refreshAt = loginHost + "/refresh?return="
	refusedAt = loginHost + client.NoAccessPath
)

func visitors(t *testing.T) map[string]visitor {
	t.Helper()

	everything := func(c *client.Claims) { c.Roles, c.Admin = client.Roles, true }
	role := withRoles(client.RoleTasksUser)
	_, otherKey := newKey()
	keyforge := access(t, client.KeyforgeCards, everything)
	otherAudience := access(t, client.MklvTech, func(c *client.Claims) {
		everything(c)
		c.Audience = client.KeyforgeCards.Audience()
	})
	expired := access(t, client.MklvTech, func(c *client.Claims) {
		role(c)
		c.IssuedAt -= 3600
		c.Expires -= 3600
	})

	anonymous := func(c *http.Cookie, bearer string) visitor {
		return visitor{c, bearer, http.StatusUnauthorized, signInAt}
	}
	refused := func(edit func(c *client.Claims)) visitor {
		token := session(access(t, client.MklvTech, edit))

		return visitor{token, "", http.StatusForbidden, refusedAt}
	}

	return map[string]visitor{
		"anonymous":              anonymous(nil, ""),
		"no role":                refused(withRoles()),
		"another role":           refused(withRoles(client.DiscordRoles...)),
		"admin without the role": refused(asAdmin),
		"keyforge.cards token":   anonymous(session(keyforge), ""),
		"keyforge.cards cookie": anonymous(
			&http.Cookie{Name: client.CookieName, Value: keyforge},
			"",
		),
		"keyforge.cards bearer":   anonymous(nil, keyforge),
		"keyforge.cards audience": anonymous(session(otherAudience), ""),
		"another key": anonymous(
			session(accessOf(t, otherKey, client.MklvTech, role)),
			"",
		),
		"expired":            {session(expired), "", http.StatusUnauthorized, refreshAt},
		"owner token":        anonymous(nil, ownerToken),
		"agent token":        anonymous(nil, agentToken),
		"token with a scope": anonymous(nil, scoped(t, loginKey, client.ScopeTasks, nil)),
		"token with a scope in the cookie": anonymous(
			session(scoped(t, loginKey, client.ScopeTasks, nil)),
			"",
		),
		"owner token in the cookie": anonymous(session(ownerToken), ""),
		"no role and the owner token": {
			refused(withRoles()).cookie,
			ownerToken,
			http.StatusForbidden,
			refusedAt,
		},
	}
}

// navigation has the headers of a page load, and script those of a request of
// a script or a form on this site.
func navigation() http.Header { return http.Header{"Sec-Fetch-Mode": {"navigate"}} }

func script() http.Header { return http.Header{"Sec-Fetch-Site": {"same-origin"}} }

// send sends a request such as "POST /x" with a cookie and headers. Each
// request has its own address, so the limit of an address does not stop it.
func (s *site) send(
	route string,
	c *http.Cookie,
	bearer string,
	head http.Header,
) *httptest.ResponseRecorder {
	s.t.Helper()

	method, path, _ := strings.Cut(route, " ")
	r := httptest.NewRequest(method, origin+path, nil)
	maps.Copy(r.Header, head)
	r.Header.Set("X-Forwarded-For", cmp.Or(s.address, rand.Text()))

	if bearer != "" {
		r.Header.Set("Authorization", "Bearer "+bearer)
	}

	if c != nil {
		r.AddCookie(c)
	}

	w := httptest.NewRecorder()
	s.handler.ServeHTTP(w, r)

	return w
}

// closedRoutes returns a request for each route of the page, for each other
// method, and for paths that no route has. want is the answer to a user.
func (s *site) closedRoutes(id string) map[string]int {
	out := map[string]int{
		"GET /tasks/T-999999999": http.StatusNotFound,
		"GET /none":              http.StatusNotFound,
		"GET /login":             http.StatusNotFound,
		"POST /login":            http.StatusNotFound,
		"POST /logout":           http.StatusNotFound,
		"GET /apis":              http.StatusNotFound,
		"POST /health":           http.StatusNotFound,
		"DELETE /static/x":       http.StatusNotFound,
	}

	for pattern := range s.server.pageRoutes() {
		method, path, ok := strings.Cut(pattern, " ")
		if !ok {
			method, path = http.MethodGet, pattern+"no-such-page"
		}

		path = strings.NewReplacer("{$}", "", "{id}", id).Replace(path)
		if strings.Contains(path, "{") {
			s.t.Fatalf("give the test a value for %s", pattern)
		}

		out[method+" "+path] = http.StatusOK
		if !ok {
			out[method+" "+path] = http.StatusNotFound
		}

		for _, other := range []string{"POST", "PUT", "PATCH", "DELETE"} {
			if _, known := out[other+" "+path]; !known {
				out[other+" "+path] = http.StatusNotFound
			}
		}
	}

	return out
}

// TestThePageIsClosed sends each route of the page as each visitor without the
// role. No answer may have a word of the tracker.
func TestThePageIsClosed(t *testing.T) {
	s := newSite(t)
	title := "closed-" + s.top
	// A task without a project and an initiative are closed too: their words
	// contain the title, so saysNothing finds them.
	s.must(ownerToken, "POST /api/tasks", `{"title":"`+title+` idea","docket":"Life"}`)
	s.must(ownerToken, "POST /api/initiatives", `{"title":"`+title+` initiative","docket":"Code"}`)

	routes := s.closedRoutes(s.add(ownerToken, s.top, title))
	in := user(t)

	for route, want := range routes {
		if w := s.send(route, in, "", script()); w.Code != want {
			t.Errorf("%s gives a user %d, want %d", route, w.Code, want)
		}
	}

	for name, v := range visitors(t) {
		t.Run(name, func(t *testing.T) {
			s.t = t

			for route := range routes {
				w := s.send(route, v.cookie, v.bearer, script())
				if w.Code != v.status {
					t.Errorf("%s gives %d, want %d", route, w.Code, v.status)
				}

				s.saysNothing(route, w, title)

				if !strings.HasPrefix(route, "GET ") {
					continue
				}

				w = s.send(route, v.cookie, v.bearer, navigation())
				if w.Code != http.StatusSeeOther || w.Header().Get("Location") != v.target(route) {
					t.Errorf("%s gives %d to %q", route, w.Code, w.Header().Get("Location"))
				}

				s.saysNothing(route, w, title)
			}
		})
	}
}

// target is where a navigation to the route goes.
func (v visitor) target(route string) string {
	if v.goes == refusedAt {
		return v.goes
	}

	return v.goes + url.QueryEscape(origin+strings.TrimPrefix(route, "GET "))
}

// saysNothing checks that an answer has no page and no word of the tracker.
func (s *site) saysNothing(route string, w *httptest.ResponseRecorder, title string) {
	s.t.Helper()

	body := w.Body.String()
	if strings.Contains(body, title) || strings.Contains(body, s.top) ||
		strings.Contains(body, "<main") {
		s.t.Errorf("%s shows %s", route, body)
	}

	if got := w.Header().Get("Cache-Control"); got != "" && !strings.Contains(got, "no-store") {
		s.t.Errorf("%s has the cache rule %q", route, got)
	}
}

// TestThePublicRoutes names each route that needs no sign-in, so a new one
// needs a decision here.
func TestThePublicRoutes(t *testing.T) {
	want := []string{"GET /favicon.svg", "GET /health", "GET /robots.txt", "GET /static/"}
	if got := slices.Sorted(maps.Keys(publicRoutes())); !slices.Equal(got, want) {
		t.Errorf("the public routes are %q, want %q", got, want)
	}
}

func TestAnotherOriginChangesNothing(t *testing.T) {
	s := newSite(t)
	in := user(t)

	for name, tc := range map[string]struct {
		head   http.Header
		status int
	}{
		"this origin":   {http.Header{"Origin": {origin}}, http.StatusNotFound},
		"other site":    {http.Header{"Origin": {"https://evil.example"}}, http.StatusForbidden},
		"login host":    {http.Header{"Origin": {loginHost}}, http.StatusForbidden},
		"same domain":   {http.Header{"Sec-Fetch-Site": {"same-site"}}, http.StatusForbidden},
		"no origin":     {nil, http.StatusForbidden},
		"opaque origin": {http.Header{"Origin": {"null"}}, http.StatusForbidden},
	} {
		for _, method := range []string{"POST", "PUT", "PATCH", "DELETE"} {
			if w := s.send(method+" /", in, "", tc.head); w.Code != tc.status {
				t.Errorf("%s from %s gives %d, want %d", method, name, w.Code, tc.status)
			}
		}
	}
}

// TestASessionDoesNotOpenTheAPI sends a token of the login service, which
// opens the page, to the API.
func TestASessionDoesNotOpenTheAPI(t *testing.T) {
	s := newSite(t)
	in := user(t)

	for pattern := range s.server.apiRoutes() {
		route := strings.NewReplacer("{id}", "T-1", "{by}", "T-2", "{name}", "Code", "{path...}", s.top).
			Replace(pattern)
		if !strings.Contains(route, " ") {
			route = "GET " + route
		}

		for name, w := range map[string]*httptest.ResponseRecorder{
			"cookie": s.send(route, in, "", script()),
			"bearer": s.send(route, nil, in.Value, nil),
		} {
			// The mux sends /api/ to /api before the check of the token.
			if w.Code != http.StatusUnauthorized && w.Header().Get("Location") != "/api" {
				t.Errorf("%s with the %s gives %d", route, name, w.Code)
			}
		}
	}

	if w := s.send("GET /api/next", in, agentToken, nil); w.Code != http.StatusOK {
		t.Errorf("a token next to a session gives %d", w.Code)
	}
}
