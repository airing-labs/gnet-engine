package genieacs

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/airing-labs/valreta/internal/circuit"
	"github.com/airing-labs/valreta/internal/egress"
	"github.com/airing-labs/valreta/internal/secret"
	"golang.org/x/sync/singleflight"
)

var (
	// ErrCircuitOpen is returned immediately when a GenieACS endpoint breaker is open.
	ErrCircuitOpen = errors.New("genieacs circuit breaker open")
	// ErrCPENotFound is returned when no device matches the PPPoE username.
	ErrCPENotFound = errors.New("cpe device not found")
)

const nbiProjection = "_id,_lastInform,_deviceId,VirtualParameters,InternetGatewayDevice.DeviceInfo.UpTime,InternetGatewayDevice.LANDevice.1.WLANConfiguration.1.SSID,Device.DeviceInfo.UpTime,Device.WiFi.SSID.1.SSID"

// Endpoint identifies a tenant's external GenieACS NBI server.
type Endpoint struct {
	ID       string
	TenantID string
	BaseURL  string
	Secret   string
	Egress   *egress.Target
}

// CPEStatus represents read-only TR-069/TR-181 telemetry returned to operators.
type CPEStatus struct {
	DeviceID      string   `json:"device_id"`
	PPPoEUsername string   `json:"pppoe_username"`
	SerialNumber  string   `json:"serial_number"`
	Model         string   `json:"model"`
	RxPowerDBM    *float64 `json:"rx_power_dbm"`
	TxPowerDBM    *float64 `json:"tx_power_dbm"`
	TemperatureC  *float64 `json:"temperature_c"`
	UptimeSec     int64    `json:"uptime_sec"`
	LastInform    string   `json:"last_inform"`
	SSID          string   `json:"ssid"`
	Online        bool     `json:"online"`
	Cached        bool     `json:"cached"`
}

// Bridge abstracts GenieACS NBI operations for HTTP handlers and tests.
type Bridge interface {
	GetCPEByPPPoE(ctx context.Context, ep Endpoint, pppoeUser string) (CPEStatus, error)
	RebootCPE(ctx context.Context, ep Endpoint, deviceID string) error
}

type cacheEntry struct {
	status    CPEStatus
	expiresAt time.Time
}

// Client queries GenieACS NBI (:7557) with circuit breaking, singleflight dedup, and 30s TTL cache.
type Client struct {
	Breaker  *circuit.Breaker
	Timeout  time.Duration
	CacheTTL time.Duration
	// Egress resolves the target when Endpoint.Egress is nil.
	Egress *egress.Config

	sfGroup singleflight.Group
	cacheMu sync.RWMutex
	cache   map[string]cacheEntry
}

// NewClient constructs a GenieACS NBI client with safe production defaults.
func NewClient() *Client {
	return &Client{
		Breaker:  circuit.NewBreaker(3, 30*time.Second),
		CacheTTL: 30 * time.Second,
		cache:    make(map[string]cacheEntry),
	}
}

// GetCPEByPPPoE fetches CPE telemetry by PPPoE username using projection, cache, singleflight, and breaker.
func (c *Client) GetCPEByPPPoE(ctx context.Context, ep Endpoint, pppoeUser string) (CPEStatus, error) {
	pppoeUser = strings.TrimSpace(pppoeUser)
	if pppoeUser == "" {
		return CPEStatus{}, errors.New("pppoe username is required")
	}

	if !c.Breaker.Allow(ep.ID) {
		return CPEStatus{}, fmt.Errorf("%w: endpoint %s", ErrCircuitOpen, ep.ID)
	}

	cacheKey := ep.ID + ":" + pppoeUser
	if st, ok := c.getCached(cacheKey); ok {
		st.Cached = true
		return st, nil
	}

	res, err, _ := c.sfGroup.Do(cacheKey, func() (any, error) {
		reqCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), c.httpTimeout())
		defer cancel()

		st, fetchErr := c.fetchDevice(reqCtx, ep, pppoeUser)
		if fetchErr != nil {
			if errors.Is(fetchErr, egress.ErrDenied) {
				// Policy denial is not a device failure.
			} else if !errors.Is(fetchErr, ErrCPENotFound) {
				c.Breaker.RecordFailure(ep.ID)
			} else {
				c.Breaker.RecordSuccess(ep.ID)
			}
			return CPEStatus{}, fetchErr
		}
		c.Breaker.RecordSuccess(ep.ID)
		c.setCached(cacheKey, st)
		return st, nil
	})
	if err != nil {
		return CPEStatus{}, err
	}
	return res.(CPEStatus), nil
}

