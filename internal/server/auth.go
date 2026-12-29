package server

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/dmikalova/tasks/internal/task"
)

// auth checks the tokens and the session of the page. It keeps only the
// hashes of the tokens, so every compare has the same length.
type auth struct {
	agent, owner [sha256.Size]byte
	// session signs the cookie. It comes from the owner token, so a new owner
	// token ends every session.
	session []byte
}

func newAuth(agent, owner string) auth {
	return auth{
		agent:   sha256.Sum256([]byte(agent)),
		owner:   sha256.Sum256([]byte(owner)),
		session: sign([]byte(owner), "tasks session key v1"),
	}
}

func sign(key []byte, message string) []byte {
	m := hmac.New(sha256.New, key)
	_, _ = io.WriteString(m, message)

	return m.Sum(nil)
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

const (
	// The browser takes a __Host- cookie only with Secure, for this host only.
	sessionCookie = "__Host-tasks"
	sessionLife   = 365 * 24 * time.Hour
)

// cookie returns a new session. The value is the start time with its
// signature, not the token.
func (a auth) cookie(now time.Time) *http.Cookie {
	start := strconv.FormatInt(now.Unix(), 10)

	return &http.Cookie{
		Name:     sessionCookie,
		Value:    start + "." + base64.RawURLEncoding.EncodeToString(sign(a.session, start)),
		Path:     "/",
		MaxAge:   int(sessionLife.Seconds()),
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteLaxMode,
	}
}

// signedIn reports whether the request has a session of the owner.
func (a auth) signedIn(r *http.Request, now time.Time) bool {
	c, err := r.Cookie(sessionCookie)
	if err != nil {
		return false
	}

	start, mac, _ := strings.Cut(c.Value, ".")

	got, err := base64.RawURLEncoding.DecodeString(mac)
	if err != nil || !hmac.Equal(got, sign(a.session, start)) {
		return false
	}

	unix, err := strconv.ParseInt(start, 10, 64)

	return err == nil && now.Before(time.Unix(unix, 0).Add(sessionLife))
}

// noSession returns the cookie that ends the session of the browser.
func noSession() *http.Cookie {
	return &http.Cookie{
		Name:     sessionCookie,
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteLaxMode,
	}
}
