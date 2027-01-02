//go:build devsignin

package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/dmikalova/login/client"
	"github.com/dmikalova/login/client/clienttest"

	"github.com/dmikalova/tasks/internal/task"
)

// pagesStore answers the queries of the home page, with no database.
type pagesStore struct{ Store }

func (pagesStore) Projects(context.Context, task.Viewer, bool) ([]task.Project, error) {
	return nil, nil
}

func (pagesStore) Tasks(context.Context, task.Viewer, task.Filter) (task.List, error) {
	return task.List{}, nil
}

// TestTestSignIn signs each test person in through /dev/sign-in and opens the
// private page with the cookies. Only the person with the roles has the role
// tasks-user, so the others are refused: this is the rule of the site, and the
// test sign-in does not bend it.
func TestTestSignIn(t *testing.T) {
	s, err := clienttest.New(clienttest.Config{Domain: client.MklvTech})
	if err != nil {
		t.Fatal(err)
	}

	h := New(Options{
		Store: pagesStore{}, Login: s.Client(), DevSignIn: s.Handler(),
	})

	for _, tc := range []struct {
		as     string
		status int
		goes   string // the Location of a navigation, when it is not the page
	}{
		{"roles", http.StatusOK, ""},
		{"user", http.StatusSeeOther, client.MklvTech.LoginURL() + client.NoAccessPath},
		{"other", http.StatusSeeOther, client.MklvTech.LoginURL() + client.NoAccessPath},
		{"admin", http.StatusSeeOther, client.MklvTech.LoginURL() + client.NoAccessPath},
	} {
		t.Run(tc.as, func(t *testing.T) {
			w := httptest.NewRecorder()
			in := httptest.NewRequest(
				http.MethodGet, "http://localhost:8080/dev/sign-in?as="+tc.as+"&next=/", nil)
			in.RemoteAddr = loopbackAddr
			h.ServeHTTP(w, in)

			if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/" {
				t.Fatalf("sign-in = %d to %q", w.Code, w.Header().Get("Location"))
			}

			names := map[string]bool{}

			r := httptest.NewRequest(http.MethodGet, "http://localhost:8080/", nil)
			r.Header.Set("Sec-Fetch-Mode", "navigate")
			r.Header.Set("Sec-Fetch-Dest", "document")

			for _, c := range w.Result().Cookies() {
				names[c.Name] = true

				r.AddCookie(c)
			}

			if !names[client.MklvTech.SessionCookie()] || !names[client.MklvTech.SignedInCookie()] {
				t.Fatalf("cookies = %v, want the session and the hint of mklv.tech", names)
			}

			page := httptest.NewRecorder()
			h.ServeHTTP(page, r)

			if page.Code != tc.status || page.Header().Get("Location") != tc.goes {
				t.Errorf("GET / = %d to %q, want %d to %q",
					page.Code, page.Header().Get("Location"), tc.status, tc.goes)
			}
		})
	}
}

// TestTestSignInOnlyOnLoopback: a public Host, a remote client and a POST get
// no cookie.
func TestTestSignInOnlyOnLoopback(t *testing.T) {
	s, err := clienttest.New(clienttest.Config{Domain: client.MklvTech})
	if err != nil {
		t.Fatal(err)
	}

	h := New(Options{Store: pagesStore{}, Login: s.Client(), DevSignIn: s.Handler()})

	remote := httptest.NewRequest(http.MethodGet, "http://localhost:8080/dev/sign-in?as=roles", nil)
	public := httptest.NewRequest(
		http.MethodGet,
		"https://tasks.mklv.tech/dev/sign-in?as=roles",
		nil,
	)
	post := httptest.NewRequest(http.MethodPost, "http://localhost:8080/dev/sign-in?as=roles",
		strings.NewReader(""))

	// Only the client of the remote request is not on this machine.
	public.RemoteAddr, post.RemoteAddr = loopbackAddr, loopbackAddr

	for _, req := range []*http.Request{remote, public, post} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)

		if len(w.Result().Cookies()) > 0 {
			t.Errorf("%s %s set a cookie", req.Method, req.Host)
		}
	}
}

// loopbackAddr is a client on this machine. httptest gives 192.0.2.1, which
// the test sign-in turns away.
const loopbackAddr = "127.0.0.1:50000"
