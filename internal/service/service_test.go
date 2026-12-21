package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rnet/burst-calc/internal/calc"
	"github.com/rnet/burst-calc/internal/routeros"
)

const testToken = "token-admin-uji-yang-panjang-dan-acak"
const testTokenHash = "5d1a4f09d9a0b8c7e6f5a4b3c2d1e0f9a8b7c6d5e4f3a2b1c0d9e8f7a6b5c4d3"

var _ = testToken

func TestCalcServiceGoldenAndRenderOne(t *testing.T) {
	svc := NewCalcService(calc.NewCalculator())
	res, err := svc.Calculate(calc.DefaultInput())
	if err != nil {
		t.Fatalf("Calculate: %v", err)
	}
	want := "5M/10M 10M/20M 3750k/7500k 8/8 8 2500k/5000k"
	if res.Snippets.RateLimit != want {
		t.Errorf("RateLimit = %q, want %q", res.Snippets.RateLimit, want)
	}
	if res.Upload.BurstKbps != 10000 || res.Download.BurstKbps != 20000 {
		t.Errorf("hasil burst = %+v / %+v", res.Upload, res.Download)
	}
	if len(res.Warnings) != 0 {
		t.Errorf("warnings = %v", res.Warnings)
	}
	if len(res.ResultID) != 64 {
		t.Errorf("ResultID = %q", res.ResultID)
	}

	formats := svc.Formats()
	if len(formats) != 6 {
		t.Errorf("formats = %v", formats)
	}
	snippet, err := svc.RenderOne("ppp-profile", calc.DefaultInput())
	if err != nil {
		t.Fatalf("RenderOne: %v", err)
	}
	if !strings.Contains(snippet, want) {
		t.Errorf("snippet ppp = %q", snippet)
	}
	if _, err := svc.RenderOne("tidak-ada", calc.DefaultInput()); !errors.Is(err, ErrUnknownFormat) {
		t.Errorf("format tidak dikenal error = %v, want ErrUnknownFormat", err)
	}
	if _, err := svc.RenderOne("rate-limit", calc.CalcInput{}); err == nil {
		t.Error("input invalid seharusnya error")
	}
}

func TestCalcServiceValidate(t *testing.T) {
	svc := NewCalcService(calc.NewCalculator())
	normalized, err := svc.Validate(calc.CalcInput{
		ProfileName: "paket-1",
		Upload:      calc.DirectionInput{MaxKbps: 5000},
		Download:    calc.DirectionInput{MaxKbps: 10000},
	})
	if err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if normalized.ThresholdPct != 75 || normalized.Priority != 8 || normalized.Upload.BurstRatioPct != 200 {
		t.Errorf("normalized = %+v", normalized)
	}
	_, err = svc.Validate(calc.CalcInput{ProfileName: `bad"name`})
	var ve *calc.ValidationError
	if !errors.As(err, &ve) || len(ve.Errors) < 2 {
		t.Errorf("error = %v, want ValidationError dengan beberapa field", err)
	}
}

// stubProvider adalah provider palsu untuk menguji service tanpa RouterOS.
type stubProvider struct {
	kind string

	mu           sync.Mutex
	targets      []routeros.Target
	listCalls    int
	listErr      func(call int) error
	applyCalls   int
	restoreCalls int
	applyFn      func(ctx context.Context, target routeros.Target, result calc.CalcResult) (string, error)
	restoreFn    func(ctx context.Context, target routeros.Target, prev string) (string, error)
	lastTarget   routeros.Target
	lastResult   calc.CalcResult
	lastPrev     string
}

func (p *stubProvider) Kind() string { return p.kind }

func (p *stubProvider) List(ctx context.Context) ([]routeros.Target, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.listCalls++
	if p.listErr != nil {
		if err := p.listErr(p.listCalls); err != nil {
			return nil, err
		}
	}
	return append([]routeros.Target(nil), p.targets...), nil
}

func (p *stubProvider) Apply(ctx context.Context, target routeros.Target, result calc.CalcResult) (string, error) {
	p.mu.Lock()
	p.applyCalls++
	fn := p.applyFn
	p.lastTarget = target
	p.lastResult = result
	p.mu.Unlock()
	if fn != nil {
		return fn(ctx, target, result)
	}
	return "verified-value", nil
}

