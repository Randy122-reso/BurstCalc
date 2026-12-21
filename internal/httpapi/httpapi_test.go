package httpapi

import (
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rnet/burst-calc/internal/calc"
	"github.com/rnet/burst-calc/internal/render"
	"github.com/rnet/burst-calc/internal/routeros"
	"github.com/rnet/burst-calc/internal/service"
	"github.com/rnet/burst-calc/web"
)

// ── Stub provider/client untuk test handler ────────────────────────────────

type stubClient struct {
	mu       sync.Mutex
	calls    int
	failWith error
}

func (c *stubClient) Call(_ context.Context, words []string) ([]map[string]string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls++
	if c.failWith != nil {
		return nil, c.failWith
	}
	if len(words) > 0 && words[0] == "/system/identity/print" {
		return []map[string]string{{"name": "RB-TEST"}}, nil
	}
	return nil, nil
}

type stubProvider struct {
	kind      string
	mu        sync.Mutex
	targets   []routeros.Target
	listCalls int
	applyErr  error
}

func (p *stubProvider) Kind() string { return p.kind }

func (p *stubProvider) List(context.Context) ([]routeros.Target, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.listCalls++
	out := make([]routeros.Target, len(p.targets))
	copy(out, p.targets)
	return out, nil
}

func desiredForStub(kind string, result calc.CalcResult) string {
	if kind == "queue" {
		return render.QueueValues(result).String()
	}
	return result.Snippets.RateLimit
}

func (p *stubProvider) Apply(_ context.Context, target routeros.Target, result calc.CalcResult) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.applyErr != nil {
		return "", p.applyErr
	}
	for i := range p.targets {
		if p.targets[i].ID != target.ID {
			continue
		}
		if p.targets[i].Name != target.Name {
			return "", &routeros.TargetMismatchError{Kind: p.kind, ID: target.ID, ExpectedName: target.Name, ActualName: p.targets[i].Name}
		}
		if p.targets[i].Dynamic {
			return "", &routeros.DynamicTargetError{Kind: p.kind, Name: target.Name}
		}
		if p.targets[i].CurrentValue != target.CurrentValue {
			return "", &routeros.StaleTargetError{Kind: p.kind, Name: target.Name, ExpectedValue: target.CurrentValue, CurrentValue: p.targets[i].CurrentValue}
		}
		val := desiredForStub(p.kind, result)
		p.targets[i].CurrentValue = val
		return val, nil
	}
	return "", &routeros.TargetNotFoundError{Kind: p.kind, ID: target.ID, Name: target.Name}
}

func (p *stubProvider) Restore(_ context.Context, target routeros.Target, previousValue string) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for i := range p.targets {
		if p.targets[i].ID != target.ID {
			continue
		}
		if p.targets[i].Name != target.Name {
			return "", &routeros.TargetMismatchError{Kind: p.kind, ID: target.ID, ExpectedName: target.Name, ActualName: p.targets[i].Name}
		}
		if p.targets[i].CurrentValue != target.CurrentValue {
			return "", &routeros.StaleTargetError{Kind: p.kind, Name: target.Name, ExpectedValue: target.CurrentValue, CurrentValue: p.targets[i].CurrentValue}
		}
		p.targets[i].CurrentValue = previousValue
		return previousValue, nil
	}
	return "", &routeros.TargetNotFoundError{Kind: p.kind, ID: target.ID, Name: target.Name}
}

// ── Helper test ────────────────────────────────────────────────────────────

const (
	testToken       = "token-admin-uji-cukup-panjang"
	testTargetValue = "lama/tidak-standar"
)

var testGoldenBody = `{"profileName":"contoh-5m","upload":{"maxKbps":5000,"burstRatioPct":200},"download":{"maxKbps":10000,"burstRatioPct":200},"thresholdPct":75,"limitAtPct":50,"burstTimeSec":8,"priority":8}`

func tokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

type testEnv struct {
	handler http.Handler
	now     *time.Time
	ppp     *stubProvider
	queue   *stubProvider
	client  *stubClient
	opts    Options
}

