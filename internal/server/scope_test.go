package server

import (
	"crypto/ed25519"
	"net/http"
	"testing"
	"time"

	"github.com/dmikalova/login/client"
)

// scoped returns an access token with a scope. edit changes its claims.
func scoped(
	t *testing.T,
	key ed25519.PrivateKey,
	scope string,
	edit func(c *client.ScopedClaims),
) string {
	t.Helper()

	now := time.Now()
	c := &client.ScopedClaims{
		Issuer:   client.MklvTech.LoginURL(),
		Audience: client.MklvTech.ScopedAudience(),
		Subject:  "u1",
		IssuedAt: now.Unix(),
		Expires:  now.Add(15 * time.Minute).Unix(),
		Scope:    scope,
	}

	if edit != nil {
		edit(c)
	}

	token, err := client.SignScoped(key, "k1", c)
	if err != nil {
		t.Fatal(err)
	}

	return token
}

func TestAScopeGivesTheViewer(t *testing.T) {
	s := newSite(t)
	s.must(ownerToken, "POST /api/projects",
		`{"path":"`+s.top+`/hidden","visibility":"private"}`)
	id := s.add(ownerToken, s.top+"/hidden", "private")
	agents := scoped(t, loginKey, client.ScopeTasksAgents, nil)

	s.must(agents, "GET /api/next", "")
	s.refused(agents, "GET /api/tasks/"+id, "", http.StatusNotFound)
	s.must(scoped(t, loginKey, client.ScopeTasks, nil), "GET /api/tasks/"+id, "")
}

func TestTheAPIRefusesAnotherAccessToken(t *testing.T) {
	s := newSite(t)
	_, otherKey := newKey()

	for name, token := range map[string]string{
		"a session":     access(t, client.MklvTech, withRoles(client.RoleTasksUser)),
		"another scope": scoped(t, loginKey, "other", nil),
		"another key":   scoped(t, otherKey, client.ScopeTasks, nil),
		"another domain": scoped(t, loginKey, client.ScopeTasks, func(c *client.ScopedClaims) {
			c.Issuer = client.KeyforgeCards.LoginURL()
			c.Audience = client.KeyforgeCards.ScopedAudience()
		}),
		"expired": scoped(t, loginKey, client.ScopeTasks, func(c *client.ScopedClaims) {
			c.IssuedAt -= 3600
			c.Expires -= 3600
		}),
	} {
		t.Run(name, func(t *testing.T) {
			s.t = t
			s.refused(token, "GET /api/next", "", http.StatusUnauthorized)
		})
	}
}

// signed makes an access token of an account with a scope, with no *testing.T.
func signed(account, scope string) string {
	now := time.Now()

	token, err := client.SignScoped(loginKey, "k1", &client.ScopedClaims{
		Issuer:   client.MklvTech.LoginURL(),
		Audience: client.MklvTech.ScopedAudience(),
		Subject:  account,
		IssuedAt: now.Unix(),
		Expires:  now.Add(24 * time.Hour).Unix(),
		Scope:    scope,
	})
	if err != nil {
		panic(err)
	}

	return token
}
