// Package web renders the pages of the tracker, and holds their frame and
// static files.
package web

import (
	"embed"
	"io/fs"
	"strings"

	"github.com/dmikalova/mklv-ui/assets"
	"github.com/dmikalova/mklv-ui/layout"
	"github.com/dmikalova/mklv-ui/static"
	"github.com/dmikalova/mklv-ui/theme"
)

//go:embed static
var embedded embed.FS

// Site is the frame of every page. A theme below the contrast minimums stops
// the tests of this package.
var Site = must(newSite())

// CSP is the Content-Security-Policy of every response. The text of an item
// can hold any link, so a page loads nothing from another host.
var CSP = must(policy(Site))

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}

	return v
}

func newSite() (*layout.Site, error) {
	own, err := fs.Sub(embedded, "static")
	if err != nil {
		return nil, err
	}

	bundle, err := theme.NewBundle(theme.Config{
		Cookie: theme.Cookie{Name: "mklv-theme", Domain: "mklv.tech"},
	})
	if err != nil {
		return nil, err
	}

	return &layout.Site{
		Name:        "Tasks",
		Title:       "Tasks",
		Description: "The tasks of the user and the agents.",
		SiteName:    "mklv.tech",
		Parent:      layout.Link{URL: "/", Label: "Tasks"},
		Files: static.New(
			own,
			static.Mount(assets.Prefix, assets.FS),
			bundle.Mount(),
		),
		Theme:  bundle,
		Styles: []string{"css/app.css"},
		About: layout.About{
			Intro: about(),
			Privacy: layout.Privacy{
				Cookies: []layout.Entry{
					{Name: "__Host-tasks", Purpose: "keeps you signed in", Lifetime: "1 year"},
					{Name: "mklv-theme", Purpose: "keeps the theme", Lifetime: "1 year"},
				},
				Statement: "This site does not track you.",
			},
			Source: layout.Link{
				URL:   "https://github.com/dmikalova/tasks",
				Label: "Source code",
			},
		},
	}, nil
}

func policy(s *layout.Site) (string, error) {
	scripts, styles, err := s.InlineHashes()
	if err != nil {
		return "", err
	}

	return strings.Join([]string{
		"default-src 'none'",
		"script-src 'self' " + strings.Join(scripts, " "),
		"style-src 'self' " + strings.Join(styles, " "),
		"img-src 'self' data:",
		"font-src 'self'",
		"connect-src 'self'",
		"form-action 'self'",
		"base-uri 'none'",
		"frame-ancestors 'none'",
	}, "; "), nil
}
