package server

import (
	"net/http"
	"time"

	"github.com/dmikalova/login/client"

	"github.com/dmikalova/tasks/internal/task"
)

// scopeRoles gives what each scope of the login service can see.
var scopeRoles = map[string]task.Role{
	client.ScopeTasks:       task.Owner,
	client.ScopeTasksAgents: task.Agent,
}

// auth checks the access tokens of the API. The token is of one account, and
// the scope says what the token may see of it.
type auth struct {
	login *client.Verifier
}

func newAuth(keys client.KeySource) auth {
	const domain = client.MklvTech

	if keys == nil {
		keys = client.NewJWKS(domain.LoginURL()+client.JWKSPath, nil)
	}

	return auth{login: &client.Verifier{
		Keys:     keys,
		Issuer:   domain.LoginURL(),
		Audience: domain.Audience(),
		Now:      time.Now,
	}}
}

// bearer returns who sent the request to the API. The login service checks
// the role of the user when it makes an access token with a scope.
func (a auth) bearer(r *http.Request) (task.Viewer, bool) {
	token := client.BearerToken(r)
	if token == "" {
		return task.Viewer{}, false
	}

	c, err := a.login.VerifyScoped(r.Context(), token)
	if err != nil {
		return task.Viewer{}, false
	}

	role, ok := scopeRoles[c.Scope]

	return task.Viewer{Role: role, Account: c.Subject}, ok
}
