package server

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/dmikalova/login/idtoken/idtokentest"
)

const loginRun = "login-run@example.iam.gserviceaccount.com"

func TestAccountDataEndpoints(t *testing.T) {
	s := newSite(t)

	iss, err := idtokentest.New()
	if err != nil {
		t.Fatal(err)
	}

	v := AccountDataVerifier([]string{loginRun})
	v.Keys = iss.Keys()
	s.server.accountData = v
	s.handler = s.server.handler()

	mine := signed("u-data", "tasks")
	s.must(mine, "POST /api/projects", `{"path":"`+s.top+`"}`)
	id := s.add(mine, s.top, "mine")

	call := func(method, path, account string) int {
		r := httptest.NewRequest(method, path, nil)
		r.Header.Set("X-Forwarded-For", "203.0.113.9")

		if account != "" {
			tok, err := iss.Token(origin, account, time.Now())
			if err != nil {
				t.Fatal(err)
			}

			r.Header.Set("Authorization", "Bearer "+tok)
		}

		w := httptest.NewRecorder()
		s.handler.ServeHTTP(w, r)

		return w.Code
	}

	for _, m := range []string{http.MethodGet, http.MethodDelete} {
		path := "/internal/users/u-data"
		if m == http.MethodGet {
			path += "/export"
		}

		if got := call(m, path, ""); got != http.StatusUnauthorized {
			t.Errorf("%s without a token: %d", m, got)
		}

		if got := call(
			m,
			path,
			"other@example.iam.gserviceaccount.com",
		); got != http.StatusForbidden {
			t.Errorf("%s from another account: %d", m, got)
		}
	}

	// A user token of the site does not open them.
	r := httptest.NewRequest(http.MethodGet, "/internal/users/u-data/export", nil)
	r.Header.Set("Authorization", "Bearer "+mine)
	w := httptest.NewRecorder()
	s.handler.ServeHTTP(w, r)

	if w.Code != http.StatusUnauthorized {
		t.Errorf("an API token opens the export: %d", w.Code)
	}

	if got := call(
		http.MethodGet,
		"/internal/users/u-data/export",
		loginRun,
	); got != http.StatusOK {
		t.Errorf("the export: %d", got)
	}

	if got := call(
		http.MethodGet,
		"/internal/users/a%20b/export",
		loginRun,
	); got != http.StatusBadRequest {
		t.Errorf("a bad ID: %d", got)
	}

	if got := call(
		http.MethodDelete,
		"/internal/users/u-data",
		loginRun,
	); got != http.StatusNoContent {
		t.Errorf("the delete: %d", got)
	}

	s.refused(mine, "GET /api/tasks/"+id, "", http.StatusNotFound)
}
