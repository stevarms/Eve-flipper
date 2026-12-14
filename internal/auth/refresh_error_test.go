package auth

import (
	"errors"
	"fmt"
	"testing"
)

func TestIsRevokedRefreshError(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"revoked", &TokenError{StatusCode: 400, Body: `{"error":"invalid_grant","error_description":"Invalid refresh token."}`}, true},
		{"wrapped revoked", fmt.Errorf("refresh: %w", &TokenError{StatusCode: 400, Body: `{"error":"invalid_grant"}`}), true},
		{"bad client config", &TokenError{StatusCode: 401, Body: `{"error":"invalid_client"}`}, false},
		{"sso down", &TokenError{StatusCode: 503, Body: "Service Unavailable"}, false},
		{"network", errors.New("token request: dial tcp: i/o timeout"), false},
	}
	for _, c := range cases {
		if got := isRevokedRefreshError(c.err); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}
