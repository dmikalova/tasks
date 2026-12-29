package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/dmikalova/tasks/internal/task"
)

// The environment of the CLI.
const (
	urlEnv       = "TASKS_URL"
	tokenEnv     = "TASKS_TOKEN"
	tokenFileEnv = "TASKS_TOKEN_FILE"

	defaultURL = "https://tasks.mklv.tech"
	// The service scales to zero, so the first request waits for its start.
	timeout = 60 * time.Second
	// maxAnswer is the largest answer that the CLI reads, in bytes.
	maxAnswer = 64 << 20
)

// client sends requests to the API.
type client struct {
	base  string
	token string
	http  *http.Client
}

func newClient(get func(string) string) (*client, error) {
	base := strings.TrimRight(get(urlEnv), "/")
	if base == "" {
		base = defaultURL
	}

	if err := checkURL(base); err != nil {
		return nil, err
	}

	token := strings.TrimSpace(get(tokenEnv))

	if path := get(tokenFileEnv); token == "" && path != "" {
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil, &task.Error{
				Message: "the token file is not readable: " + err.Error(),
				Hint:    "Make sure that " + tokenFileEnv + " names a file with the token",
			}
		}

		token = string(bytes.TrimSpace(raw))
	}

	if token == "" {
		return nil, &task.Error{
			Message: "there is no token",
			Hint:    "Set " + tokenEnv + " to the token, or " + tokenFileEnv + " to a file that has it",
		}
	}

	return &client{base: base, token: token, http: &http.Client{Timeout: timeout}}, nil
}

// checkURL keeps the token off a connection that others can read.
func checkURL(base string) error {
	u, err := url.Parse(base)
	if err != nil || u.Host == "" {
		return &task.Error{
			Message: urlEnv + " is not a URL",
			Hint:    "Use a value such as " + defaultURL,
		}
	}

	host := u.Hostname()
	ip := net.ParseIP(host)
	local := host == "localhost" || (ip != nil && ip.IsLoopback())

	if u.Scheme != "https" && (u.Scheme != "http" || !local) {
		return &task.Error{
			Message: urlEnv + " must start with https://",
			Hint:    "Use a value such as " + defaultURL + ". Only localhost can use http://",
		}
	}

	return nil
}

// do sends one request and returns the JSON of the answer.
func (c *client) do(
	ctx context.Context,
	method, path string,
	q url.Values,
	body any,
) ([]byte, error) {
	var payload io.Reader

	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("write the request: %w", err)
		}

		payload = bytes.NewReader(raw)
	}

	target := c.base + path
	if len(q) > 0 {
		target += "?" + q.Encode()
	}

	req, err := http.NewRequestWithContext(ctx, method, target, payload)
	if err != nil {
		return nil, fmt.Errorf("make the request: %w", err)
	}

	req.Header.Set("Authorization", "Bearer "+c.token)

	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, &task.Error{
			Message: "no answer from " + c.base + ": " + cause(err),
			Hint:    "Check " + urlEnv + " and the network, then try again",
		}
	}

	defer func() { _ = resp.Body.Close() }()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxAnswer))
	if err != nil {
		return nil, fmt.Errorf("read the answer: %w", err)
	}

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, answerError(resp.StatusCode, raw)
	}

	if !json.Valid(raw) {
		return nil, &task.Error{
			Message: c.base + " did not answer with JSON",
			Hint:    "Make sure that " + urlEnv + " is the address of the tasks service",
		}
	}

	return raw, nil
}

// cause leaves out the URL that url.Error repeats.
func cause(err error) string {
	if u, ok := errors.AsType[*url.Error](err); ok {
		return u.Err.Error()
	}

	return err.Error()
}

func answerError(status int, raw []byte) error {
	var e task.Error
	if err := json.Unmarshal(raw, &e); err == nil && e.Message != "" {
		return &e
	}

	return &task.Error{
		Message: fmt.Sprintf("the server answered %d %s", status, http.StatusText(status)),
		Hint:    "Wait a minute, then try again",
	}
}