func (p *stubProvider) Restore(ctx context.Context, target routeros.Target, prev string) (string, error) {
	p.mu.Lock()
	p.restoreCalls++
	fn := p.restoreFn
	p.lastTarget = target
	p.lastPrev = prev
	p.mu.Unlock()
	if fn != nil {
		return fn(ctx, target, prev)
	}
	return prev, nil
}

func (p *stubProvider) counts() (list, apply, restore int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.listCalls, p.applyCalls, p.restoreCalls
}

type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func newFakeClock() *fakeClock {
	return &fakeClock{t: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)}
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

type fakeClient struct {
	mu    sync.Mutex
	calls int
	fn    func(call int, words []string) ([]map[string]string, error)
}

func (c *fakeClient) Call(_ context.Context, words []string) ([]map[string]string, error) {
	c.mu.Lock()
	c.calls++
	fn := c.fn
	c.mu.Unlock()
	return fn(c.calls, words)
}

// ── TargetService ──

func TestTargetServiceCacheAndTTL(t *testing.T) {
	clock := newFakeClock()
	prov := &stubProvider{kind: "ppp", targets: []routeros.Target{{ID: "*1", Kind: "ppp", Name: "a"}}}
	svc := NewTargetService(nil, []routeros.RouterProvider{prov})
	svc.now = clock.Now

	got, err := svc.List(t.Context(), "ppp")
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	got[0].Name = "diubah-pemanggil"
	again, err := svc.List(t.Context(), "ppp")
	if err != nil {
		t.Fatalf("List kedua: %v", err)
	}
	if again[0].Name != "a" {
		t.Errorf("cache tidak boleh membocorkan slice internal: %+v", again)
	}
	if prov.listCalls != 1 {
		t.Errorf("List calls = %d, want 1 (cache)", prov.listCalls)
	}

	// Masih dalam TTL.
	clock.Advance(9 * time.Second)
	if _, err := svc.List(t.Context(), "ppp"); err != nil {
		t.Fatal(err)
	}
	if prov.listCalls != 1 {
		t.Errorf("List calls = %d, want tetap 1", prov.listCalls)
	}

	// Lewat TTL -> baca ulang.
	clock.Advance(2 * time.Second)
	prov.targets = append(prov.targets, routeros.Target{ID: "*2", Kind: "ppp", Name: "b"})
	updated, err := svc.List(t.Context(), "ppp")
	if err != nil {
		t.Fatal(err)
	}
	if len(updated) != 2 || prov.listCalls != 2 {
		t.Errorf("setelah TTL: len=%d calls=%d", len(updated), prov.listCalls)
	}

	// Invalidate memaksa baca ulang.
	svc.Invalidate("ppp")
	if _, err := svc.List(t.Context(), "ppp"); err != nil {
		t.Fatal(err)
	}
	if prov.listCalls != 3 {
		t.Errorf("setelah invalidate calls = %d, want 3", prov.listCalls)
	}

	// Kind tidak dikenal -> 404.
	_, err = svc.List(t.Context(), "radius")
	var op *OpError
	if !errors.As(err, &op) || op.Status != 404 {
		t.Errorf("error kind tidak dikenal = %v", err)
	}
}

func TestTargetServiceRetryConnectErrorOnce(t *testing.T) {
	prov := &stubProvider{kind: "queue"}
	prov.listErr = func(call int) error {
		if call == 1 {
			return &routeros.Error{Kind: routeros.KindUnavailable, Message: "koneksi ditolak"}
		}
		return nil
	}
	prov.targets = []routeros.Target{{ID: "*1", Kind: "queue", Name: "q1"}}
	svc := NewTargetService(nil, []routeros.RouterProvider{prov})
	svc.retryBackoff = time.Millisecond

	targets, err := svc.List(t.Context(), "queue")
	if err != nil {
		t.Fatalf("List seharusnya sukses setelah 1 retry: %v", err)
	}
	if len(targets) != 1 || prov.listCalls != 2 {
		t.Errorf("targets=%v calls=%d, want 1 target dan 2 panggilan", targets, prov.listCalls)
	}
}

