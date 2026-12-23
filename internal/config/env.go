package config

import (
	"errors"
	"fmt"
	"os"

	"github.com/joho/godotenv"
)

// DefaultEnvFiles are loaded in order; later files override earlier ones for
// variables that are not already present in the process environment.
var DefaultEnvFiles = []string{".env", ".env.local"}

// LoadEnv reads .env then .env.local (unless explicit files are given) and
// applies values to the process environment with the precedence:
//
//	.env < .env.local < real process environment
//
// Missing files are ignored. Parse errors are returned. Existing process
// variables are never overwritten, so a real export always wins.
//
// Call this once from main/CLI entry before resolving runtime configuration;
// library packages and tests must not rely on ambient .env files.
func LoadEnv(files ...string) error {
	if len(files) == 0 {
		files = DefaultEnvFiles
	}

	existing := make([]string, 0, len(files))
	for _, file := range files {
		if _, err := os.Stat(file); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return fmt.Errorf("stat env file %s: %w", file, err)
		}
		existing = append(existing, file)
	}

	if len(existing) == 0 {
		return nil
	}

	values, err := godotenv.Read(existing...)
	if err != nil {
		return fmt.Errorf("read env files: %w", err)
	}

	for key, value := range values {
		if _, ok := os.LookupEnv(key); ok {
			continue
		}
		if err := os.Setenv(key, value); err != nil {
			return fmt.Errorf("set env %s: %w", key, err)
		}
	}

	return nil
}
