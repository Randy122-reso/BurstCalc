package calc

import (
	"fmt"
	"strconv"
	"strings"
)

// MaxParseRateKbps adalah batas atas nilai rate yang diterima parser.
const MaxParseRateKbps = 100000000

// FormatRate memformat rate utama (rate dan burst-rate): kelipatan 1000
// ditulis dengan akhiran M (contoh 1000 -> 1M, 10000 -> 10M), nilai lain
// ditulis dengan akhiran k (contoh 999 -> 999k, 7500 -> 7500k), dan nol
// ditulis "0".
func FormatRate(kbps int) string {
	if kbps <= 0 {
		return "0"
	}
	if kbps >= 1000 && kbps%1000 == 0 {
		return strconv.Itoa(kbps/1000) + "M"
	}
	return strconv.Itoa(kbps) + "k"
}

// FormatRateK memformat rate pendukung (threshold dan limit-at) yang selalu
// ditulis dengan akhiran k agar sesuai contoh golden RouterOS
// (3750k/7500k dan 2500k/5000k). Nol ditulis "0" mengikuti default RouterOS.
func FormatRateK(kbps int) string {
	if kbps <= 0 {
		return "0"
	}
	return strconv.Itoa(kbps) + "k"
}

// FormatRatePair memformat pasangan rx/tx (upload/download) untuk rate utama.
func FormatRatePair(rxKbps, txKbps int) string {
	return FormatRate(rxKbps) + "/" + FormatRate(txKbps)
}

// FormatRatePairK memformat pasangan rx/tx untuk threshold dan limit-at.
func FormatRatePairK(rxKbps, txKbps int) string {
	return FormatRateK(rxKbps) + "/" + FormatRateK(txKbps)
}

// ParseRate mem-parse string rate RouterOS (contoh "7500k", "10M", "1G",
// "1.5M", "0") menjadi integer kbps. Pembulatan pecahan memakai setengah ke
// atas. Satuan polos dianggap kbps agar konsisten dengan format internal.
func ParseRate(s string) (int, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, fmt.Errorf("rate kosong")
	}
	i := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	if i == 0 {
		return 0, fmt.Errorf("rate %q tidak valid", s)
	}
	intPart, err := strconv.ParseInt(s[:i], 10, 64)
	if err != nil {
		return 0, fmt.Errorf("rate %q tidak valid", s)
	}

	var fracPart int64
	fracDigits := 0
	if i < len(s) && s[i] == '.' {
		i++
		start := i
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
		}
		fracDigits = i - start
		if fracDigits == 0 || fracDigits > 6 {
			return 0, fmt.Errorf("rate %q tidak valid", s)
		}
		fracPart, err = strconv.ParseInt(s[start:i], 10, 64)
		if err != nil {
			return 0, fmt.Errorf("rate %q tidak valid", s)
		}
	}

	var mult int64
	switch strings.ToLower(s[i:]) {
	case "":
		mult = 1
	case "k":
		mult = 1
	case "m":
		mult = 1000
	case "g":
		mult = 1000000
	default:
		return 0, fmt.Errorf("satuan rate %q tidak dikenal", s[i:])
	}

	if intPart > int64(MaxParseRateKbps)/mult {
		return 0, fmt.Errorf("rate %q melebihi batas", s)
	}

	pow := int64(1)
	for j := 0; j < fracDigits; j++ {
		pow *= 10
	}
	numerator := intPart*mult*pow + fracPart*mult
	kbps := (numerator + pow/2) / pow
	if kbps > MaxParseRateKbps {
		return 0, fmt.Errorf("rate %q melebihi batas", s)
	}
	return int(kbps), nil
}

// ParseRatePair mem-parse pasangan rate "rx/tx" menjadi dua nilai kbps.
func ParseRatePair(s string) (int, int, error) {
	parts := strings.Split(strings.TrimSpace(s), "/")
	if len(parts) != 2 {
		return 0, 0, fmt.Errorf("pasangan rate %q tidak valid", s)
	}
	rx, err := ParseRate(parts[0])
	if err != nil {
		return 0, 0, err
	}
	tx, err := ParseRate(parts[1])
	if err != nil {
		return 0, 0, err
	}
	return rx, tx, nil
}
