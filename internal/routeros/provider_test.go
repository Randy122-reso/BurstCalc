package routeros

import (
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rnet/burst-calc/internal/calc"
	"github.com/rnet/burst-calc/internal/render"
)

func testCalcResult(t *testing.T, mutate func(*calc.CalcInput)) calc.CalcResult {
	t.Helper()
	in := calc.DefaultInput()
	if mutate != nil {
		mutate(&in)
	}
	res, err := calc.NewCalculator().Calculate(in)
	if err != nil {
		t.Fatalf("Calculate: %v", err)
	}
	return res
}

func fastPPP(t *testing.T, f *fakeRouter) *PPPProvider {
	t.Helper()
	p := NewPPPProvider(testClient(t, f, nil))
	p.impl.backoff = time.Millisecond
	return p
}

func fastHotspot(t *testing.T, f *fakeRouter) *HotspotProvider {
	t.Helper()
	p := NewHotspotProvider(testClient(t, f, nil))
	p.impl.backoff = time.Millisecond
	return p
}

func fastQueue(t *testing.T, f *fakeRouter) *SimpleQueueProvider {
	t.Helper()
	return &SimpleQueueProvider{client: testClient(t, f, nil), backoff: time.Millisecond}
}

func TestPPPProviderList(t *testing.T) {
	f := newFakeRouter(t)
	idDefault := f.add(pppProfilePath, map[string]string{"name": "default", "rate-limit": "", "disabled": "true"})
	id5 := f.add(pppProfilePath, map[string]string{"name": "paket-5m", "rate-limit": "5M/10M", "dynamic": "false"})
	id10 := f.add(pppProfilePath, map[string]string{"name": "paket-10m", "rate-limit": "10M/20M", "disabled": "false"})

	p := fastPPP(t, f)
	targets, err := p.List(t.Context())
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if p.Kind() != "ppp" {
		t.Errorf("Kind = %q", p.Kind())
	}
	if len(targets) != 3 {
		t.Fatalf("targets = %+v", targets)
	}
	wantOrder := []string{"default", "paket-10m", "paket-5m"}
	for i, name := range wantOrder {
		if targets[i].Name != name || targets[i].Kind != "ppp" {
			t.Errorf("targets[%d] = %+v, want name %q", i, targets[i], name)
		}
	}
	if targets[0].ID != idDefault || !targets[0].Disabled || targets[0].Dynamic {
		t.Errorf("target default = %+v", targets[0])
	}
	if targets[1].ID != id10 || targets[1].CurrentValue != "10M/20M" {
		t.Errorf("target 10m = %+v", targets[1])
	}
	if targets[2].ID != id5 || targets[2].CurrentValue != "5M/10M" {
		t.Errorf("target 5m = %+v", targets[2])
	}
	prints := f.commandsFor(pppProfilePath + "/print")
	if len(prints) != 1 || len(prints[0]) != 1 {
		t.Errorf("perintah print = %v", prints)
	}
}

