package main

import (
	"net/http"
	"strings"
	"testing"
)

func TestScalarDocsArePublic(t *testing.T) {
	_, h := newTestServer()

	docs := do(h, http.MethodGet, "/docs", "")
	if docs.Code != http.StatusOK {
		t.Fatalf("/docs status = %d, want 200", docs.Code)
	}
	if got := docs.Header().Get("Content-Type"); got != "text/html; charset=utf-8" {
		t.Fatalf("/docs content type = %q", got)
	}
	for _, want := range []string{"@scalar/api-reference", "Scalar.createApiReference", "/openapi.yaml"} {
		if !strings.Contains(docs.Body.String(), want) {
			t.Errorf("/docs body does not contain %q", want)
		}
	}

	spec := do(h, http.MethodGet, "/openapi.yaml", "")
	if spec.Code != http.StatusOK {
		t.Fatalf("/openapi.yaml status = %d, want 200", spec.Code)
	}
	if got := spec.Header().Get("Content-Type"); got != "application/yaml; charset=utf-8" {
		t.Fatalf("/openapi.yaml content type = %q", got)
	}
	for _, want := range []string{"openapi: 3.1.0", "/notes/{id}:", "BearerAuth:", "ErrorResponse:"} {
		if !strings.Contains(spec.Body.String(), want) {
			t.Errorf("OpenAPI document does not contain %q", want)
		}
	}
}
