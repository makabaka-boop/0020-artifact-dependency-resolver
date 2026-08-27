// Package config provides environment-driven configuration loading.
package config

import (
	"fmt"
	"os"
	"strconv"
	"time"
)

// Config holds all runtime configuration for the service.
type Config struct {
	Port              int
	DBURL             string
	StorageDir        string
	MaxUploadMB       int64
	RetentionInterval time.Duration
}

// Load reads configuration from environment variables with sane defaults.
func Load() (Config, error) {
	cfg := Config{
		Port:              8080,
		DBURL:             envOr("DATABASE_URL", "postgres://artifact:artifact@localhost:5432/artifact?sslmode=disable"),
		StorageDir:        envOr("STORAGE_DIR", "./data"),
		MaxUploadMB:       64,
		RetentionInterval: 24 * time.Hour,
	}

	if p := os.Getenv("PORT"); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil || n <= 0 {
			return cfg, fmt.Errorf("invalid PORT %q", p)
		}
		cfg.Port = n
	}
	if m := os.Getenv("MAX_UPLOAD_MB"); m != "" {
		n, err := strconv.ParseInt(m, 10, 64)
		if err != nil || n <= 0 {
			return cfg, fmt.Errorf("invalid MAX_UPLOAD_MB %q", m)
		}
		cfg.MaxUploadMB = n
	}
	if ri := os.Getenv("RETENTION_INTERVAL"); ri != "" {
		d, err := time.ParseDuration(ri)
		if err != nil || d < 0 {
			return cfg, fmt.Errorf("invalid RETENTION_INTERVAL %q", ri)
		}
		cfg.RetentionInterval = d
	}
	return cfg, nil
}

// Validate performs semantic checks on the loaded configuration.
func (c Config) Validate() error {
	if c.DBURL == "" {
		return fmt.Errorf("DATABASE_URL must not be empty")
	}
	if c.StorageDir == "" {
		return fmt.Errorf("STORAGE_DIR must not be empty")
	}
	if c.Port <= 0 || c.Port > 65535 {
		return fmt.Errorf("PORT %d out of range", c.Port)
	}
	if c.MaxUploadMB <= 0 {
		return fmt.Errorf("MAX_UPLOAD_MB must be positive")
	}
	return nil
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