func TestPPPApplySetsOnlyRateLimit(t *testing.T) {
	f := newFakeRouter(t)
	id := f.add(pppProfilePath, map[string]string{"name": "pelanggan-1", "rate-limit": "3M/6M 6M/12M 2250k/4500k 8/8 8 1500k/3000k", "local-address": "10.0.0.1"})
	p := fastPPP(t, f)
	result := testCalcResult(t, nil)
	newValue := render.FormatRateLimit(result)

	targets, err := p.List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	f.clearCommands()

	verified, err := p.Apply(t.Context(), targets[0], result)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if verified != newValue || verified != "5M/10M 10M/20M 3750k/7500k 8/8 8 2500k/5000k" {
		t.Errorf("verified = %q, want %q", verified, newValue)
	}
	if got := f.field(pppProfilePath, id, "rate-limit"); got != newValue {
		t.Errorf("rate-limit di router = %q, want %q", got, newValue)
	}
	if got := f.field(pppProfilePath, id, "name"); got != "pelanggan-1" {
		t.Errorf("name berubah: %q", got)
	}
	if got := f.field(pppProfilePath, id, "local-address"); got != "10.0.0.1" {
		t.Errorf("field lain berubah: %q", got)
	}

	sets := f.commandsFor(pppProfilePath + "/set")
	if len(sets) != 1 {
		t.Fatalf("jumlah set = %d, want 1", len(sets))
	}
	wantWords := []string{"/ppp/profile/set", "=.id=" + id, "=rate-limit=" + newValue}
	if len(sets[0]) != len(wantWords) {
		t.Fatalf("set words = %v, want %v", sets[0], wantWords)
	}
	for i := range wantWords {
		if sets[0][i] != wantWords[i] {
			t.Errorf("set word[%d] = %q, want %q", i, sets[0][i], wantWords[i])
		}
	}
	// Read: 1 baca awal sebelum set + read-back.
	if prints := f.commandsFor(pppProfilePath + "/print"); len(prints) != 2 {
		t.Errorf("jumlah print = %d, want 2", len(prints))
	}
}

func TestHotspotApplySetsOnlyRateLimit(t *testing.T) {
	f := newFakeRouter(t)
	id := f.add(hotspotProfilePath, map[string]string{"name": "voucher-1", "rate-limit": "2M/4M", "shared-users": "2", "session-timeout": "1h"})
	p := fastHotspot(t, f)
	result := testCalcResult(t, func(in *calc.CalcInput) {
		in.ProfileName = "voucher-1"
		in.Upload.MaxKbps = 8000
		in.Download.MaxKbps = 16000
	})

	targets, err := p.List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if p.Kind() != "hotspot" || len(targets) != 1 || targets[0].Kind != "hotspot" || targets[0].CurrentValue != "2M/4M" {
		t.Fatalf("targets = %+v", targets)
	}
	f.clearCommands()

	newValue := render.FormatRateLimit(result)
	verified, err := p.Apply(t.Context(), targets[0], result)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if verified != newValue {
		t.Errorf("verified = %q, want %q", verified, newValue)
	}
	if got := f.field(hotspotProfilePath, id, "rate-limit"); got != newValue {
		t.Errorf("rate-limit = %q, want %q", got, newValue)
	}
	if got := f.field(hotspotProfilePath, id, "shared-users"); got != "2" {
		t.Errorf("shared-users berubah: %q", got)
	}
	if got := f.field(hotspotProfilePath, id, "session-timeout"); got != "1h" {
		t.Errorf("session-timeout berubah: %q", got)
	}
	sets := f.commandsFor(hotspotProfilePath + "/set")
	if len(sets) != 1 {
		t.Fatalf("jumlah set = %d, want 1", len(sets))
	}
	wantWords := []string{"/ip/hotspot/user/profile/set", "=.id=" + id, "=rate-limit=" + newValue}
	if len(sets[0]) != len(wantWords) {
		t.Fatalf("set words = %v, want %v", sets[0], wantWords)
	}
	for i := range wantWords {
		if sets[0][i] != wantWords[i] {
			t.Errorf("set word[%d] = %q, want %q", i, sets[0][i], wantWords[i])
		}
	}
	if prints := f.commandsFor(hotspotProfilePath + "/print"); len(prints) != 2 {
		t.Errorf("jumlah print = %d, want 2", len(prints))
	}
}

func queueRecord() map[string]string {
	return map[string]string{
		"name":            "q-pelanggan",
		"target":          "10.10.0.2/32",
		"parent":          "none",
		"max-limit":       "3M/6M",
		"burst-limit":     "6M/12M",
		"burst-threshold": "2250k/4500k",
		"burst-time":      "8s/8s",
		"limit-at":        "1500k/3000k",
		"priority":        "8",
		"disabled":        "false",
		"dynamic":         "false",
	}
}

