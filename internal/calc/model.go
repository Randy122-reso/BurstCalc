// Package calc berisi model input, validasi, format rate, dan rumus burst
// BurstCalc. Semua nilai rate disimpan sebagai integer kbps (1M = 1000k).
package calc

import (
	"encoding/json"
	"fmt"
	"net/netip"
	"regexp"
	"strings"
)

const (
	// SchemaVersion adalah versi schema state browser (preset, journal,
	// settings) yang didukung BurstCalc 1.0.0.
	SchemaVersion = 1

	// MinMaxKbps dan MaxMaxKbps membatasi rate maksimum per arah.
	MinMaxKbps = 64
	MaxMaxKbps = 10000000

	// Batas dan default rasio burst (persen dari max).
	MinBurstRatioPct     = 100
	MaxBurstRatioPct     = 400
	DefaultBurstRatioPct = 200

	// Batas dan default threshold (persen dari max, bukan dari burst).
	MinThresholdPct     = 10
	MaxThresholdPct     = 95
	DefaultThresholdPct = 75

	// Batas dan default limit-at (persen dari max per arah).
	MinLimitAtPct     = 1
	MaxLimitAtPct     = 100
	DefaultLimitAtPct = 50

	// Batas dan default burst-time dalam detik.
	MinBurstTimeSec     = 1
	MaxBurstTimeSec     = 60
	DefaultBurstTimeSec = 8

	// Batas dan default prioritas RouterOS (1 tertinggi, 8 terendah).
	MinPriority     = 1
	MaxPriority     = 8
	DefaultPriority = 8

	// DefaultProfileName adalah nama profil pada input bawaan.
	DefaultProfileName = "contoh-5m"
)

var (
	profileNamePattern = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)
	usernamePattern    = regexp.MustCompile(`^[A-Za-z0-9._@-]{1,64}$`)
	macAddressPattern  = regexp.MustCompile(`^([0-9A-Fa-f]{2}[:-]){5}[0-9A-Fa-f]{2}$`)
)

// DirectionInput adalah input untuk satu arah (upload/rx atau download/tx).
type DirectionInput struct {
	MaxKbps       int `json:"maxKbps"`       // 64..10000000
	BurstRatioPct int `json:"burstRatioPct"` // 100..400, default 200
}

// CalcInput adalah input kalkulasi. Field persen yang bernilai nol dianggap
// belum diisi dan diganti dengan default oleh Normalize.
type CalcInput struct {
	ProfileName  string         `json:"profileName"` // pola A-Za-z0-9._-, 1..64
	Upload       DirectionInput `json:"upload"`
	Download     DirectionInput `json:"download"`
	ThresholdPct int            `json:"thresholdPct"` // 10..95, default 75
	LimitAtPct   int            `json:"limitAtPct"`   // 1..100, default 50
	BurstTimeSec int            `json:"burstTimeSec"` // 1..60, default 8
	Priority     int            `json:"priority"`     // 1..8, default 8
	Username     string         `json:"username"`     // opsional, pola aman
	TargetIPv4   string         `json:"targetIpv4"`   // opsional
	MACAddress   string         `json:"macAddress"`   // opsional
}

// DirectionResult adalah hasil hitung untuk satu arah.
type DirectionResult struct {
	MaxKbps       int `json:"maxKbps"`
	BurstKbps     int `json:"burstKbps"`
	ThresholdKbps int `json:"thresholdKbps"`
	LimitAtKbps   int `json:"limitAtKbps"`
}

// SnippetSet adalah semua snippet yang dirender dari satu CalcResult.
type SnippetSet struct {
	RateLimit      string `json:"rateLimit"`
	PPPProfile     string `json:"pppProfile"`
	HotspotProfile string `json:"hotspotProfile"`
	SimpleQueue    string `json:"simpleQueue"`
	Radius         string `json:"radius"`
	StaticIP       string `json:"staticIp"`
}

// CalcResult adalah sumber tunggal untuk ringkasan, snippet, dan apply.
type CalcResult struct {
	Input    CalcInput       `json:"input"`
	Upload   DirectionResult `json:"upload"`
	Download DirectionResult `json:"download"`
	Snippets SnippetSet      `json:"snippets"`
	Warnings []string        `json:"warnings"`
	ResultID string          `json:"resultId"` // SHA-256 JSON kanonik input
}

