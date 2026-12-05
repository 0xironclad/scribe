package main

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strconv"
	"time"
)

const minJWTSecretBytes = 32

type config struct {
	DatabaseURL     string
	Port            string
	LogFormat       string
	ShutdownTimeout time.Duration
	JWTSecret       string
}

func loadConfig(getenv func(string) string) (config, error) {
	cfg := config{
		DatabaseURL:     getenv("DATABASE_URL"),
		Port:            "8080",
		LogFormat:       "text",
		ShutdownTimeout: 10 * time.Second,
		JWTSecret:       getenv("JWT_SECRET_KEY"),
	}
	var errs []error

	if cfg.DatabaseURL == "" {
		errs = append(errs, errors.New("DATABASE_URL is not set"))
	}

	if cfg.JWTSecret == "" {
		errs = append(errs, errors.New("JWT_SECRET_KEY is not set"))
	} else if len(cfg.JWTSecret) < minJWTSecretBytes {
		errs = append(errs, fmt.Errorf("JWT_SECRET_KEY must be at least %d bytes, got %d", minJWTSecretBytes, len(cfg.JWTSecret)))
	}

	if v := getenv("PORT"); v != "" {
		if n, err := strconv.Atoi(v); err != nil || n < 1 || n > 65535 {
			errs = append(errs, fmt.Errorf("PORT must be between 1 and 65535, got %q", v))
		} else {
			cfg.Port = v
		}
	}

	if v := getenv("LOG_FORMAT"); v != "" {
		if v != "text" && v != "json" {
			errs = append(errs, fmt.Errorf("LOG_FORMAT must be text or json, got %q", v))
		} else {
			cfg.LogFormat = v
		}
	}

	if v := getenv("SHUTDOWN_TIMEOUT"); v != "" {
		if d, err := time.ParseDuration(v); err != nil || d <= 0 {
			errs = append(errs, fmt.Errorf("SHUTDOWN_TIMEOUT must be a positive duration like 10s, got %q", v))
		} else {
			cfg.ShutdownTimeout = d
		}
	}

	return cfg, errors.Join(errs...)
}

func newLogger(w io.Writer, format string) *slog.Logger {
	if format == "json" {
		return slog.New(slog.NewJSONHandler(w, nil))
	}
	return slog.New(slog.NewTextHandler(w, nil))
}
