package config

import (
	"errors"
	"fmt"
	"os"

	"github.com/joho/godotenv"
)

// LoadEnvFile loads path into the environment without overriding existing variables
func LoadEnvFile(path string) error {
	if _, err := os.Stat(path); err != nil {
		// @info - A missing file is normal: production sets real environment variables
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("stat %s: %w", path, err)
	}

	if err := godotenv.Load(path); err != nil {
		return fmt.Errorf("load %s: %w", path, err)
	}

	return nil
}
