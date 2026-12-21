package render

import (
	"strings"
	"testing"

	"github.com/rnet/burst-calc/internal/calc"
)

const goldenRateLimit = "5M/10M 10M/20M 3750k/7500k 8/8 8 2500k/5000k"

func goldenResult(t *testing.T) calc.CalcResult {
	t.Helper()
	result, err := calc.NewCalculator().Calculate(calc.DefaultInput())
	if err != nil {
		t.Fatalf("Calculate gagal: %v", err)
	}
	return result
}

func TestGoldenRateLimitString(t *testing.T) {
	result := goldenResult(t)
	got := FormatRateLimit(result)
	if got != goldenRateLimit {
		t.Errorf("rate-limit = %q, want %q", got, goldenRateLimit)
	}
	rendered, err := RateLimitRenderer{}.Render(result)
	if err != nil || rendered != goldenRateLimit {
		t.Errorf("Render rate-limit = %q, %v", rendered, err)
	}
}

func TestGoldenResultSnippetSet(t *testing.T) {
	result := goldenResult(t)
	snippets, err := RenderAll(result)
	if err != nil {
		t.Fatalf("RenderAll gagal: %v", err)
	}
	if snippets.RateLimit != goldenRateLimit {
		t.Errorf("RateLimit = %q", snippets.RateLimit)
	}
	wantPPP := `/ppp profile set [find name="contoh-5m"] rate-limit="` + goldenRateLimit + `"`
	if snippets.PPPProfile != wantPPP {
		t.Errorf("PPPProfile = %q, want %q", snippets.PPPProfile, wantPPP)
	}
	wantHotspot := `/ip hotspot user profile set [find name="contoh-5m"] rate-limit="` + goldenRateLimit + `"`
	if snippets.HotspotProfile != wantHotspot {
		t.Errorf("HotspotProfile = %q, want %q", snippets.HotspotProfile, wantHotspot)
	}
	wantQueue := `/queue simple set [find name="contoh-5m"] max-limit=5M/10M burst-limit=10M/20M burst-threshold=3750k/7500k burst-time=8s/8s limit-at=2500k/5000k priority=8`
	if snippets.SimpleQueue != wantQueue {
		t.Errorf("SimpleQueue = %q, want %q", snippets.SimpleQueue, wantQueue)
	}
	if !strings.Contains(snippets.Radius, "Mikrotik-Rate-Limit") || !strings.Contains(snippets.Radius, goldenRateLimit) {
		t.Errorf("Radius tidak memuat atribut/golden: %q", snippets.Radius)
	}
	if !strings.Contains(snippets.StaticIP, "Lengkapi username") {
		t.Errorf("StaticIP tanpa field opsional harus memberi petunjuk: %q", snippets.StaticIP)
	}
}

func TestRateLimitUsesUploadAsRxDownloadAsTx(t *testing.T) {
	input := calc.DefaultInput()
	input.Upload.MaxKbps = 3000
	input.Download.MaxKbps = 12000
	input.Upload.BurstRatioPct = 200   // 6M
	input.Download.BurstRatioPct = 150 // 18M
	input.ThresholdPct = 80            // 2400k / 9600k
	input.LimitAtPct = 25              // 750k / 3000k
	input.BurstTimeSec = 12
	input.Priority = 3
	result, err := calc.NewCalculator().Calculate(input)
	if err != nil {
		t.Fatal(err)
	}
	got := FormatRateLimit(result)
	want := "3M/12M 6M/18M 2400k/9600k 12/12 3 750k/3000k"
	if got != want {
		t.Errorf("rate-limit = %q, want %q", got, want)
	}
}

func TestSimpleQueueValuesAndSnippet(t *testing.T) {
	result := goldenResult(t)
	q := QueueValues(result)
	if q.MaxLimit != "5M/10M" || q.BurstLimit != "10M/20M" || q.BurstThreshold != "3750k/7500k" ||
		q.BurstTime != "8s/8s" || q.LimitAt != "2500k/5000k" || q.Priority != "8" {
		t.Errorf("QueueValues = %+v", q)
	}
	snippet, err := SimpleQueueRenderer{}.Render(result)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"name=", "target=", "parent="} {
		// "name=" hanya boleh muncul di [find name="..."], bukan sebagai argumen set.
		if forbidden == "name=" {
			if strings.Count(snippet, "name=") != 1 {
				t.Errorf("snippet queue tidak boleh mengubah name: %q", snippet)
			}
			continue
		}
		if strings.Contains(snippet, forbidden) {
			t.Errorf("snippet queue memuat %q: %q", forbidden, snippet)
		}
	}
}

