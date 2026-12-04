package main

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strconv"
	"time"
)

type config struct {
	DatabaseURL     string
	Port            string
	StubUserID      int64
	LogFormat       string
	ShutdownTimeout time.Duration
}

func loadConfig(getenv func(string) string) (config, error) {
	cfg := config{
		DatabaseURL:     getenv("DATABASE_URL"),
		Port:            "8080",
		LogFormat:       "text",
		ShutdownTimeout: 10 * time.Second,
	}
	var errs []error

	if cfg.DatabaseURL == "" {
		errs = append(errs, errors.New("DATABASE_URL is not set"))
	}

	if v := getenv("STUB_USER_ID"); v == "" {
		errs = append(errs, errors.New("STUB_USER_ID is not set"))
	} else if id, err := strconv.ParseInt(v, 10, 64); err != nil || id < 1 {
		errs = append(errs, fmt.Errorf("STUB_USER_ID must be a positive number, got %q", v))
	} else {
		cfg.StubUserID = id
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
