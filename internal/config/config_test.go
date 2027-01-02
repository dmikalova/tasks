package config

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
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

	for _, env := range []string{DatabaseEnv, AccountDataCallersEnv, "PORT"} {
		t.Setenv(env, "")
	}
}

const full = `{"DATABASE_URL_TRANSACTION":"postgres://secret","DATABASE_URL_SESSION":"x","CHECKS":[1]}`

func TestLoad(t *testing.T) {
	noEnv(t)

	c, err := Load(write(t, full))
	if err != nil {
		t.Fatal(err)
	}

	if c.DatabaseURL != "postgres://secret" || c.Port != "8080" || c.AccountDataCallers != nil {
		t.Errorf("the settings are %+v", c)
	}

	t.Setenv(DatabaseEnv, "postgres://local")
	t.Setenv(AccountDataCallersEnv, " a@x.test, ,b@x.test")

	c, err = Load(write(t, full))
	if err != nil || c.DatabaseURL != "postgres://local" {
		t.Errorf("the environment does not win: %+v, %v", c, err)
	}

	if !slices.Equal(c.AccountDataCallers, []string{"a@x.test", "b@x.test"}) {
		t.Errorf("the callers are %q", c.AccountDataCallers)
	}
}

func TestLoadRefuses(t *testing.T) {
	noEnv(t)

	for name, tc := range map[string]struct{ secret, want string }{
		"nothing":  {`{}`, DatabaseKey},
		"not JSON": {`secret`, "not a JSON object"},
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
