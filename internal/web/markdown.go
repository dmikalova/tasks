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

// Markdown renders the text of an item or a note.
func Markdown(text string) templ.Component {
	return templ.ComponentFunc(func(_ context.Context, w io.Writer) error {
		var b bytes.Buffer
		if err := markdown.Convert([]byte(text), &b); err != nil {
			return err
		}

		_, err := b.WriteTo(w)

		return err
	})
}