// Preset adalah preset pengguna yang disimpan di localStorage browser.
type Preset struct {
	SchemaVersion int       `json:"schemaVersion"` // wajib 1
	ID            string    `json:"id"`            // UUID
	Name          string    `json:"name"`          // unik case-insensitive
	Input         CalcInput `json:"input"`
	UpdatedAt     string    `json:"updatedAt"` // RFC3339
}

// JournalEntry adalah satu entri journal lokal browser.
type JournalEntry struct {
	SchemaVersion int        `json:"schemaVersion"` // wajib 1
	ID            string     `json:"id"`            // UUID
	CreatedAt     string     `json:"createdAt"`     // RFC3339
	Kind          string     `json:"kind"`          // calc, apply, restore
	Summary       string     `json:"summary"`       // maksimum 160 karakter
	Result        CalcResult `json:"result"`
	TargetKind    string     `json:"targetKind"` // ppp, hotspot, queue, kosong
	TargetName    string     `json:"targetName"`
	PreviousValue string     `json:"previousValue"`
	AppliedValue  string     `json:"appliedValue"`
}

// FieldError adalah satu kesalahan validasi pada field tertentu.
type FieldError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

// ValidationError membungkus satu atau lebih kesalahan validasi input.
type ValidationError struct {
	Errors []FieldError `json:"errors"`
}

func (e *ValidationError) Error() string {
	if len(e.Errors) == 0 {
		return "input tidak valid"
	}
	parts := make([]string, 0, len(e.Errors))
	for _, fe := range e.Errors {
		parts = append(parts, fe.Field+": "+fe.Message)
	}
	return "input tidak valid: " + strings.Join(parts, "; ")
}

// DefaultInput mengembalikan input awal 5M/10M dengan semua default.
func DefaultInput() CalcInput {
	return CalcInput{
		ProfileName: DefaultProfileName,
		Upload: DirectionInput{
			MaxKbps:       5000,
			BurstRatioPct: DefaultBurstRatioPct,
		},
		Download: DirectionInput{
			MaxKbps:       10000,
			BurstRatioPct: DefaultBurstRatioPct,
		},
		ThresholdPct: DefaultThresholdPct,
		LimitAtPct:   DefaultLimitAtPct,
		BurstTimeSec: DefaultBurstTimeSec,
		Priority:     DefaultPriority,
	}
}

// Normalize mengisi default untuk field persen/durasi/prioritas yang nol dan
// menormalkan format MAC serta IPv4. Normalize tidak memvalidasi rentang.
func Normalize(input CalcInput) CalcInput {
	if input.Upload.BurstRatioPct == 0 {
		input.Upload.BurstRatioPct = DefaultBurstRatioPct
	}
	if input.Download.BurstRatioPct == 0 {
		input.Download.BurstRatioPct = DefaultBurstRatioPct
	}
	if input.ThresholdPct == 0 {
		input.ThresholdPct = DefaultThresholdPct
	}
	if input.LimitAtPct == 0 {
		input.LimitAtPct = DefaultLimitAtPct
	}
	if input.BurstTimeSec == 0 {
		input.BurstTimeSec = DefaultBurstTimeSec
	}
	if input.Priority == 0 {
		input.Priority = DefaultPriority
	}
	if input.MACAddress != "" && macAddressPattern.MatchString(input.MACAddress) {
		input.MACAddress = strings.ToUpper(strings.ReplaceAll(input.MACAddress, "-", ":"))
	}
	if input.TargetIPv4 != "" {
		if addr, err := netip.ParseAddr(input.TargetIPv4); err == nil && addr.Is4() && addr.Zone() == "" {
			input.TargetIPv4 = addr.String()
		}
	}
	return input
}

// Prepare menormalkan input lalu memvalidasinya. Input yang dikembalikan
// adalah input kanonik yang dipakai untuk hitung dan hash ResultID.
func Prepare(input CalcInput) (CalcInput, []FieldError) {
	normalized := Normalize(input)
	return normalized, validateNormalized(normalized)
}

// Validate menormalkan input lalu mengembalikan daftar kesalahan validasi.
func Validate(input CalcInput) []FieldError {
	_, errs := Prepare(input)
	return errs
}

