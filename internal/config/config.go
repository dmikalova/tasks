// Package config reads the settings of the server.
//
// The cloud-run-app module mounts every secret as one JSON object at
// /secrets/config.json. An environment variable wins over it, for local work.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
)

// DefaultSecretsPath is where the cloud-run-app module mounts the secret.
const DefaultSecretsPath = "/secrets/config.json"

// The keys of the secret, and the environment variables that win over them.
const (
	DatabaseKey   = "DATABASE_URL_TRANSACTION"
	DatabaseEnv   = "TASKS_DATABASE_URL"
	AgentTokenKey = "TASKS_AGENT_TOKEN"
	OwnerTokenKey = "TASKS_OWNER_TOKEN"
)

// minToken is the shortest token that the server takes.
const minToken = 24

// Config is the settings of the server.
type Config struct {
	DatabaseURL string
	AgentToken  string
	OwnerToken  string
	Port        string
}

// Load reads the secret at path and the environment. Without the file, every
// value comes from the environment. An error never shows a value.
func Load(path string) (Config, error) {
	secrets := map[string]any{}

	raw, err := os.ReadFile(path)

	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return Config{}, fmt.Errorf("read the secrets file: %w", err)
	default:
		if err := json.Unmarshal(raw, &secrets); err != nil {
			return Config{}, errors.New("the secrets file is not a JSON object")
		}
	}

	get := func(key, env string) string {
		if v := strings.TrimSpace(os.Getenv(env)); v != "" {
			return v
		}

		v, _ := secrets[key].(string)

		return strings.TrimSpace(v)
	}

	c := Config{
		DatabaseURL: get(DatabaseKey, DatabaseEnv),
		AgentToken:  get(AgentTokenKey, AgentTokenKey),
		OwnerToken:  get(OwnerTokenKey, OwnerTokenKey),
		Port:        os.Getenv("PORT"),
	}
	if c.Port == "" {
		c.Port = "8080"
	}

	return c, c.validate()
}

func (c Config) validate() error {
	var errs []error

	if c.DatabaseURL == "" {
		errs = append(
			errs,
			fmt.Errorf("no database: set %s in the secret, or %s", DatabaseKey, DatabaseEnv),
		)
	}

	for _, t := range []struct{ name, value string }{
		{AgentTokenKey, c.AgentToken},
		{OwnerTokenKey, c.OwnerToken},
	} {
		if len(t.value) < minToken {
			errs = append(errs, fmt.Errorf("%s must have %d characters or more", t.name, minToken))
		}
	}

	if c.AgentToken != "" && c.AgentToken == c.OwnerToken {
		errs = append(errs, errors.New("the two tokens must be different"))
	}

	return errors.Join(errs...)
}
