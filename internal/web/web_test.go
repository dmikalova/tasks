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