// RebootCPE sends an immediate reboot task to GenieACS NBI for deviceID.
func (c *Client) RebootCPE(ctx context.Context, ep Endpoint, deviceID string) error {
	deviceID = strings.TrimSpace(deviceID)
	if deviceID == "" {
		return errors.New("device_id is required")
	}
	if !c.Breaker.Allow(ep.ID) {
		return fmt.Errorf("%w: endpoint %s", ErrCircuitOpen, ep.ID)
	}

	httpClient, tgt, err := c.httpClientFor(ctx, ep)
	if err != nil {
		return err
	}
	defer tgt.Close()
	base := strings.TrimRight(ep.BaseURL, "/")
	targetURL := fmt.Sprintf("%s/devices/%s/tasks?connection_request", base, url.PathEscape(deviceID))
	body, _ := json.Marshal(map[string]string{"name": "reboot"})

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, bytes.NewReader(body))
	if err != nil {
		return redactErr(err, ep.Secret)
	}
	applyAuth(req, ep.Secret)
	req.Header.Set("Content-Type", "application/json")

	resp, err := httpClient.Do(req)
	if err != nil {
		c.Breaker.RecordFailure(ep.ID)
		return egress.Sanitize(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		// The device response body is never stored or returned: it may
		// echo credentials. Only the status code is reported.
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		if resp.StatusCode >= 500 {
			c.Breaker.RecordFailure(ep.ID)
		}
		return fmt.Errorf("genieacs reboot status %d", resp.StatusCode)
	}

	c.Breaker.RecordSuccess(ep.ID)
	return nil
}

func (c *Client) fetchDevice(ctx context.Context, ep Endpoint, pppoeUser string) (CPEStatus, error) {
	queryObj := map[string]any{
		"$or": []map[string]string{
			{"VirtualParameters.pppoeUsername": pppoeUser},
			{"InternetGatewayDevice.WANDevice.1.WANConnectionDevice.1.WANPPPConnection.1.Username": pppoeUser},
			{"Device.PPP.Interface.1.Username": pppoeUser},
		},
	}
	queryJSON, _ := json.Marshal(queryObj)

	httpClient, tgt, err := c.httpClientFor(ctx, ep)
	if err != nil {
		return CPEStatus{}, err
	}
	defer tgt.Close()
	base := strings.TrimRight(ep.BaseURL, "/")
	params := url.Values{}
	params.Set("query", string(queryJSON))
	params.Set("projection", nbiProjection)
	reqURL := base + "/devices?" + params.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return CPEStatus{}, redactErr(err, ep.Secret)
	}
	applyAuth(req, ep.Secret)

	resp, err := httpClient.Do(req)
	if err != nil {
		return CPEStatus{}, egress.Sanitize(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return CPEStatus{}, fmt.Errorf("genieacs nbi status %d", resp.StatusCode)
	}

	var devices []map[string]any
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&devices); err != nil {
		return CPEStatus{}, fmt.Errorf("decode genieacs response: %w", err)
	}
	if len(devices) == 0 {
		return CPEStatus{}, ErrCPENotFound
	}

	return parseDevice(devices[0], pppoeUser), nil
}

func parseDevice(doc map[string]any, pppoeUser string) CPEStatus {
	st := CPEStatus{
		PPPoEUsername: pppoeUser,
		DeviceID:      extractString(doc, "_id"),
		LastInform:    extractString(doc, "_lastInform"),
		SerialNumber:  extractString(doc, "_deviceId.SerialNumber"),
		Model:         extractString(doc, "_deviceId.ProductClass"),
		RxPowerDBM:    extractFloatPtr(doc, "VirtualParameters.RXPower"),
		TxPowerDBM:    extractFloatPtr(doc, "VirtualParameters.TXPower"),
		TemperatureC:  extractFloatPtr(doc, "VirtualParameters.temperature"),
		UptimeSec:     firstInt64(doc, "InternetGatewayDevice.DeviceInfo.UpTime", "Device.DeviceInfo.UpTime"),
		SSID:          firstString(doc, "InternetGatewayDevice.LANDevice.1.WLANConfiguration.1.SSID", "Device.WiFi.SSID.1.SSID"),
	}
	if ts, err := time.Parse(time.RFC3339, st.LastInform); err == nil {
		st.Online = time.Since(ts) <= 10*time.Minute
	}
	return st
}

