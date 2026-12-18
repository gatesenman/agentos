package auth

import (
	"net/http"
	"testing"
)

func TestCheckOriginRejectsUserinfo(t *testing.T) {
	r := &http.Request{Header: http.Header{"Origin": {"http://evil@localhost:7800"}}, Host: "localhost:7800"}
	if CheckOrigin(r) {
		t.Fatal("origin with userinfo must not pass as same-host")
	}
}

func TestCheckOriginAllowsPlainSameOrigin(t *testing.T) {
	r := &http.Request{Header: http.Header{"Origin": {"http://localhost:7800"}}, Host: "localhost:7800"}
	if !CheckOrigin(r) {
		t.Fatal("plain same-origin should be allowed")
	}
}