func newTestEnv(t *testing.T, applyEnabled bool, mutate func(*Options)) *testEnv {
	t.Helper()
	calcSvc := service.NewCalcService(calc.NewCalculator())
	env := &testEnv{now: timePtr(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC))}
	opts := Options{
		Version:      "1.0.0-test",
		ApplyEnabled: applyEnabled,
		MaxBodyBytes: DefaultMaxBodyBytes,
		CalcService:  calcSvc,
		Logger:       discardLogger(),
		Now:          func() time.Time { return *env.now },
		WebFS:        web.Files,
	}
	if applyEnabled {
		env.ppp = &stubProvider{kind: "ppp", targets: []routeros.Target{
			{ID: "id-1", Kind: "ppp", Name: "profil-uji", CurrentValue: testTargetValue},
			{ID: "id-2", Kind: "ppp", Name: "dynamic-1", CurrentValue: "x", Dynamic: true},
		}}
		hotspot := &stubProvider{kind: "hotspot", targets: []routeros.Target{
			{ID: "hs-1", Kind: "hotspot", Name: "default", CurrentValue: "1M/2M 2M/4M 1500k/3000k 8/8 8 500k/1000k"},
		}}
		env.queue = &stubProvider{kind: "queue", targets: []routeros.Target{
			{ID: "q-1", Kind: "queue", Name: "queue-uji", CurrentValue: "max-limit=1M/2M burst-limit=2M/4M burst-threshold=1500k/3000k burst-time=8s/8s limit-at=500k/1000k priority=8"},
		}}
		providers := []routeros.RouterProvider{env.ppp, hotspot, env.queue}
		env.client = &stubClient{}
		opts.TargetService = service.NewTargetService(env.client, providers)
		applySvc, err := service.NewApplyService(calcSvc, providers, tokenHash(testToken))
		if err != nil {
			t.Fatalf("NewApplyService: %v", err)
		}
		opts.ApplyService = applySvc
		opts.Auth = NewAuthGuard(applySvc, opts.Now, opts.Logger)
	}
	if mutate != nil {
		mutate(&opts)
	}
	h, err := NewHandler(opts)
	if err != nil {
		t.Fatalf("NewHandler: %v", err)
	}
	env.handler = h
	env.opts = opts
	return env
}

func timePtr(t time.Time) *time.Time { return &t }

type reqOpt func(*http.Request)

func withToken(token string) reqOpt {
	return func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+token) }
}
func withRemote(addr string) reqOpt { return func(r *http.Request) { r.RemoteAddr = addr } }
func withHeader(k, v string) reqOpt {
	return func(r *http.Request) { r.Header.Set(k, v) }
}

func (e *testEnv) request(method, path, body string, opts ...reqOpt) *httptest.ResponseRecorder {
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, reader)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for _, o := range opts {
		o(req)
	}
	rec := httptest.NewRecorder()
	e.handler.ServeHTTP(rec, req)
	return rec
}

func decodeError(t *testing.T, rec *httptest.ResponseRecorder) APIError {
	t.Helper()
	var env struct {
		Error APIError `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("body error bukan JSON: %v; body=%q", err, rec.Body.String())
	}
	return env.Error
}

func assertError(t *testing.T, rec *httptest.ResponseRecorder, wantStatus int, wantCode string) APIError {
	t.Helper()
	if rec.Code != wantStatus {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, wantStatus, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("Content-Type = %q, want application/json", ct)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", cc)
	}
	apiErr := decodeError(t, rec)
	if apiErr.Code != wantCode {
		t.Fatalf("code = %q, want %q; body=%s", apiErr.Code, wantCode, rec.Body.String())
	}
	if apiErr.RequestID == "" || apiErr.RequestID != rec.Header().Get("X-Request-Id") {
		t.Fatalf("requestId error %q != header %q", apiErr.RequestID, rec.Header().Get("X-Request-Id"))
	}
	return apiErr
}

// ── Test calc, meta, validasi, snippet ─────────────────────────────────────

func TestCalcGoldenAndSecurityHeaders(t *testing.T) {
	env := newTestEnv(t, false, nil)
	rec := env.request(http.MethodPost, "/api/v1/calc", testGoldenBody)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d; body=%s", rec.Code, rec.Body.String())
	}
	var res calc.CalcResult
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	const want = "5M/10M 10M/20M 3750k/7500k 8/8 8 2500k/5000k"
	if res.Snippets.RateLimit != want {
		t.Fatalf("rate-limit = %q, want %q", res.Snippets.RateLimit, want)
	}
	if res.ResultID == "" || len(res.Warnings) != 0 {
		t.Fatalf("resultId=%q warnings=%v", res.ResultID, res.Warnings)
	}
	// Header keamanan & request ID.
	if rec.Header().Get("X-Request-Id") == "" {
		t.Fatal("X-Request-Id kosong")
	}
	if csp := rec.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'self'") || !strings.Contains(csp, "frame-ancestors 'none'") || strings.Contains(csp, "unsafe-inline") {
		t.Fatalf("CSP tidak sesuai: %q", csp)
	}
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" || rec.Header().Get("X-Frame-Options") != "DENY" {
		t.Fatal("header keamanan dasar hilang")
	}
	if rec.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatal("CORS tidak boleh diaktifkan")
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("Cache-Control = %q", rec.Header().Get("Cache-Control"))
	}
	// Request ID acak berbeda tiap request.
	rec2 := env.request(http.MethodPost, "/api/v1/calc", testGoldenBody)
	if rec2.Header().Get("X-Request-Id") == rec.Header().Get("X-Request-Id") {
		t.Fatal("request ID harus unik per request")
	}
}

func TestValidateAndSnippetRender(t *testing.T) {
	env := newTestEnv(t, false, nil)
	rec := env.request(http.MethodPost, "/api/v1/validate", testGoldenBody)
	if rec.Code != http.StatusOK {
		t.Fatalf("validate status = %d; body=%s", rec.Code, rec.Body.String())
	}
	var vr struct {
		Valid    bool           `json:"valid"`
		Input    calc.CalcInput `json:"input"`
		ResultID string         `json:"resultId"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &vr); err != nil {
		t.Fatal(err)
	}
	if !vr.Valid || vr.ResultID != calc.ResultID(calc.Normalize(mustInput(t, testGoldenBody))) {
		t.Fatalf("validate response tidak sesuai: %+v", vr)
	}

	// Invalid 422 dengan details per field.
	bad := `{"profileName":"bad name;","upload":{"maxKbps":10,"burstRatioPct":99},"download":{"maxKbps":10000001,"burstRatioPct":500},"thresholdPct":5,"limitAtPct":101,"burstTimeSec":61,"priority":9,"username":"a b","targetIpv4":"999.1.1.1","macAddress":"xyz"}`
	rec = env.request(http.MethodPost, "/api/v1/validate", bad)
	apiErr := assertError(t, rec, http.StatusUnprocessableEntity, CodeValidationFailed)
	details, ok := apiErr.Details.([]any)
	if !ok || len(details) < 9 {
		t.Fatalf("details validasi tidak lengkap: %#v", apiErr.Details)
	}

	// Snippet render.
	rec = env.request(http.MethodPost, "/api/v1/snippet/render", `{"format":"simple-queue","input":`+testGoldenBody+`}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("snippet render status = %d; body=%s", rec.Code, rec.Body.String())
	}
	var sr struct {
		Format   string `json:"format"`
		Snippet  string `json:"snippet"`
		ResultID string `json:"resultId"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &sr); err != nil {
		t.Fatal(err)
	}
	if sr.Format != "simple-queue" || !strings.Contains(sr.Snippet, "max-limit=5M/10M") || !strings.Contains(sr.Snippet, "priority=8") || sr.ResultID == "" {
		t.Fatalf("snippet render tidak sesuai: %+v", sr)
	}
	rec = env.request(http.MethodPost, "/api/v1/snippet/render", `{"format":"tidak-ada","input":`+testGoldenBody+`}`)
	assertError(t, rec, http.StatusUnprocessableEntity, CodeUnknownFormat)
}

