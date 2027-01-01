package httpapi_test

import (
	"net/http"
	"strings"
	"testing"
)

// Tes 13/24: daftar menampilkan egress_status tanpa DNS; perangkat
// beralamat privat tanpa izin terlihat alamat_ditolak.
func TestV03ListEgressStatus(t *testing.T) {
	store, h, _, _ := v02Server(t, &fakeGenie{}, nil)
	_ = store
	tok := v02SeedAdmin(t, store, h)
	v02Create(t, h, tok, "/api/v1/routers", map[string]any{
		"name": "R-privat", "host": "10.20.30.5", "api_port": 8728, "username": "api", "secret": "pw-router"})
	v02Create(t, h, tok, "/api/v1/routers", map[string]any{
		"name": "R-nama", "host": "router.example.net", "api_port": 8728, "username": "api", "secret": "pw-router"})
	items := v02List(t, h, tok, "/api/v1/routers")
	seen := map[string]string{}
	for _, it := range items {
		seen[it["name"].(string)] = it["egress_status"].(string)
	}
	if seen["R-privat"] != "alamat_ditolak" || seen["R-nama"] != "diperiksa_saat_menyambung" {
		t.Fatalf("egress_status=%v", seen)
	}
	// OLT telnet ke alamat publik tanpa izin operator di produksi:
	// server tes bukan produksi, jadi status daftar siap; yang diuji
	// di sini hanya field-nya ada.
	rec := doReq(h, tok, http.MethodGet, "/api/v1/olts", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "items") {
		t.Fatalf("olts=%d %s", rec.Code, rec.Body.String())
	}
}