func TestQueueApplySetsSixFieldsOnly(t *testing.T) {
	f := newFakeRouter(t)
	id := f.add(simpleQueuePath, queueRecord())
	p := fastQueue(t, f)
	result := testCalcResult(t, nil)

	targets, err := p.List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if p.Kind() != "queue" || len(targets) != 1 {
		t.Fatalf("targets = %+v", targets)
	}
	if targets[0].Name != "q-pelanggan" || targets[0].ID != id || targets[0].Dynamic {
		t.Errorf("target = %+v", targets[0])
	}
	wantOld := "max-limit=3M/6M burst-limit=6M/12M burst-threshold=2250k/4500k burst-time=8s/8s limit-at=1500k/3000k priority=8"
	if targets[0].CurrentValue != wantOld {
		t.Errorf("CurrentValue = %q, want %q", targets[0].CurrentValue, wantOld)
	}
	f.clearCommands()

	newValue, err := p.Apply(t.Context(), targets[0], result)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	wantNew := "max-limit=5M/10M burst-limit=10M/20M burst-threshold=3750k/7500k burst-time=8s/8s limit-at=2500k/5000k priority=8"
	if newValue != wantNew {
		t.Errorf("Apply value = %q, want %q", newValue, wantNew)
	}

	sets := f.commandsFor(simpleQueuePath + "/set")
	if len(sets) != 1 {
		t.Fatalf("jumlah set = %d, want 1", len(sets))
	}
	words := sets[0]
	if len(words) != 8 {
		t.Fatalf("set words harus 8 (command + .id + 6 field), dapat %d: %v", len(words), words)
	}
	if words[0] != "/queue/simple/set" || words[1] != "=.id="+id {
		t.Errorf("dua word pertama = %v", words[:2])
	}
	allowed := map[string]bool{
		"max-limit": true, "burst-limit": true, "burst-threshold": true,
		"burst-time": true, "limit-at": true, "priority": true,
	}
	seen := map[string]bool{}
	for _, w := range words[2:] {
		if !strings.HasPrefix(w, "=") {
			t.Errorf("word set tidak valid: %q", w)
			continue
		}
		key, _, ok := strings.Cut(w[1:], "=")
		if !ok || !allowed[key] {
			t.Errorf("field terlarang di-set: %q", w)
		}
		seen[key] = true
	}
	if len(seen) != 6 {
		t.Errorf("field yang di-set = %v, want 6 field", seen)
	}
	for _, forbidden := range []string{"=name=", "=target=", "=parent=", "=disabled=", "=dynamic="} {
		for _, w := range words {
			if strings.HasPrefix(w, forbidden) {
				t.Errorf("field terlarang dikirim: %q", w)
			}
		}
	}

	for key, want := range map[string]string{
		"max-limit":       "5M/10M",
		"burst-limit":     "10M/20M",
		"burst-threshold": "3750k/7500k",
		"burst-time":      "8s/8s",
		"limit-at":        "2500k/5000k",
		"priority":        "8",
	} {
		if got := f.field(simpleQueuePath, id, key); got != want {
			t.Errorf("field %s = %q, want %q", key, got, want)
		}
	}
	if got := f.field(simpleQueuePath, id, "name"); got != "q-pelanggan" {
		t.Errorf("name berubah: %q", got)
	}
	if got := f.field(simpleQueuePath, id, "target"); got != "10.10.0.2/32" {
		t.Errorf("target berubah: %q", got)
	}
	if prints := f.commandsFor(simpleQueuePath + "/print"); len(prints) != 2 {
		t.Errorf("jumlah print = %d, want 2", len(prints))
	}
}

