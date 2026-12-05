package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/0xironclad/scribe/internal/auth"
)

var jwtTestSecret = []byte("middleware-test-secret-32-bytes-long")

func mustToken(t *testing.T, userID int64, secret []byte, ttl time.Duration) string {
	t.Helper()
	tok, err := auth.CreateToken(userID, secret, ttl)
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

func TestJWTAuth(t *testing.T) {
	valid := mustToken(t, 7, jwtTestSecret, time.Hour)

	tests := []struct {
		name       string
		header     string
		wantStatus int
		wantUser   int64
		wantMsg    string
	}{
		{"valid token", "Bearer " + valid, http.StatusOK, 7, ""},
		{"scheme is case-insensitive", "bearer " + valid, http.StatusOK, 7, ""},
		{"no header", "", http.StatusUnauthorized, 0, "missing bearer token"},
		{"short header does not panic", "abc", http.StatusUnauthorized, 0, "missing bearer token"},
		{"wrong scheme", "Basic " + valid, http.StatusUnauthorized, 0, "missing bearer token"},
		{"bearer without token", "Bearer ", http.StatusUnauthorized, 0, "missing bearer token"},
		{"token without scheme", valid, http.StatusUnauthorized, 0, "missing bearer token"},
		{"garbage token", "Bearer not-a-jwt", http.StatusUnauthorized, 0, "invalid or expired token"},
		{"expired token", "Bearer " + mustToken(t, 7, jwtTestSecret, -time.Minute), http.StatusUnauthorized, 0, "invalid or expired token"},
		{"signed with another secret", "Bearer " + mustToken(t, 7, []byte("another-secret-also-32-bytes-long!"), time.Hour), http.StatusUnauthorized, 0, "invalid or expired token"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var gotUser int64
			called := false
			next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				called = true
				gotUser, _ = userIDFromContext(r.Context())
			})

			req := httptest.NewRequest("GET", "/notes", nil)
			if tc.header != "" {
				req.Header.Set("Authorization", tc.header)
			}
			rec := httptest.NewRecorder()
			jwtAuth(jwtTestSecret)(next).ServeHTTP(rec, req)

			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tc.wantStatus)
			}
			if tc.wantStatus == http.StatusOK {
				if !called || gotUser != tc.wantUser {
					t.Fatalf("next called=%v with user %d, want user %d", called, gotUser, tc.wantUser)
				}
				return
			}
			if called {
				t.Fatal("next handler must not run for a rejected request")
			}
			if got := errorCode(t, rec); got != "unauthorized" {
				t.Fatalf("error code = %q, want unauthorized", got)
			}
			if !strings.Contains(rec.Body.String(), tc.wantMsg) {
				t.Fatalf("body = %q, want message %q", rec.Body.String(), tc.wantMsg)
			}
			if rec.Header().Get("WWW-Authenticate") != "Bearer" {
				t.Fatalf("missing WWW-Authenticate header")
			}
		})
	}
}

func TestJWTAuthThroughRoutes(t *testing.T) {
	repo := newFakeRepo()
	h := newServer(repo, nil).routes(jwtAuth(jwtTestSecret))

	req := httptest.NewRequest("POST", "/notes", strings.NewReader(`{"title":"from a token"}`))
	req.Header.Set("Authorization", "Bearer "+mustToken(t, strangerID, jwtTestSecret, time.Hour))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201 (body %q)", rec.Code, rec.Body.String())
	}
	if n := decodeNote(t, rec); repo.notes[n.ID].UserID != strangerID {
		t.Fatalf("note owner = %d, want the token's user %d", repo.notes[n.ID].UserID, strangerID)
	}

	rec = do(h, "GET", "/notes/1", "")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("no token: status = %d, want 401", rec.Code)
	}

	if rec := do(h, "GET", "/healthz", ""); rec.Code != http.StatusOK {
		t.Fatalf("healthz must stay public, got %d", rec.Code)
	}
}
