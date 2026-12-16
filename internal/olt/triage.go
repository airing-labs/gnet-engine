package olt

import (
	"fmt"
	"sort"
	"strings"

	"github.com/airing-labs/fiberdoctor/pkg/driver"
	"github.com/airing-labs/fiberdoctor/pkg/driver/cdata"
)

const (
	BucketKuat    = "KUAT"
	BucketWarning = "WARNING"
	BucketKritis  = "KRITIS"
	BucketLOS     = "LOS"
	BucketUnknown = "UNKNOWN"

	ClassDropcoreFault  = "GPON_DROPCORE_FAULT"
	ClassODCDegradation = "GPON_ODC_DEGRADATION"
	ClassFiberCut       = "FIBER_CUT_ABSOLUTE"
)

// SOPCounts holds optical power bucket totals across all ONUs on an OLT.
type SOPCounts struct {
	Kuat    int `json:"kuat"`
	Warning int `json:"warning"`
	Kritis  int `json:"kritis"`
	LOS     int `json:"los"`
	Unknown int `json:"unknown"`
}

// Incident groups optical degradation or outage by PON port (blast-radius).
type Incident struct {
	PONPort        string   `json:"pon_port"`
	Classification string   `json:"classification"`
	TotalONUs      int      `json:"total_onus"`
	OfflineONUs    int      `json:"offline_onus"`
	DegradedONUs   int      `json:"degraded_onus"`
	AffectedONUs   int      `json:"affected_onus"`
	SampleONUs     []string `json:"sample_onus"`
}

// TriageReport represents a strict read-only FiberDoctor diagnostic snapshot.
type TriageReport struct {
	OLTID     string             `json:"olt_id"`
	OLTName   string             `json:"olt_name"`
	Vendor    string             `json:"vendor"`
	ReadOnly  bool               `json:"read_only"`
	Summary   *driver.OLTSummary `json:"summary,omitempty"`
	SOPCounts SOPCounts          `json:"sop_counts"`
	Incidents []Incident         `json:"incidents"`
	ONUs      []driver.ONURecord `json:"onus"`
}

// ClassifyOptical classifies an ONU into KUAT, WARNING, KRITIS, LOS, or UNKNOWN
// per SPEC_P1 optical thresholds (RxOLT preferred, fallback RxONU).
func ClassifyOptical(status string, rxOLT, rxONU *float64) (string, *float64) {
	lower := strings.ToLower(strings.TrimSpace(status))
	if lower == "los" || lower == "offline" || lower == "dyinggasp" || lower == "dying_gasp" {
		return BucketLOS, nil
	}
	rx := rxOLT
	if rx == nil {
		rx = rxONU
	}
	if rx == nil {
		return BucketUnknown, nil
	}
	switch {
	case *rx >= -24.0:
		return BucketKuat, rx
	case *rx > -27.0:
		return BucketWarning, rx
	default:
		return BucketKritis, rx
	}
}

type ponStats struct {
	total    int
	offline  int
	degraded int
	samples  []string
}

// AnalyzeTriage computes SOP optical buckets and per-PON blast-radius incidents.
func AnalyzeTriage(oltID, oltName, vendor string, summary *driver.OLTSummary, onus []driver.ONURecord) TriageReport {
	report := TriageReport{
		OLTID:     oltID,
		OLTName:   oltName,
		Vendor:    vendor,
		ReadOnly:  true,
		Summary:   summary,
		Incidents: make([]Incident, 0),
		ONUs:      onus,
	}
	if report.ONUs == nil {
		report.ONUs = make([]driver.ONURecord, 0)
	}

	byPort := make(map[string]*ponStats)
	for _, onu := range report.ONUs {
		pon := fmt.Sprintf("%d/%d/%d", onu.PON.Slot, onu.PON.Subslot, onu.PON.Port)
		st, ok := byPort[pon]
		if !ok {
			st = &ponStats{}
			byPort[pon] = st
		}
		st.total++

		bucket, _ := ClassifyOptical(onu.Status, onu.RxOLT, onu.RxONU)
		switch bucket {
		case BucketKuat:
			report.SOPCounts.Kuat++
		case BucketWarning:
			report.SOPCounts.Warning++
			st.degraded++
			if len(st.samples) < 5 {
				st.samples = append(st.samples, onu.ONUID)
			}
		case BucketKritis:
			report.SOPCounts.Kritis++
			st.degraded++
			if len(st.samples) < 5 {
				st.samples = append(st.samples, onu.ONUID)
			}
		case BucketLOS:
			report.SOPCounts.LOS++
			st.offline++
			if len(st.samples) < 5 {
				st.samples = append(st.samples, onu.ONUID)
			}
		default:
			report.SOPCounts.Unknown++
		}
	}

	ports := make([]string, 0, len(byPort))
	for p := range byPort {
		ports = append(ports, p)
	}
	sort.Strings(ports)

	for _, p := range ports {
		st := byPort[p]
		affected := st.offline + st.degraded
		if affected == 0 {
			continue
		}
		var class string
		switch {
		case st.offline >= 5:
			class = ClassFiberCut
		case affected >= 5:
			class = ClassODCDegradation
		case affected <= 2:
			class = ClassDropcoreFault
		default:
			class = ClassODCDegradation
		}
		report.Incidents = append(report.Incidents, Incident{
			PONPort:        p,
			Classification: class,
			TotalONUs:      st.total,
			OfflineONUs:    st.offline,
			DegradedONUs:   st.degraded,
			AffectedONUs:   affected,
			SampleONUs:     st.samples,
		})
	}

	return report
}

// ConvertCDataSummaryToONUs maps C-Data ONT summary records into canonical driver.ONURecord entries.
func ConvertCDataSummaryToONUs(oltName string, sum cdata.ONTInfoSummary) []driver.ONURecord {
	out := make([]driver.ONURecord, 0, len(sum.ONTs))
	for _, ont := range sum.ONTs {
		out = append(out, driver.ONURecord{
			OLT:         oltName,
			ONUID:       fmt.Sprintf("%d/%d/%d:%d", ont.Frame, ont.Slot, ont.Port, ont.ONTID),
			PON:         driver.PONLocation{Slot: ont.Frame, Subslot: ont.Slot, Port: ont.Port, Index: ont.ONTID},
			SN:          ont.SN,
			Description: ont.Description,
			Status:      ont.Status(),
			RxOLT:       ont.OLTRxOntPower,
			RxONU:       ont.RxPower,
		})
	}
	return out
}