func TestTargetServiceRetryAtMostOnce(t *testing.T) {
	prov := &stubProvider{kind: "queue"}
	prov.listErr = func(call int) error {
		return &routeros.Error{Kind: routeros.KindUnavailable, Message: "tetap gagal"}
	}
	svc := NewTargetService(nil, []routeros.RouterProvider{prov})
	svc.retryBackoff = time.Millisecond

	_, err := svc.List(t.Context(), "queue")
	if !routeros.IsKind(err, routeros.KindUnavailable) {
		t.Fatalf("error = %v, want unavailable", err)
	}
	if prov.listCalls != 2 {
		t.Errorf("List calls = %d, want 2 (1 retry)", prov.listCalls)
	}
	// Error tidak di-cache: panggilan berikutnya mencoba lagi.
	_, _ = svc.List(t.Context(), "queue")
	if prov.listCalls != 4 {
		t.Errorf("List calls = %d, want 4", prov.listCalls)
	}
}

func TestTargetServiceDoesNotRetryNonConnectError(t *testing.T) {
	cases := []error{
		&routeros.Error{Kind: routeros.KindTimeout, Message: "timeout"},
		&routeros.Error{Kind: routeros.KindAPI, Message: "trap"},
		&routeros.Error{Kind: routeros.KindAuth, Message: "auth"},
	}
	for _, cause := range cases {
		prov := &stubProvider{kind: "ppp"}
		prov.listErr = func(call int) error { return cause }
		svc := NewTargetService(nil, []routeros.RouterProvider{prov})
		svc.retryBackoff = time.Millisecond
		if _, err := svc.List(t.Context(), "ppp"); err == nil {
			t.Errorf("seharusnya error untuk %v", cause)
		}
		if prov.listCalls != 1 {
			t.Errorf("error %v: List calls = %d, want 1 (tanpa retry)", cause, prov.listCalls)
		}
	}
}

func TestTargetServiceStatusCached(t *testing.T) {
	clock := newFakeClock()
	client := &fakeClient{fn: func(call int, words []string) ([]map[string]string, error) {
		if len(words) == 0 || words[0] != "/system/identity/print" {
			t.Errorf("perintah status = %v", words)
		}
		return []map[string]string{{"name": "RB5009-UJI"}}, nil
	}}
	svc := NewTargetService(client, nil)
	svc.now = clock.Now

	st := svc.Status(t.Context())
	if !st.Connected || st.Identity != "RB5009-UJI" || st.Error != "" {
		t.Errorf("status = %+v", st)
	}
	if st.CheckedAt == "" {
		t.Error("checkedAt kosong")
	}
	st2 := svc.Status(t.Context())
	if st2.Identity != "RB5009-UJI" || client.calls != 1 {
		t.Errorf("status harus di-cache: calls=%d", client.calls)
	}
	clock.Advance(11 * time.Second)
	_ = svc.Status(t.Context())
	if client.calls != 2 {
		t.Errorf("setelah TTL calls=%d, want 2", client.calls)
	}

	// Status gagal tidak membocorkan error mentah dan tetap ter-cache.
	clock.Advance(11 * time.Second)
	client.fn = func(call int, words []string) ([]map[string]string, error) {
		return nil, &routeros.Error{Kind: routeros.KindTLSPin, Message: "pin salah password rahasia"}
	}
	st = svc.Status(t.Context())
	if st.Connected || st.Error == "" || strings.Contains(st.Error, "rahasia") {
		t.Errorf("status gagal = %+v", st)
	}
	svc.Status(t.Context())
	if client.calls != 3 {
		t.Errorf("status gagal harus di-cache: calls=%d", client.calls)
	}
}

// ── ApplyService ──

func newTestApplyService(t *testing.T, provs ...routeros.RouterProvider) (*ApplyService, *fakeClock) {
	t.Helper()
	svc, err := NewApplyService(NewCalcService(calc.NewCalculator()), provs, testTokenHash)
	if err != nil {
		t.Fatalf("NewApplyService: %v", err)
	}
	clock := newFakeClock()
	svc.now = clock.Now
	svc.lastCleanup = clock.Now()
	svc.applyWait = 40 * time.Millisecond
	return svc, clock
}

