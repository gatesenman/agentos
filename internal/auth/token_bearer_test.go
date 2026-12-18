package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestTokenFromRequestBearerIsCaseInsensitive(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/x", nil)
	req.Header.Set("Authorization", "bearer secret-token")
	if got := TokenFromRequest(req); got != "secret-token" {
		t.Fatalf("got %q", got)
	}
	req.Header.Set("Authorization", "BEARER secret-token")
	if got := TokenFromRequest(req); got != "secret-token" {
		t.Fatalf("got %q", got)
	}
}
