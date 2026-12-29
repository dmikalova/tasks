package server

import (
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/dmikalova/tasks/internal/task"
)

// browse sends a request of a browser with a cookie. A form makes it a POST.
func (s *site) browse(
	path string,
	c *http.Cookie,
	form url.Values,
	head http.Header,
) *http.Response {
	s.t.Helper()

	r := httptest.NewRequest(http.MethodGet, path, nil)
	if form != nil {
		r = httptest.NewRequest(http.MethodPost, path, strings.NewReader(form.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}

	maps.Copy(r.Header, head)

	if c != nil {
		r.AddCookie(c)
	}

	w := httptest.NewRecorder()
	s.handler.ServeHTTP(w, r)

	return w.Result()
}

// page returns the status and the text of a page.
func (s *site) page(path string, c *http.Cookie) (int, string) {
	s.t.Helper()

	resp := s.browse(path, c, nil, nil)

	defer func() { _ = resp.Body.Close() }()

	var b strings.Builder
	if err := resp.Write(&b); err != nil {
		s.t.Fatal(err)
	}

	return resp.StatusCode, b.String()
}

func (s *site) signIn(token, next string, head http.Header) *http.Response {
	s.t.Helper()

	return s.browse("/login", nil, url.Values{"token": {token}, "next": {next}}, head)
}

func TestLogin(t *testing.T) {
	s := newSite(t)

	resp := s.signIn(ownerToken, "/items/T-1", nil)
	_ = resp.Body.Close()

	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/items/T-1" {
		t.Fatalf("the login answers %d to %q", resp.StatusCode, resp.Header.Get("Location"))
	}

	c := resp.Cookies()[0]
	if !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteLaxMode || c.MaxAge != 365*24*3600 {
		t.Errorf("the cookie is %+v", c)
	}

	if strings.Contains(c.Value, ownerToken) {
		t.Error("the cookie has the token")
	}

	if code, _ := s.page("/", c); code != http.StatusOK {
		t.Errorf("the overview answers %d", code)
	}

	out := s.browse("/logout", c, url.Values{}, nil)
	_ = out.Body.Close()

	if got := out.Cookies()[0]; got.MaxAge >= 0 || got.Name != c.Name {
		t.Errorf("the logout sets %+v", got)
	}
}

func TestLoginRefuses(t *testing.T) {
	for name, tc := range map[string]struct {
		token  string
		head   http.Header
		status int
	}{
		"no token":     {"", nil, http.StatusUnauthorized},
		"agent token":  {agentToken, nil, http.StatusUnauthorized},
		"other origin": {ownerToken, http.Header{"Origin": {"https://evil.example"}}, http.StatusForbidden},
		"other site":   {ownerToken, http.Header{"Sec-Fetch-Site": {"cross-site"}}, http.StatusForbidden},
	} {
		t.Run(name, func(t *testing.T) {
			resp := newSite(t).signIn(tc.token, "/", tc.head)
			_ = resp.Body.Close()

			if resp.StatusCode != tc.status || len(resp.Cookies()) > 0 {
				t.Errorf(
					"%d with %d cookies, want %d",
					resp.StatusCode,
					len(resp.Cookies()),
					tc.status,
				)
			}
		})
	}
}

func TestLoginHasALimit(t *testing.T) {
	s := newSite(t)
	last := 0

	for range loginBurst + 1 {
		resp := s.signIn("wrong", "/", nil)
		_ = resp.Body.Close()
		last = resp.StatusCode
	}

	if last != http.StatusTooManyRequests {
		t.Errorf("the last try gives %d", last)
	}
}

func TestThePagesNeedTheOwner(t *testing.T) {
	s := newSite(t)
	now := time.Now()
	id := s.add(ownerToken, s.top, "x")

	old := s.handlerAuth().cookie(now.Add(-sessionLife - time.Minute))
	newer := newAuth(agentToken, "another owner token").cookie(now)
	forged := s.handlerAuth().cookie(now)
	forged.Value = "9" + forged.Value

	raw := *forged
	raw.Value = ownerToken

	for name, c := range map[string]*http.Cookie{
		"no cookie": nil, "old": old, "another token": newer, "forged": forged, "raw token": &raw,
	} {
		for _, path := range []string{"/", "/items/" + id, "/items/T-999999999", "/none"} {
			resp := s.browse(path, c, nil, nil)
			_ = resp.Body.Close()

			if resp.StatusCode != http.StatusSeeOther ||
				!strings.HasPrefix(resp.Header.Get("Location"), "/login?next=") {
				t.Errorf("%s with %s gives %d", path, name, resp.StatusCode)
			}
		}
	}
}

func (s *site) handlerAuth() auth { return newAuth(agentToken, ownerToken) }

func TestPages(t *testing.T) {
	s := newSite(t)
	c := s.handlerAuth().cookie(time.Now())
	id := s.add(ownerToken, s.top, "an <item>")
	s.must(ownerToken, "PATCH /api/items/"+id,
		`{"status":"waiting","body":"**bold** <script>alert(1)</script> [x](javascript:alert(1))"}`)
	s.must(agentToken, "POST /api/items/"+id+"/notes", `{"body":"a _note_","kind":"result"}`)
	s.must(agentToken, "POST /api/items/"+id+"/refs",
		`{"kind":"pr","repo":"den","ref":"12","url":"https://example.com/12"}`)
	s.must(agentToken, "PUT /api/items/"+id+"/costs",
		`{"thread":"t","provider":"anthropic","model":"opus","input_tokens":1500,"usd":1.5}`)

	has := func(path string, code int, texts ...string) string {
		t.Helper()

		got, body := s.page(path, c)
		if got != code {
			t.Errorf("%s gives %d, want %d", path, got, code)
		}

		for _, text := range texts {
			if !strings.Contains(body, text) {
				t.Errorf("%s has no %q", path, text)
			}
		}

		return body
	}

	has("/?project="+s.top, 200, "Waiting on you", "an &lt;item&gt;", "Milestone 1", "/items/"+id)
	has("/?project=none-such", 404, "does not exist")
	has("/none", 404)
	has("/items/T-999999999", 404)
	has("/items/none", 404)

	body := has(
		"/items/"+id,
		200,
		"<strong>bold</strong>",
		"<em>note</em>",
		"den #12",
		"$1.50",
		"1.5k",
	)
	for _, script := range []string{"<script>alert", "javascript:"} {
		if strings.Contains(body, script) {
			t.Errorf("the page has the %s of the item", script)
		}
	}
}

func TestPublicRoutes(t *testing.T) {
	s := newSite(t)

	for path, text := range map[string]string{
		"/health":      "ok",
		"/robots.txt":  "Disallow: /",
		"/login":       "Owner token",
		"/favicon.svg": "<svg",
	} {
		code, body := s.page(path, nil)
		if code != http.StatusOK || !strings.Contains(body, text) {
			t.Errorf("%s gives %d without %q", path, code, text)
		}

		if !strings.Contains(body, "X-Robots-Tag: noindex") {
			t.Errorf("%s can be in an index", path)
		}
	}
}

func TestLocalPath(t *testing.T) {
	for in, want := range map[string]string{
		"/items/T-1?a=b":       "/items/T-1?a=b",
		"":                     "/",
		"items":                "/",
		"//evil.example":       "/",
		`/\evil.example`:       "/",
		"/\t/evil.example":     "/",
		"https://evil.example": "/",
		"javascript:alert(1)":  "/",
	} {
		if got := localPath(in); got != want {
			t.Errorf("localPath(%q) is %q, want %q", in, got, want)
		}
	}
}

func TestViewer(t *testing.T) {
	a := newAuth(agentToken, ownerToken)

	for token, want := range map[string]task.Viewer{
		agentToken: task.Agent, ownerToken: task.Owner, "": "", "other": "",
	} {
		if got, ok := a.viewer(token); got != want || ok != (want != "") {
			t.Errorf("the token %q is of %q", token, got)
		}
	}
}

// TestTheLimitSparesTheOwner uses up the limit of the address first.
func TestTheLimitSparesTheOwner(t *testing.T) {
	s := newSite(t)

	// The limit refills with time, so one request after the limit can pass.
	refused := func(path string, session *http.Cookie) bool {
		for range 500 {
			if code, _ := s.page(path, session); code == http.StatusTooManyRequests {
				return true
			}
		}

		return false
	}

	if !refused("/login", nil) {
		t.Fatal("the address has no limit")
	}

	if code, _ := s.page("/", s.handlerAuth().cookie(time.Now())); code != http.StatusOK {
		t.Errorf("the owner gets %d", code)
	}

	forged := s.handlerAuth().cookie(time.Now())
	forged.Value += "x"

	if !refused("/", forged) {
		t.Error("a forged session has no limit")
	}

	s.must(agentToken, "GET /api/next", "")
}