func applyRequest(id string) ApplyRequest {
	return ApplyRequest{
		ClientRequestID: id,
		TargetID:        "*1A",
		TargetName:      "pelanggan-1",
		ExpectedValue:   "3M/6M 6M/12M 2250k/4500k 8/8 8 1500k/3000k",
		Input:           calc.DefaultInput(),
	}
}

const (
	uuid1 = "11111111-1111-4111-8111-111111111111"
	uuid2 = "22222222-2222-4222-8222-222222222222"
	uuid3 = "33333333-3333-4333-8333-333333333333"
)

func TestApplyServiceTokenVerify(t *testing.T) {
	hash := sha256HexForTest(testToken)
	svc, err := NewApplyService(NewCalcService(calc.NewCalculator()), nil, hash)
	if err != nil {
		t.Fatalf("NewApplyService: %v", err)
	}
	if !svc.VerifyToken(testToken) {
		t.Error("token benar harus diterima")
	}
	for _, bad := range []string{"", "salah", testToken + "x", strings.ToUpper(testToken)} {
		if svc.VerifyToken(bad) {
			t.Errorf("token %q seharusnya ditolak", bad)
		}
	}
	for _, badHash := range []string{"", "abc", strings.Repeat("z", 64), strings.Repeat("a", 63)} {
		if _, err := NewApplyService(NewCalcService(calc.NewCalculator()), nil, badHash); err == nil {
			t.Errorf("hash %q seharusnya ditolak", badHash)
		}
	}
}

func TestApplyServiceApplySuccessAndReplay(t *testing.T) {
	prov := &stubProvider{kind: "ppp", applyFn: func(_ context.Context, target routeros.Target, result calc.CalcResult) (string, error) {
		if target.ID != "*1A" || target.Name != "pelanggan-1" {
			t.Errorf("target diteruskan salah: %+v", target)
		}
		if result.Snippets.RateLimit != "5M/10M 10M/20M 3750k/7500k 8/8 8 2500k/5000k" {
			t.Errorf("result tidak dihitung ulang: %q", result.Snippets.RateLimit)
		}
		return result.Snippets.RateLimit, nil
	}}
	svc, _ := newTestApplyService(t, prov)
	req := applyRequest(uuid1)

	resp, err := svc.Apply(t.Context(), "ppp", req)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if resp.Status != "applied" || !resp.Verified || resp.Replayed || resp.AppliedValue != "5M/10M 10M/20M 3750k/7500k 8/8 8 2500k/5000k" {
		t.Errorf("resp = %+v", resp)
	}
	if resp.Result == nil || resp.Result.Snippets.RateLimit != resp.AppliedValue {
		t.Errorf("result pada response = %+v", resp.Result)
	}
	if prov.applyCalls != 1 {
		t.Errorf("applyCalls = %d, want 1", prov.applyCalls)
	}

	// Replay payload sama: response cache, provider tidak dipanggil lagi.
	replay, err := svc.Apply(t.Context(), "ppp", req)
	if err != nil {
		t.Fatalf("replay: %v", err)
	}
	if !replay.Replayed || replay.AppliedValue != resp.AppliedValue || replay.Status != "applied" {
		t.Errorf("replay = %+v", replay)
	}
	if prov.applyCalls != 1 {
		t.Errorf("applyCalls setelah replay = %d, want 1", prov.applyCalls)
	}
}

