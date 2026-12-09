package config

import (
	"fmt"
	"os"
	"strconv"
)

type Config struct {
	Port         string
	Environment  string
	DatabaseURL  string
	AIServiceURL string
}

func Load() (*Config, error) {
	cfg := &Config{
		Port:         getEnv("PORT", "8080"),
		Environment:  getEnv("APP_ENV", "development"),
		DatabaseURL:  os.Getenv("DATABASE_URL"),
		AIServiceURL: getEnv("AI_SERVICE_URL", "http://127.0.0.1:8000"),
	}

	// Validate the server port.
	port, err := strconv.Atoi(cfg.Port)

	if err != nil || port < 1 || port > 65535 {
		return nil, fmt.Errorf("invalid PORT: %q", cfg.Port)
	}

	// Validate the application environment.
	switch cfg.Environment {
	case "development", "production", "test":
	default:
		return nil, fmt.Errorf(
			"invalid APP_ENV: %q",
			cfg.Environment,
		)
	}

	return cfg, nil
}

func getEnv(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}

	return fallback
}
