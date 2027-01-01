package server

import (
	"net/http"
	"strings"
	"testing"

	"github.com/dmikalova/tasks/internal/task"
)

// page returns the status and the text of a page.
func (s *site) page(path string, c *http.Cookie) (int, string) {
	s.t.Helper()

	resp := s.send("GET "+path, c, "", navigation()).Result()

	defer func() { _ = resp.Body.Close() }()

	var b strings.Builder
	if err := resp.Write(&b); err != nil {
		s.t.Fatal(err)
	}

	return resp.StatusCode, b.String()
}

func TestPages(t *testing.T) {
	s := newSite(t)
	c := user(t)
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

func TestViewer(t *testing.T) {
	a := newAuth(agentToken, ownerToken, nil)

	for token, want := range map[string]task.Viewer{
		agentToken: task.Agent, ownerToken: task.Owner, "": "", "other": "",
	} {
		if got, ok := a.fixed(token); got != want || ok != (want != "") {
			t.Errorf("the token %q is of %q", token, got)
		}
	}
}

// TestTheLimitSparesTheOwner uses up the limit of the address first.
func TestTheLimitSparesTheOwner(t *testing.T) {
	s := newSite(t)
	s.address = "192.0.2.1"

	// The limit refills with time, so one request after the limit can pass.
	refused := func(path string, session *http.Cookie) bool {
		for range 500 {
			if code, _ := s.page(path, session); code == http.StatusTooManyRequests {
				return true
			}
		}

		return false
	}

	if !refused("/", nil) {
		t.Fatal("the address has no limit")
	}

	if code, _ := s.page("/", user(t)); code != http.StatusOK {
		t.Errorf("the owner gets %d", code)
	}

	for name, v := range visitors(t) {
		if v.bearer == "" && !refused("/", v.cookie) {
			t.Errorf("a visitor has no limit: %s", name)
		}
	}

	s.must(agentToken, "GET /api/next", "")
}
