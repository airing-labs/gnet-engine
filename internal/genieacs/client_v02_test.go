package genieacs

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Tes 11: error response body is never included in the returned error.
func TestV02ErrorBodyNotIncluded(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte("detail rahasia perangkat acspass"))
	}))
	defer srv.Close()
	client := NewClient()
	client.Egress = testEgress()
	client.CacheTTL = 0
	ep := Endpoint{ID: "acs1", BaseURL: srv.URL, Secret: "acsuser:acspass"}
	if _, err := client.GetCPEByPPPoE(context.Background(), ep, "budi@example.net"); err == nil ||
		strings.Contains(err.Error(), "detail rahasia") || strings.Contains(err.Error(), "acspass") {
		t.Fatalf("galat CPE bocor badan respons: %v", err)
	}
	if err := client.RebootCPE(context.Background(), ep, "dev1"); err == nil ||
		strings.Contains(err.Error(), "detail rahasia") || strings.Contains(err.Error(), "acspass") {
		t.Fatalf("galat reboot bocor badan respons: %v", err)
	}
}