func TestApplyServiceIdempotencyConflict409(t *testing.T) {
	prov := &stubProvider{kind: "ppp"}
	svc, _ := newTestApplyService(t, prov, &stubProvider{kind: "hotspot"})
	req := applyRequest(uuid1)
	if _, err := svc.Apply(t.Context(), "ppp", req); err != nil {
		t.Fatalf("Apply pertama: %v", err)
	}

	// Payload berbeda (target beda) dengan ID sama -> 409 tanpa memanggil provider.
	diff := req
	diff.TargetName = "pelanggan-2"
	_, err := svc.Apply(t.Context(), "ppp", diff)
	var op *OpError
	if !errors.As(err, &op) || op.Status != 409 || op.Code != "idempotency_conflict" {
		t.Fatalf("error = %v, want 409 idempotency_conflict", err)
	}
	if prov.applyCalls != 1 {
		t.Errorf("applyCalls = %d, want 1", prov.applyCalls)
	}

	// Payload berbeda pada kind lain dengan ID sama juga 409.
	_, err = svc.Apply(t.Context(), "hotspot", req)
	if !errors.As(err, &op) || op.Status != 409 {
		t.Errorf("error kind lain = %v, want 409", err)
	}

	// Payload berbeda dan tidak valid tetap 409 (konflik didahulukan).
	diffBad := diff
	diffBad.Input.ProfileName = `bad"name`
	_, err = svc.Apply(t.Context(), "ppp", diffBad)
	if !errors.As(err, &op) || op.Status != 409 {
		t.Errorf("error payload invalid = %v, want 409", err)
	}

	// ID berbeda, payload sama -> apply baru.
	other := req
	other.ClientRequestID = uuid2
	resp, err := svc.Apply(t.Context(), "ppp", other)
	if err != nil {
		t.Fatalf("Apply ID baru: %v", err)
	}
	if resp.Replayed || prov.applyCalls != 2 {
		t.Errorf("Apply ID baru: replayed=%v calls=%d", resp.Replayed, prov.applyCalls)
	}
}

func TestApplyServiceIdempotencyTTLAndCapacity(t *testing.T) {
	prov := &stubProvider{kind: "ppp"}
	svc, clock := newTestApplyService(t, prov)

	// Isi 130 entri unik; kapasitas 128 dengan eviksi entri tertua.
	for i := 0; i < 130; i++ {
		id := uuidForTest(i)
		// Payload sama boleh dipakai ulang dengan ID berbeda; provider dipanggil tiap ID baru.
		if _, err := svc.Apply(t.Context(), "ppp", applyRequest(id)); err != nil {
			t.Fatalf("Apply %d: %v", i, err)
		}
	}
	svc.mu.Lock()
	size := len(svc.idem)
	svc.mu.Unlock()
	if size != 128 {
		t.Fatalf("ukuran cache = %d, want 128", size)
	}

	// Entri paling awal (0 dan 1) sudah ter-evict: ID sama dianggap baru.
	before := prov.applyCalls
	if _, err := svc.Apply(t.Context(), "ppp", applyRequest(uuidForTest(0))); err != nil {
		t.Fatalf("Apply setelah evict: %v", err)
	}
	if prov.applyCalls != before+1 {
		t.Errorf("entri ter-evict seharusnya diproses ulang")
	}

	// Entri terbaru masih replay sampai TTL 600 detik.
	latestID := uuidForTest(129)
	before = prov.applyCalls
	replay, err := svc.Apply(t.Context(), "ppp", applyRequest(latestID))
	if err != nil {
		t.Fatalf("replay terbaru: %v", err)
	}
	if !replay.Replayed || prov.applyCalls != before {
		t.Errorf("entri terbaru harus replay: %+v calls=%d", replay, prov.applyCalls)
	}

	// Setelah 600 detik + cleanup lazily, cache kosong.
	clock.Advance(601 * time.Second)
	svc.mu.Lock()
	svc.lookupIdempotentLockedForTest(clock.Now())
	remaining := len(svc.idem)
	svc.mu.Unlock()
	if remaining != 0 {
		t.Errorf("sisa cache setelah TTL = %d, want 0", remaining)
	}
}

func TestApplyServiceValidationErrors(t *testing.T) {
	prov := &stubProvider{kind: "ppp"}
	svc, _ := newTestApplyService(t, prov)

	bad := applyRequest("bukan-uuid")
	bad.TargetID = "ada spasi"
	bad.TargetName = ""
	bad.Input.ProfileName = `bad"name`
	bad.Input.Upload.MaxKbps = 10
	_, err := svc.Apply(t.Context(), "ppp", bad)
	var op *OpError
	if !errors.As(err, &op) || op.Status != 422 || op.Code != "validation_failed" {
		t.Fatalf("error = %v, want 422 validation_failed", err)
	}
	details, ok := op.Details.([]calc.FieldError)
	if !ok {
		t.Fatalf("details type = %T", op.Details)
	}
	fields := map[string]bool{}
	for _, d := range details {
		fields[d.Field] = true
	}
	for _, want := range []string{"clientRequestId", "targetId", "targetName", "profileName", "upload.maxKbps"} {
		if !fields[want] {
			t.Errorf("field error %q tidak ada di %v", want, fields)
		}
	}
	if prov.applyCalls != 0 {
		t.Errorf("provider tidak boleh dipanggil saat validasi gagal")
	}

	// Kind tidak dikenal -> 404.
	_, err = svc.Apply(t.Context(), "radius", applyRequest(uuid1))
	if !errors.As(err, &op) || op.Status != 404 {
		t.Errorf("kind tidak dikenal error = %v", err)
	}
}