func TestQueueListFiltersDynamicAndCanonicalizes(t *testing.T) {
	f := newFakeRouter(t)
	f.add(simpleQueuePath, map[string]string{
		"name": "q-dynamic", "dynamic": "true", "max-limit": "1M/1M",
	})
	idB := f.add(simpleQueuePath, map[string]string{
		"name":       "q-b",
		"target":     "10.0.0.3/32",
		"max-limit":  "10000k/20M",
		"burst-time": "8/8",
		"priority":   "8/8",
	})
	f.add(simpleQueuePath, map[string]string{
		"name": "", "target": "10.0.0.9/32", "max-limit": "1M/1M",
	})

	p := fastQueue(t, f)
	targets, err := p.List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(targets) != 2 {
		t.Fatalf("targets = %+v, want 2 (dynamic difilter, unnamed tetap ada)", targets)
	}
	if targets[0].Name != "q-b" || targets[0].ID != idB {
		t.Errorf("target[0] = %+v", targets[0])
	}
	wantB := "max-limit=10M/20M burst-limit=0/0 burst-threshold=0/0 burst-time=8s/8s limit-at=0/0 priority=8"
	if targets[0].CurrentValue != wantB {
		t.Errorf("CurrentValue q-b = %q, want %q", targets[0].CurrentValue, wantB)
	}
	if targets[1].Name != "" {
		t.Errorf("target tanpa nama harus di akhir: %+v", targets[1])
	}
	for _, tg := range targets {
		if tg.Dynamic {
			t.Errorf("target dynamic tidak boleh masuk daftar: %+v", tg)
		}
	}
}

func TestStaleTargetReturns409NoSet(t *testing.T) {
	f := newFakeRouter(t)
	id := f.add(pppProfilePath, map[string]string{"name": "pelanggan", "rate-limit": "1M/2M"})
	p := fastPPP(t, f)
	result := testCalcResult(t, nil)
	target := Target{ID: id, Kind: "ppp", Name: "pelanggan", CurrentValue: "nilai-lama-yang-berbeda"}

	_, err := p.Apply(t.Context(), target, result)
	var stale *StaleTargetError
	if !errors.As(err, &stale) {
		t.Fatalf("error = %v, want *StaleTargetError", err)
	}
	if stale.CurrentValue != "1M/2M" || stale.ExpectedValue != "nilai-lama-yang-berbeda" {
		t.Errorf("stale = %+v", stale)
	}
	if sets := f.commandsFor(pppProfilePath + "/set"); len(sets) != 0 {
		t.Errorf("tidak boleh ada sentence set saat stale: %v", sets)
	}
	if got := f.field(pppProfilePath, id, "rate-limit"); got != "1M/2M" {
		t.Errorf("nilai berubah: %q", got)
	}
}

func TestQueueStaleNoSet(t *testing.T) {
	f := newFakeRouter(t)
	id := f.add(simpleQueuePath, queueRecord())
	p := fastQueue(t, f)
	result := testCalcResult(t, nil)
	target := Target{ID: id, Kind: "queue", Name: "q-pelanggan", CurrentValue: "max-limit=1M/1M burst-limit=0/0 burst-threshold=0/0 burst-time=0s/0s limit-at=0/0 priority=8"}
	_, err := p.Apply(t.Context(), target, result)
	var stale *StaleTargetError
	if !errors.As(err, &stale) {
		t.Fatalf("error = %v, want *StaleTargetError", err)
	}
	if sets := f.commandsFor(simpleQueuePath + "/set"); len(sets) != 0 {
		t.Errorf("tidak boleh ada set saat stale: %v", sets)
	}
}

func TestTargetMismatchNoSet(t *testing.T) {
	f := newFakeRouter(t)
	id := f.add(pppProfilePath, map[string]string{"name": "nama-asli", "rate-limit": "1M/2M"})
	p := fastPPP(t, f)
	result := testCalcResult(t, nil)
	_, err := p.Apply(t.Context(), Target{ID: id, Kind: "ppp", Name: "nama-lain", CurrentValue: "1M/2M"}, result)
	var mm *TargetMismatchError
	if !errors.As(err, &mm) {
		t.Fatalf("error = %v, want *TargetMismatchError", err)
	}
	if mm.ActualName != "nama-asli" || mm.ExpectedName != "nama-lain" {
		t.Errorf("mismatch = %+v", mm)
	}
	if sets := f.commandsFor(pppProfilePath + "/set"); len(sets) != 0 {
		t.Errorf("tidak boleh ada set saat nama tidak cocok: %v", sets)
	}
}

