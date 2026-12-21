package calc

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestGoldenExampleNumbers(t *testing.T) {
	input := DefaultInput()
	result, err := NewCalculator().Calculate(input)
	if err != nil {
		t.Fatalf("Calculate gagal: %v", err)
	}

	wantUpload := DirectionResult{MaxKbps: 5000, BurstKbps: 10000, ThresholdKbps: 3750, LimitAtKbps: 2500}
	wantDownload := DirectionResult{MaxKbps: 10000, BurstKbps: 20000, ThresholdKbps: 7500, LimitAtKbps: 5000}
	if result.Upload != wantUpload {
		t.Errorf("upload = %+v, want %+v", result.Upload, wantUpload)
	}
	if result.Download != wantDownload {
		t.Errorf("download = %+v, want %+v", result.Download, wantDownload)
	}
	if len(result.Warnings) != 0 {
		t.Errorf("warnings golden = %v, want kosong", result.Warnings)
	}
	if result.Warnings == nil {
		t.Error("warnings harus slice kosong bukan nil")
	}
	if len(result.ResultID) != 64 {
		t.Errorf("ResultID panjang = %d, want 64", len(result.ResultID))
	}
}

func TestBurstRatio100Percent(t *testing.T) {
	input := DefaultInput()
	input.Upload.BurstRatioPct = 100
	input.Download.BurstRatioPct = 100
	result, err := NewCalculator().Calculate(input)
	if err != nil {
		t.Fatalf("Calculate gagal: %v", err)
	}
	if result.Upload.BurstKbps != result.Upload.MaxKbps {
		t.Errorf("burst upload = %d, want sama dengan max %d", result.Upload.BurstKbps, result.Upload.MaxKbps)
	}
	if result.Download.BurstKbps != result.Download.MaxKbps {
		t.Errorf("burst download = %d, want sama dengan max %d", result.Download.BurstKbps, result.Download.MaxKbps)
	}
	joined := strings.Join(result.Warnings, "\n")
	if !strings.Contains(joined, "tidak ada burst efektif") {
		t.Errorf("warnings = %v, harus memuat 'tidak ada burst efektif'", result.Warnings)
	}
}

func TestThresholdComputedFromMaxNotBurst(t *testing.T) {
	input := DefaultInput()
	input.Upload.MaxKbps = 8000
	input.Upload.BurstRatioPct = 300
	input.ThresholdPct = 50
	result := Compute(Normalize(input))
	if result.Upload.BurstKbps != 24000 {
		t.Fatalf("burst = %d, want 24000", result.Upload.BurstKbps)
	}
	if result.Upload.ThresholdKbps != 4000 {
		t.Errorf("threshold = %d, want 4000 (50%% dari max 8000, bukan dari burst)", result.Upload.ThresholdKbps)
	}
}

func TestLimitAtComputedFromMaxPerDirection(t *testing.T) {
	input := DefaultInput()
	input.Upload.MaxKbps = 3000
	input.Download.MaxKbps = 7000
	input.LimitAtPct = 40
	result := Compute(Normalize(input))
	if result.Upload.LimitAtKbps != 1200 {
		t.Errorf("limit-at upload = %d, want 1200", result.Upload.LimitAtKbps)
	}
	if result.Download.LimitAtKbps != 2800 {
		t.Errorf("limit-at download = %d, want 2800", result.Download.LimitAtKbps)
	}
}

