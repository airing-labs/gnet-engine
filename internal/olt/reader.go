package olt

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/airing-labs/fiberdoctor/pkg/driver"
	_ "github.com/airing-labs/fiberdoctor/pkg/driver/cdata"
	_ "github.com/airing-labs/fiberdoctor/pkg/driver/zte"
	"github.com/airing-labs/gnet-engine/internal/circuit"
)

// ErrCircuitOpen is returned immediately when an OLT endpoint's breaker is open.
var ErrCircuitOpen = errors.New("olt circuit breaker open")

// Target defines connection info for a registered OLT device.
type Target struct {
	ID       string
	Name     string
	Vendor   string // ZTE_C320 | CDATA
	Host     string
	Port     int
	Username string
	Password string
}

// ReadOnlyReader guarantees strictly read-only telemetry capture from OLT drivers.
// Write operations (AuthorizeONU / ExecuteRawCLI) are intentionally omitted.
type ReadOnlyReader interface {
	CaptureSummaryAndONUs(ctx context.Context, target Target) (*driver.OLTSummary, []driver.ONURecord, error)
}

// FiberDoctorReader wraps fiberdoctor OLT drivers with timeout 10s, circuit breaker, and secret redaction.
type FiberDoctorReader struct {
	Breaker        *circuit.Breaker
	TimeoutSeconds int
}

// NewFiberDoctorReader creates a read-only OLT reader with safe defaults.
func NewFiberDoctorReader() *FiberDoctorReader {
	return &FiberDoctorReader{
		Breaker:        circuit.NewBreaker(3, 30*time.Second),
		TimeoutSeconds: 10,
	}
}

// CaptureSummaryAndONUs executes strictly read-only GetSummary and ListONUs calls.
func (r *FiberDoctorReader) CaptureSummaryAndONUs(ctx context.Context, target Target) (*driver.OLTSummary, []driver.ONURecord, error) {
	if !r.Breaker.Allow(target.ID) {
		return nil, nil, fmt.Errorf("%w: olt %s", ErrCircuitOpen, target.ID)
	}

	vendorKey, err := mapVendorKey(target.Vendor)
	if err != nil {
		return nil, nil, err
	}

	timeoutSec := r.TimeoutSeconds
	if timeoutSec <= 0 || timeoutSec > 10 {
		timeoutSec = 10
	}
	port := target.Port
	if port <= 0 {
		port = 23
	}

	cfg := driver.OLTConfig{
		ID:             target.ID,
		Name:           target.Name,
		Vendor:         vendorKey,
		Host:           target.Host,
		TelnetPort:     port,
		TelnetUser:     target.Username,
		TelnetPass:     target.Password,
		TimeoutSeconds: timeoutSec,
	}

	drv, err := driver.GetDriver(cfg)
	if err != nil {
		r.Breaker.RecordFailure(target.ID)
		return nil, nil, redactSecretErr(err, target.Password)
	}

	reqCtx, cancel := context.WithTimeout(ctx, time.Duration(timeoutSec)*time.Second)
	defer cancel()

	summary, sumErr := drv.GetSummary(reqCtx)
	onus, listErr := drv.ListONUs(reqCtx)
	if listErr != nil {
		r.Breaker.RecordFailure(target.ID)
		return nil, nil, redactSecretErr(listErr, target.Password)
	}
	if sumErr != nil && summary == nil {
		// Summary failure is non-fatal if ListONUs succeeded, still record success.
		summary = &driver.OLTSummary{ID: target.ID, Name: target.Name, IP: target.Host, Vendor: target.Vendor}
	}
	r.Breaker.RecordSuccess(target.ID)
	return summary, onus, nil
}

func mapVendorKey(v string) (string, error) {
	switch strings.ToUpper(strings.TrimSpace(v)) {
	case "ZTE_C320", "ZTE":
		return "zte", nil
	case "CDATA":
		return "cdata", nil
	default:
		return "", fmt.Errorf("unsupported OLT vendor: %s", v)
	}
}

func redactSecretErr(err error, secret string) error {
	if err == nil {
		return nil
	}
	msg := err.Error()
	if secret != "" {
		msg = strings.ReplaceAll(msg, secret, "[REDACTED]")
	}
	return errors.New(msg)
}
