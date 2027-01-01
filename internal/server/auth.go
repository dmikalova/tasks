package server

import (
	"crypto/sha256"
	"crypto/subtle"
	"net/http"
	"time"

	"github.com/dmikalova/login/client"

	"github.com/dmikalova/tasks/internal/task"
)

// scopeViewers gives what each scope of the login service can see.
var scopeViewers = map[string]task.Viewer{
	client.ScopeTasks:       task.Owner,
	client.ScopeTasksAgents: task.Agent,
}

// auth checks the tokens of the API: the two fixed tokens, and the access
// tokens with a scope of the login service. It keeps only the hashes of the
// fixed tokens, so every compare has the same length.
type auth struct {
	agent, owner [sha256.Size]byte
	login        *client.Verifier
}

func newAuth(agent, owner string, keys client.KeySource) auth {
	const domain = client.MklvTech

	if keys == nil {
		keys = client.NewJWKS(domain.LoginURL()+client.JWKSPath, nil)
	}

	return auth{
		agent: sha256.Sum256([]byte(agent)),
		owner: sha256.Sum256([]byte(owner)),
		login: &client.Verifier{
			Keys:     keys,
			Issuer:   domain.LoginURL(),
			Audience: domain.Audience(),
			Now:      time.Now,
		},
	}
}

// fixed returns who has one of the two fixed tokens.
func (a auth) fixed(token string) (task.Viewer, bool) {
	sum := sha256.Sum256([]byte(token))
	owner := subtle.ConstantTimeCompare(sum[:], a.owner[:])
	agent := subtle.ConstantTimeCompare(sum[:], a.agent[:])

	switch {
	case owner == 1:
		return task.Owner, true
	case agent == 1:
		return task.Agent, true
	default:
		return "", false
	}
}

// bearer returns who sent the request to the API. The login service checks
// the role of the user when it makes an access token with a scope.
func (a auth) bearer(r *http.Request) (task.Viewer, bool) {
	token := client.BearerToken(r)
	if token == "" {
		return "", false
	}

	if v, ok := a.fixed(token); ok {
		return v, true
	}

	c, err := a.login.VerifyScoped(r.Context(), token)
	if err != nil {
		return "", false
	}

	v, ok := scopeViewers[c.Scope]

	return v, ok
}
