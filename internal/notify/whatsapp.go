package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Sender sends outbound WhatsApp notifications via SaaS HTTP gateway.
type Sender interface {
	Send(ctx context.Context, phoneE164, message string) error
}

// FonnteClient implements Sender against Fonnte-compatible HTTP APIs.
type FonnteClient struct {
	BaseURL    string
	Token      string
	HTTPClient *http.Client
}

// NewFonnteClient builds a lightweight WA SaaS HTTP client with a 5s timeout.
func NewFonnteClient(baseURL, token string) *FonnteClient {
	if baseURL == "" {
		baseURL = "https://api.fonnte.com"
	}
	return &FonnteClient{
		BaseURL: strings.TrimRight(baseURL, "/"),
		Token:   token,
		HTTPClient: &http.Client{
			Timeout: 5 * time.Second,
		},
	}
}

// Send dispatches a single WhatsApp message to phoneE164.
func (c *FonnteClient) Send(ctx context.Context, phoneE164, message string) error {
	if c.Token == "" {
		return errors.New("wa api token not configured")
	}
	if phoneE164 == "" || message == "" {
		return errors.New("phone and message are required")
	}

	body, err := json.Marshal(map[string]string{
		"target":  phoneE164,
		"message": message,
	})
	if err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/send", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", c.Token)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
		return fmt.Errorf("wa gateway status %d: %s", resp.StatusCode, string(raw))
	}
	return nil
}

// RenderTemplate formats Indonesian customer notification text from outbox payload JSON.
func RenderTemplate(templateKey, payloadJSON string) (phone string, message string, err error) {
	var p struct {
		CustomerName  string `json:"customer_name"`
		PhoneE164     string `json:"phone_e164"`
		InvoiceNumber string `json:"invoice_number"`
		Amount        int64  `json:"amount"`
		DueDate       string `json:"due_date"`
		PaymentURL    string `json:"payment_url"`
	}
	if err := json.Unmarshal([]byte(payloadJSON), &p); err != nil {
		return "", "", fmt.Errorf("decode notification payload: %w", err)
	}
	if p.PhoneE164 == "" {
		return "", "", errors.New("missing phone_e164 in payload")
	}

	name := p.CustomerName
	if name == "" {
		name = "Pelanggan"
	}

	switch templateKey {
	case "PAYMENT_RECEIPT":
		return p.PhoneE164, fmt.Sprintf("Halo %s, pembayaran tagihan %s sebesar Rp %d telah kami terima. Layanan Anda aktif kembali. Terima kasih.", name, p.InvoiceNumber, p.Amount), nil
	case "INVOICE_ISSUED":
		msg := fmt.Sprintf("Halo %s, tagihan internet %s sebesar Rp %d telah terbit (jatuh tempo %s).", name, p.InvoiceNumber, p.Amount, p.DueDate)
		if p.PaymentURL != "" {
			msg += " Bayar via: " + p.PaymentURL
		}
		return p.PhoneE164, msg, nil
	case "REMINDER_H3":
		return p.PhoneE164, fmt.Sprintf("Pengingat untuk %s: tagihan %s sebesar Rp %d jatuh tempo pada %s. Mohon selesaikan pembayaran tepat waktu.", name, p.InvoiceNumber, p.Amount, p.DueDate), nil
	case "ISOLATION_NOTICE":
		return p.PhoneE164, fmt.Sprintf("Halo %s, layanan internet Anda sementara diisolir karena keterlambatan pembayaran. Layanan otomatis aktif setelah tagihan dilunasi.", name), nil
	default:
		return p.PhoneE164, fmt.Sprintf("Pemberitahuan layanan untuk %s (%s).", name, templateKey), nil
	}
}
