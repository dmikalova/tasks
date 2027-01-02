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
	DatabaseKey = "DATABASE_URL_TRANSACTION"
	DatabaseEnv = "TASKS_DATABASE_URL"
	// AccountDataCallersEnv lists the service account emails that may call the
	// account data endpoints: the login service. Empty turns every call away.
	AccountDataCallersEnv = "ACCOUNT_DATA_CALLERS"
)

// Config is the settings of the server.
type Config struct {
	DatabaseURL string
	// AccountDataCallers are the service accounts that may export and delete
	// the data of an account.
	AccountDataCallers []string
	Port               string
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
		DatabaseURL:        get(DatabaseKey, DatabaseEnv),
		AccountDataCallers: callers(os.Getenv(AccountDataCallersEnv)),
		Port:               os.Getenv("PORT"),
	}
	if c.Port == "" {
		c.Port = "8080"
	}

	return c, c.validate()
}

// callers splits a comma separated list of emails.
func callers(list string) []string {
	var out []string

	for s := range strings.SplitSeq(list, ",") {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, strings.ToLower(s))
		}
	}

	return out
}

func (c Config) validate() error {
	if c.DatabaseURL == "" {
		return fmt.Errorf("no database: set %s in the secret, or %s", DatabaseKey, DatabaseEnv)
	}

	return nil
}
