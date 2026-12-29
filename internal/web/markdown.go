package web

import (
	"bytes"
	"context"
	"io"

	"github.com/a-h/templ"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
)

// markdown leaves out raw HTML and unsafe links, which is the default of
// goldmark. An agent writes the text, so it is not trusted.
var markdown = goldmark.New(goldmark.WithExtensions(extension.GFM))

// The most bytes that a page renders as Markdown. The time of goldmark is
// quadratic for some texts, such as many ">".
const (
	maxMarkdown     = 30_000
	maxPageMarkdown = 120_000
)

// prose renders the texts of one page until left is used up.
type prose struct{ left int }

func newProse() *prose { return &prose{left: maxPageMarkdown} }

// text renders one text as Markdown, or as plain text if it is too long.
func (p *prose) text(s string) templ.Component {
	if len(s) > min(maxMarkdown, p.left) {
		return plain(s)
	}

	p.left -= len(s)

	return templ.ComponentFunc(func(_ context.Context, w io.Writer) error {
		var b bytes.Buffer
		if err := markdown.Convert([]byte(s), &b); err != nil {
			return err
		}

		_, err := b.WriteTo(w)

		return err
	})
}
