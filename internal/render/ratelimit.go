package render

import (
	"fmt"

	"github.com/rnet/burst-calc/internal/calc"
)

// FormatRateLimit memformat CalcResult menjadi string rate-limit RouterOS
// kanonik: rx/tx adalah upload/download, lalu burst, threshold, burst-time,
// priority, dan limit-at. Contoh golden 5M/10M:
//
//	5M/10M 10M/20M 3750k/7500k 8/8 8 2500k/5000k
func FormatRateLimit(result calc.CalcResult) string {
	u := result.Upload
	d := result.Download
	return fmt.Sprintf("%s %s %s %d/%d %d %s",
		calc.FormatRatePair(u.MaxKbps, d.MaxKbps),
		calc.FormatRatePair(u.BurstKbps, d.BurstKbps),
		calc.FormatRatePairK(u.ThresholdKbps, d.ThresholdKbps),
		result.Input.BurstTimeSec, result.Input.BurstTimeSec,
		result.Input.Priority,
		calc.FormatRatePairK(u.LimitAtKbps, d.LimitAtKbps),
	)
}

// RateLimitRenderer merender string rate-limit saja.
type RateLimitRenderer struct{}

// ID mengembalikan ID format rate-limit.
func (RateLimitRenderer) ID() string { return FormatIDRateLimit }

// Render menghasilkan string rate-limit kanonik.
func (RateLimitRenderer) Render(result calc.CalcResult) (string, error) {
	return FormatRateLimit(result), nil
}

// PPPSecretSnippet membentuk baris RouterOS untuk mengatur remote-address PPP
// secret. Baris hanya dibuat jika username dan targetIpv4 tersedia.
func PPPSecretSnippet(result calc.CalcResult) (string, bool) {
	return pppSecretSnippet(result.Input)
}

func pppSecretSnippet(input calc.CalcInput) (string, bool) {
	if input.Username == "" || input.TargetIPv4 == "" {
		return "", false
	}
	return fmt.Sprintf(`/ppp secret set [find name="%s"] remote-address=%s`, input.Username, input.TargetIPv4), true
}
