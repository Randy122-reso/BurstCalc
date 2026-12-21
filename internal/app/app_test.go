package app

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const goldenBody = `{"profileName":"contoh-5m","upload":{"maxKbps":5000,"burstRatioPct":200},"download":{"maxKbps":10000,"burstRatioPct":200},"thresholdPct":75,"limitAtPct":50,"burstTimeSec":8,"priority":8}`

func newTestHTTPServer(t *testing.T, env map[string]string) *httptest.Server {
	t.Helper()
	cfg, err := LoadConfig(envMap(env))
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	srv, err := New(cfg, "1.0.0", NewLogger(slog.LevelError, io.Discard))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if srv.httpServer.MaxHeaderBytes != 16384 {
		t.Fatalf("MaxHeaderBytes = %d", srv.httpServer.MaxHeaderBytes)
	}
	if srv.httpServer.ReadHeaderTimeout <= 0 || srv.httpServer.ReadTimeout <= 0 || srv.httpServer.WriteTimeout <= 0 || srv.httpServer.IdleTimeout <= 0 {
		t.Fatalf("timeout server belum diisi: %+v", srv.httpServer)
	}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return ts
}

func doHTTP(t *testing.T, client *http.Client, method, url, body string, headers map[string]string) (*http.Response, string) {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, url, reader)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	return resp, string(data)
}

func TestAppE2EApplyDisabled(t *testing.T) {
	env := baseEnv(t)
	env["APPLY_ENABLED"] = "false"
	ts := newTestHTTPServer(t, env)
	client := &http.Client{Timeout: 5 * time.Second}

	resp, body := doHTTP(t, client, http.MethodGet, ts.URL+"/healthz", "", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, `"status":"ok"`) {
		t.Fatalf("healthz status=%d body=%s", resp.StatusCode, body)
	}
	resp, body = doHTTP(t, client, http.MethodGet, ts.URL+"/readyz", "", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, `"applyEnabled":false`) {
		t.Fatalf("readyz status=%d body=%s", resp.StatusCode, body)
	}
	resp, body = doHTTP(t, client, http.MethodGet, ts.URL+"/", "", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, "BurstCalc") {
		t.Fatalf("index status=%d", resp.StatusCode)
	}
	if csp := resp.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'self'") {
		t.Fatalf("CSP = %q", csp)
	}
	resp, body = doHTTP(t, client, http.MethodGet, ts.URL+"/assets/app.js", "", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, "BurstCalc UI") || resp.Header.Get("Content-Security-Policy") == "" {
		t.Fatalf("app.js status=%d", resp.StatusCode)
	}
	resp, body = doHTTP(t, client, http.MethodPost, ts.URL+"/api/v1/calc", goldenBody, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("calc status=%d body=%s", resp.StatusCode, body)
	}
	var res struct {
		Snippets struct {
			RateLimit string `json:"rateLimit"`
		} `json:"snippets"`
		ResultID string `json:"resultId"`
	}
	if err := json.Unmarshal([]byte(body), &res); err != nil {
		t.Fatalf("unmarshal calc: %v", err)
	}
	if res.Snippets.RateLimit != "5M/10M 10M/20M 3750k/7500k 8/8 8 2500k/5000k" || res.ResultID == "" {
		t.Fatalf("calc golden tidak sesuai: %+v", res)
	}
	// Apply nonaktif → semua route router 503 apply_disabled.
	for _, p := range []string{"/api/v1/router/status", "/api/v1/router/ppp-profiles", "/api/v1/router/hotspot-profiles", "/api/v1/router/simple-queues"} {
		resp, body = doHTTP(t, client, http.MethodGet, ts.URL+p, "", nil)
		if resp.StatusCode != http.StatusServiceUnavailable || !strings.Contains(body, `"code":"apply_disabled"`) {
			t.Fatalf("GET %s status=%d body=%s", p, resp.StatusCode, body)
		}
	}
	resp, body = doHTTP(t, client, http.MethodPost, ts.URL+"/api/v1/router/apply/ppp-profile", `{}`, nil)
	if resp.StatusCode != http.StatusServiceUnavailable || !strings.Contains(body, `"code":"apply_disabled"`) {
		t.Fatalf("apply disabled status=%d body=%s", resp.StatusCode, body)
	}
	// Body terlalu besar lewat app → 413.
	big := `{"profileName":"` + strings.Repeat("a", 17000) + `"}`
	resp, body = doHTTP(t, client, http.MethodPost, ts.URL+"/api/v1/calc", big, nil)
	if resp.StatusCode != http.StatusRequestEntityTooLarge || !strings.Contains(body, `"code":"payload_too_large"`) {
		t.Fatalf("body besar status=%d body=%s", resp.StatusCode, body)
	}
}