func validateNormalized(input CalcInput) []FieldError {
	var errs []FieldError
	add := func(field, msg string) {
		errs = append(errs, FieldError{Field: field, Message: msg})
	}

	switch {
	case input.ProfileName == "":
		add("profileName", "wajib diisi")
	case !profileNamePattern.MatchString(input.ProfileName):
		add("profileName", "hanya boleh A-Z, a-z, 0-9, titik, garis bawah, dan tanda hubung; panjang 1 sampai 64 karakter")
	}

	validateDirection := func(prefix string, d DirectionInput) {
		switch {
		case d.MaxKbps < MinMaxKbps || d.MaxKbps > MaxMaxKbps:
			add(prefix+".maxKbps", fmt.Sprintf("harus di antara %d dan %d kbps", MinMaxKbps, MaxMaxKbps))
		}
		switch {
		case d.BurstRatioPct < MinBurstRatioPct || d.BurstRatioPct > MaxBurstRatioPct:
			add(prefix+".burstRatioPct", fmt.Sprintf("harus di antara %d dan %d persen", MinBurstRatioPct, MaxBurstRatioPct))
		}
	}
	validateDirection("upload", input.Upload)
	validateDirection("download", input.Download)

	switch {
	case input.ThresholdPct < MinThresholdPct || input.ThresholdPct > MaxThresholdPct:
		add("thresholdPct", fmt.Sprintf("harus di antara %d dan %d persen", MinThresholdPct, MaxThresholdPct))
	}
	switch {
	case input.LimitAtPct < MinLimitAtPct || input.LimitAtPct > MaxLimitAtPct:
		add("limitAtPct", fmt.Sprintf("harus di antara %d dan %d persen", MinLimitAtPct, MaxLimitAtPct))
	}
	switch {
	case input.BurstTimeSec < MinBurstTimeSec || input.BurstTimeSec > MaxBurstTimeSec:
		add("burstTimeSec", fmt.Sprintf("harus di antara %d dan %d detik", MinBurstTimeSec, MaxBurstTimeSec))
	}
	switch {
	case input.Priority < MinPriority || input.Priority > MaxPriority:
		add("priority", fmt.Sprintf("harus di antara %d dan %d", MinPriority, MaxPriority))
	}

	if input.Username != "" && !usernamePattern.MatchString(input.Username) {
		add("username", "hanya boleh A-Z, a-z, 0-9, titik, garis bawah, @, dan tanda hubung; panjang 1 sampai 64 karakter")
	}
	if input.TargetIPv4 != "" {
		addr, err := netip.ParseAddr(input.TargetIPv4)
		if err != nil || !addr.Is4() || addr.Zone() != "" {
			add("targetIpv4", "harus alamat IPv4 literal yang valid")
		}
	}
	if input.MACAddress != "" && !macAddressPattern.MatchString(input.MACAddress) {
		add("macAddress", "harus format MAC 6 oktet hex, contoh AA:BB:CC:DD:EE:FF")
	}
	return errs
}

// ResultID menghitung SHA-256 dari JSON kanonik CalcInput yang sudah
// dinormalkan. Input harus sudah melalui Prepare/Normalize.
func ResultID(normalized CalcInput) string {
	return hashCanonical(normalized)
}

func hashCanonical(v any) string {
	data, err := json.Marshal(v)
	if err != nil {
		// Struct berisi tipe primitif sehingga json.Marshal tidak mungkin gagal.
		panic("calc: marshal kanonik gagal: " + err.Error())
	}
	return sha256Hex(data)
}

// PresetDefinition adalah preset bawaan yang disediakan server.
type PresetDefinition struct {
	ID    string    `json:"id"`
	Name  string    `json:"name"`
	Input CalcInput `json:"input"`
}

// DefaultPresets mengembalikan empat preset bawaan dalam format
// upload/download.
func DefaultPresets() []PresetDefinition {
	specs := []struct {
		id      string
		name    string
		profile string
		upload  int
		down    int
	}{
		{id: "bawaan-5m-10m", name: "5M/10M", profile: "paket-5m", upload: 5000, down: 10000},
		{id: "bawaan-10m-20m", name: "10M/20M", profile: "paket-10m", upload: 10000, down: 20000},
		{id: "bawaan-15m-30m", name: "15M/30M", profile: "paket-15m", upload: 15000, down: 30000},
		{id: "bawaan-25m-50m", name: "25M/50M", profile: "paket-25m", upload: 25000, down: 50000},
	}
	presets := make([]PresetDefinition, 0, len(specs))
	for _, sp := range specs {
		input := DefaultInput()
		input.ProfileName = sp.profile
		input.Upload.MaxKbps = sp.upload
		input.Download.MaxKbps = sp.down
		presets = append(presets, PresetDefinition{
			ID:    sp.id,
			Name:  sp.name,
			Input: input,
		})
	}
	return presets
}