func mustInput(t *testing.T, body string) calc.CalcInput {
	t.Helper()
	var in calc.CalcInput
	if err := json.Unmarshal([]byte(body), &in); err != nil {
		t.Fatal(err)
	}
	return in
}

func TestMetaPresetsHealthAndFallbacks(t *testing.T) {
	env := newTestEnv(t, false, nil)
	rec := env.request(http.MethodGet, "/api/v1/meta", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("meta status = %d", rec.Code)
	}
	var meta metaResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &meta); err != nil {
		t.Fatal(err)
	}
	if meta.Version != "1.0.0-test" || meta.SchemaVersion != 1 || meta.ApplyEnabled || len(meta.Formats) != 6 || len(meta.DefaultPresets) != 4 || meta.Limits.MaxBodyBytes != DefaultMaxBodyBytes {
		t.Fatalf("meta tidak sesuai: %+v", meta)
	}
	rec = env.request(http.MethodGet, "/api/v1/presets/defaults", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("presets status = %d", rec.Code)
	}
	var presets presetsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &presets); err != nil || len(presets.Presets) != 4 {
		t.Fatalf("presets tidak sesuai: err=%v presets=%+v", err, presets)
	}
	// healthz & readyz tanpa auth, headers keamanan tetap ada.
	for _, p := range []string{"/healthz", "/readyz"} {
		rec = env.request(http.MethodGet, p, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("%s status = %d", p, rec.Code)
		}
		if !strings.Contains(rec.Body.String(), `"version":"1.0.0-test"`) {
			t.Fatalf("%s body = %s", p, rec.Body.String())
		}
	}
	// trailing slash /api/v1/calc/ → fallback, metode salah 405.
	rec = env.request(http.MethodGet, "/api/v1/calc", "")
	apiErr := assertError(t, rec, http.StatusMethodNotAllowed, CodeMethodNotAllowed)
	if rec.Header().Get("Allow") != http.MethodPost || apiErr.Code != CodeMethodNotAllowed {
		t.Fatalf("405 Allow=%q", rec.Header().Get("Allow"))
	}
	rec = env.request(http.MethodGet, "/api/v1/tidak-ada", "")
	assertError(t, rec, http.StatusNotFound, CodeNotFound)
}

