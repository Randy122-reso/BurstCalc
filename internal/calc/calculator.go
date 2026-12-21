package calc

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
)

// Calculator menghitung CalcResult dari CalcInput. Implementasi utama adalah
// DefaultCalculator; semua hitungan memakai aritmetika integer.
type Calculator interface {
	Calculate(input CalcInput) (CalcResult, error)
}

// DefaultCalculator adalah implementasi Calculator standar BurstCalc.
type DefaultCalculator struct{}

// NewCalculator membuat Calculator standar.
func NewCalculator() *DefaultCalculator {
	return &DefaultCalculator{}
}

// Calculate menormalkan, memvalidasi, lalu menghitung hasil burst. Snippet
// belum diisi di sini; service merender semua snippet dari CalcResult yang
// sama.
func (c *DefaultCalculator) Calculate(input CalcInput) (CalcResult, error) {
	normalized, fieldErrs := Prepare(input)
	if len(fieldErrs) > 0 {
		return CalcResult{}, &ValidationError{Errors: fieldErrs}
	}
	return Compute(normalized), nil
}

// Compute menghitung CalcResult dari input yang sudah dinormalkan dan valid.
// Semua snippet masih kosong; ResultID dihitung dari JSON kanonik input.
func Compute(input CalcInput) CalcResult {
	upload := computeDirection(input.Upload, input.ThresholdPct, input.LimitAtPct)
	download := computeDirection(input.Download, input.ThresholdPct, input.LimitAtPct)

	return CalcResult{
		Input:    input,
		Upload:   upload,
		Download: download,
		Warnings: buildWarnings(input),
		ResultID: ResultID(input),
	}
}

func computeDirection(d DirectionInput, thresholdPct, limitAtPct int) DirectionResult {
	return DirectionResult{
		MaxKbps:       d.MaxKbps,
		BurstKbps:     roundHalfUpPercent(d.MaxKbps, d.BurstRatioPct),
		ThresholdKbps: roundHalfUpPercent(d.MaxKbps, thresholdPct),
		LimitAtKbps:   roundHalfUpPercent(d.MaxKbps, limitAtPct),
	}
}

// roundHalfUpPercent menghitung (value * pct + 50) / 100 dengan setengah ke
// atas. Perkalian memakai int64 agar tidak overflow di 32-bit.
func roundHalfUpPercent(value, pct int) int {
	return int((int64(value)*int64(pct) + 50) / 100)
}

func buildWarnings(input CalcInput) []string {
	warnings := make([]string, 0, 4)
	directions := []struct {
		label string
		ratio int
	}{
		{label: "upload", ratio: input.Upload.BurstRatioPct},
		{label: "download", ratio: input.Download.BurstRatioPct},
	}
	for _, d := range directions {
		if d.ratio == MinBurstRatioPct {
			warnings = append(warnings, fmt.Sprintf("%s: rasio burst 100%% membuat burst sama dengan max; tidak ada burst efektif.", d.label))
		}
	}
	return warnings
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
