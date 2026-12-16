package billing

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"time"
)

// ComputePPN calculates integer Rupiah PPN using basis points (e.g. 1100 = 11%, 1200 = 12%)
// with deterministic half-up rounding.
func ComputePPN(dppAmount, ppnRateBPS int64) (ppnAmount, totalAmount int64) {
	if dppAmount <= 0 || ppnRateBPS <= 0 {
		return 0, dppAmount
	}
	ppnAmount = (dppAmount*ppnRateBPS + 5000) / 10000
	totalAmount = dppAmount + ppnAmount
	return ppnAmount, totalAmount
}

// GenerateInvoiceNumber builds a unique human-readable invoice number per period.
func GenerateInvoiceNumber(now time.Time) string {
	var b [3]byte
	_, _ = rand.Read(b[:])
	return fmt.Sprintf("INV-%s-%s", now.UTC().Format("200601"), hex.EncodeToString(b[:]))
}