// ── Test decode JSON & body 413 ────────────────────────────────────────────

func TestDecodeJSONStrictAndPayloadTooLarge(t *testing.T) {
	env := newTestEnv(t, false, nil)
	cases := []struct {
		name string
		body string
	}{
		{"kosong", ""},
		{"rusak", `{"profileName":`},
		{"field asing", `{"profileName":"a","asing":1}`},
		{"tipe salah", `{"profileName":"a","upload":[]}`},
		{"trailing", testGoldenBody + ` {"x":1}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := env.request(http.MethodPost, "/api/v1/calc", tc.body)
			assertError(t, rec, http.StatusBadRequest, CodeInvalidJSON)
		})
	}
	// Body melebihi 16384 byte (Content-Length diketahui).
	big := `{"profileName":"` + strings.Repeat("a", 17000) + `"}`
	rec := env.request(http.MethodPost, "/api/v1/calc", big)
	apiErr := assertError(t, rec, http.StatusRequestEntityTooLarge, CodePayloadTooLarge)
	if apiErr.Code != CodePayloadTooLarge {
		t.Fatalf("code = %q", apiErr.Code)
	}
	// Body chunked (Content-Length tidak diketahui) tetap ditolak 413.
	env2 := newTestEnv(t, false, nil)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/calc", strings.NewReader(big))
	req.ContentLength = -1
	req.Header.Set("Content-Type", "application/json")
	rec2 := httptest.NewRecorder()
	env2.handler.ServeHTTP(rec2, req)
	assertError(t, rec2, http.StatusRequestEntityTooLarge, CodePayloadTooLarge)

	// MAX_BODY_BYTES kustom.
	env3 := newTestEnv(t, false, func(o *Options) { o.MaxBodyBytes = 64 })
	rec = env3.request(http.MethodPost, "/api/v1/calc", testGoldenBody)
	assertError(t, rec, http.StatusRequestEntityTooLarge, CodePayloadTooLarge)
}

// ── Test trusted CIDR ──────────────────────────────────────────────────────

func TestTrustedCIDRs(t *testing.T) {
	env := newTestEnv(t, false, nil)
	// Handler dengan TRUSTED_CIDRS=10.0.0.0/8.
	pref := netip.MustParsePrefix("10.0.0.0/8")
	inner, err := NewHandler(Options{
		Version: "test", CalcService: env.opts.CalcService, Logger: discardLogger(), WebFS: web.Files,
		TrustedCIDRs: []netip.Prefix{pref},
	})
	if err != nil {
		t.Fatal(err)
	}
	do := func(method, path, remote string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, nil)
		req.RemoteAddr = remote
		rec := httptest.NewRecorder()
		inner.ServeHTTP(rec, req)
		return rec
	}
	rec := do(http.MethodGet, "/", "192.168.1.10:4567")
	assertError(t, rec, http.StatusForbidden, CodeIPNotAllowed)
	// Header keamanan tetap terpasang meski ditolak.
	if rec.Header().Get("Content-Security-Policy") == "" {
		t.Fatal("CSP hilang pada 403")
	}
	// healthz/readyz dikecualikan dari CIDR.
	if rec := do(http.MethodGet, "/healthz", "192.168.1.10:4567"); rec.Code != http.StatusOK {
		t.Fatalf("healthz dari IP luar = %d", rec.Code)
	}
	if rec := do(http.MethodGet, "/readyz", "192.168.1.10:4567"); rec.Code != http.StatusOK {
		t.Fatalf("readyz dari IP luar = %d", rec.Code)
	}
	// IP diizinkan.
	req := httptest.NewRequest(http.MethodGet, "/api/v1/meta", nil)
	req.RemoteAddr = "10.20.30.40:9999"
	rec = httptest.NewRecorder()
	inner.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("meta dari IP diizinkan = %d; body=%s", rec.Code, rec.Body.String())
	}
	// X-Forwarded-For tidak dipercaya.
	req = httptest.NewRequest(http.MethodGet, "/api/v1/meta", nil)
	req.RemoteAddr = "192.168.1.10:4567"
	req.Header.Set("X-Forwarded-For", "10.1.2.3")
	rec = httptest.NewRecorder()
	inner.ServeHTTP(rec, req)
	assertError(t, rec, http.StatusForbidden, CodeIPNotAllowed)
}

// ── Test static asset & gzip ───────────────────────────────────────────────

func TestStaticAssetsAndGzip(t *testing.T) {
	env := newTestEnv(t, false, nil)
	rec := env.request(http.MethodGet, "/", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET / = %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Fatalf("Content-Type / = %q", ct)
	}
	if !strings.Contains(rec.Body.String(), "BurstCalc") || !strings.Contains(rec.Body.String(), "assets/app.js") {
		t.Fatal("index.html tidak memuat asset yang diharapkan")
	}
	// Tanpa gzip.
	rec = env.request(http.MethodGet, "/assets/app.js", "")
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Encoding") != "" {
		t.Fatalf("app.js status=%d encoding=%q", rec.Code, rec.Header().Get("Content-Encoding"))
	}
	plain := rec.Body.String()
	if rec.Header().Get("ETag") == "" || rec.Header().Get("Vary") != "Accept-Encoding" || !strings.Contains(plain, "BurstCalc UI") {
		t.Fatalf("etag=%q vary=%q", rec.Header().Get("ETag"), rec.Header().Get("Vary"))
	}
	// Dengan gzip.
	rec = env.request(http.MethodGet, "/assets/app.js", "", withHeader("Accept-Encoding", "br, gzip;q=0.8"))
	if rec.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("Content-Encoding = %q, want gzip", rec.Header().Get("Content-Encoding"))
	}
	zr, err := gzip.NewReader(rec.Body)
	if err != nil {
		t.Fatalf("gzip reader: %v", err)
	}
	unzipped, err := io.ReadAll(zr)
	_ = zr.Close()
	if err != nil || string(unzipped) != plain {
		t.Fatalf("isi gzip tidak sama dengan asli (err=%v len=%d vs %d)", err, len(unzipped), len(plain))
	}
	// q=0 → tanpa gzip.
	rec = env.request(http.MethodGet, "/assets/app.js", "", withHeader("Accept-Encoding", "gzip;q=0"))
	if rec.Header().Get("Content-Encoding") != "" {
		t.Fatalf("gzip;q=0 tetap dikompresi")
	}
	// ETag 304.
	rec = env.request(http.MethodGet, "/assets/app.css", "", withHeader("If-None-Match", etagFor(t, env, "/assets/app.css")))
	if rec.Code != http.StatusNotModified || rec.Body.Len() != 0 {
		t.Fatalf("If-None-Match status=%d bodyLen=%d", rec.Code, rec.Body.Len())
	}
	// Manifest, ikon, dan fallback.
	for _, p := range []string{"/manifest.webmanifest", "/assets/icon.svg", "/favicon.ico"} {
		if rec := env.request(http.MethodGet, p, ""); rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d", p, rec.Code)
		}
	}
	// Accept-Encoding parser.
	if !acceptsGzip("gzip") || !acceptsGzip("br, GZIP;q=0.5") || acceptsGzip("gzip;q=0") || acceptsGzip("identity") || acceptsGzip("") {
		t.Fatal("acceptsGzip tidak sesuai")
	}
}

func etagFor(t *testing.T, env *testEnv, path string) string {
	t.Helper()
	rec := env.request(http.MethodGet, path, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET %s = %d", path, rec.Code)
	}
	return rec.Header().Get("ETag")
}

// ── Test rate limit ────────────────────────────────────────────────────────

func TestRateLimiterAndInFlight(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	l := NewRateLimiter()
	l.now = func() time.Time { return now }
	for i := 0; i < 3; i++ {
		if ok, _ := l.Allow("calc|ip1", 3, time.Minute); !ok {
			t.Fatalf("request %d ditolak", i+1)
		}
	}
	ok, retry := l.Allow("calc|ip1", 3, time.Minute)
	if ok || retry <= 0 || retry > time.Minute {
		t.Fatalf("request ke-4 ok=%v retry=%v", ok, retry)
	}
	// IP lain tidak terdampak.
	now = now.Add(31 * time.Second)
	if ok, retry := l.Allow("calc|ip2", 3, time.Minute); !ok || retry != 0 {
		t.Fatal("IP lain ikut terblokir")
	}
	now = now.Add(31 * time.Second) // window IP1 sudah lewat
	if ok, _ := l.Allow("calc|ip1", 3, time.Minute); !ok {
		t.Fatal("window baru seharusnya mengizinkan lagi")
	}

	// In-flight 32: slot ke-33 langsung ditolak.
	inf := NewInFlightLimiter(0)
	releases := make([]func(), 0, 32)
	for i := 0; i < 32; i++ {
		rel, ok := inf.Acquire()
		if !ok {
			t.Fatalf("slot %d ditolak", i+1)
		}
		releases = append(releases, rel)
	}
	if _, ok := inf.Acquire(); ok {
		t.Fatal("slot ke-33 seharusnya ditolak")
	}
	releases[0]()
	if rel, ok := inf.Acquire(); !ok {
		t.Fatal("slot seharusnya tersedia setelah release")
	} else {
		rel()
	}

	// Integrasi: /api/v1/calc dibatasi 120/menit per IP → request ke-121 429.
	env := newTestEnv(t, false, nil)
	for i := 0; i < CalcRateLimit; i++ {
		rec := env.request(http.MethodPost, "/api/v1/calc", `{}`)
		if rec.Code == http.StatusTooManyRequests {
			t.Fatalf("request %d sudah kena rate limit", i+1)
		}
	}
	rec := env.request(http.MethodPost, "/api/v1/calc", `{}`)
	apiErr := assertError(t, rec, http.StatusTooManyRequests, CodeRateLimited)
	if rec.Header().Get("Retry-After") == "" {
		t.Fatal("Retry-After kosong")
	}
	if d, ok := apiErr.Details.(map[string]any); !ok || d["retryAfterSeconds"] == nil {
		t.Fatalf("details rate limit = %#v", apiErr.Details)
	}
}

// ── Test apply disabled, auth lockout, apply/restore ───────────────────────

func TestApplyDisabledReturns503SebelumAuth(t *testing.T) {
	env := newTestEnv(t, false, nil)
	for _, tc := range []struct{ method, path, body string }{
		{http.MethodGet, "/api/v1/router/status", ""},
		{http.MethodGet, "/api/v1/router/ppp-profiles", ""},
		{http.MethodGet, "/api/v1/router/simple-queues", ""},
		{http.MethodPost, "/api/v1/router/apply/ppp-profile", `{}`},
		{http.MethodPost, "/api/v1/router/restore", `{}`},
	} {
		rec := env.request(tc.method, tc.path, tc.body)
		assertError(t, rec, http.StatusServiceUnavailable, CodeApplyDisabled)
	}
	// Tanpa apply, kalkulator tetap jalan.
	if rec := env.request(http.MethodPost, "/api/v1/calc", testGoldenBody); rec.Code != http.StatusOK {
		t.Fatalf("calc tanpa apply = %d", rec.Code)
	}
}

func TestRouterAuthLockoutAndRecovery(t *testing.T) {
	env := newTestEnv(t, true, nil)
	// Tanpa token → 401 + WWW-Authenticate.
	rec := env.request(http.MethodGet, "/api/v1/router/ppp-profiles", "")
	assertError(t, rec, http.StatusUnauthorized, CodeUnauthorized)
	if wa := rec.Header().Get("WWW-Authenticate"); !strings.Contains(wa, "Bearer") {
		t.Fatalf("WWW-Authenticate = %q", wa)
	}
	// 4 kegagalan berikutnya (total 5) tetap 401.
	for i := 0; i < AuthFailureLimit-1; i++ {
		rec = env.request(http.MethodGet, "/api/v1/router/ppp-profiles", "", withToken("token-salah"))
		assertError(t, rec, http.StatusUnauthorized, CodeUnauthorized)
	}
	// Kegagalan ke-6 → 429 token_locked, Retry-After 300.
	rec = env.request(http.MethodGet, "/api/v1/router/ppp-profiles", "", withToken("token-salah"))
	assertError(t, rec, http.StatusTooManyRequests, CodeTokenLocked)
	if ra := rec.Header().Get("Retry-After"); ra != "300" {
		t.Fatalf("Retry-After = %q, want 300", ra)
	}
	// Token benar pun ditolak selama lock.
	rec = env.request(http.MethodGet, "/api/v1/router/ppp-profiles", "", withToken(testToken))
	assertError(t, rec, http.StatusTooManyRequests, CodeTokenLocked)
	// IP lain tetap bisa dengan token benar.
	rec = env.request(http.MethodGet, "/api/v1/router/ppp-profiles", "", withToken(testToken), withRemote("10.9.9.9:1234"))
	if rec.Code != http.StatusOK {
		t.Fatalf("IP lain status = %d; body=%s", rec.Code, rec.Body.String())
	}
	// Setelah 5 menit, IP terkunci pulih.
	*env.now = env.now.Add(AuthLockDuration + time.Second)
	rec = env.request(http.MethodGet, "/api/v1/router/ppp-profiles", "", withToken(testToken))
	if rec.Code != http.StatusOK {
		t.Fatalf("setelah lock berakhir status = %d; body=%s", rec.Code, rec.Body.String())
	}
	var list targetsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil || list.Kind != "ppp" || len(list.Targets) != 2 {
		t.Fatalf("list response tidak sesuai: err=%v %+v", err, list)
	}
}

func TestRouterListCacheStatusAndApplyRestoreFlow(t *testing.T) {
	env := newTestEnv(t, true, nil)
	// List pertama → provider dipanggil; kedua → cache; list kind lain terpisah.
	rec := env.request(http.MethodGet, "/api/v1/router/ppp-profiles", "", withToken(testToken))
	if rec.Code != http.StatusOK {
		t.Fatalf("list status=%d body=%s", rec.Code, rec.Body.String())
	}
	if rec := env.request(http.MethodGet, "/api/v1/router/ppp-profiles", "", withToken(testToken)); rec.Code != http.StatusOK {
		t.Fatalf("list kedua = %d", rec.Code)
	}
	env.ppp.mu.Lock()
	calls := env.ppp.listCalls
	env.ppp.mu.Unlock()
	if calls != 1 {
		t.Fatalf("provider.List dipanggil %d kali, want 1 (cache)", calls)
	}
	// Status router.
	rec = env.request(http.MethodGet, "/api/v1/router/status", "", withToken(testToken))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d; body=%s", rec.Code, rec.Body.String())
	}
	var st service.RouterStatus
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil || !st.Connected || st.Identity != "RB-TEST" {
		t.Fatalf("router status tidak sesuai: err=%v %+v", err, st)
	}

	// Apply dengan expectedValue salah → 409 stale_target, tidak ada perubahan.
	uuid1 := "11111111-1111-4111-8111-111111111111"
	bodyStale := `{"clientRequestId":"` + uuid1 + `","targetId":"id-1","targetName":"profil-uji","expectedValue":"nilai-salah","input":` + testGoldenBody + `}`
	rec = env.request(http.MethodPost, "/api/v1/router/apply/ppp-profile", bodyStale, withToken(testToken))
	apiErr := assertError(t, rec, http.StatusConflict, "stale_target")
	if apiErr.Details == nil {
		t.Fatal("stale_target harus memuat details currentValue")
	}

	// Apply sukses.
	uuid2 := "22222222-2222-4222-8222-222222222222"
	bodyOK := `{"clientRequestId":"` + uuid2 + `","targetId":"id-1","targetName":"profil-uji","expectedValue":"` + testTargetValue + `","input":` + testGoldenBody + `}`
	rec = env.request(http.MethodPost, "/api/v1/router/apply/ppp-profile", bodyOK, withToken(testToken))
	if rec.Code != http.StatusOK {
		t.Fatalf("apply status=%d body=%s", rec.Code, rec.Body.String())
	}
	var applied service.ApplyResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &applied); err != nil {
		t.Fatal(err)
	}
	const wantRate = "5M/10M 10M/20M 3750k/7500k 8/8 8 2500k/5000k"
	if applied.Status != "applied" || !applied.Verified || applied.PreviousValue != testTargetValue || applied.AppliedValue != wantRate || applied.Replayed || applied.Result == nil || applied.Result.Snippets.RateLimit != wantRate {
		t.Fatalf("apply response tidak sesuai: %+v", applied)
	}
	// Idempotensi replay: request sama → 200 replayed, tanpa set kedua.
	rec = env.request(http.MethodPost, "/api/v1/router/apply/ppp-profile", bodyOK, withToken(testToken))
	if rec.Code != http.StatusOK {
		t.Fatalf("replay status=%d body=%s", rec.Code, rec.Body.String())
	}
	var replayed service.ApplyResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &replayed); err != nil || !replayed.Replayed || replayed.AppliedValue != wantRate {
		t.Fatalf("replay response tidak sesuai: err=%v %+v", err, replayed)
	}
	// Payload berbeda dengan clientRequestId sama → 409 idempotency_conflict.
	bodyDiff := `{"clientRequestId":"` + uuid2 + `","targetId":"id-1","targetName":"profil-uji","expectedValue":"nilai-lain","input":` + testGoldenBody + `}`
	rec = env.request(http.MethodPost, "/api/v1/router/apply/ppp-profile", bodyDiff, withToken(testToken))
	assertError(t, rec, http.StatusConflict, CodeIdempotencyConflict)

	// TargetService di-invalidate setelah apply → list berikut memanggil provider lagi dan nilai baru terlihat.
	rec = env.request(http.MethodGet, "/api/v1/router/ppp-profiles", "", withToken(testToken))
	if rec.Code != http.StatusOK {
		t.Fatalf("list setelah apply = %d", rec.Code)
	}
	var list2 targetsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &list2); err != nil {
		t.Fatal(err)
	}
	if list2.Targets[0].CurrentValue != wantRate {
		t.Fatalf("currentValue setelah apply = %q", list2.Targets[0].CurrentValue)
	}
	env.ppp.mu.Lock()
	calls = env.ppp.listCalls
	env.ppp.mu.Unlock()
	if calls != 2 {
		t.Fatalf("provider.List setelah invalidate = %d, want 2", calls)
	}

	// Restore ke nilai lama.
	uuid3 := "33333333-3333-4333-8333-333333333333"
	restoreBody := `{"clientRequestId":"` + uuid3 + `","targetKind":"ppp","targetId":"id-1","targetName":"profil-uji","expectedValue":"` + wantRate + `","previousValue":"` + testTargetValue + `"}`
	rec = env.request(http.MethodPost, "/api/v1/router/restore", restoreBody, withToken(testToken))
	if rec.Code != http.StatusOK {
		t.Fatalf("restore status=%d body=%s", rec.Code, rec.Body.String())
	}
	var restored service.ApplyResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &restored); err != nil {
		t.Fatal(err)
	}
	if restored.Status != "restored" || !restored.Verified || restored.AppliedValue != testTargetValue || restored.PreviousValue != wantRate || restored.TargetKind != "ppp" {
		t.Fatalf("restore response tidak sesuai: %+v", restored)
	}

	// Apply Simple Queue meng-update enam field.
	uuid4 := "44444444-4444-4444-8444-444444444444"
	queueBody := `{"clientRequestId":"` + uuid4 + `","targetId":"q-1","targetName":"queue-uji","expectedValue":"max-limit=1M/2M burst-limit=2M/4M burst-threshold=1500k/3000k burst-time=8s/8s limit-at=500k/1000k priority=8","input":` + testGoldenBody + `}`
	rec = env.request(http.MethodPost, "/api/v1/router/apply/simple-queue", queueBody, withToken(testToken))
	if rec.Code != http.StatusOK {
		t.Fatalf("apply queue status=%d body=%s", rec.Code, rec.Body.String())
	}
	var qresp service.ApplyResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &qresp); err != nil {
		t.Fatal(err)
	}
	wantQ := "max-limit=5M/10M burst-limit=10M/20M burst-threshold=3750k/7500k burst-time=8s/8s limit-at=2500k/5000k priority=8"
	if qresp.AppliedValue != wantQ || qresp.TargetKind != "queue" {
		t.Fatalf("apply queue = %+v", qresp)
	}

	// Hotspot profile apply route juga valid.
	uuid5 := "55555555-5555-4555-8555-555555555555"
	hsBody := `{"clientRequestId":"` + uuid5 + `","targetId":"hs-1","targetName":"default","expectedValue":"1M/2M 2M/4M 1500k/3000k 8/8 8 500k/1000k","input":` + testGoldenBody + `}`
	rec = env.request(http.MethodPost, "/api/v1/router/apply/hotspot-profile", hsBody, withToken(testToken))
	if rec.Code != http.StatusOK {
		t.Fatalf("apply hotspot status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestApplyRateLimitPerIPAndValidation(t *testing.T) {
	env := newTestEnv(t, true, nil)
	// Body invalid → 422 validation_failed dengan details.
	rec := env.request(http.MethodPost, "/api/v1/router/apply/ppp-profile", `{"clientRequestId":"bukan-uuid"}`, withToken(testToken))
	apiErr := assertError(t, rec, http.StatusUnprocessableEntity, CodeValidationFailed)
	if _, ok := apiErr.Details.([]any); !ok {
		t.Fatalf("details validasi apply = %#v", apiErr.Details)
	}
	// Restore dengan targetKind tidak dikenal → 422.
	rec = env.request(http.MethodPost, "/api/v1/router/restore", `{"clientRequestId":"bukan-uuid","targetKind":"x"}`, withToken(testToken))
	assertError(t, rec, http.StatusUnprocessableEntity, CodeValidationFailed)

	// Rate limit apply 10/menit per IP (request valid/invalid setelah auth dihitung).
	// 10 request pertama sudah terpakai 2 di atas; sisa 8 lalu ke-11 kena 429.
	for i := 0; i < ApplyRateLimit-2; i++ {
		rec = env.request(http.MethodPost, "/api/v1/router/apply/ppp-profile", `{}`, withToken(testToken))
		if rec.Code == http.StatusTooManyRequests {
			t.Fatalf("request ke-%d sudah kena rate limit", i+3)
		}
	}
	rec = env.request(http.MethodPost, "/api/v1/router/apply/ppp-profile", `{}`, withToken(testToken))
	assertError(t, rec, http.StatusTooManyRequests, CodeRateLimited)
	// IP lain tetap boleh.
	rec = env.request(http.MethodPost, "/api/v1/router/apply/ppp-profile", `{}`, withToken(testToken), withRemote("10.5.5.5:2222"))
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("IP lain status = %d, want 422; body=%s", rec.Code, rec.Body.String())
	}
}

// ── Test RecoveryMiddleware ────────────────────────────────────────────────

func TestRecoveryMiddlewareMapsPanicTo500(t *testing.T) {
	h := RequestIDMiddleware(RecoveryMiddleware(discardLogger(), http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic("boom rahasia internal")
	})))
	req := httptest.NewRequest(http.MethodGet, "/panic", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	apiErr := assertError(t, rec, http.StatusInternalServerError, CodeInternalError)
	if strings.Contains(rec.Body.String(), "boom") {
		t.Fatal("detail panic bocor ke response")
	}
	if apiErr.RequestID != rec.Header().Get("X-Request-Id") {
		t.Fatal("request ID panic tidak cocok")
	}
}