func TestRoundingHalfUpForOddValues(t *testing.T) {
	cases := []struct {
		value, pct, want int
	}{
		{value: 65, pct: 50, want: 33},        // 32.5 -> 33
		{value: 250, pct: 75, want: 188},      // 187.5 -> 188
		{value: 100001, pct: 50, want: 50001}, // 50000.5 -> 50001
		{value: 64, pct: 75, want: 48},        // 48.0 -> 48
		{value: 7, pct: 50, want: 4},          // 3.5 -> 4
		{value: 1, pct: 49, want: 0},          // 0.49 -> 0
		{value: 3, pct: 50, want: 2},          // 1.5 -> 2
	}
	for _, tc := range cases {
		if got := roundHalfUpPercent(tc.value, tc.pct); got != tc.want {
			t.Errorf("roundHalfUpPercent(%d, %d) = %d, want %d", tc.value, tc.pct, got, tc.want)
		}
	}

	input := DefaultInput()
	input.Upload.MaxKbps = 65
	input.Upload.BurstRatioPct = 100 // 65
	input.Download.MaxKbps = 250
	input.Download.BurstRatioPct = 150 // 375
	input.ThresholdPct = 75
	input.LimitAtPct = 50
	res := Compute(Normalize(input))
	if res.Upload.ThresholdKbps != 49 {
		t.Errorf("threshold upload = %d, want 49", res.Upload.ThresholdKbps)
	}
	if res.Upload.LimitAtKbps != 33 {
		t.Errorf("limit-at upload = %d, want 33", res.Upload.LimitAtKbps)
	}
	if res.Download.BurstKbps != 375 {
		t.Errorf("burst download = %d, want 375", res.Download.BurstKbps)
	}
	if res.Download.ThresholdKbps != 188 {
		t.Errorf("threshold download = %d, want 188", res.Download.ThresholdKbps)
	}
	if res.Download.LimitAtKbps != 125 {
		t.Errorf("limit-at download = %d, want 125", res.Download.LimitAtKbps)
	}
}

func TestFormatRate(t *testing.T) {
	cases := []struct {
		kbps int
		want string
	}{
		{999, "999k"},
		{1000, "1M"},
		{7500, "7500k"},
		{10000, "10M"},
		{64, "64k"},
		{1500, "1500k"},
		{1000000, "1000M"},
		{0, "0"},
	}
	for _, tc := range cases {
		if got := FormatRate(tc.kbps); got != tc.want {
			t.Errorf("FormatRate(%d) = %q, want %q", tc.kbps, got, tc.want)
		}
	}
	if got := FormatRatePair(5000, 10000); got != "5M/10M" {
		t.Errorf("FormatRatePair = %q", got)
	}
	kCases := []struct {
		kbps int
		want string
	}{
		{2500, "2500k"},
		{5000, "5000k"},
		{3750, "3750k"},
		{10000, "10000k"},
		{0, "0"},
	}
	for _, tc := range kCases {
		if got := FormatRateK(tc.kbps); got != tc.want {
			t.Errorf("FormatRateK(%d) = %q, want %q", tc.kbps, got, tc.want)
		}
	}
	if got := FormatRatePairK(2500, 5000); got != "2500k/5000k" {
		t.Errorf("FormatRatePairK = %q", got)
	}
}

func TestParseRate(t *testing.T) {
	cases := []struct {
		in   string
		want int
	}{
		{"999k", 999},
		{"1000k", 1000},
		{"1M", 1000},
		{"10m", 10000},
		{"7500k", 7500},
		{"1G", 1000000},
		{"1.5M", 1500},
		{"0", 0},
		{"0/0", -1},
		{"500", 500},
		{"2.0005M", 2001}, // 2000.5 -> 2001
	}
	for _, tc := range cases {
		got, err := ParseRate(tc.in)
		if tc.want == -1 {
			if err == nil {
				t.Errorf("ParseRate(%q) seharusnya error", tc.in)
			}
			continue
		}
		if err != nil {
			t.Errorf("ParseRate(%q) error: %v", tc.in, err)
			continue
		}
		if got != tc.want {
			t.Errorf("ParseRate(%q) = %d, want %d", tc.in, got, tc.want)
		}
	}
	for _, bad := range []string{"", "M", "-5M", "1.2.3M", "10X", "1..5M", "999999999G", "1.2345678M"} {
		if _, err := ParseRate(bad); err == nil {
			t.Errorf("ParseRate(%q) seharusnya error", bad)
		}
	}

	rx, tx, err := ParseRatePair("5M/10M")
	if err != nil || rx != 5000 || tx != 10000 {
		t.Errorf("ParseRatePair(5M/10M) = %d,%d,%v", rx, tx, err)
	}
	if _, _, err := ParseRatePair("5M"); err == nil {
		t.Error("ParseRatePair tanpa slash seharusnya error")
	}
	if _, _, err := ParseRatePair("5M/10M/1M"); err == nil {
		t.Error("ParseRatePair tiga bagian seharusnya error")
	}
}

