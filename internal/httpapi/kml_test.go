package httpapi_test

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/airing-labs/gnet-engine/internal/kml"
)

func buildKMLMultipart(t *testing.T, filename string, content []byte, fields map[string]string) (*bytes.Buffer, string) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for k, v := range fields {
		_ = mw.WriteField(k, v)
	}
	fw, err := mw.CreateFormFile("file", filename)
	if err != nil {
		t.Fatalf("CreateFormFile: %v", err)
	}
	_, _ = fw.Write(content)
	_ = mw.Close()
	return &buf, mw.FormDataContentType()
}

// AT-11 (HTTP API): KML upload <=5MB persisted with link budget, >5MB rejected 413,
// malformed XML rejected 400, tenant isolation 404, and stateless link budget calculator.
func TestAT11_KMLUploadLimitsAndLinkBudgetAPI(t *testing.T) {
	store, h, _ := newTestServer(t)
	seedTenantOperator(t, store, "t_example", "example-isp", "admin@example.net", "SecretPass123!")
	seedTenantOperator(t, store, "t_other", "otherisp", "admin@other.id", "SecretPass123!")
	tokA := loginHelper(t, h, "example-isp", "admin@example.net", "SecretPass123!")
	tokB := loginHelper(t, h, "otherisp", "admin@other.id", "SecretPass123!")

	validKML := []byte(`<?xml version="1.0" encoding="UTF-8"?>
<kml><Document><name>Ring-Backbone</name><Placemark><LineString>
<coordinates>110.3695,-7.7956,0 110.3785,-7.7956,0</coordinates>
</LineString></Placemark></Document></kml>`)

	body, ctype := buildKMLMultipart(t, "backbone.kml", validKML, map[string]string{
		"wavelength_nm":  "1550",
		"splitter_ratio": "1:8",
	})
	reqUp := httptest.NewRequest(http.MethodPost, "/api/v1/kml/routes", body)
	reqUp.Header.Set("Authorization", "Bearer "+tokA)
	reqUp.Header.Set("Content-Type", ctype)
	recUp := httptest.NewRecorder()
	h.ServeHTTP(recUp, reqUp)
	if recUp.Code != http.StatusCreated {
		t.Fatalf("expected 201 upload, got %d %s", recUp.Code, recUp.Body.String())
	}
	var upRes struct {
		Route struct {
			ID          string  `json:"id"`
			DistanceKM  float64 `json:"distance_km"`
			TotalLossDB float64 `json:"total_loss_db"`
		} `json:"route"`
	}
	_ = json.Unmarshal(recUp.Body.Bytes(), &upRes)
	if upRes.Route.ID == "" || upRes.Route.DistanceKM <= 0 || upRes.Route.TotalLossDB <= 10.5 {
		t.Fatalf("unexpected uploaded route result: %+v", upRes)
	}

	// Cross-tenant GET -> 404.
	reqCross := httptest.NewRequest(http.MethodGet, "/api/v1/kml/routes/"+upRes.Route.ID, nil)
	reqCross.Header.Set("Authorization", "Bearer "+tokB)
	recCross := httptest.NewRecorder()
	h.ServeHTTP(recCross, reqCross)
	if recCross.Code != http.StatusNotFound {
		t.Fatalf("expected 404 cross-tenant get route, got %d", recCross.Code)
	}

	// Malformed XML -> 400.
	badBody, badType := buildKMLMultipart(t, "bad.kml", []byte("<kml><broken"), nil)
	reqBad := httptest.NewRequest(http.MethodPost, "/api/v1/kml/routes", badBody)
	reqBad.Header.Set("Authorization", "Bearer "+tokA)
	reqBad.Header.Set("Content-Type", badType)
	recBad := httptest.NewRecorder()
	h.ServeHTTP(recBad, reqBad)
	if recBad.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 malformed kml, got %d %s", recBad.Code, recBad.Body.String())
	}

	// Oversized upload (> 5 MB) -> 413 Request Entity Too Large.
	oversized := bytes.Repeat([]byte("x"), int(kml.MaxUploadBytes)+100*1024)
	bigBody, bigType := buildKMLMultipart(t, "huge.kml", oversized, nil)
	reqBig := httptest.NewRequest(http.MethodPost, "/api/v1/kml/routes", bigBody)
	reqBig.Header.Set("Authorization", "Bearer "+tokA)
	reqBig.Header.Set("Content-Type", bigType)
	recBig := httptest.NewRecorder()
	h.ServeHTTP(recBig, reqBig)
	if recBig.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413 oversized kml, got %d %s", recBig.Code, recBig.Body.String())
	}

	// Stateless link budget calculator.
	calcPayload, _ := json.Marshal(map[string]any{
		"distance_km": 4.0, "wavelength_nm": 1310, "splitter_ratio": "1:16",
	})
	reqCalc := httptest.NewRequest(http.MethodPost, "/api/v1/kml/link-budget", bytes.NewReader(calcPayload))
	reqCalc.Header.Set("Authorization", "Bearer "+tokA)
	recCalc := httptest.NewRecorder()
	h.ServeHTTP(recCalc, reqCalc)
	if recCalc.Code != http.StatusOK || !strings.Contains(recCalc.Body.String(), `"total_loss_db"`) {
		t.Fatalf("unexpected link-budget calc response: %d %s", recCalc.Code, recCalc.Body.String())
	}
}
