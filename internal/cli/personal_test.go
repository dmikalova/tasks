package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	login "github.com/dmikalova/login/client"
)

const patForTests = login.PersonalTokenPrefix + "for-the-tests"

// loginService trades the personal token of the tests. It counts the trades,
// and each access token has the number of its trade.
type loginService struct {
	*httptest.Server
	trades    int
	expiresIn int
	form      string
}

func newLogin(t *testing.T) *loginService {
	t.Helper()

	l := &loginService{expiresIn: 900}
	l.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		l.form = r.Method + " " + r.URL.Path + " " + string(raw)

		if !strings.HasSuffix(l.form, patForTests) {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w,
				`{"error":"invalid_grant","error_description":"The token is unknown."}`)

			return
		}

		l.trades++
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token": "access-" + strconv.Itoa(l.trades), "expires_in": l.expiresIn,
		})
	}))
	t.Cleanup(l.Close)

	return l
}

func personalEnv(t *testing.T, a *api, l *loginService) map[string]string {
	t.Helper()

	return map[string]string{
		urlEnv: a.URL, loginEnv: l.URL, tokenEnv: patForTests, cacheEnv: t.TempDir(),
	}
}

func TestAPersonalTokenIsTradedOneTime(t *testing.T) {
	a, l := newAPI(t, http.StatusOK, `{}`), newLogin(t)
	env := personalEnv(t, a, l)

	for range 2 {
		if r := tasks(env, "", "next"); r.code != exitOK || a.auth != "Bearer access-1" {
			t.Fatalf("exit code %d, %q, %s", r.code, a.auth, r.err)
		}
	}

	if want := "POST /oauth/token grant_type=refresh_token&refresh_token=" + patForTests; l.trades != 1 ||
		l.form != want {
		t.Errorf("%d trades, the last one is %q", l.trades, l.form)
	}

	files, err := filepath.Glob(filepath.Join(env[cacheEnv], "tasks", "*"))
	if err != nil || len(files) != 1 {
		t.Fatalf("the files are %q, %v", files, err)
	}

	info, err := os.Stat(files[0])
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("the mode is %v, %v", info.Mode(), err)
	}

	raw, err := os.ReadFile(files[0])
	if err != nil || bytes.Contains(raw, []byte(patForTests)) {
		t.Errorf("the file has the personal token, %v", err)
	}
}

func TestAnAccessTokenNearItsEndIsReplaced(t *testing.T) {
	a, l := newAPI(t, http.StatusOK, `{}`), newLogin(t)
	l.expiresIn = 30
	env := personalEnv(t, a, l)

	tasks(env, "", "next")
	tasks(env, "", "next")

	if l.trades != 2 || a.auth != "Bearer access-2" {
		t.Errorf("%d trades, %q", l.trades, a.auth)
	}
}

func TestARefusedKeptTokenGetsOneNewTrade(t *testing.T) {
	a, l := newAPI(t, http.StatusOK, `{}`), newLogin(t)
	env := personalEnv(t, a, l)
	tasks(env, "", "next")

	a.status, a.answer = http.StatusUnauthorized, `{"error":"no","hint":"do this"}`

	r := tasks(env, "", "next")
	if r.code != exitError || l.trades != 2 || a.auth != "Bearer access-2" ||
		r.err != "tasks: no\nhint: do this\n" {
		t.Errorf("exit code %d, %d trades, %q, %q", r.code, l.trades, a.auth, r.err)
	}
}

func TestARefusedPersonalToken(t *testing.T) {
	a, l := newAPI(t, http.StatusOK, `{}`), newLogin(t)
	env := personalEnv(t, a, l)
	env[tokenEnv] = login.PersonalTokenPrefix + "revoked"

	r := tasks(env, "", "next")
	if r.code != exitError || a.request != "" || strings.Contains(r.err, "revoked") ||
		!strings.Contains(r.err, "The token is unknown.") || !strings.Contains(r.err, "/account") {
		t.Errorf("exit code %d, %q, %q", r.code, a.request, r.err)
	}
}

func TestThePersonalTokenFollowsNoRedirect(t *testing.T) {
	a, l := newAPI(t, http.StatusOK, `{}`), newLogin(t)
	other := httptest.NewServer(http.RedirectHandler(l.URL+login.TokenPath,
		http.StatusTemporaryRedirect))
	t.Cleanup(other.Close)

	env := personalEnv(t, a, l)
	env[loginEnv] = other.URL

	if r := tasks(env, "", "next"); r.code != exitError || l.trades != 0 {
		t.Errorf("exit code %d, %d trades", r.code, l.trades)
	}
}

func TestThePersonalTokenNeedsHTTPS(t *testing.T) {
	a := newAPI(t, http.StatusOK, `{}`)
	env := map[string]string{
		urlEnv: a.URL, tokenEnv: patForTests, loginEnv: "http://login.example",
		cacheEnv: t.TempDir(),
	}

	if r := tasks(env, "", "next"); r.code != exitError || !strings.Contains(r.err, loginEnv) {
		t.Errorf("exit code %d, %q", r.code, r.err)
	}
}
