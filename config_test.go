package main

import (
	"strings"
	"testing"
	"time"
)

func TestLoadConfig(t *testing.T) {
	const secret = "a-test-jwt-secret-that-is-32-bytes!!"
	base := map[string]string{"DATABASE_URL": "postgres://u:s3cret@localhost/scribe", "JWT_SECRET_KEY": secret}
	with := func(k, v string) map[string]string {
		env := map[string]string{}
		for key, val := range base {
			env[key] = val
		}
		env[k] = v
		return env
	}
	want := func(edit func(*config)) config {
		c := config{DatabaseURL: base["DATABASE_URL"], Port: "8080", LogFormat: "text", ShutdownTimeout: 10 * time.Second, JWTSecret: secret}
		if edit != nil {
			edit(&c)
		}
		return c
	}

	tests := []struct {
		name     string
		env      map[string]string
		wantErrs []string
		want     config
	}{
		{"defaults", base, nil, want(nil)},
		{"port", with("PORT", "9090"), nil, want(func(c *config) { c.Port = "9090" })},
		{"json logs", with("LOG_FORMAT", "json"), nil, want(func(c *config) { c.LogFormat = "json" })},
		{"timeout", with("SHUTDOWN_TIMEOUT", "30s"), nil, want(func(c *config) { c.ShutdownTimeout = 30 * time.Second })},
		{"missing database url", with("DATABASE_URL", ""), []string{"DATABASE_URL"}, config{}},
		{"missing jwt secret", with("JWT_SECRET_KEY", ""), []string{"JWT_SECRET_KEY is not set"}, config{}},
		{"short jwt secret", with("JWT_SECRET_KEY", "too-short"), []string{"JWT_SECRET_KEY must be at least 32 bytes"}, config{}},
		{"bad port", with("PORT", "70000"), []string{"PORT"}, config{}},
		{"bad log format", with("LOG_FORMAT", "xml"), []string{"LOG_FORMAT"}, config{}},
		{"bad timeout", with("SHUTDOWN_TIMEOUT", "10"), []string{"SHUTDOWN_TIMEOUT"}, config{}},
		{"all problems reported together", map[string]string{"PORT": "x"}, []string{"DATABASE_URL", "JWT_SECRET_KEY", "PORT"}, config{}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := loadConfig(func(k string) string { return tc.env[k] })
			if len(tc.wantErrs) > 0 {
				if err == nil {
					t.Fatalf("expected an error mentioning %v", tc.wantErrs)
				}
				for _, w := range tc.wantErrs {
					if !strings.Contains(err.Error(), w) {
						t.Fatalf("error = %v, want it to mention %q", err, w)
					}
				}
				for _, leak := range []string{"s3cret", secret, "too-short"} {
					if strings.Contains(err.Error(), leak) {
						t.Fatalf("error leaks a secret value: %v", err)
					}
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Fatalf("config = %+v, want %+v", got, tc.want)
			}
		})
	}
}
