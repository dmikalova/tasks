// Package web renders the pages of the tracker, and holds their frame and
// static files.
package web

import (
	"embed"
	"io/fs"
	"strings"

	"github.com/dmikalova/login/client"
	"github.com/dmikalova/mklv-ui/assets"
	"github.com/dmikalova/mklv-ui/layout"
	"github.com/dmikalova/mklv-ui/static"
	"github.com/dmikalova/mklv-ui/theme"
)

//go:embed static
var embedded embed.FS

// domain is the domain of the login service for this site. It gives the login
// host and the names of the cookies.
const domain = client.MklvTech

// Site is the frame of every page. A theme below the contrast minimums stops
// the tests of this package.
var Site = must(newSite())

// CSP is the Content-Security-Policy of every response. The text of an item
// can hold any link, so a page loads only the avatar images from another host.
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

	login := domain.LoginURL()

	bundle, err := theme.NewBundle(theme.Config{
		Cookie: theme.Cookie{Name: "mklv-theme", Domain: string(domain)},
	})
	if err != nil {
		return nil, err
	}

	return &layout.Site{
		Name:        "Tasks",
		Title:       "Tasks",
		Description: "The tasks of the user and the agents.",
		SiteName:    string(domain),
		Parent:      layout.Link{URL: "/", Label: "Tasks"},
		Files: static.New(
			own,
			static.Mount(assets.Prefix, assets.FS),
			bundle.Mount(),
		),
		Theme:  bundle,
		Styles: []string{"css/app.css"},
		Account: &layout.Account{
			Me:      login + "/api/me",
			Refresh: login + "/refresh",
			SignIn:  login + "/?return=",
			SignOut: login + "/api/logout",
			Hint:    domain.SignedInCookie(),
			Admin:   "https://admin.mklv.tech/",
		},
		About: layout.About{
			Intro: about(),
			Privacy: layout.Privacy{
				Cookies: []layout.Entry{
					{
						Name:     domain.SessionCookie(),
						Purpose:  "keeps you signed in",
						Lifetime: "1 year",
					},
					{
						Name:     domain.SignedInCookie(),
						Purpose:  "marks that you are signed in",
						Lifetime: "1 year",
					},
					{
						Name:     domain.RefreshedCookie(),
						Purpose:  "stops a redirect loop",
						Lifetime: "30 seconds",
					},
					{Name: "mklv-theme", Purpose: "keeps the theme", Lifetime: "1 year"},
				},
				Storage: []layout.Entry{{
					Name:     "mk-account",
					Purpose:  "shows your name and avatar at once",
					Lifetime: "until you sign out",
				}},
				Statement: "This site does not track you.",
			},
			Source: layout.Link{
				URL:   "https://github.com/dmikalova/tasks",
				Label: "Source code",
			},
		},
	}, nil
}

// policy allows the login host for the account menu. It is also a form target,
// because a browser checks the redirect of a form: with an expired session, the
// project filter goes through the login host and comes back.
func policy(s *layout.Site) (string, error) {
	scripts, styles, err := s.InlineHashes()
	if err != nil {
		return "", err
	}

	return strings.Join([]string{
		"default-src 'none'",
		"script-src 'self' " + strings.Join(scripts, " "),
		"style-src 'self' " + strings.Join(styles, " "),
		"img-src 'self' data: " + client.ImageBase,
		"font-src 'self'",
		"connect-src 'self' " + domain.LoginURL(),
		"form-action 'self' " + domain.LoginURL(),
		"base-uri 'none'",
		"frame-ancestors 'none'",
	}, "; "), nil
}