func TestTargetNotFoundNoCreate(t *testing.T) {
	f := newFakeRouter(t)
	f.add(pppProfilePath, map[string]string{"name": "ada", "rate-limit": ""})
	p := fastPPP(t, f)
	result := testCalcResult(t, nil)
	_, err := p.Apply(t.Context(), Target{ID: "*999", Kind: "ppp", Name: "hantu", CurrentValue: ""}, result)
	var nf *TargetNotFoundError
	if !errors.As(err, &nf) {
		t.Fatalf("error = %v, want *TargetNotFoundError", err)
	}
	if sets := f.commandsFor(pppProfilePath + "/set"); len(sets) != 0 {
		t.Errorf("tidak boleh ada set untuk target tidak ditemukan: %v", sets)
	}
	if len(f.snapshot(pppProfilePath)) != 1 {
		t.Errorf("jumlah objek berubah: %+v", f.snapshot(pppProfilePath))
	}
}

func TestDynamicQueueTargetRejected(t *testing.T) {
	f := newFakeRouter(t)
	id := f.add(simpleQueuePath, map[string]string{"name": "q-dyn", "dynamic": "true", "max-limit": "1M/1M"})
	p := fastQueue(t, f)
	result := testCalcResult(t, nil)
	target := Target{ID: id, Kind: "queue", Name: "q-dyn", CurrentValue: render.QueueValueFromRecord(f.snapshot(simpleQueuePath)[0])}
	_, err := p.Apply(t.Context(), target, result)
	var dyn *DynamicTargetError
	if !errors.As(err, &dyn) {
		t.Fatalf("error = %v, want *DynamicTargetError", err)
	}
	if sets := f.commandsFor(simpleQueuePath + "/set"); len(sets) != 0 {
		t.Errorf("tidak boleh ada set ke target dynamic: %v", sets)
	}
}

func TestSetTimeoutVerifiedByReadBack(t *testing.T) {
	f := newFakeRouter(t)
	id := f.add(pppProfilePath, map[string]string{"name": "timeout-ok", "rate-limit": "1M/2M"})
	f.setOnSet(func(path string, words []string) fakeSetAction {
		return fakeSetAction{Delay: 250 * time.Millisecond}
	})
	p := NewPPPProvider(testClient(t, f, func(cfg *ClientConfig) {
		cfg.Timeout = 60 * time.Millisecond
		cfg.DialTimeout = time.Second
	}))
	p.impl.backoff = time.Millisecond
	result := testCalcResult(t, nil)
	newValue := render.FormatRateLimit(result)

	start := time.Now()
	verified, err := p.Apply(t.Context(), Target{ID: id, Kind: "ppp", Name: "timeout-ok", CurrentValue: "1M/2M"}, result)
	if err != nil {
		t.Fatalf("Apply harus sukses setelah read-back memverifikasi: %v", err)
	}
	if verified != newValue {
		t.Errorf("verified = %q, want %q", verified, newValue)
	}
	if got := f.field(pppProfilePath, id, "rate-limit"); got != newValue {
		t.Errorf("nilai di router = %q", got)
	}
	// Set timeout (1x) + read-back cepat; tidak boleh menunggu 250ms penuh untuk read-back.
	if time.Since(start) > 200*time.Millisecond {
		t.Errorf("Apply terlalu lama: %v", time.Since(start))
	}
}