func TestApplyServiceMapsProviderErrors(t *testing.T) {
	cases := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
	}{
		{"not found", &routeros.TargetNotFoundError{Kind: "ppp", ID: "*9", Name: "x"}, 404, "target_not_found"},
		{"mismatch", &routeros.TargetMismatchError{Kind: "ppp", ID: "*1", ExpectedName: "a", ActualName: "b"}, 409, "target_mismatch"},
		{"stale", &routeros.StaleTargetError{Kind: "ppp", Name: "a", ExpectedValue: "old", CurrentValue: "new"}, 409, "stale_target"},
		{"dynamic", &routeros.DynamicTargetError{Kind: "queue", Name: "q"}, 409, "target_dynamic"},
		{"verify", &routeros.VerifyError{Kind: "ppp", Name: "a", ExpectedValue: "new", ActualValue: "old"}, 502, "verify_failed"},
		{"timeout", &routeros.Error{Kind: routeros.KindTimeout, Message: "timeout"}, 504, "routeros_timeout"},
		{"unavailable", &routeros.Error{Kind: routeros.KindUnavailable, Message: "down"}, 502, "routeros_unavailable"},
		{"auth", &routeros.Error{Kind: routeros.KindAuth, Message: "auth"}, 502, "routeros_auth_failed"},
		{"pin", &routeros.Error{Kind: routeros.KindTLSPin, Message: "pin"}, 502, "routeros_tls_pin_mismatch"},
		{"api", &routeros.Error{Kind: routeros.KindAPI, Message: "trap"}, 502, "routeros_error"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			prov := &stubProvider{kind: "ppp", applyFn: func(context.Context, routeros.Target, calc.CalcResult) (string, error) {
				return "", tc.err
			}}
			svc, _ := newTestApplyService(t, prov)
			_, err := svc.Apply(t.Context(), "ppp", applyRequest(uuid1))
			var op *OpError
			if !errors.As(err, &op) {
				t.Fatalf("error = %v, want *OpError", err)
			}
			if op.Status != tc.wantStatus || op.Code != tc.wantCode {
				t.Errorf("status/code = %d/%s, want %d/%s", op.Status, op.Code, tc.wantStatus, tc.wantCode)
			}
		})
	}

	// Stale target menyertakan currentValue di details.
	prov := &stubProvider{kind: "ppp", applyFn: func(context.Context, routeros.Target, calc.CalcResult) (string, error) {
		return "", &routeros.StaleTargetError{Kind: "ppp", Name: "a", ExpectedValue: "old", CurrentValue: "new"}
	}}
	svc, _ := newTestApplyService(t, prov)
	_, err := svc.Apply(t.Context(), "ppp", applyRequest(uuid1))
	var op *OpError
	if !errors.As(err, &op) {
		t.Fatal(err)
	}
	details, _ := op.Details.(map[string]any)
	if details["currentValue"] != "new" {
		t.Errorf("details = %+v", op.Details)
	}
}

func TestApplyServiceFailureNotCached(t *testing.T) {
	prov := &stubProvider{kind: "ppp", applyFn: func(_ context.Context, _ routeros.Target, r calc.CalcResult) (string, error) {
		return "", &routeros.StaleTargetError{Kind: "ppp", Name: "x", ExpectedValue: "old", CurrentValue: "new"}
	}}
	svc, _ := newTestApplyService(t, prov)
	req := applyRequest(uuid1)
	if _, err := svc.Apply(t.Context(), "ppp", req); err == nil {
		t.Fatal("seharusnya gagal")
	}
	// Setelah masalah diperbaiki, ID yang sama boleh dicoba lagi dan sukses.
	prov.applyFn = func(_ context.Context, _ routeros.Target, r calc.CalcResult) (string, error) {
		return r.Snippets.RateLimit, nil
	}
	resp, err := svc.Apply(t.Context(), "ppp", req)
	if err != nil {
		t.Fatalf("retry setelah gagal: %v", err)
	}
	if resp.Replayed || resp.AppliedValue != "5M/10M 10M/20M 3750k/7500k 8/8 8 2500k/5000k" {
		t.Errorf("resp = %+v", resp)
	}
}

