package server

import (
	"net/http"
	"strings"
	"testing"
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
	id := s.add(ownerToken, s.top, "a <task>")
	s.must(ownerToken, "PATCH /api/tasks/"+id,
		`{"status":"waiting","body":"**bold** <script>alert(1)</script> [x](javascript:alert(1))"}`)
	s.must(agentToken, "POST /api/tasks/"+id+"/notes", `{"body":"a _note_","kind":"result"}`)
	s.must(agentToken, "POST /api/tasks/"+id+"/refs",
		`{"kind":"pr","repo":"den","ref":"12","url":"https://example.com/12"}`)
	s.must(agentToken, "PUT /api/tasks/"+id+"/costs",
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

	has("/?project="+s.top, 200, "Waiting on you", "a &lt;task&gt;", "Reserve", "/tasks/"+id)

	// A task without a project shows under its docket.
	s.must(ownerToken, "POST /api/tasks", `{"title":"a loose idea","docket":"Life"}`)
	has("/", 200, "a loose idea", "Life", "no project")
	has("/?project=none-such", 404, "does not exist")
	has("/none", 404)
	has("/tasks/T-999999999", 404)
	has("/tasks/none", 404)

	body := has(
		"/tasks/"+id,
		200,
		"<strong>bold</strong>",
		"<em>note</em>",
		"den #12",
		"$1.50",
		"1.5k",
	)
	for _, script := range []string{"<script>alert", "javascript:"} {
		if strings.Contains(body, script) {
			t.Errorf("the page has the %s of the task", script)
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
