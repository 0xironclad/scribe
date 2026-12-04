package main

import (
	"strings"
	"testing"
	"time"
)

func TestLoadConfig(t *testing.T) {
	base := map[string]string{"DATABASE_URL": "postgres://u:s3cret@localhost/scribe", "STUB_USER_ID": "3"}
	with := func(k, v string) map[string]string {
		env := map[string]string{}
		for key, val := range base {
			env[key] = val
		}
		env[k] = v
		return env
	}

	tests := []struct {
		name    string
		env     map[string]string
		wantErr string
		want    config
	}{
		{"defaults", base, "", config{base["DATABASE_URL"], "8080", 3, "text", 10 * time.Second}},
		{"port", with("PORT", "9090"), "", config{base["DATABASE_URL"], "9090", 3, "text", 10 * time.Second}},
		{"json logs", with("LOG_FORMAT", "json"), "", config{base["DATABASE_URL"], "8080", 3, "json", 10 * time.Second}},
		{"timeout", with("SHUTDOWN_TIMEOUT", "30s"), "", config{base["DATABASE_URL"], "8080", 3, "text", 30 * time.Second}},
		{"missing database url", with("DATABASE_URL", ""), "DATABASE_URL", config{}},
		{"missing stub user", with("STUB_USER_ID", ""), "STUB_USER_ID", config{}},
		{"bad stub user", with("STUB_USER_ID", "abc"), "STUB_USER_ID", config{}},
		{"bad port", with("PORT", "70000"), "PORT", config{}},
		{"bad log format", with("LOG_FORMAT", "xml"), "LOG_FORMAT", config{}},
		{"bad timeout", with("SHUTDOWN_TIMEOUT", "10"), "SHUTDOWN_TIMEOUT", config{}},
		{"all problems reported together", map[string]string{"PORT": "x"}, "STUB_USER_ID", config{}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := loadConfig(func(k string) string { return tc.env[k] })
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("error = %v, want it to mention %s", err, tc.wantErr)
				}
				if strings.Contains(err.Error(), "s3cret") {
					t.Fatalf("error leaks the database password: %v", err)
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
