package olt

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/airing-labs/fiberdoctor/pkg/driver"
	"github.com/airing-labs/fiberdoctor/pkg/driver/cdata"
	"github.com/airing-labs/fiberdoctor/pkg/driver/zte"
	"github.com/airing-labs/gnet-engine/internal/circuit"
)

// AT-10: Synthetic RFC 5737 golden fixtures for ZTE C320 and C-Data verify
// optical classification, blast-radius incident grouping, and strict read-only usage.
func TestAT10_FiberDoctorGoldenTriageAndReadOnly(t *testing.T) {
	// Golden synthetic output of `show gpon onu state` covering 3 PON ports:
	// - 1/2/1: 1 degraded ONU (dropcore fault)
	// - 1/2/2: 5 degraded ONUs (1 offline, 4 warning/kritis -> ODC degradation)
	// - 1/2/3: 5 offline/LOS ONUs -> FIBER_CUT_ABSOLUTE
	zteStateRaw := `
OnuIndex   Admin State  OMCC State  Phase State  Channel
--------------------------------------------------------------
1/2/1:1     enable       enable      working      1(GPON)
1/2/1:2     enable       enable      working      1(GPON)
1/2/2:1     enable       enable      working      1(GPON)
1/2/2:2     enable       enable      working      1(GPON)
1/2/2:3     enable       enable      working      1(GPON)
1/2/2:4     enable       enable      working      1(GPON)
1/2/2:5     enable       disable     OffLine      1(GPON)
1/2/3:1     enable       disable     LOS          1(GPON)
1/2/3:2     enable       disable     LOS          1(GPON)
1/2/3:3     enable       disable     OffLine      1(GPON)
1/2/3:4     enable       disable     DyingGasp    1(GPON)
1/2/3:5     enable       disable     LOS          1(GPON)
`

	onus, err := zte.ParseZTEONUState(zteStateRaw, "OLT-SYNTH-ZTE")
	if err != nil {
		t.Fatalf("ParseZTEONUState: %v", err)
	}
	if len(onus) != 12 {
		t.Fatalf("expected 12 parsed ONUs, got %d", len(onus))
	}

	// Attach synthetic optical readings matching the 3 blast-radius scenarios.
	fPtr := func(v float64) *float64 { return &v }
	optByID := map[string]*float64{
		"1/2/1:1": fPtr(-20.5), // KUAT
		"1/2/1:2": fPtr(-28.0), // KRITIS (1 ONU -> GPON_DROPCORE_FAULT)
		"1/2/2:1": fPtr(-25.1), // WARNING
		"1/2/2:2": fPtr(-25.8), // WARNING
		"1/2/2:3": fPtr(-27.4), // KRITIS
		"1/2/2:4": fPtr(-28.9), // KRITIS
		// 1/2/2:5 is OffLine (1 offline + 4 degraded = 5 affected -> GPON_ODC_DEGRADATION)
	}
	for i := range onus {
		if rx, ok := optByID[onus[i].ONUID]; ok {
			onus[i].RxOLT = rx
		}
	}

	report := AnalyzeTriage("olt_1", "OLT-SYNTH-ZTE", "ZTE_C320", &driver.OLTSummary{
		ID:   "olt_1",
		Name: "OLT-SYNTH-ZTE",
		IP:   "192.0.2.50", // RFC 5737 TEST-NET-1
	}, onus)

	if !report.ReadOnly {
		t.Fatalf("expected ReadOnly=true")
	}
	if report.SOPCounts.Kuat != 1 || report.SOPCounts.Warning != 2 || report.SOPCounts.Kritis != 3 || report.SOPCounts.LOS != 6 {
		t.Fatalf("unexpected SOP counts: %+v", report.SOPCounts)
	}
	if len(report.Incidents) != 3 {
		t.Fatalf("expected 3 PON incidents, got %d: %+v", len(report.Incidents), report.Incidents)
	}

	gotClass := map[string]string{}
	for _, inc := range report.Incidents {
		gotClass[inc.PONPort] = inc.Classification
	}
	if gotClass["1/2/1"] != ClassDropcoreFault || gotClass["1/2/2"] != ClassODCDegradation || gotClass["1/2/3"] != ClassFiberCut {
		t.Fatalf("unexpected blast-radius classifications: %+v", gotClass)
	}

	// Synthetic C-Data FD16xx golden fixture verification.
	cdataRaw := `
F/S   Port ONT-ID SN            Control  Run      Config   Match    LastDownTime Description
-------------------------------------------------------------------------------------------
0/0   2    1      XSYNT00000001 Active   Offline  success  match    2026-11-30   CUST-A
0/0   2    2      XSYNT00000002 Active   Offline  success  match    2026-11-30   CUST-B
0/0   2    3      XSYNT00000003 Active   Offline  success  match    2026-11-30   CUST-C
0/0   2    4      XSYNT00000004 Active   Offline  success  match    2026-11-30   CUST-D
0/0   2    5      XSYNT00000005 Active   Offline  success  match    2026-11-30   CUST-E
0/0   2    6      XSYNT00000006 Active   Online   success  match    -            CUST-F
Total: 6, online: 1, deactive: 0, success: 6, failed: 0
`
	cdSum := cdata.ParseONTInfoSummary(cdataRaw)
	cdONUs := ConvertCDataSummaryToONUs("OLT-SYNTH-CDATA", cdSum)
	if len(cdONUs) != 6 {
		t.Fatalf("expected 6 C-Data ONUs, got %d", len(cdONUs))
	}
	cdReport := AnalyzeTriage("olt_2", "OLT-SYNTH-CDATA", "CDATA", nil, cdONUs)
	if len(cdReport.Incidents) != 1 || cdReport.Incidents[0].Classification != ClassFiberCut {
		t.Fatalf("expected C-Data FIBER_CUT_ABSOLUTE incident, got %+v", cdReport.Incidents)
	}
}

// Verify FiberDoctorReader enforces circuit breaker and zero write calls exist in internal/olt.
func TestAT10_ReadOnlyGuardAndCircuitBreaker(t *testing.T) {
	reader := &FiberDoctorReader{
		Breaker:        circuit.NewBreaker(2, 5*time.Second),
		TimeoutSeconds: 1,
	}
	// Trigger breaker open manually via unsupported/failing calls or RecordFailure.
	reader.Breaker.RecordFailure("olt_down")
	reader.Breaker.RecordFailure("olt_down")

	_, _, err := reader.CaptureSummaryAndONUs(context.Background(), Target{
		ID:     "olt_down",
		Vendor: "ZTE_C320",
		Host:   "192.0.2.99",
	})
	if !errors.Is(err, ErrCircuitOpen) {
		t.Fatalf("expected ErrCircuitOpen, got %v", err)
	}

	// Ensure production code in internal/olt never references AuthorizeONU or ExecuteRawCLI.
	for _, fname := range []string{"reader.go", "triage.go"} {
		b, readErr := os.ReadFile(filepath.Join(".", fname))
		if readErr != nil {
			t.Fatalf("read %s: %v", fname, readErr)
		}
		txt := string(b)
		if strings.Contains(txt, ".AuthorizeONU(") || strings.Contains(txt, ".ExecuteRawCLI(") {
			t.Fatalf("read-only violation: %s calls write method on OLT driver", fname)
		}
	}
}