func TestSetTimeoutUnverifiedReturnsVerifyError(t *testing.T) {
	f := newFakeRouter(t)
	id := f.add(pppProfilePath, map[string]string{"name": "timeout-gagal", "rate-limit": "1M/2M"})
	f.setOnSet(func(path string, words []string) fakeSetAction {
		return fakeSetAction{Delay: 250 * time.Millisecond, SkipApply: true}
	})
	p := NewPPPProvider(testClient(t, f, func(cfg *ClientConfig) {
		cfg.Timeout = 60 * time.Millisecond
		cfg.DialTimeout = time.Second
	}))
	p.impl.backoff = time.Millisecond
	result := testCalcResult(t, nil)

	_, err := p.Apply(t.Context(), Target{ID: id, Kind: "ppp", Name: "timeout-gagal", CurrentValue: "1M/2M"}, result)
	var ve *VerifyError
	if !errors.As(err, &ve) {
		t.Fatalf("error = %v, want *VerifyError", err)
	}
	if !ve.SetTimedOut {
		t.Error("SetTimedOut harus true")
	}
	if ve.ExpectedValue != render.FormatRateLimit(result) || ve.ActualValue != "1M/2M" {
		t.Errorf("verify error = %+v", ve)
	}
	// print: 1 baca awal + 2 read-back (retry).
	if prints := f.commandsFor(pppProfilePath + "/print"); len(prints) != 3 {
		t.Errorf("jumlah print = %d, want 3", len(prints))
	}
}

func TestReadBackMismatchReturnsVerifyError(t *testing.T) {
	f := newFakeRouter(t)
	id := f.add(pppProfilePath, map[string]string{"name": "mismatch", "rate-limit": "1M/2M"})
	f.setOnSet(func(path string, words []string) fakeSetAction {
		return fakeSetAction{SkipApply: true}
	})
	p := fastPPP(t, f)
	result := testCalcResult(t, nil)

	_, err := p.Apply(t.Context(), Target{ID: id, Kind: "ppp", Name: "mismatch", CurrentValue: "1M/2M"}, result)
	var ve *VerifyError
	if !errors.As(err, &ve) {
		t.Fatalf("error = %v, want *VerifyError", err)
	}
	if ve.SetTimedOut {
		t.Error("SetTimedOut harus false")
	}
	if ve.ActualValue != "1M/2M" {
		t.Errorf("ActualValue = %q, want 1M/2M", ve.ActualValue)
	}
	if prints := f.commandsFor(pppProfilePath + "/print"); len(prints) != 3 {
		t.Errorf("jumlah print = %d, want 3 (retry read-back 1x)", len(prints))
	}
}

func TestReadBackTransientErrorRetried(t *testing.T) {
	f := newFakeRouter(t)
	id := f.add(pppProfilePath, map[string]string{"name": "retry", "rate-limit": "1M/2M"})
	var printCount atomic.Int32
	f.setOnPrint(func(path string, words []string) fakePrintAction {
		if path == pppProfilePath && printCount.Add(1) == 2 {
			return fakePrintAction{Trap: "temporary failure"}
		}
		return fakePrintAction{}
	})
	p := fastPPP(t, f)
	result := testCalcResult(t, nil)
	verified, err := p.Apply(t.Context(), Target{ID: id, Kind: "ppp", Name: "retry", CurrentValue: "1M/2M"}, result)
	if err != nil {
		t.Fatalf("Apply harus sukses setelah retry read-back: %v", err)
	}
	if verified != render.FormatRateLimit(result) {
		t.Errorf("verified = %q", verified)
	}
	if got := printCount.Load(); got != 3 {
		t.Errorf("jumlah print = %d, want 3", got)
	}
}

