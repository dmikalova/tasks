package server

import (
	"crypto/sha256"
	"crypto/subtle"
	"net/http"
	"strings"

	"github.com/dmikalova/tasks/internal/task"
)

// auth checks the two tokens of the API. It keeps only the hashes of the
// tokens, so every compare has the same length.
type auth struct {
	agent, owner [sha256.Size]byte
}

func newAuth(agent, owner string) auth {
	return auth{
		agent: sha256.Sum256([]byte(agent)),
		owner: sha256.Sum256([]byte(owner)),
	}
}

// viewer returns who has the token.
func (a auth) viewer(token string) (task.Viewer, bool) {
	sum := sha256.Sum256([]byte(token))
	owner := subtle.ConstantTimeCompare(sum[:], a.owner[:])
	agent := subtle.ConstantTimeCompare(sum[:], a.agent[:])

	switch {
	case token == "":
		return "", false
	case owner == 1:
		return task.Owner, true
	case agent == 1:
		return task.Agent, true
	default:
		return "", false
	}
}

// bearer returns who sent the request to the API.
func (a auth) bearer(r *http.Request) (task.Viewer, bool) {
	scheme, token, ok := strings.Cut(r.Header.Get("Authorization"), " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return "", false
	}

	return a.viewer(strings.TrimSpace(token))
}