func TestApplyServiceRestore(t *testing.T) {
	prov := &stubProvider{kind: "ppp", restoreFn: func(_ context.Context, target routeros.Target, prev string) (string, error) {
		if target.CurrentValue != "nilai-baru" || prev != "nilai-lama" {
			t.Errorf("target/prev salah: %+v / %q", target, prev)
		}
		return prev, nil
	}}
	svc, _ := newTestApplyService(t, prov)
	req := RestoreRequest{
		ClientRequestID: uuid1,
		TargetKind:      "ppp",
		TargetID:        "*1A",
		TargetName:      "pelanggan-1",
		ExpectedValue:   "nilai-baru",
		PreviousValue:   "nilai-lama",
	}
	resp, err := svc.Restore(t.Context(), req)
	if err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if resp.Status != "restored" || !resp.Verified || resp.PreviousValue != "nilai-baru" || resp.AppliedValue != "nilai-lama" {
		t.Errorf("resp = %+v", resp)
	}
	if prov.restoreCalls != 1 {
		t.Errorf("restoreCalls = %d", prov.restoreCalls)
	}
	// Replay.
	replay, err := svc.Restore(t.Context(), req)
	if err != nil || !replay.Replayed || prov.restoreCalls != 1 {
		t.Errorf("replay restore = %+v, %v, calls=%d", replay, err, prov.restoreCalls)
	}
	// ID sama payload beda -> 409.
	diff := req
	diff.PreviousValue = "nilai-lain"
	_, err = svc.Restore(t.Context(), diff)
	var op *OpError
	if !errors.As(err, &op) || op.Status != 409 {
		t.Errorf("error = %v, want 409", err)
	}

	// Restore invalid: kind salah, field kurang, dan newline.
	badCases := []RestoreRequest{
		{ClientRequestID: uuid2, TargetKind: "radius", TargetID: "*1", TargetName: "x", ExpectedValue: "a", PreviousValue: "b"},
		{ClientRequestID: "x", TargetKind: "ppp", TargetID: "", TargetName: "", ExpectedValue: "a", PreviousValue: "b"},
		{ClientRequestID: uuid2, TargetKind: "ppp", TargetID: "*1", TargetName: "x", ExpectedValue: "a", PreviousValue: "b\n/system reboot"},
	}
	for i, bc := range badCases {
		_, err := svc.Restore(t.Context(), bc)
		if !errors.As(err, &op) || op.Status != 422 {
			t.Errorf("kasus %d: error = %v, want 422", i, err)
		}
	}

	// Error provider InvalidValueError previousValue -> 422 invalid_previous_value.
	prov.restoreFn = func(context.Context, routeros.Target, string) (string, error) {
		return "", &routeros.InvalidValueError{Field: "previousValue", Message: "tidak valid"}
	}
	req2 := req
	req2.ClientRequestID = uuid2
	_, err = svc.Restore(t.Context(), req2)
	if !errors.As(err, &op) || op.Status != 422 || op.Code != "invalid_previous_value" {
		t.Errorf("error = %v, want 422 invalid_previous_value", err)
	}
}

