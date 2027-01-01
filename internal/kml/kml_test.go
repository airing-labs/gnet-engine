package kml

import (
	"archive/zip"
	"bytes"
	"errors"
	"math"
	"strings"
	"testing"
)

const sampleKML = `<?xml version="1.0" encoding="UTF-8"?>
<kml xmlns="http://www.opengis.net/kml/2.2">
  <Document>
    <name>Feeder-Contoh-01</name>
    <Placemark>
      <name>Segmen OLT-ODC</name>
      <LineString>
        <coordinates>
          100.3695,-7.7956,0 100.3785,-7.7956,0 100.3875,-7.7956,0
        </coordinates>
      </LineString>
    </Placemark>
  </Document>
</kml>`

func TestAT11_StreamingKMLKMZAndLinkBudget(t *testing.T) {
	// 1. Valid KML (~2 km east-west at synthetic coordinates in open sea).
	parsed, err := ReadAndParse(strings.NewReader(sampleKML), "feeder.kml", MaxUploadBytes)
	if err != nil {
		t.Fatalf("ReadAndParse KML: %v", err)
	}
	if parsed.Name != "Feeder-Contoh-01" || parsed.PointCount != 3 {
		t.Fatalf("unexpected parsed metadata: %+v", parsed)
	}
	if math.Abs(parsed.DistanceKM-1.98) > 0.15 {
		t.Fatalf("expected ~1.98 km, got %.2f km", parsed.DistanceKM)
	}
	if !strings.Contains(parsed.GeoJSONSummary, `"LineString"`) {
		t.Fatalf("expected GeoJSON LineString summary, got %s", parsed.GeoJSONSummary)
	}

	// 2. Valid KMZ wrapping doc.kml.
	var zipBuf bytes.Buffer
	zw := zip.NewWriter(&zipBuf)
	fw, _ := zw.Create("doc.kml")
	_, _ = fw.Write([]byte(sampleKML))
	_ = zw.Close()

	parsedKMZ, err := ReadAndParse(&zipBuf, "feeder.kmz", MaxUploadBytes)
	if err != nil {
		t.Fatalf("ReadAndParse KMZ: %v", err)
	}
	if parsedKMZ.DistanceKM != parsed.DistanceKM {
		t.Fatalf("KMZ distance %.2f != KML %.2f", parsedKMZ.DistanceKM, parsed.DistanceKM)
	}

	// 3. Hard 5 MB size guard.
	oversized := bytes.Repeat([]byte("a"), int(MaxUploadBytes)+10)
	_, err = ReadAndParse(bytes.NewReader(oversized), "huge.kml", MaxUploadBytes)
	if !errors.Is(err, ErrTooLarge) {
		t.Fatalf("expected ErrTooLarge, got %v", err)
	}

	// 4. Malformed XML guard.
	_, err = ReadAndParse(strings.NewReader("<kml><broken"), "bad.kml", MaxUploadBytes)
	if !errors.Is(err, ErrInvalidKML) {
		t.Fatalf("expected ErrInvalidKML, got %v", err)
	}

	// 5. Link budget 1310nm & 1550nm with 1:8 splitter.
	sp := 2
	cn := 2
	lb1310, err := ComputeLinkBudget(LinkBudgetInput{
		DistanceKM:     2.0,
		WavelengthNM:   1310,
		SpliceCount:    &sp,
		ConnectorCount: &cn,
		SplitterRatio:  "1:8",
	})
	if err != nil {
		t.Fatalf("ComputeLinkBudget 1310: %v", err)
	}
	// 2*0.35 (0.70) + 2*0.10 (0.20) + 2*0.25 (0.50) + 10.5 = 11.90 dB
	if lb1310.TotalLossDB != 11.9 || lb1310.SOPStatus != "NORMAL" {
		t.Fatalf("unexpected 1310 link budget: %+v", lb1310)
	}

	lb1550, err := ComputeLinkBudget(LinkBudgetInput{
		DistanceKM:     10.0,
		WavelengthNM:   1550,
		SpliceCount:    &sp,
		ConnectorCount: &cn,
		SplitterRatio:  "1:64",
	})
	if err != nil {
		t.Fatalf("ComputeLinkBudget 1550: %v", err)
	}
	// 10*0.22 (2.2) + 0.2 + 0.5 + 20.5 = 23.4 dB -> NORMAL (<24)
	if lb1550.TotalLossDB != 23.4 || lb1550.SOPStatus != "NORMAL" {
		t.Fatalf("unexpected 1550 link budget: %+v", lb1550)
	}
}
