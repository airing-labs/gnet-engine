package mikrotik

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/airing-labs/valreta/internal/circuit"
	"github.com/airing-labs/valreta/internal/egress"
	"github.com/airing-labs/valreta/internal/secret"
)

// ErrCircuitOpen is returned immediately when a router's circuit breaker is open.
var ErrCircuitOpen = errors.New("mikrotik circuit breaker open")

// RouterTarget identifies a MikroTik router endpoint and credentials.
type RouterTarget struct {
	ID       string
	TenantID string
	Egress   *egress.Target
	Host     string
	APIPort  int
	Username string
	Password string
}

// Provisioner defines atomic PPPoE isolation/unisolation operations.
type Provisioner interface {
	Isolate(ctx context.Context, target RouterTarget, pppoeUser, isolirProfile string) error
	Unisolate(ctx context.Context, target RouterTarget, pppoeUser, normalProfile string) error
}

// CircuitBreaker aliases the shared per-target circuit breaker.
type CircuitBreaker = circuit.Breaker

// NewCircuitBreaker constructs a per-router circuit breaker.
func NewCircuitBreaker(threshold int, cooldown time.Duration) *CircuitBreaker {
	return circuit.NewBreaker(threshold, cooldown)
}

// Client calls MikroTik RouterOS v7 REST API with strict timeouts and per-router circuit breaking.
type Client struct {
	Scheme  string
	Timeout time.Duration
	Breaker *CircuitBreaker
	// Egress resolves the target when RouterTarget.Egress is nil.
	// Without either, operations fail closed with alamat_ditolak.
	Egress *egress.Config
}

// NewClient builds a MikroTik REST client with a 5-second timeout and circuit breaker.
func NewClient(scheme string) *Client {
	if scheme == "" {
		scheme = "https"
	}
	return &Client{Scheme: scheme, Breaker: NewCircuitBreaker(3, 30*time.Second)}
}

// Isolate moves a customer's PPPoE secret to isolirProfile and kicks any active session.
func (c *Client) Isolate(ctx context.Context, target RouterTarget, pppoeUser, isolirProfile string) error {
	if isolirProfile == "" {
		isolirProfile = "ISOLIR"
	}
	return c.applyProfileAndKick(ctx, target, pppoeUser, isolirProfile, false)
}

// Unisolate restores normalProfile, ensures secret is enabled, and kicks any active isolir session.
func (c *Client) Unisolate(ctx context.Context, target RouterTarget, pppoeUser, normalProfile string) error {
	return c.applyProfileAndKick(ctx, target, pppoeUser, normalProfile, true)
}

func (c *Client) applyProfileAndKick(ctx context.Context, target RouterTarget, pppoeUser, profile string, ensureEnabled bool) error {
	if !c.Breaker.Allow(target.ID) {
		return fmt.Errorf("%w: router %s", ErrCircuitOpen, target.ID)
	}

	err := c.execute(ctx, target, pppoeUser, profile, ensureEnabled)
	if err != nil {
		if !errors.Is(err, egress.ErrDenied) {
			c.Breaker.RecordFailure(target.ID)
		}
		return err
	}
	c.Breaker.RecordSuccess(target.ID)
	return nil
}

type rosRecord struct {
	ID string `json:".id"`
}

func (c *Client) execute(ctx context.Context, target RouterTarget, pppoeUser, profile string, ensureEnabled bool) error {
	tgt := target.Egress
	if tgt == nil {
		if c.Egress == nil {
			return egress.ErrDenied
		}
		resolved, err := c.Egress.Policy(target.TenantID).Resolve(ctx, target.Host,
			egress.Options{Plain: c.Scheme == "http", PlainKind: "mikrotik"})
		if err != nil {
			return err
		}
		tgt = resolved
	}
	defer tgt.Close()
	timeout := c.Timeout
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	httpClient := tgt.HTTPClient(timeout)
	host := target.Host
	if target.APIPort > 0 {
		host = net.JoinHostPort(host, fmt.Sprint(target.APIPort))
	} else if strings.Contains(host, ":") && !strings.HasPrefix(host, "[") {
		host = "[" + host + "]"
	}
	base := fmt.Sprintf("%s://%s/rest", c.Scheme, host)

	var secrets []rosRecord
	secretQuery := fmt.Sprintf("%s/ppp/secret?name=%s", base, url.QueryEscape(pppoeUser))
	if err := c.doJSON(ctx, httpClient, http.MethodGet, secretQuery, target, nil, &secrets); err != nil {
		return err
	}
	if len(secrets) == 0 || secrets[0].ID == "" {
		return fmt.Errorf("pppoe secret not found for %s", pppoeUser)
	}

	patchBody := map[string]string{"profile": profile}
	if ensureEnabled {
		patchBody["disabled"] = "false"
	}
	patchURL := fmt.Sprintf("%s/ppp/secret/%s", base, url.PathEscape(secrets[0].ID))
	if err := c.doJSON(ctx, httpClient, http.MethodPatch, patchURL, target, patchBody, nil); err != nil {
		return err
	}

	var actives []rosRecord
	activeQuery := fmt.Sprintf("%s/ppp/active?name=%s", base, url.QueryEscape(pppoeUser))
	if err := c.doJSON(ctx, httpClient, http.MethodGet, activeQuery, target, nil, &actives); err != nil {
		return err
	}
	for _, act := range actives {
		if act.ID == "" {
			continue
		}
		delURL := fmt.Sprintf("%s/ppp/active/%s", base, url.PathEscape(act.ID))
		if err := c.doJSON(ctx, httpClient, http.MethodDelete, delURL, target, nil, nil); err != nil {
			return err
		}
	}
	return nil
}

func (c *Client) doJSON(ctx context.Context, httpClient *http.Client, method, rawURL string, target RouterTarget, reqBody any, dst any) error {
	var bodyReader io.Reader
	if reqBody != nil {
		b, err := json.Marshal(reqBody)
		if err != nil {
			return err
		}
		bodyReader = bytes.NewReader(b)
	}

	req, err := http.NewRequestWithContext(ctx, method, rawURL, bodyReader)
	if err != nil {
		return errors.New(secret.Redact(err.Error(), target.Password))
	}
	req.SetBasicAuth(target.Username, target.Password)
	if reqBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := httpClient.Do(req)
	if err != nil {
		return egress.Sanitize(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		// The device response body is never stored or returned: it may
		// echo credentials. Only method and status code are reported.
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("routeros %s status %d", method, resp.StatusCode)
	}

	if dst != nil {
		return json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(dst)
	}
	return nil
}
