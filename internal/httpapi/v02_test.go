package httpapi_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/airing-labs/fiberdoctor/pkg/driver"
	"github.com/airing-labs/valreta/internal/config"
	"github.com/airing-labs/valreta/internal/db"
	"github.com/airing-labs/valreta/internal/genieacs"
	"github.com/airing-labs/valreta/internal/httpapi"
	"github.com/airing-labs/valreta/internal/olt"
)

type fakeGenie struct {
	getCalls    atomic.Int32
	rebootCalls atomic.Int32
	lastSecret  atomic.Value
}

func (f *fakeGenie) GetCPEByPPPoE(_ context.Context, ep genieacs.Endpoint, pppoeUser string) (genieacs.CPEStatus, error) {
	f.getCalls.Add(1)
	f.lastSecret.Store(ep.Secret)
	return genieacs.CPEStatus{DeviceID: "dev1", PPPoEUsername: pppoeUser, Online: true}, nil
}

func (f *fakeGenie) RebootCPE(_ context.Context, ep genieacs.Endpoint, deviceID string) error {
	f.rebootCalls.Add(1)
	f.lastSecret.Store(ep.Secret)
	return nil
}

func v02Server(t *testing.T, genie genieacs.Bridge, reader olt.ReadOnlyReader) (*db.Store, http.Handler, config.Config, *bytes.Buffer) {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "v02.db")
	store, err := db.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	cfg := config.Config{Addr: ":0", DBPath: dbPath, JWTSecret: "test-secret-key-32-bytes-minimum",
		Env: "test", SecretKeys: testSecretKeys(t), EgressTestAllow: []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8"), netip.MustParsePrefix("192.0.2.0/24")}, EgressLocalAddrs: []netip.Addr{}}
	buf := &bytes.Buffer{}
	logger := slog.New(slog.NewJSONHandler(buf, nil))
	return store, httpapi.NewRouterWithDeps(store, cfg, logger, genie, reader), cfg, buf
}

func v02SeedAdmin(t *testing.T, store *db.Store, h http.Handler) string {
	t.Helper()
	seedTenantOperator(t, store, "t_example", "example-isp", "admin@example.net", "SecretPass123!")
	return loginHelper(t, h, "example-isp", "admin@example.net", "SecretPass123!")
}

func v02Create(t *testing.T, h http.Handler, tok, path string, payload any) (string, *httptest.ResponseRecorder) {
	t.Helper()
	b, _ := json.Marshal(payload)
	rec := doReq(h, tok, http.MethodPost, path, string(b))
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST %s=%d %s", path, rec.Code, rec.Body.String())
	}
	var res struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &res)
	return res.ID, rec
}

func v02List(t *testing.T, h http.Handler, tok, path string) []map[string]any {
	t.Helper()
	rec := doReq(h, tok, http.MethodGet, path, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET %s=%d %s", path, rec.Code, rec.Body.String())
	}
	var res struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	return res.Items
}

func v02PutSecret(t *testing.T, h http.Handler, tok, path, value string) *httptest.ResponseRecorder {
	t.Helper()
	b, _ := json.Marshal(map[string]string{"secret": value})
	return doReq(h, tok, http.MethodPut, path, string(b))
}

