package auth

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

var testSecret = []byte("test-secret-that-is-at-least-32-bytes")

func TestCreateAndVerifyRoundTrip(t *testing.T) {
	tok, err := CreateToken(42, testSecret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	id, err := VerifyToken(tok, testSecret)
	if err != nil {
		t.Fatal(err)
	}
	if id != 42 {
		t.Fatalf("user id = %d, want 42", id)
	}
}

func TestTokenClaims(t *testing.T) {
	tok, err := CreateToken(42, testSecret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	var claims jwt.RegisteredClaims
	if _, err := jwt.ParseWithClaims(tok, &claims, func(*jwt.Token) (any, error) { return testSecret, nil }); err != nil {
		t.Fatal(err)
	}
	if claims.Subject != "42" {
		t.Fatalf("sub = %q, want \"42\"", claims.Subject)
	}
	if claims.IssuedAt == nil || claims.ExpiresAt == nil {
		t.Fatalf("iat and exp must be set: %+v", claims)
	}
	if got := claims.ExpiresAt.Sub(claims.IssuedAt.Time); got != time.Hour {
		t.Fatalf("lifetime = %v, want 1h", got)
	}
}

func sign(t *testing.T, method jwt.SigningMethod, claims jwt.Claims, key any) string {
	t.Helper()
	tok, err := jwt.NewWithClaims(method, claims).SignedString(key)
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

func TestVerifyRejects(t *testing.T) {
	valid, err := CreateToken(42, testSecret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	expired, err := CreateToken(42, testSecret, -time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(valid, ".")
	forged := sign(t, jwt.SigningMethodHS256, jwt.RegisteredClaims{Subject: "1", ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour))}, testSecret)
	tampered := parts[0] + "." + strings.Split(forged, ".")[1] + "." + parts[2]
	future := jwt.NewNumericDate(time.Now().Add(time.Hour))

	tests := []struct {
		name  string
		token string
	}{
		{"empty string", ""},
		{"garbage", "not-a-jwt"},
		{"wrong secret", sign(t, jwt.SigningMethodHS256, jwt.RegisteredClaims{Subject: "42", ExpiresAt: future}, []byte("some-other-secret"))},
		{"expired", expired},
		{"payload swapped after signing", tampered},
		{"different algorithm", sign(t, jwt.SigningMethodHS512, jwt.RegisteredClaims{Subject: "42", ExpiresAt: future}, testSecret)},
		{"alg none", sign(t, jwt.SigningMethodNone, jwt.RegisteredClaims{Subject: "42", ExpiresAt: future}, jwt.UnsafeAllowNoneSignatureType)},
		{"no expiry", sign(t, jwt.SigningMethodHS256, jwt.RegisteredClaims{Subject: "42"}, testSecret)},
		{"subject not a number", sign(t, jwt.SigningMethodHS256, jwt.RegisteredClaims{Subject: "alice", ExpiresAt: future}, testSecret)},
		{"subject zero", sign(t, jwt.SigningMethodHS256, jwt.RegisteredClaims{Subject: "0", ExpiresAt: future}, testSecret)},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			id, err := VerifyToken(tc.token, testSecret)
			if !errors.Is(err, ErrInvalidToken) {
				t.Fatalf("err = %v, want ErrInvalidToken", err)
			}
			if id != 0 {
				t.Fatalf("id = %d, want 0 on failure", id)
			}
		})
	}
}

func TestEmptySecretIsRejected(t *testing.T) {
	if _, err := CreateToken(42, nil, time.Hour); err == nil {
		t.Fatal("CreateToken with an empty secret must fail")
	}
	tok, err := CreateToken(42, testSecret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyToken(tok, nil); err == nil {
		t.Fatal("VerifyToken with an empty secret must fail")
	}
}