func TestSetNonTimeoutErrorDoesNotReadBack(t *testing.T) {
	f := newFakeRouter(t)
	id := f.add(pppProfilePath, map[string]string{"name": "trap", "rate-limit": "1M/2M"})
	f.setOnSet(func(path string, words []string) fakeSetAction {
		return fakeSetAction{Trap: "no such item"}
	})
	p := fastPPP(t, f)
	result := testCalcResult(t, nil)
	_, err := p.Apply(t.Context(), Target{ID: id, Kind: "ppp", Name: "trap", CurrentValue: "1M/2M"}, result)
	if !IsKind(err, KindAPI) {
		t.Fatalf("error = %v, want KindAPI", err)
	}
	if prints := f.commandsFor(pppProfilePath + "/print"); len(prints) != 1 {
		t.Errorf("jumlah print = %d, want 1 (tanpa read-back)", len(prints))
	}
}

func TestRateLimitRestore(t *testing.T) {
	f := newFakeRouter(t)
	oldValue := "3M/6M 6M/12M 2250k/4500k 8/8 8 1500k/3000k"
	id := f.add(pppProfilePath, map[string]string{"name": "restore-ppp", "rate-limit": oldValue})
	p := fastPPP(t, f)
	result := testCalcResult(t, nil)
	newValue := render.FormatRateLimit(result)

	if _, err := p.Apply(t.Context(), Target{ID: id, Kind: "ppp", Name: "restore-ppp", CurrentValue: oldValue}, result); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	f.clearCommands()

	restored, err := p.Restore(t.Context(), Target{ID: id, Kind: "ppp", Name: "restore-ppp", CurrentValue: newValue}, oldValue)
	if err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if restored != oldValue {
		t.Errorf("restored = %q, want %q", restored, oldValue)
	}
	if got := f.field(pppProfilePath, id, "rate-limit"); got != oldValue {
		t.Errorf("nilai setelah restore = %q, want %q", got, oldValue)
	}
	sets := f.commandsFor(pppProfilePath + "/set")
	if len(sets) != 1 || len(sets[0]) != 3 || sets[0][2] != "=rate-limit="+oldValue {
		t.Errorf("set restore = %v", sets)
	}

	// Restore dengan expected value salah -> stale, tanpa set.
	f.clearCommands()
	_, err = p.Restore(t.Context(), Target{ID: id, Kind: "ppp", Name: "restore-ppp", CurrentValue: "bukan-nilai-sekarang"}, oldValue)
	var stale *StaleTargetError
	if !errors.As(err, &stale) {
		t.Errorf("error restore stale = %v, want *StaleTargetError", err)
	}
	if len(f.commandsFor(pppProfilePath+"/set")) != 0 {
		t.Error("restore stale tidak boleh mengirim set")
	}

	// Nilai sebelumnya dengan newline ditolak tanpa menyentuh RouterOS.
	f.clearCommands()
	_, err = p.Restore(t.Context(), Target{ID: id, Kind: "ppp", Name: "restore-ppp", CurrentValue: oldValue}, "5M/10M\n/system reboot")
	var ive *InvalidValueError
	if !errors.As(err, &ive) {
		t.Errorf("error restore newline = %v, want *InvalidValueError", err)
	}
	if len(f.allCommands()) != 0 {
		t.Errorf("tidak boleh ada command untuk nilai invalid: %v", f.allCommands())
	}

	// Restore ke rate-limit kosong diizinkan.
	restoredEmpty, err := p.Restore(t.Context(), Target{ID: id, Kind: "ppp", Name: "restore-ppp", CurrentValue: oldValue}, "")
	if err != nil || restoredEmpty != "" {
		t.Errorf("restore kosong = %q, %v", restoredEmpty, err)
	}
	if got := f.field(pppProfilePath, id, "rate-limit"); got != "" {
		t.Errorf("rate-limit setelah restore kosong = %q", got)
	}
}