// Tes 1/2/3/11: write-only, operator 403 before body, cross-tenant 404,
// no read endpoint, audit/log/response never carry the value.
func TestV02WriteOnlyOperatorAndCrossTenant(t *testing.T) {
	store, h, _, logBuf := v02Server(t, &fakeGenie{}, &fakeOLTReader{})
	tok := v02SeedAdmin(t, store, h)
	seedTenantOperator(t, store, "t_other", "otherisp", "admin@other.id", "SecretPass123!")
	tokB := loginHelper(t, h, "otherisp", "admin@other.id", "SecretPass123!")
	seedOperatorWithRole(t, h, "t_example", "noc@example.net", "SecretPass123!", "OPERATOR",
		func(ctx context.Context, q string, args ...any) error {
			_, err := store.ExecWrite(ctx, q, args...)
			return err
		})
	tokOp := loginHelper(t, h, "example-isp", "noc@example.net", "SecretPass123!")

	value := "p@ss word/+="
	routerID, rec := v02Create(t, h, tok, "/api/v1/routers", map[string]any{
		"name": "R1", "host": "192.0.2.1", "username": "u", "secret": value,
	})
	for _, leak := range []string{value, base64.StdEncoding.EncodeToString([]byte(value)), url.QueryEscape(value), "ciphertext", "key_id", "nonce"} {
		if strings.Contains(rec.Body.String(), leak) {
			t.Fatalf("respons buat bocor %q: %s", leak, rec.Body.String())
		}
	}
	items := v02List(t, h, tok, "/api/v1/routers")
	if len(items) != 1 || items[0]["secret_status"] != "terisi" {
		t.Fatalf("daftar router=%v", items)
	}
	if _, ok := items[0]["secret_rotated_at"]; !ok {
		t.Fatalf("daftar harus memuat secret_rotated_at: %v", items[0])
	}
	// No read endpoint.
	if rec := doReq(h, tok, http.MethodGet, "/api/v1/secrets", ""); rec.Code == http.StatusOK {
		t.Fatalf("GET /api/v1/secrets harus tidak ada, got %d", rec.Code)
	}
	if rec := doReq(h, tok, http.MethodGet, "/api/v1/routers/"+routerID+"/secret", ""); rec.Code == http.StatusOK ||
		strings.Contains(rec.Body.String(), value) {
		t.Fatalf("GET secret perangkat harus ditolak, got %d %s", rec.Code, rec.Body.String())
	}
	// Operator rejected before body is read (invalid JSON still 403).
	for _, path := range []string{
		"/api/v1/routers/" + routerID + "/secret",
		"/api/v1/olts/x/secret",
		"/api/v1/acs/endpoints/x/secret",
	} {
		if rec := doReq(h, tokOp, http.MethodPut, path, "{bukan json"); rec.Code != http.StatusForbidden {
			t.Fatalf("OPERATOR PUT %s=%d want 403", path, rec.Code)
		}
	}
	// Cross-tenant cannot rotate or see the device.
	if rec := v02PutSecret(t, h, tokB, "/api/v1/routers/"+routerID+"/secret", "nilai-lain"); rec.Code != http.StatusNotFound {
		t.Fatalf("lintas tenant PUT secret=%d want 404 (%s)", rec.Code, rec.Body.String())
	}
	if items := v02List(t, h, tokB, "/api/v1/routers"); len(items) != 0 {
		t.Fatalf("tenant B melihat router A: %v", items)
	}
	// Audit + log carry no value in any form.
	rows, err := store.Reader.Query(`SELECT action, detail_json FROM audit_logs`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	sawCreated := false
	for rows.Next() {
		var action, detail string
		_ = rows.Scan(&action, &detail)
		if action == "secret.created" {
			sawCreated = true
		}
		for _, leak := range []string{value, base64.StdEncoding.EncodeToString([]byte(value)), url.QueryEscape(value)} {
			if strings.Contains(detail, leak) {
				t.Fatalf("audit bocor %q: %s", leak, detail)
			}
		}
	}
	if !sawCreated {
		t.Fatal("audit secret.created tidak ada")
	}
	if strings.Contains(logBuf.String(), value) {
		t.Fatalf("log bocor nilai rahasia: %s", logBuf.String())
	}
	// Rotation updates rotated_at and status stays terisi.
	if rec := v02PutSecret(t, h, tok, "/api/v1/routers/"+routerID+"/secret", "nilai-baru"); rec.Code != http.StatusOK ||
		strings.Contains(rec.Body.String(), "nilai-baru") {
		t.Fatalf("rotasi=%d %s", rec.Code, rec.Body.String())
	}
	items = v02List(t, h, tok, "/api/v1/routers")
	if items[0]["secret_status"] != "terisi" || items[0]["secret_rotated_at"] == "" {
		t.Fatalf("sesudah rotasi=%v", items[0])
	}
	var rotated int
	_ = store.Reader.QueryRow(`SELECT COUNT(*) FROM audit_logs WHERE action='secret.rotated'`).Scan(&rotated)
	if rotated != 1 {
		t.Fatalf("audit secret.rotated=%d want 1", rotated)
	}
}

// Tes 5/18/19/20/21 (HTTP): address/port/base_url change, five paths,
// legacy ACS, invalid input.
func TestV02AddressChangePathsAndInvalidInput(t *testing.T) {
	genie := &fakeGenie{}
	rx := -20.0
	reader := &fakeOLTReader{
		summary: &driver.OLTSummary{ID: "olt1", Name: "OLT1"},
		onus: []driver.ONURecord{{ONUID: "1/1/1:1", PON: driver.PONLocation{Slot: 1, Subslot: 1, Port: 1},
			PPPoE: "siti@example.net", SN: "SN1", Status: "Online", RxOLT: &rx}},
	}
	store, h, _, _ := v02Server(t, genie, reader)
	tok := v02SeedAdmin(t, store, h)
	custID := setupBillingFixture(t, h, tok)
	ctx := context.Background()

	// OLT triage ready, then port change -> perlu_diisi + 422 zero connection.
	oltID, _ := v02Create(t, h, tok, "/api/v1/olts", map[string]any{
		"name": "OLT1", "vendor": "ZTE_C320", "host": "192.0.2.10", "port": 23,
		"username": "noc", "secret": "  olt-pass  ",
	})
	if rec := doReq(h, tok, http.MethodGet, "/api/v1/olts/"+oltID+"/triage", ""); rec.Code != http.StatusOK {
		t.Fatalf("triage siap=%d %s", rec.Code, rec.Body.String())
	}
	if reader.password != "  olt-pass  " {
		t.Fatalf("rahasia harus tanpa trim, got %q", reader.password)
	}
	if _, err := store.ExecWrite(ctx, `UPDATE olt_devices SET port=2323 WHERE id=?`, oltID); err != nil {
		t.Fatal(err)
	}
	if items := v02List(t, h, tok, "/api/v1/olts"); items[0]["secret_status"] != "perlu_diisi" {
		t.Fatalf("port OLT berubah status=%v", items)
	}
	callsBefore := reader.calls
	if rec := doReq(h, tok, http.MethodGet, "/api/v1/olts/"+oltID+"/triage", ""); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("triage belum siap=%d want 422", rec.Code)
	}
	if reader.calls != callsBefore {
		t.Fatal("triage belum siap membuka koneksi")
	}
	// Optical: OLT needs_secret, ACS not configured yet.
	rec := doReq(h, tok, http.MethodGet, "/api/v1/customers/"+custID+"/optical", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"needs_secret"`) {
		t.Fatalf("optik needs_secret=%d %s", rec.Code, rec.Body.String())
	}
	if reader.calls != callsBefore {
		t.Fatal("optik belum siap membuka koneksi OLT")
	}
	if rec := v02PutSecret(t, h, tok, "/api/v1/olts/"+oltID+"/secret", "olt-pass-2"); rec.Code != http.StatusOK {
		t.Fatalf("isi ulang OLT=%d %s", rec.Code, rec.Body.String())
	}
	if rec := doReq(h, tok, http.MethodGet, "/api/v1/olts/"+oltID+"/triage", ""); rec.Code != http.StatusOK {
		t.Fatalf("triage sesudah isi ulang=%d", rec.Code)
	}

	// ACS with secret: CPE + reboot ready; base_url change -> 422 zero hits.
	acsID, _ := v02Create(t, h, tok, "/api/v1/acs/endpoints", map[string]any{
		"name": "ACS1", "base_url": "http://192.0.2.20:7557", "secret": "acsuser:acspass",
	})
	if rec := doReq(h, tok, http.MethodGet, "/api/v1/customers/"+custID+"/cpe", ""); rec.Code != http.StatusOK {
		t.Fatalf("CPE siap=%d %s", rec.Code, rec.Body.String())
	}
	if genie.lastSecret.Load() != "acsuser:acspass" {
		t.Fatalf("rahasia ACS tidak diteruskan: %v", genie.lastSecret.Load())
	}
	if _, err := store.ExecWrite(ctx, `UPDATE acs_endpoints SET base_url='http://192.0.2.21:7557' WHERE id=?`, acsID); err != nil {
		t.Fatal(err)
	}
	if items := v02List(t, h, tok, "/api/v1/acs/endpoints"); items[0]["secret_status"] != "perlu_diisi" {
		t.Fatalf("base_url berubah status=%v", items)
	}
	getBefore, rebootBefore := genie.getCalls.Load(), genie.rebootCalls.Load()
	if rec := doReq(h, tok, http.MethodGet, "/api/v1/customers/"+custID+"/cpe", ""); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("CPE belum siap=%d want 422", rec.Code)
	}
	if rec := doReq(h, tok, http.MethodPost, "/api/v1/customers/"+custID+"/cpe/reboot", ""); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("reboot belum siap=%d want 422", rec.Code)
	}
	rec = doReq(h, tok, http.MethodGet, "/api/v1/customers/"+custID+"/optical", "")
	if !strings.Contains(rec.Body.String(), `"needs_secret"`) {
		t.Fatalf("optik ACS needs_secret: %s", rec.Body.String())
	}
	if genie.getCalls.Load() != getBefore || genie.rebootCalls.Load() != rebootBefore {
		t.Fatal("jalur ACS belum siap membuka koneksi")
	}
	if rec := v02PutSecret(t, h, tok, "/api/v1/acs/endpoints/"+acsID+"/secret", "acsuser:baru"); rec.Code != http.StatusOK {
		t.Fatalf("isi ulang ACS=%d %s", rec.Code, rec.Body.String())
	}
	if rec := doReq(h, tok, http.MethodPost, "/api/v1/customers/"+custID+"/cpe/reboot", ""); rec.Code != http.StatusAccepted {
		t.Fatalf("reboot sesudah isi ulang=%d %s", rec.Code, rec.Body.String())
	}

	// Router host/port change -> perlu_diisi (worker path covered in worker tests).
	routerID, _ := v02Create(t, h, tok, "/api/v1/routers", map[string]any{
		"name": "R9", "host": "192.0.2.30", "api_port": 8728, "username": "u", "secret": "pass-9",
	})
	if _, err := store.ExecWrite(ctx, `UPDATE routers SET api_port=443 WHERE id=?`, routerID); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, item := range v02List(t, h, tok, "/api/v1/routers") {
		if item["id"] == routerID {
			found = true
			if item["secret_status"] != "perlu_diisi" {
				t.Fatalf("port router berubah status=%v", item)
			}
		}
	}
	if !found {
		t.Fatal("router R9 tidak ada di daftar")
	}
	if _, err := store.ExecWrite(ctx, `UPDATE routers SET api_port=8728, host='192.0.2.31' WHERE id=?`, routerID); err != nil {
		t.Fatal(err)
	}
	for _, item := range v02List(t, h, tok, "/api/v1/routers") {
		if item["id"] == routerID && item["secret_status"] != "perlu_diisi" {
			t.Fatalf("host router berubah status=%v", item)
		}
	}

	// Invalid input table (tes 21).
	invalid := []struct {
		path    string
		payload any
	}{
		{"/api/v1/routers", map[string]any{"name": "X", "host": "192.0.2.1", "username": "u", "secret": ""}},
		{"/api/v1/routers", map[string]any{"name": "X", "host": "192.0.2.1", "username": "u", "secret": strings.Repeat("a", 1025)}},
		{"/api/v1/routers", map[string]any{"name": "X", "host": "192.0.2.1", "username": "u", "secret": "a\nb"}},
		{"/api/v1/routers", map[string]any{"name": "X", "host": "192.0.2.1", "username": "u", "secret_ref": "OLD"}},
		{"/api/v1/routers", map[string]any{"name": "X", "host": "http://192.0.2.1", "username": "u", "secret": "pass"}},
		{"/api/v1/olts", map[string]any{"name": "X", "vendor": "ZTE_C320", "host": "192.0.2.1", "port": 70000, "username": "u", "secret": "pass"}},
		{"/api/v1/acs/endpoints", map[string]any{"name": "X", "base_url": "http://user:pass@192.0.2.1:7557", "secret": "a:b"}},
		{"/api/v1/acs/endpoints", map[string]any{"name": "X", "base_url": "http://192.0.2.1:7557/?q=1", "secret": "a:b"}},
		{"/api/v1/acs/endpoints", map[string]any{"name": "X", "base_url": "http://192.0.2.1:7557/#f", "secret": "a:b"}},
		{"/api/v1/acs/endpoints", map[string]any{"name": "X", "base_url": "http://192.0.2.1:7557"}},
		{"/api/v1/acs/endpoints", map[string]any{"name": "X", "base_url": "http://192.0.2.1:7557", "auth_required": true}},
		{"/api/v1/acs/endpoints", map[string]any{"name": "X", "base_url": "http://192.0.2.1:7557", "auth_required": false, "secret": "a:b"}},
	}
	for i, tc := range invalid {
		b, _ := json.Marshal(tc.payload)
		if rec := doReq(h, tok, http.MethodPost, tc.path, string(b)); rec.Code != http.StatusBadRequest {
			t.Fatalf("invalid %d POST %s=%d want 400 (%s)", i, tc.path, rec.Code, rec.Body.String())
		}
	}
	// secret_ref rejection names the replacement field.
	b, _ := json.Marshal(map[string]any{"name": "X", "host": "192.0.2.1", "username": "u", "secret_ref": "OLD"})
	if rec := doReq(h, tok, http.MethodPost, "/api/v1/routers", string(b)); !strings.Contains(rec.Body.String(), "secret") {
		t.Fatalf("penolakan secret_ref harus menyebut secret: %s", rec.Body.String())
	}
	_ = io.Discard
	_ = time.Now
}

// Tes 20 + userinfo lama: legacy ACS no-auth works; legacy userinfo masked
// and perlu_diisi until secret fill cleans it.
func TestV02LegacyACSNoAuthAndUserinfo(t *testing.T) {
	genie := &fakeGenie{}
	store, h, _, _ := v02Server(t, genie, &fakeOLTReader{})
	tok := v02SeedAdmin(t, store, h)
	custID := setupBillingFixture(t, h, tok)
	ctx := context.Background()
	now := time.Now().UTC().Format(time.RFC3339)

	// Legacy ACS migrated to auth_required=0: CPE works with no secret.
	if _, err := store.ExecWrite(ctx, `INSERT INTO acs_endpoints (id,tenant_id,name,base_url,secret_ref,auth_required,is_active,created_at)
		VALUES ('acs_old','t_example','ACS-old','http://192.0.2.40:7557','',0,1,?)`, now); err != nil {
		t.Fatal(err)
	}
	items := v02List(t, h, tok, "/api/v1/acs/endpoints")
	if len(items) != 1 || items[0]["secret_status"] != "tidak_perlu" {
		t.Fatalf("ACS lama tanpa auth status=%v", items)
	}
	if rec := doReq(h, tok, http.MethodGet, "/api/v1/customers/"+custID+"/cpe", ""); rec.Code != http.StatusOK {
		t.Fatalf("CPE ACS tanpa auth=%d %s", rec.Code, rec.Body.String())
	}
	if genie.lastSecret.Load() != "" {
		t.Fatalf("ACS tanpa auth harus tanpa kredensial, got %v", genie.lastSecret.Load())
	}
	// New ACS explicit no-auth also works and is listed tidak_perlu.
	if _, err := store.ExecWrite(ctx, `UPDATE acs_endpoints SET is_active=0 WHERE id='acs_old'`); err != nil {
		t.Fatal(err)
	}
	v02Create(t, h, tok, "/api/v1/acs/endpoints", map[string]any{
		"name": "ACS-new-noauth", "base_url": "http://192.0.2.41:7557", "auth_required": false,
	})
	if rec := doReq(h, tok, http.MethodGet, "/api/v1/customers/"+custID+"/cpe", ""); rec.Code != http.StatusOK {
		t.Fatalf("CPE ACS baru tanpa auth=%d", rec.Code)
	}

	// Legacy userinfo base_url: masked, perlu_diisi, zero connection, fill cleans.
	if _, err := store.ExecWrite(ctx, `UPDATE acs_endpoints SET is_active=0`); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ExecWrite(ctx, `INSERT INTO acs_endpoints (id,tenant_id,name,base_url,secret_ref,auth_required,is_active,created_at)
		VALUES ('acs_ui','t_example','ACS-ui','http://user:pass@192.0.2.42:7557','OLD_REF',1,1,?)`, now); err != nil {
		t.Fatal(err)
	}
	rec := doReq(h, tok, http.MethodGet, "/api/v1/acs/endpoints", "")
	if strings.Contains(rec.Body.String(), "user:pass") || strings.Contains(rec.Body.String(), "pass@") {
		t.Fatalf("userinfo bocor di daftar: %s", rec.Body.String())
	}
	for _, item := range v02List(t, h, tok, "/api/v1/acs/endpoints") {
		if item["id"] == "acs_ui" && item["secret_status"] != "perlu_diisi" {
			t.Fatalf("userinfo lama status=%v", item)
		}
	}
	getBefore := genie.getCalls.Load()
	if rec := doReq(h, tok, http.MethodGet, "/api/v1/customers/"+custID+"/cpe", ""); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("CPE userinfo lama=%d want 422", rec.Code)
	}
	if genie.getCalls.Load() != getBefore {
		t.Fatal("CPE userinfo lama membuka koneksi")
	}
	if rec := v02PutSecret(t, h, tok, "/api/v1/acs/endpoints/acs_ui/secret", "user:baru"); rec.Code != http.StatusOK {
		t.Fatalf("isi rahasia userinfo lama=%d %s", rec.Code, rec.Body.String())
	}
	var baseURL string
	_ = store.Reader.QueryRow(`SELECT base_url FROM acs_endpoints WHERE id='acs_ui'`).Scan(&baseURL)
	if baseURL != "http://192.0.2.42:7557" {
		t.Fatalf("base_url sesudah isi=%q want bersih", baseURL)
	}
	if rec := doReq(h, tok, http.MethodGet, "/api/v1/customers/"+custID+"/cpe", ""); rec.Code != http.StatusOK {
		t.Fatalf("CPE sesudah bersih=%d", rec.Code)
	}
}

// Router/OLT lama beralamat IPv6 tidak ringkas: isi ulang rahasia
// menyimpan host ternormalisasi dalam transaksi yang sama, status terisi.
func TestV02PutSecretNormalizesLegacyIPv6Host(t *testing.T) {
	store, h, _, _ := v02Server(t, &fakeGenie{}, &fakeOLTReader{})
	tok := v02SeedAdmin(t, store, h)
	ctx := context.Background()
	for _, q := range []string{
		`INSERT INTO routers (id,tenant_id,name,host,api_port,username,secret_ref,is_active,created_at) VALUES ('r6','t_example','R6','2001:db8:0:0:0:0:0:1',8728,'u','',1,'2026-01-01T00:00:00Z')`,
		`INSERT INTO olt_devices (id,tenant_id,name,vendor,host,port,username,secret_ref,is_active,created_at) VALUES ('o6','t_example','O6','ZTE_C320','2001:db8:0:0:0:0:0:2',23,'u','',1,'2026-01-01T00:00:00Z')`,
	} {
		if _, err := store.ExecWrite(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	if rec := v02PutSecret(t, h, tok, "/api/v1/routers/r6/secret", "router-pass"); rec.Code != http.StatusOK {
		t.Fatalf("PUT router secret=%d %s", rec.Code, rec.Body.String())
	}
	if rec := v02PutSecret(t, h, tok, "/api/v1/olts/o6/secret", "olt-pass"); rec.Code != http.StatusOK {
		t.Fatalf("PUT olt secret=%d %s", rec.Code, rec.Body.String())
	}
	var rHost, oHost string
	_ = store.Reader.QueryRow(`SELECT host FROM routers WHERE id='r6'`).Scan(&rHost)
	_ = store.Reader.QueryRow(`SELECT host FROM olt_devices WHERE id='o6'`).Scan(&oHost)
	if rHost != "2001:db8::1" || oHost != "2001:db8::2" {
		t.Fatalf("host tersimpan router=%q olt=%q want ringkas", rHost, oHost)
	}
	if items := v02List(t, h, tok, "/api/v1/routers"); len(items) != 1 || items[0]["secret_status"] != "terisi" {
		t.Fatalf("daftar router=%v want terisi", items)
	}
	if items := v02List(t, h, tok, "/api/v1/olts"); len(items) != 1 || items[0]["secret_status"] != "terisi" {
		t.Fatalf("daftar olt=%v want terisi", items)
	}
}