func TestSnippetsRejectNoInjectionFromValidatedInput(t *testing.T) {
	input := calc.DefaultInput()
	input.ProfileName = "profil-aman_1.0"
	input.Username = "user-aman"
	input.TargetIPv4 = "10.10.10.2"
	input.MACAddress = "aa:bb:cc:dd:ee:ff"
	normalized, errs := calc.Prepare(input)
	if len(errs) != 0 {
		t.Fatalf("error validasi: %v", errs)
	}
	result := calc.Compute(normalized)
	snippets, err := RenderAll(result)
	if err != nil {
		t.Fatal(err)
	}
	for name, s := range map[string]string{
		"ppp": snippets.PPPProfile, "hotspot": snippets.HotspotProfile, "queue": snippets.SimpleQueue,
		"radius": snippets.Radius, "static": snippets.StaticIP, "rate": snippets.RateLimit,
	} {
		if strings.ContainsAny(s, "\x00\r") {
			t.Errorf("snippet %s memuat karakter kontrol: %q", name, s)
		}
		// Hanya snippet multi-baris (static-ip dan radius) yang boleh memuat newline.
		if name != "static" && name != "radius" && strings.Contains(s, "\n") {
			t.Errorf("snippet satu baris %s memuat newline: %q", name, s)
		}
	}
	if !strings.Contains(snippets.StaticIP, `/ppp secret set [find name="user-aman"] remote-address=10.10.10.2`) {
		t.Errorf("StaticIP PPP secret = %q", snippets.StaticIP)
	}
	if !strings.Contains(snippets.StaticIP, `/ip dhcp-server lease set [find mac-address="AA:BB:CC:DD:EE:FF"] address=10.10.10.2`) {
		t.Errorf("StaticIP DHCP lease = %q", snippets.StaticIP)
	}
	if strings.Contains(snippets.StaticIP, "Lengkapi") {
		t.Errorf("StaticIP lengkap tidak boleh memuat petunjuk: %q", snippets.StaticIP)
	}
}

func TestStaticIPParsial(t *testing.T) {
	input := calc.DefaultInput()
	input.Username = "budi"
	input.TargetIPv4 = "10.10.10.9"
	normalized, errs := calc.Prepare(input)
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	result := calc.Compute(normalized)
	s, err := StaticIPRenderer{}.Render(result)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(s, "remote-address=10.10.10.9") || !strings.Contains(s, "lengkapi macAddress") {
		t.Errorf("StaticIP parsial = %q", s)
	}
	if strings.Contains(s, "dhcp-server lease set") {
		t.Errorf("DHCP lease tidak boleh muncul tanpa MAC: %q", s)
	}

	onlyMAC := calc.DefaultInput()
	onlyMAC.MACAddress = "AA-BB-CC-DD-EE-01"
	onlyMAC.TargetIPv4 = "10.10.10.10"
	n2, errs := calc.Prepare(onlyMAC)
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	s2, _ := StaticIPRenderer{}.Render(calc.Compute(n2))
	if !strings.Contains(s2, `mac-address="AA:BB:CC:DD:EE:01"`) || strings.Contains(s2, "/ppp secret set") {
		t.Errorf("StaticIP hanya MAC = %q", s2)
	}
}

func TestRenderByIDAndFormatIDs(t *testing.T) {
	result := goldenResult(t)
	ids := FormatIDs()
	wantIDs := []string{"rate-limit", "ppp-profile", "hotspot-profile", "simple-queue", "radius", "static-ip"}
	if len(ids) != len(wantIDs) {
		t.Fatalf("FormatIDs = %v", ids)
	}
	for i, id := range wantIDs {
		if ids[i] != id {
			t.Errorf("FormatIDs[%d] = %q, want %q", i, ids[i], id)
		}
		out, err := RenderByID(id, result)
		if err != nil || out == "" {
			t.Errorf("RenderByID(%q) = %q, %v", id, out, err)
		}
	}
	if _, err := RenderByID("tidak-ada", result); err != ErrUnknownRenderer {
		t.Errorf("RenderByID unknown error = %v, want ErrUnknownRenderer", err)
	}
}