func TestHotspotRestore(t *testing.T) {
	f := newFakeRouter(t)
	oldValue := "2M/4M 4M/8M 1500k/3000k 8/8 8 1000k/2000k"
	id := f.add(hotspotProfilePath, map[string]string{"name": "hs-restore", "rate-limit": oldValue})
	p := fastHotspot(t, f)
	result := testCalcResult(t, nil)
	if _, err := p.Apply(t.Context(), Target{ID: id, Kind: "hotspot", Name: "hs-restore", CurrentValue: oldValue}, result); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	newValue := render.FormatRateLimit(result)
	restored, err := p.Restore(t.Context(), Target{ID: id, Kind: "hotspot", Name: "hs-restore", CurrentValue: newValue}, oldValue)
	if err != nil || restored != oldValue {
		t.Fatalf("Restore = %q, %v", restored, err)
	}
	if got := f.field(hotspotProfilePath, id, "rate-limit"); got != oldValue {
		t.Errorf("rate-limit hotspot = %q, want %q", got, oldValue)
	}
}

func TestQueueRestore(t *testing.T) {
	f := newFakeRouter(t)
	id := f.add(simpleQueuePath, queueRecord())
	p := fastQueue(t, f)
	result := testCalcResult(t, nil)
	targets, err := p.List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	oldValue := targets[0].CurrentValue
	newValue, err := p.Apply(t.Context(), targets[0], result)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	f.clearCommands()

	restored, err := p.Restore(t.Context(), Target{ID: id, Kind: "queue", Name: "q-pelanggan", CurrentValue: newValue}, oldValue)
	if err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if restored != oldValue {
		t.Errorf("restored = %q, want %q", restored, oldValue)
	}
	for key, want := range map[string]string{
		"max-limit": "3M/6M", "burst-limit": "6M/12M", "burst-threshold": "2250k/4500k",
		"burst-time": "8s/8s", "limit-at": "1500k/3000k", "priority": "8",
	} {
		if got := f.field(simpleQueuePath, id, key); got != want {
			t.Errorf("field %s setelah restore = %q, want %q", key, got, want)
		}
	}
	if got := f.field(simpleQueuePath, id, "target"); got != "10.10.0.2/32" {
		t.Errorf("target berubah setelah restore: %q", got)
	}
	sets := f.commandsFor(simpleQueuePath + "/set")
	if len(sets) != 1 || len(sets[0]) != 8 {
		t.Errorf("set restore = %v", sets)
	}

	// previousValue tidak valid -> InvalidValueError tanpa command ke RouterOS.
	f.clearCommands()
	badValues := []string{
		"",
		"max-limit=5M/10M",
		"max-limit=5M/10M burst-limit=10M/20M burst-threshold=3750k/7500k burst-time=8s/8s limit-at=2500k/5000k priority=99",
		"max-limit=5M/10M burst-limit=10M/20M burst-threshold=3750k/7500k burst-time=8s/8s limit-at=2500k/5000k priority=8 target=10.0.0.1/32",
	}
	for _, bad := range badValues {
		_, err := p.Restore(t.Context(), Target{ID: id, Kind: "queue", Name: "q-pelanggan", CurrentValue: oldValue}, bad)
		var ive *InvalidValueError
		if !errors.As(err, &ive) {
			t.Errorf("Restore(%q) error = %v, want *InvalidValueError", bad, err)
		}
	}
	if cmds := f.allCommands(); len(cmds) != 0 {
		t.Errorf("restore invalid tidak boleh mengirim command: %v", cmds)
	}

	// Restore dengan expected value salah -> stale.
	_, err = p.Restore(t.Context(), Target{ID: id, Kind: "queue", Name: "q-pelanggan", CurrentValue: "max-limit=1M/1M burst-limit=0/0 burst-threshold=0/0 burst-time=0s/0s limit-at=0/0 priority=8"}, oldValue)
	var stale *StaleTargetError
	if !errors.As(err, &stale) {
		t.Errorf("error = %v, want *StaleTargetError", err)
	}
	if len(f.commandsFor(simpleQueuePath+"/set")) != 0 {
		t.Error("restore stale tidak boleh mengirim set")
	}
}
