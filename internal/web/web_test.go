package web

import (
	"strings"
	"testing"

	"github.com/dmikalova/tasks/internal/task"
)

func TestGroup(t *testing.T) {
	one := 1
	items := []task.Item{
		{ID: "T-1", Project: "b", Milestone: &one},
		{ID: "T-2", Project: "b"},
		{ID: "T-3", Project: "a"},
		{ID: "T-4", Project: "b"},
	}
	projects := []task.Project{
		{Path: "a", Priority: 2}, {Path: "b", Priority: 1}, {Path: "empty", Priority: 1},
	}
	titles := map[string][]task.Milestone{"b": {{Number: 1, Title: "First", Done: 3}}}

	got := Group(projects, items, titles)
	if len(got) != 2 || got[0].Project.Path != "b" || len(got[0].Milestones) != 2 {
		t.Fatalf("the groups are %+v", got)
	}

	first, backlog := got[0].Milestones[0], got[0].Milestones[1]
	if first.Heading() != "Milestone 1: First" || first.Done != 3 || len(first.Items) != 1 {
		t.Errorf("milestone 1 is %+v", first)
	}

	if backlog.Heading() != "Backlog" || len(backlog.Items) != 2 {
		t.Errorf("the backlog is %+v", backlog)
	}
}

func TestMarkdownIsSafe(t *testing.T) {
	for _, text := range []string{
		"<script>alert(1)</script>",
		`<img src=x onerror="alert(1)">`,
		"[x](javascript:alert(1))",
		"[x](data:text/html,alert(1))",
	} {
		var b strings.Builder
		if err := newProse().text(text).Render(t.Context(), &b); err != nil {
			t.Fatal(err)
		}

		if out := b.String(); strings.Contains(out, "alert") {
			t.Errorf("%s gives %s", text, out)
		}
	}
}

func TestCSPHasNoInlineException(t *testing.T) {
	if strings.Contains(CSP, "unsafe") || !strings.Contains(CSP, "sha256-") {
		t.Errorf("the policy is %s", CSP)
	}
}

// TestTheFrame checks the account menu of mklv.tech, and that the About dialog
// names each cookie of the login service that reaches this site.
func TestTheFrame(t *testing.T) {
	var b strings.Builder
	if err := Problem("x", "y").Render(t.Context(), &b); err != nil {
		t.Fatal(err)
	}

	page := b.String()

	for _, want := range []string{
		`data-me="https://login.mklv.tech/api/me"`,
		`data-mk-signout="https://login.mklv.tech/api/logout"`,
		`data-hint="mklv_signed_in"`,
		"mklv_session", "mklv_refreshed", "mklv-theme", "mk-account",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the page has no %s", want)
		}
	}

	for _, old := range []string{"__Host-tasks", "kf_", "keyforge.cards"} {
		if strings.Contains(page, old) {
			t.Errorf("the page has %s", old)
		}
	}
}

// TestTheCSPAllowsTheLoginHost pins the sources of the sign-in. A browser also
// checks the redirect of a form, and an expired session redirects the filter.
func TestTheCSPAllowsTheLoginHost(t *testing.T) {
	for _, want := range []string{
		"connect-src 'self' https://login.mklv.tech;",
		"form-action 'self' https://login.mklv.tech;",
	} {
		if !strings.Contains(CSP, want) {
			t.Errorf("the policy has no %s: %s", want, CSP)
		}
	}
}

func TestLongTextIsPlain(t *testing.T) {
	render := func(p *prose, text string) string {
		t.Helper()

		var b strings.Builder
		if err := p.text(text).Render(t.Context(), &b); err != nil {
			t.Fatal(err)
		}

		return b.String()
	}

	p := newProse()

	if out := render(
		p,
		strings.Repeat(">", maxMarkdown+1),
	); !strings.HasPrefix(
		out,
		`<pre class="plain">&gt;`,
	) {
		t.Errorf("a long text is %.60s", out)
	}

	full := "**a** " + strings.Repeat("b", maxMarkdown-6)
	for range maxPageMarkdown / maxMarkdown {
		if out := render(p, full); !strings.Contains(out, "<strong>") {
			t.Fatalf("a text at the limit is %.60s", out)
		}
	}

	if out := render(p, "**a**"); !strings.HasPrefix(out, "<pre") {
		t.Errorf("a text after the limit of the page is %s", out)
	}
}