func TestDefaultPresets(t *testing.T) {
	presets := DefaultPresets()
	want := []struct {
		name   string
		upload int
		down   int
	}{
		{"5M/10M", 5000, 10000},
		{"10M/20M", 10000, 20000},
		{"15M/30M", 15000, 30000},
		{"25M/50M", 25000, 50000},
	}
	if len(presets) != len(want) {
		t.Fatalf("jumlah preset = %d, want %d", len(presets), len(want))
	}
	for i, w := range want {
		p := presets[i]
		if p.Name != w.name || p.Input.Upload.MaxKbps != w.upload || p.Input.Download.MaxKbps != w.down {
			t.Errorf("preset[%d] = %+v, want %+v", i, p, w)
		}
		if errs := Validate(p.Input); len(errs) != 0 {
			t.Errorf("preset %s tidak valid: %v", p.Name, errs)
		}
	}
}

func TestValidationOutOfRangePerField(t *testing.T) {
	base := DefaultInput()

	// Pastikan input dasar valid.
	if errs := Validate(base); len(errs) != 0 {
		t.Fatalf("input default tidak valid: %v", errs)
	}

	mods := []struct {
		name   string
		field  string
		mutate func(*CalcInput)
	}{
		{"upload max terlalu kecil", "upload.maxKbps", func(in *CalcInput) { in.Upload.MaxKbps = 63 }},
		{"upload max terlalu besar", "upload.maxKbps", func(in *CalcInput) { in.Upload.MaxKbps = 10000001 }},
		{"upload max negatif", "upload.maxKbps", func(in *CalcInput) { in.Upload.MaxKbps = -100 }},
		{"upload ratio rendah", "upload.burstRatioPct", func(in *CalcInput) { in.Upload.BurstRatioPct = 99 }},
		{"upload ratio tinggi", "upload.burstRatioPct", func(in *CalcInput) { in.Upload.BurstRatioPct = 401 }},
		{"download max kecil", "download.maxKbps", func(in *CalcInput) { in.Download.MaxKbps = 10 }},
		{"download ratio tinggi", "download.burstRatioPct", func(in *CalcInput) { in.Download.BurstRatioPct = 500 }},
		{"threshold rendah", "thresholdPct", func(in *CalcInput) { in.ThresholdPct = 9 }},
		{"threshold tinggi", "thresholdPct", func(in *CalcInput) { in.ThresholdPct = 96 }},
		{"limit-at rendah", "limitAtPct", func(in *CalcInput) { in.LimitAtPct = -1 }},
		{"limit-at tinggi", "limitAtPct", func(in *CalcInput) { in.LimitAtPct = 101 }},
		{"burst-time rendah", "burstTimeSec", func(in *CalcInput) { in.BurstTimeSec = -2 }},
		{"burst-time tinggi", "burstTimeSec", func(in *CalcInput) { in.BurstTimeSec = 61 }},
		{"priority rendah", "priority", func(in *CalcInput) { in.Priority = -1 }},
		{"priority tinggi", "priority", func(in *CalcInput) { in.Priority = 9 }},
		{"profil kosong", "profileName", func(in *CalcInput) { in.ProfileName = "" }},
		{"username tidak aman", "username", func(in *CalcInput) { in.Username = "budi;rm" }},
		{"ipv4 tidak valid", "targetIpv4", func(in *CalcInput) { in.TargetIPv4 = "999.1.1.1" }},
		{"ipv4 bukan v4", "targetIpv4", func(in *CalcInput) { in.TargetIPv4 = "::1" }},
		{"mac tidak valid", "macAddress", func(in *CalcInput) { in.MACAddress = "AA:BB:CC:DD:EE" }},
	}
	for _, tc := range mods {
		t.Run(tc.name, func(t *testing.T) {
			in := base
			tc.mutate(&in)
			errs := Validate(in)
			if len(errs) == 0 {
				t.Fatalf("seharusnya ada error validasi")
			}
			found := false
			for _, fe := range errs {
				if fe.Field == tc.field && fe.Message != "" {
					found = true
				}
			}
			if !found {
				t.Errorf("error untuk field %q tidak ditemukan: %+v", tc.field, errs)
			}
		})
	}
}