func TestAppE2EBasePath(t *testing.T) {
	env := baseEnv(t)
	env["APP_BASE_PATH"] = "/burstcalc"
	env["APPLY_ENABLED"] = "false"
	ts := newTestHTTPServer(t, env)

	noRedirect := &http.Client{
		Timeout: 5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	resp, _ := doHTTP(t, noRedirect, http.MethodGet, ts.URL+"/burstcalc", "", nil)
	if resp.StatusCode != http.StatusPermanentRedirect || resp.Header.Get("Location") != "/burstcalc/" {
		t.Fatalf("redirect base path status=%d location=%q", resp.StatusCode, resp.Header.Get("Location"))
	}

	client := &http.Client{Timeout: 5 * time.Second}
	for _, p := range []string{"/burstcalc/", "/burstcalc/index.html", "/burstcalc/assets/app.js", "/burstcalc/assets/app.css", "/burstcalc/assets/icon.svg", "/burstcalc/manifest.webmanifest"} {
		resp, body := doHTTP(t, client, http.MethodGet, ts.URL+p, "", nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s = %d", p, resp.StatusCode)
		}
		if p == "/burstcalc/" && (!strings.Contains(body, "assets/app.js") || !strings.Contains(body, `href="manifest.webmanifest"`)) {
			t.Fatal("index.html harus memakai URL relatif")
		}
	}
	resp, body := doHTTP(t, client, http.MethodGet, ts.URL+"/burstcalc/healthz", "", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, `"status":"ok"`) {
		t.Fatalf("healthz base path status=%d body=%s", resp.StatusCode, body)
	}
	resp, body = doHTTP(t, client, http.MethodGet, ts.URL+"/burstcalc/api/v1/meta", "", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, `"schemaVersion":1`) {
		t.Fatalf("meta base path status=%d body=%s", resp.StatusCode, body)
	}
	resp, body = doHTTP(t, client, http.MethodGet, ts.URL+"/burstcalc/api/v1/presets/defaults", "", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, "5M/10M") {
		t.Fatalf("presets base path status=%d body=%s", resp.StatusCode, body)
	}
	resp, body = doHTTP(t, client, http.MethodPost, ts.URL+"/burstcalc/api/v1/calc", goldenBody, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, "5M/10M 10M/20M 3750k/7500k 8/8 8 2500k/5000k") {
		t.Fatalf("calc base path status=%d body=%s", resp.StatusCode, body)
	}
	resp, body = doHTTP(t, client, http.MethodPost, ts.URL+"/burstcalc/api/v1/router/restore", `{}`, nil)
	if resp.StatusCode != http.StatusServiceUnavailable || !strings.Contains(body, `"code":"apply_disabled"`) {
		t.Fatalf("restore disabled base path status=%d body=%s", resp.StatusCode, body)
	}
	// Di luar base path → 404; API dalam base path yang tidak ada → JSON 404.
	if resp, _ = doHTTP(t, client, http.MethodGet, ts.URL+"/healthz", "", nil); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("healthz di luar base path = %d, want 404", resp.StatusCode)
	}
	if resp, _ = doHTTP(t, client, http.MethodGet, ts.URL+"/", "", nil); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("root di luar base path = %d, want 404", resp.StatusCode)
	}
	resp, body = doHTTP(t, client, http.MethodGet, ts.URL+"/burstcalc/api/v1/tidak-ada", "", nil)
	if resp.StatusCode != http.StatusNotFound || !strings.Contains(body, `"code":"not_found"`) {
		t.Fatalf("API 404 base path status=%d body=%s", resp.StatusCode, body)
	}
}

