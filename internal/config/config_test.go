package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	agent = "agent-token-for-the-tests"
	owner = "owner-token-for-the-tests"
)

func write(t *testing.T, text string) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}

	return path
}

func noEnv(t *testing.T) {
	t.Helper()

	for _, env := range []string{DatabaseEnv, AgentTokenKey, OwnerTokenKey, "PORT"} {
		t.Setenv(env, "")
	}
}

const full = `{"DATABASE_URL_TRANSACTION":"postgres://secret","DATABASE_URL_SESSION":"x","CHECKS":[1],
	"TASKS_AGENT_TOKEN":"` + agent + `","TASKS_OWNER_TOKEN":"` + owner + `\n"}`

func TestLoad(t *testing.T) {
	noEnv(t)

	c, err := Load(write(t, full))
	if err != nil {
		t.Fatal(err)
	}

	if want := (Config{"postgres://secret", agent, owner, "8080"}); c != want {
		t.Errorf("the settings are %+v", c)
	}

	t.Setenv(DatabaseEnv, "postgres://local")

	if c, err := Load(write(t, full)); err != nil || c.DatabaseURL != "postgres://local" {
		t.Errorf("the environment does not win: %+v, %v", c, err)
	}
}

func TestLoadRefuses(t *testing.T) {
	noEnv(t)

	for name, tc := range map[string]struct{ secret, want string }{
		"nothing":     {`{}`, DatabaseKey},
		"no agent":    {strings.Replace(full, AgentTokenKey, "X", 1), AgentTokenKey},
		"no owner":    {strings.Replace(full, OwnerTokenKey, "X", 1), OwnerTokenKey},
		"short owner": {strings.Replace(full, owner, "secret", 1), OwnerTokenKey},
		"same tokens": {strings.Replace(full, owner, agent, 1), "different"},
		"not JSON":    {`secret`, "not a JSON object"},
	} {
		_, err := Load(write(t, tc.secret))
		if err == nil || !strings.Contains(err.Error(), tc.want) ||
			strings.Contains(err.Error(), "secret\"") {
			t.Errorf("%s: the error is %v", name, err)
		}
	}

	if _, err := Load(filepath.Join(t.TempDir(), "none")); err == nil {
		t.Error("the server starts without settings")
	}
}
