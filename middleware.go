package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"strconv"
)

type contextKey string

const userIDKey contextKey = "userID"

func stubUserIDFromEnv() (int64, error) {
	raw := os.Getenv("STUB_USER_ID")
	if raw == "" {
		return 0, errors.New("STUB_USER_ID is not set")
	}
	return strconv.ParseInt(raw, 10, 64)
}

func stubAuth(userID int64) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := context.WithValue(r.Context(), userIDKey, userID)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

func userIDFromContext(ctx context.Context) (int64, bool) {
	id, ok := ctx.Value(userIDKey).(int64)
	return id, ok
}
