package cli

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	login "github.com/dmikalova/login/client"

	"github.com/dmikalova/tasks/internal/task"
)

const (
	cacheEnv = "XDG_CACHE_HOME"
	// early is how long before its end the CLI replaces an access token.
	early = time.Minute
	// maxTrade is the largest answer of the login service, in bytes.
	maxTrade = 64 << 10
)

// personal is a personal token of the login service. The API accepts only the
// access token of 15 minutes that the login service gives for it.
type personal struct {
	token string
	login string
	// file keeps the access token between two commands. "" keeps nothing.
	file string
	http *http.Client
}

// keptToken is the content of the file.
type keptToken struct {
	Access  string    `json:"access_token"`
	Expires time.Time `json:"expires"`
}

func newPersonal(get func(string) string, token string) (*personal, error) {
	example := login.MklvTech.LoginURL()
	base := strings.TrimRight(cmp.Or(get(loginEnv), example), "/")

	if err := checkURL(loginEnv, base, example); err != nil {
		return nil, err
	}

	return &personal{
		token: token,
		login: base,
		file:  tokenFile(get(cacheEnv), base, token),
		http: &http.Client{
			Timeout: timeout,
			// A redirect can send the personal token to another host.
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}, nil
}

// tokenFile returns the file of a personal token. The name has a hash, so a
// new token or another login service gets another file.
func tokenFile(cache, base, token string) string {
	if cache == "" {
		dir, err := os.UserCacheDir()
		if err != nil {
			return ""
		}

		cache = dir
	}

	if !filepath.IsAbs(cache) {
		return ""
	}

	sum := sha256.Sum256([]byte(base + "\n" + token))

	return filepath.Join(cache, "tasks", "access-"+hex.EncodeToString(sum[:16])+".json")
}

// access returns an access token, and whether an earlier command kept it.
func (p *personal) access(ctx context.Context) (token string, kept bool, err error) {
	if raw, err := os.ReadFile(p.file); err == nil {
		var k keptToken
		if json.Unmarshal(raw, &k) == nil && k.Access != "" &&
			time.Until(k.Expires) > early {
			return k.Access, true, nil
		}
	}

	token, err = p.trade(ctx)

	return token, false, err
}

// trade gets a new access token from the login service and keeps it.
func (p *personal) trade(ctx context.Context) (string, error) {
	form := url.Values{"grant_type": {"refresh_token"}, "refresh_token": {p.token}}

	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		p.login+login.TokenPath,
		strings.NewReader(form.Encode()),
	)
	if err != nil {
		return "", fmt.Errorf("make the request: %w", err)
	}

	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := p.http.Do(req)
	if err != nil {
		return "", &task.Error{
			Message: "no answer from " + p.login + ": " + cause(err),
			Hint:    "Check the network, then try again",
		}
	}

	defer func() { _ = resp.Body.Close() }()

	var a struct {
		Access      string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
		Error       string `json:"error"`
		Description string `json:"error_description"`
	}

	err = json.NewDecoder(io.LimitReader(resp.Body, maxTrade)).Decode(&a)

	switch {
	case a.Error == "invalid_grant":
		return "", &task.Error{
			Message: "the login service refused the personal token: " + a.Description,
			Hint:    "Make a new token on " + p.login + "/account, and put it in " + tokenEnv,
		}
	case err != nil || resp.StatusCode != http.StatusOK || a.Access == "":
		return "", &task.Error{
			Message: fmt.Sprintf("the login service answered %d %s",
				resp.StatusCode, http.StatusText(resp.StatusCode)),
			Hint: "Wait a minute, then try again",
		}
	}

	p.keep(keptToken{
		Access:  a.Access,
		Expires: time.Now().Add(time.Duration(a.ExpiresIn) * time.Second),
	})

	return a.Access, nil
}

// keep writes the file for the next command. Without the file, the next
// command makes a trade of its own, so a failure is not an error.
func (p *personal) keep(k keptToken) {
	if p.file == "" {
		return
	}

	raw, err := json.Marshal(k)
	if err != nil {
		return
	}

	dir := filepath.Dir(p.file)
	if os.MkdirAll(dir, 0o700) != nil {
		return
	}

	// CreateTemp gives the mode 0600. The rename keeps the file whole when two
	// commands write at the same time.
	f, err := os.CreateTemp(dir, "access-*.tmp")
	if err != nil {
		return
	}

	_, err = f.Write(raw)
	if cerr := f.Close(); err != nil || cerr != nil || os.Rename(f.Name(), p.file) != nil {
		_ = os.Remove(f.Name())
	}
}
