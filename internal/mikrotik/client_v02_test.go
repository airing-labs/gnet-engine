package mikrotik

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// Tes 11: error response body is never included in the returned error.
func TestV02ErrorBodyNotIncluded(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte("detail rahasia perangkat router-pass-1"))
	}))
	defer srv.Close()
	host, port := parseTestServerHostPort(t, srv.URL)
	client := &Client{Scheme: "http", HTTPClient: &http.Client{Timeout: 2 * time.Second}, Breaker: NewCircuitBreaker(3, time.Second)}
	err := client.Isolate(context.Background(),
		RouterTarget{ID: "r1", Host: host, APIPort: port, Username: "u", Password: "router-pass-1"},
		"budi@example.net", "ISOLIR")
	if err == nil {
		t.Fatal("expected error")
	}
	if strings.Contains(err.Error(), "detail rahasia") || strings.Contains(err.Error(), "router-pass-1") {
		t.Fatalf("badan respons galat bocor: %v", err)
	}
	if !strings.Contains(err.Error(), "401") {
		t.Fatalf("status harus tetap disebut: %v", err)
	}
}