func TestAllSnippetsFromSingleResult(t *testing.T) {
	// Satu CalcResult harus menghasilkan semua snippet yang konsisten.
	input := calc.DefaultInput()
	input.Upload.MaxKbps = 12000
	input.Download.MaxKbps = 24000
	input.Upload.BurstRatioPct = 250
	input.Download.BurstRatioPct = 150
	input.ThresholdPct = 70
	input.LimitAtPct = 30
	input.BurstTimeSec = 10
	input.Priority = 4
	result, err := calc.NewCalculator().Calculate(input)
	if err != nil {
		t.Fatal(err)
	}
	snippets, err := RenderAll(result)
	if err != nil {
		t.Fatal(err)
	}
	for name, s := range map[string]string{
		"ppp": snippets.PPPProfile, "hotspot": snippets.HotspotProfile, "radius": snippets.Radius,
	} {
		if !strings.Contains(s, snippets.RateLimit) {
			t.Errorf("snippet %s = %q tidak memuat rate-limit hasil yang sama %q", name, s, snippets.RateLimit)
		}
	}
	q := QueueValues(result)
	for _, p := range q.Pairs() {
		if !strings.Contains(snippets.SimpleQueue, p[0]+"="+p[1]) {
			t.Errorf("snippet queue tidak memuat %s=%s: %q", p[0], p[1], snippets.SimpleQueue)
		}
	}
	// 12M/24M 30M/36M threshold 8400k/16800k, time 10/10, priority 4, limit-at 3600k/7200k
	want := "12M/24M 30M/36M 8400k/16800k 10/10 4 3600k/7200k"
	if snippets.RateLimit != want {
		t.Errorf("RateLimit = %q, want %q", snippets.RateLimit, want)
	}
	if !strings.Contains(snippets.SimpleQueue, "burst-time=10s/10s") || !strings.Contains(snippets.SimpleQueue, "priority=4") {
		t.Errorf("SimpleQueue = %q", snippets.SimpleQueue)
	}
}

func TestQueueParseAndNormalize(t *testing.T) {
	raw := "max-limit=10000k/20M burst-limit=20M/40M burst-threshold=7500k/15000k burst-time=8/8 limit-at=5000k/10M priority=8"
	q, err := ParseQueueValue(raw)
	if err != nil {
		t.Fatalf("ParseQueueValue error: %v", err)
	}
	want := QueueFields{
		MaxLimit:       "10M/20M",
		BurstLimit:     "20M/40M",
		BurstThreshold: "7500k/15000k",
		BurstTime:      "8s/8s",
		LimitAt:        "5000k/10000k",
		Priority:       "8",
	}
	if q != want {
		t.Errorf("ParseQueueValue = %+v, want %+v", q, want)
	}
	q2, _ := ParseQueueValue("max-limit=10M/20M burst-limit=20M/40M burst-threshold=7500k/15000k burst-time=8s/8s limit-at=5M/10M priority=8/8")
	if q != q2 {
		t.Errorf("normalisasi tidak konsisten: %+v vs %+v", q, q2)
	}
	if !QueueEqual(raw, q2.String()) {
		t.Error("QueueEqual seharusnya true untuk nilai setara")
	}
	if QueueEqual(raw, strings.Replace(q2.String(), "priority=8", "priority=7", 1)) {
		t.Error("QueueEqual seharusnya false untuk priority berbeda")
	}

	bad := []string{
		"",
		"max-limit=5M/10M",
		raw + " extra=1",
		raw + " priority=7",
		strings.Replace(raw, "priority=8", "priority=0", 1),
		strings.Replace(raw, "priority=8", "priority=9", 1),
		strings.Replace(raw, "priority=8", "priority=8/7", 1),
		strings.Replace(raw, "burst-time=8/8", "burst-time=8", 1),
		strings.Replace(raw, "burst-time=8/8", "burst-time=-1/1s", 1),
		strings.Replace(raw, "max-limit=10000k/20M", "max-limit=5M", 1),
		strings.Replace(raw, "max-limit=10000k/20M", "max-limit=", 1),
		"max-limit=5M/10M;rm burst-limit=1M/1M burst-threshold=1M/1M burst-time=8/8 limit-at=1M/1M priority=8",
	}
	for _, b := range bad {
		if _, err := ParseQueueValue(b); err == nil {
			t.Errorf("ParseQueueValue(%q) seharusnya error", b)
		}
	}
}

func TestQueueValueFromRecordDefaults(t *testing.T) {
	rec := map[string]string{"max-limit": "10M/10M", "name": "q1", "target": "10.0.0.2"}
	got := QueueValueFromRecord(rec)
	want := "max-limit=10M/10M burst-limit=0/0 burst-threshold=0/0 burst-time=0s/0s limit-at=0/0 priority=8"
	if got != want {
		t.Errorf("QueueValueFromRecord = %q, want %q", got, want)
	}
	if _, err := ParseQueueValue(got); err != nil {
		t.Errorf("nilai default harus bisa diparse: %v", err)
	}
}

func TestBurstTimeNormalization(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"8/8", "8s/8s"},
		{"8s/8s", "8s/8s"},
		{"500ms/1s", "0.5s/1s"},
		{"0/0", "0s/0s"},
	}
	for _, tc := range cases {
		got, err := normalizeBurstTimePair(tc.in)
		if err != nil || got != tc.want {
			t.Errorf("normalizeBurstTimePair(%q) = %q, %v; want %q", tc.in, got, err, tc.want)
		}
	}
}