func applyAuth(req *http.Request, secret string) {
	if secret == "" {
		return
	}
	if user, pass, ok := strings.Cut(secret, ":"); ok {
		req.SetBasicAuth(user, pass)
		return
	}
	req.Header.Set("Authorization", secret)
}

func (c *Client) httpTimeout() time.Duration {
	if c.Timeout > 0 {
		return c.Timeout
	}
	return 5 * time.Second
}

// httpClientFor returns the per-operation client for ep, resolving
// through egress when the caller did not. Fail closed without either.
func (c *Client) httpClientFor(ctx context.Context, ep Endpoint) (*http.Client, *egress.Target, error) {
	tgt := ep.Egress
	if tgt == nil {
		if c.Egress == nil {
			return nil, nil, egress.ErrDenied
		}
		u, err := url.Parse(ep.BaseURL)
		if err != nil || u.Hostname() == "" {
			return nil, nil, egress.ErrDenied
		}
		resolved, err := c.Egress.Policy(ep.TenantID).Resolve(ctx, u.Hostname(),
			egress.Options{Plain: u.Scheme == "http", PlainKind: "acs"})
		if err != nil {
			return nil, nil, err
		}
		tgt = resolved
	}
	return tgt.HTTPClient(c.httpTimeout()), tgt, nil
}

func (c *Client) getCached(key string) (CPEStatus, bool) {
	if c.CacheTTL <= 0 {
		return CPEStatus{}, false
	}
	c.cacheMu.RLock()
	defer c.cacheMu.RUnlock()
	ent, ok := c.cache[key]
	if !ok || time.Now().After(ent.expiresAt) {
		return CPEStatus{}, false
	}
	return ent.status, true
}

func (c *Client) setCached(key string, st CPEStatus) {
	if c.CacheTTL <= 0 {
		return
	}
	c.cacheMu.Lock()
	defer c.cacheMu.Unlock()
	if c.cache == nil {
		c.cache = make(map[string]cacheEntry)
	}
	c.cache[key] = cacheEntry{
		status:    st,
		expiresAt: time.Now().Add(c.CacheTTL),
	}
}

func extractValue(root map[string]any, dotPath string) (any, bool) {
	var cur any = root
	for _, seg := range strings.Split(dotPath, ".") {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		v, exists := m[seg]
		if !exists {
			return nil, false
		}
		cur = v
	}
	if leaf, ok := cur.(map[string]any); ok {
		if val, hasVal := leaf["_value"]; hasVal {
			return val, true
		}
	}
	return cur, true
}

func extractString(root map[string]any, dotPath string) string {
	v, ok := extractValue(root, dotPath)
	if !ok || v == nil {
		return ""
	}
	switch x := v.(type) {
	case string:
		return x
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(x)
	default:
		return fmt.Sprint(x)
	}
}

func extractFloatPtr(root map[string]any, dotPath string) *float64 {
	v, ok := extractValue(root, dotPath)
	if !ok || v == nil {
		return nil
	}
	switch x := v.(type) {
	case float64:
		val := x
		return &val
	case string:
		x = strings.TrimSpace(strings.TrimSuffix(x, "dBm"))
		if f, err := strconv.ParseFloat(strings.TrimSpace(x), 64); err == nil {
			return &f
		}
	}
	return nil
}

func firstString(root map[string]any, paths ...string) string {
	for _, p := range paths {
		if s := extractString(root, p); s != "" {
			return s
		}
	}
	return ""
}

func firstInt64(root map[string]any, paths ...string) int64 {
	for _, p := range paths {
		v, ok := extractValue(root, p)
		if !ok || v == nil {
			continue
		}
		switch x := v.(type) {
		case float64:
			return int64(x)
		case string:
			if n, err := strconv.ParseInt(strings.TrimSpace(x), 10, 64); err == nil {
				return n
			}
		}
	}
	return 0
}

// redactErr strips the endpoint secret (whole "user:pass" value and the
// password part alone, in plain/base64/URL-encoded forms) from transport
// errors, whose URLs may carry legacy userinfo.
func redactErr(err error, secretValue string) error {
	if err == nil || secretValue == "" {
		return err
	}
	values := []string{secretValue}
	if _, pass, ok := strings.Cut(secretValue, ":"); ok && pass != "" {
		values = append(values, pass)
	}
	return errors.New(secret.Redact(err.Error(), values...))
}
