package notify

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestFonnteClientAndTemplates(t *testing.T) {
	var gotAuth, gotTarget, gotMsg string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/send" || r.Method != http.MethodPost {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		gotAuth = r.Header.Get("Authorization")
		var body struct {
			Target  string `json:"target"`
			Message string `json:"message"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		gotTarget = body.Target
		gotMsg = body.Message
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":true}`))
	}))
	defer srv.Close()

	phone, msg, err := RenderTemplate("PAYMENT_RECEIPT", `{"customer_name":"Siti","phone_e164":"628123456789","invoice_number":"INV-202611-01","amount":222000}`)
	if err != nil {
		t.Fatalf("RenderTemplate: %v", err)
	}

	client := NewFonnteClient(srv.URL, "secret-wa-token")
	if err := client.Send(context.Background(), phone, msg); err != nil {
		t.Fatalf("Send failed: %v", err)
	}
	if gotAuth != "secret-wa-token" || gotTarget != "628123456789" || !strings.Contains(gotMsg, "Rp 222000") {
		t.Fatalf("unexpected request: auth=%q target=%q msg=%q", gotAuth, gotTarget, gotMsg)
	}

	// Verify 500 error handling.
	errSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("upstream down"))
	}))
	defer errSrv.Close()

	errClient := NewFonnteClient(errSrv.URL, "secret-wa-token")
	if err := errClient.Send(context.Background(), phone, msg); err == nil {
		t.Fatalf("expected error on HTTP 500")
	}
}