func TestAppE2EApplyEnabledAuthWiring(t *testing.T) {
	// Cari port lokal yang tertutup agar koneksi RouterOS pasti gagal cepat.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closedPort := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()

	env := applyEnv(t)
	env["ROUTEROS_API_HOST"] = "127.0.0.1"
	env["ROUTEROS_API_PORT"] = itoaTest(closedPort)
	env["ROUTEROS_API_DIAL_TIMEOUT"] = "200ms"
	env["ROUTEROS_API_TIMEOUT"] = "300ms"
	ts := newTestHTTPServer(t, env)
	client := &http.Client{Timeout: 5 * time.Second}

	resp, body := doHTTP(t, client, http.MethodGet, ts.URL+"/readyz", "", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(body, `"applyEnabled":true`) {
		t.Fatalf("readyz apply aktif status=%d body=%s", resp.StatusCode, body)
	}
	// Tanpa token → 401.
	resp, body = doHTTP(t, client, http.MethodGet, ts.URL+"/api/v1/router/ppp-profiles", "", nil)
	if resp.StatusCode != http.StatusUnauthorized || !strings.Contains(body, `"code":"unauthorized"`) || !strings.Contains(resp.Header.Get("WWW-Authenticate"), "Bearer") {
		t.Fatalf("tanpa token status=%d body=%s", resp.StatusCode, body)
	}
	// Token salah → 401.
	resp, body = doHTTP(t, client, http.MethodGet, ts.URL+"/api/v1/router/ppp-profiles", "", map[string]string{"Authorization": "Bearer token-salah"})
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("token salah status=%d body=%s", resp.StatusCode, body)
	}
	// Token benar, JSON rusak di apply → 400 invalid_json (auth lolos, decoding jalan).
	resp, body = doHTTP(t, client, http.MethodPost, ts.URL+"/api/v1/router/apply/ppp-profile", `{rusak`, map[string]string{"Authorization": "Bearer token-admin-uji"})
	if resp.StatusCode != http.StatusBadRequest || !strings.Contains(body, `"code":"invalid_json"`) {
		t.Fatalf("apply JSON rusak status=%d body=%s", resp.StatusCode, body)
	}
	// Token benar, RouterOS tidak terjangkau → 502 routeros_unavailable.
	resp, body = doHTTP(t, client, http.MethodGet, ts.URL+"/api/v1/router/ppp-profiles", "", map[string]string{"Authorization": "Bearer token-admin-uji"})
	if resp.StatusCode != http.StatusBadGateway || !strings.Contains(body, `"code":"routeros_unavailable"`) {
		t.Fatalf("router tidak terjangkau status=%d body=%s", resp.StatusCode, body)
	}
}

func itoaTest(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

func TestAppServerRunGracefulShutdown(t *testing.T) {
	env := baseEnv(t)
	env["APP_ADDR"] = "127.0.0.1:0"
	env["LOG_LEVEL"] = "error"
	env["APPLY_ENABLED"] = "false"
	cfg, err := LoadConfig(envMap(env))
	if err != nil {
		t.Fatal(err)
	}
	srv, err := New(cfg, "1.0.0", NewLogger(slog.LevelError, io.Discard))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- srv.Run(ctx) }()
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run error: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Run tidak berhenti setelah context dibatalkan")
	}
}

func TestAppNewRejectsInvalidRouterClientConfig(t *testing.T) {
	cfg := Config{
		AppEnv: "production", Addr: ":0", BasePath: "/", LogLevel: slog.LevelError,
		ApplyEnabled: true, AdminTokenSHA256: testAdminHash(t),
		RouterOS: RouterOSConfig{
			Host: "127.0.0.1", Port: 8729, TLS: true, TLSPinSHA256: "bukan-pin",
			User: "burstcalc", Password: "password-api-acak-32-karakter-xyz",
			DialTimeout: time.Second, Timeout: time.Second,
		},
		MaxBodyBytes: 16384, MaxInFlight: 32,
	}
	if _, err := New(cfg, "1.0.0", NewLogger(slog.LevelError, io.Discard)); err == nil {
		t.Fatal("New harus menolak pin TLS tidak valid")
	}
}