func TestApplyServiceConcurrencyBusy(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	prov := &stubProvider{kind: "ppp", applyFn: func(_ context.Context, _ routeros.Target, r calc.CalcResult) (string, error) {
		once.Do(func() { close(entered) })
		<-release
		return r.Snippets.RateLimit, nil
	}}
	svc, _ := newTestApplyService(t, prov)
	svc.applyWait = 30 * time.Millisecond

	var wg sync.WaitGroup
	wg.Add(1)
	var firstErr error
	go func() {
		defer wg.Done()
		_, firstErr = svc.Apply(t.Context(), "ppp", applyRequest(uuid1))
	}()
	<-entered

	// Apply kedua menunggu antrean 30 ms lalu 429 apply_busy.
	start := time.Now()
	_, err := svc.Apply(t.Context(), "ppp", applyRequest(uuid2))
	var op *OpError
	if !errors.As(err, &op) || op.Status != 429 || op.Code != "apply_busy" {
		t.Fatalf("error = %v, want 429 apply_busy", err)
	}
	if elapsed := time.Since(start); elapsed < 25*time.Millisecond || elapsed > time.Second {
		t.Errorf("waktu tunggu = %v, want sekitar 30ms", elapsed)
	}
	// Replay ID pertama saat sibuk tidak perlu menunggu? (belum tersimpan -> tetap menunggu).
	close(release)
	wg.Wait()
	if firstErr != nil {
		t.Fatalf("Apply pertama: %v", firstErr)
	}
	if prov.applyCalls != 1 {
		t.Errorf("applyCalls = %d, want 1", prov.applyCalls)
	}
	// Setelah selesai, replay mengembalikan cache tanpa menyentuh slot.
	resp, err := svc.Apply(t.Context(), "ppp", applyRequest(uuid1))
	if err != nil || !resp.Replayed {
		t.Errorf("replay setelah selesai = %+v, %v", resp, err)
	}
}

func TestApplyServiceConcurrentDuplicateRequestsApplyOnce(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	var calls atomic.Int32
	prov := &stubProvider{kind: "ppp", applyFn: func(_ context.Context, _ routeros.Target, r calc.CalcResult) (string, error) {
		if calls.Add(1) == 1 {
			close(entered)
		}
		<-release
		return r.Snippets.RateLimit, nil
	}}
	svc, _ := newTestApplyService(t, prov)
	svc.applyWait = 2 * time.Second

	req := applyRequest(uuid1)
	results := make([]*ApplyResponse, 2)
	errs := make([]error, 2)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		results[0], errs[0] = svc.Apply(t.Context(), "ppp", req)
	}()
	<-entered

	wg.Add(1)
	go func() {
		defer wg.Done()
		results[1], errs[1] = svc.Apply(t.Context(), "ppp", req)
	}()
	// Beri kesempatan goroutine kedua mengantre di semaphore.
	time.Sleep(30 * time.Millisecond)
	close(release)
	wg.Wait()

	if errs[0] != nil || errs[1] != nil {
		t.Fatalf("errors = %v, %v", errs[0], errs[1])
	}
	if calls.Load() != 1 {
		t.Errorf("provider dipanggil %d kali, want 1", calls.Load())
	}
	replayed := 0
	for _, r := range results {
		if r != nil && r.Replayed {
			replayed++
		}
	}
	if replayed != 1 {
		t.Errorf("jumlah response replayed = %d, want 1 (results=%+v)", replayed, results)
	}
}

func sha256HexForTest(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func uuidForTest(i int) string {
	return fmt.Sprintf("%08x-1111-4111-8111-%012x", i, i)
}

// lookupIdempotentLockedForTest menjalankan cleanup lazily seperti lookup asli.
func (s *ApplyService) lookupIdempotentLockedForTest(now time.Time) {
	s.cleanupLocked(now)
	for k, e := range s.idem {
		if !now.Before(e.expiresAt) {
			delete(s.idem, k)
		}
	}
}

func TestApplyServiceCleanupThrottled(t *testing.T) {
	prov := &stubProvider{kind: "ppp"}
	svc, clock := newTestApplyService(t, prov)
	if _, err := svc.Apply(t.Context(), "ppp", applyRequest(uuid1)); err != nil {
		t.Fatal(err)
	}
	// 30 detik kemudian: cleanup belum jalan (interval 60s), entri kadaluarsa
	// belum dihapus tetapi lookup tetap memperlakukannya kedaluwarsa.
	clock.Advance(610 * time.Second)
	svc.mu.Lock()
	svc.lookupIdempotentLockedForTest(clock.Now())
	svc.mu.Unlock()
	if len(svc.idem) != 0 {
		t.Errorf("idem = %d, want 0", len(svc.idem))
	}
}
