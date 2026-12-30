package proauth

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestLocalAccessRequiresDirectSameOriginLoopback(t *testing.T) {
	const origin = "http://127.0.0.1:38181"
	service := &Service{localAccess: &localAccess{
		port: "38181", token: "synthetic-local-token",
		principal: Principal{Scopes: []string{"pro:admin"}, AuthMethod: LocalAccessMethod},
	}}

	tests := []struct {
		name string
		edit func(*http.Request)
		want bool
	}{
		{"direct", func(*http.Request) {}, true},
		{"remote peer", func(r *http.Request) { r.RemoteAddr = "192.0.2.2:12345" }, false},
		{"different listener", func(r *http.Request) {
			*r = *r.WithContext(context.WithValue(r.Context(), http.LocalAddrContextKey, &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 38182}))
		}, false},
		{"rebound host", func(r *http.Request) { r.Host = "example.test:38181" }, false},
		{"cross origin", func(r *http.Request) { r.Header.Set("Origin", "https://example.test") }, false},
		{"cross site", func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") }, false},
		{"forwarded", func(r *http.Request) { r.Header.Set("X-Forwarded-For", "192.0.2.2") }, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodPost, origin+"/api/pro/auth/local-access", nil)
			r.RemoteAddr = "127.0.0.1:12345"
			r.Header.Set("Origin", origin)
			r = r.WithContext(context.WithValue(r.Context(), http.LocalAddrContextKey, &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 38181}))
			tt.edit(r)
			if got := service.LocalAccessToken(r) != ""; got != tt.want {
				t.Errorf("local token issued = %t, want %t", got, tt.want)
			}
			r.Header.Set("Authorization", "Bearer "+service.localAccess.token)
			if _, err := service.authenticateRequest(r); (err == nil) != tt.want {
				t.Errorf("local token authentication error = %v, want access %t", err, tt.want)
			}
		})
	}
}