func TestProfileNameRejectsUnsafeCharacters(t *testing.T) {
	badNames := []string{
		`profil"quote`,
		"profil spasi",
		"profil\nnewline",
		"profil\r",
		"profil;semicolon",
		"profil'single",
		"profil$dollar",
		strings.Repeat("a", 65),
		"profil/queue",
		"profil\\slash",
	}
	for _, name := range badNames {
		in := DefaultInput()
		in.ProfileName = name
		errs := Validate(in)
		if len(errs) == 0 {
			t.Errorf("ProfileName %q seharusnya ditolak", name)
			continue
		}
		if errs[0].Field != "profileName" {
			t.Errorf("ProfileName %q error field = %q, want profileName", name, errs[0].Field)
		}
	}
	for _, good := range []string{"a", "profil-1", "paket_5M.10M", strings.Repeat("a", 64), "A.B_c-9"} {
		in := DefaultInput()
		in.ProfileName = good
		if errs := Validate(in); len(errs) != 0 {
			t.Errorf("ProfileName %q seharusnya valid: %v", good, errs)
		}
	}
}

func TestDefaultsAppliedForZeroFields(t *testing.T) {
	in := CalcInput{
		ProfileName: "tanpa-default",
		Upload:      DirectionInput{MaxKbps: 5000},
		Download:    DirectionInput{MaxKbps: 10000},
	}
	normalized, errs := Prepare(in)
	if len(errs) != 0 {
		t.Fatalf("error validasi tak terduga: %v", errs)
	}
	if normalized.Upload.BurstRatioPct != 200 || normalized.Download.BurstRatioPct != 200 ||
		normalized.ThresholdPct != 75 || normalized.LimitAtPct != 50 ||
		normalized.BurstTimeSec != 8 || normalized.Priority != 8 {
		t.Errorf("default tidak diterapkan: %+v", normalized)
	}

	// Input nol dengan eksplisit default harus menghasilkan ResultID sama.
	explicit := DefaultInput()
	explicit.ProfileName = "tanpa-default"
	if ResultID(normalized) != ResultID(explicit) {
		t.Error("ResultID input default implisit dan eksplisit harus sama")
	}
}

func TestNormalizeOptionalFields(t *testing.T) {
	in := DefaultInput()
	in.Username = "budi.santoso@isp-1"
	in.TargetIPv4 = "10.10.10.2"
	in.MACAddress = "aa-bb-cc-dd-ee-ff"
	normalized, errs := Prepare(in)
	if len(errs) != 0 {
		t.Fatalf("error tak terduga: %v", errs)
	}
	if normalized.MACAddress != "AA:BB:CC:DD:EE:FF" {
		t.Errorf("MAC = %q, want AA:BB:CC:DD:EE:FF", normalized.MACAddress)
	}
	if normalized.TargetIPv4 != "10.10.10.2" {
		t.Errorf("IPv4 = %q", normalized.TargetIPv4)
	}
}

func TestResultIDDeterministicAndSensitive(t *testing.T) {
	a := Normalize(DefaultInput())
	b := Normalize(DefaultInput())
	if ResultID(a) != ResultID(b) {
		t.Error("ResultID harus deterministik untuk input sama")
	}
	c := a
	c.Upload.MaxKbps = 6000
	if ResultID(a) == ResultID(c) {
		t.Error("ResultID harus berubah jika input berubah")
	}
}

func TestCalculateReturnsValidationError(t *testing.T) {
	in := DefaultInput()
	in.ProfileName = "nama dengan spasi"
	_, err := NewCalculator().Calculate(in)
	if err == nil {
		t.Fatal("Calculate seharusnya error")
	}
	var ve *ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("error harus *ValidationError, dapat %T", err)
	}
	if len(ve.Errors) != 1 || ve.Errors[0].Field != "profileName" {
		t.Errorf("errors = %+v", ve.Errors)
	}
}

func TestWarningOnlyForBurstRatio100(t *testing.T) {
	in := DefaultInput()
	in.Upload.BurstRatioPct = 150
	in.Download.BurstRatioPct = 105
	in.ThresholdPct = 95
	res := Compute(Normalize(in))
	if len(res.Warnings) != 0 {
		t.Errorf("warning tak terduga untuk rasio > 100: %v", res.Warnings)
	}
	in.Download.BurstRatioPct = 100
	res = Compute(Normalize(in))
	if len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "download") {
		t.Errorf("warning download 100%% = %v", res.Warnings)
	}
}

func TestExpandedStructSnippetsNotNil(t *testing.T) {
	// Memastikan SnippetSet punya field yang dipakai kontrak JSON.
	s := SnippetSet{RateLimit: "x"}
	v := reflect.ValueOf(s)
	if v.NumField() != 6 {
		t.Errorf("SnippetSet field = %d, want 6", v.NumField())
	}
}
