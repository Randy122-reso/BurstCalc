package app

import (
	"crypto/sha256"
	"encoding/hex"
	"log/slog"
	"strings"
	"testing"
	"time"
)

func envMap(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func testAdminHash(t *testing.T) string {
	t.Helper()
	sum := sha256.Sum256([]byte("token-admin-uji"))
	return hex.EncodeToString(sum[:])
}

func baseEnv(t *testing.T) map[string]string {
	t.Helper()
	return map[string]string{
		"ADMIN_TOKEN_SHA256":          testAdminHash(t),
		"ROUTEROS_API_HOST":           "172.17.0.1",
		"ROUTEROS_API_TLS":            "true",
		"ROUTEROS_API_TLS_PIN_SHA256": strings.Repeat("b", 64),
		"ROUTEROS_API_USER":           "burstcalc",
		"ROUTEROS_API_PASSWORD":       "password-api-acak-32-karakter-xyz",
	}
}

func applyEnv(t *testing.T) map[string]string {
	t.Helper()
	env := baseEnv(t)
	env["APP_ENV"] = "production"
	env["APPLY_ENABLED"] = "true"
	return env
}

func TestLoadConfigDefaults(t *testing.T) {
	cfg, err := LoadConfig(envMap(baseEnv(t)))
	if err != nil {
		t.Fatalf("LoadConfig default: %v", err)
	}
	if cfg.AppEnv != "production" || cfg.Addr != ":8080" || cfg.BasePath != "/" || cfg.LogLevel != slog.LevelInfo {
		t.Fatalf("default core tidak sesuai: %+v", cfg)
	}
	if cfg.ApplyEnabled || cfg.AdminTokenSHA256 != testAdminHash(t) {
		t.Fatalf("apply harus default false dengan hash token valid: %+v", cfg)
	}
	if !cfg.RouterOS.TLS || cfg.RouterOS.Port != 8729 || cfg.RouterOS.DialTimeout != 3*time.Second || cfg.RouterOS.Timeout != 5*time.Second {
		t.Fatalf("default RouterOS tidak sesuai: %+v", cfg.RouterOS)
	}
	if cfg.MaxBodyBytes != 16384 || cfg.MaxInFlight != 32 || len(cfg.TrustedCIDRs) != 0 {
		t.Fatalf("default runtime tidak sesuai: %+v", cfg)
	}
}

func TestLoadConfigValidatesSecretsEvenWhenApplyDisabled(t *testing.T) {
	env := baseEnv(t)
	env["APPLY_ENABLED"] = "false"
	if _, err := LoadConfig(envMap(env)); err != nil {
		t.Fatalf("env lengkap dengan apply nonaktif harus valid: %v", err)
	}
	cases := []struct {
		name    string
		key     string
		value   string
		wantErr string
	}{
		{"token placeholder", "ADMIN_TOKEN_SHA256", "<hash-sha256-token-admin>", "ADMIN_TOKEN_SHA256"},
		{"token kosong", "ADMIN_TOKEN_SHA256", "", "ADMIN_TOKEN_SHA256"},
		{"password placeholder", "ROUTEROS_API_PASSWORD", "<password-api-acak-minimum-24-karakter>", "ROUTEROS_API_PASSWORD"},
		{"password pendek", "ROUTEROS_API_PASSWORD", "terlalu-pendek", "ROUTEROS_API_PASSWORD"},
		{"pin placeholder", "ROUTEROS_API_TLS_PIN_SHA256", "<fingerprint-sha256-sertifikat>", "ROUTEROS_API_TLS_PIN_SHA256"},
		{"host kosong", "ROUTEROS_API_HOST", "", "ROUTEROS_API_HOST"},
		{"user kosong", "ROUTEROS_API_USER", "", "ROUTEROS_API_USER"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := baseEnv(t)
			e["APPLY_ENABLED"] = "false"
			e[tc.key] = tc.value
			_, err := LoadConfig(envMap(e))
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("error = %v, want memuat %q", err, tc.wantErr)
			}
			if tc.key == "ROUTEROS_API_PASSWORD" && tc.value != "" && strings.Contains(err.Error(), tc.value) {
				t.Fatalf("error membocorkan password: %v", err)
			}
		})
	}
}

func TestLoadConfigApplyEnabledValid(t *testing.T) {
	env := applyEnv(t)
	env["ROUTEROS_API_TLS_PIN_SHA256"] = strings.Repeat("AB:", 31) + "CD"
	env["ROUTEROS_API_DIAL_TIMEOUT"] = "1500ms"
	env["ROUTEROS_API_TIMEOUT"] = "7s"
	env["APP_ADDR"] = "0.0.0.0:9090"
	env["APP_BASE_PATH"] = "/burstcalc"
	env["LOG_LEVEL"] = "debug"
	env["MAX_BODY_BYTES"] = "32768"
	env["TRUSTED_CIDRS"] = "10.2.0.0/16, 192.168.1.55/24"
	cfg, err := LoadConfig(envMap(env))
	if err != nil {
		t.Fatalf("LoadConfig apply valid: %v", err)
	}
	if !cfg.ApplyEnabled || !cfg.RouterOS.TLS || cfg.RouterOS.Port != 8729 || cfg.RouterOS.Host != "172.17.0.1" {
		t.Fatalf("cfg apply tidak sesuai: %+v", cfg)
	}
	if cfg.RouterOS.TLSPinSHA256 != strings.Repeat("ab", 31)+"cd" {
		t.Fatalf("pin tidak dinormalkan: %q", cfg.RouterOS.TLSPinSHA256)
	}
	if cfg.RouterOS.DialTimeout != 1500*time.Millisecond || cfg.RouterOS.Timeout != 7*time.Second {
		t.Fatalf("timeout tidak sesuai: %+v", cfg.RouterOS)
	}
	if cfg.BasePath != "/burstcalc/" || cfg.LogLevel != slog.LevelDebug || cfg.MaxBodyBytes != 32768 {
		t.Fatalf("cfg runtime tidak sesuai: %+v", cfg)
	}
	if len(cfg.TrustedCIDRs) != 2 || cfg.TrustedCIDRs[0].String() != "10.2.0.0/16" || cfg.TrustedCIDRs[1].String() != "192.168.1.0/24" {
		t.Fatalf("CIDR tidak sesuai: %+v", cfg.TrustedCIDRs)
	}
}

func TestLoadConfigPlainTLS8728(t *testing.T) {
	env := applyEnv(t)
	env["ROUTEROS_API_TLS"] = "false"
	env["ROUTEROS_API_TLS_PIN_SHA256"] = ""
	cfg, err := LoadConfig(envMap(env))
	if err != nil {
		t.Fatalf("LoadConfig plain: %v", err)
	}
	if cfg.RouterOS.TLS || cfg.RouterOS.Port != 8728 || cfg.RouterOS.TLSPinSHA256 != "" {
		t.Fatalf("plain cfg tidak sesuai: %+v", cfg.RouterOS)
	}
	env["ROUTEROS_API_PORT"] = "8729"
	if _, err := LoadConfig(envMap(env)); err == nil || !strings.Contains(err.Error(), "ROUTEROS_API_PORT") {
		t.Fatalf("plain port 8729 harus ditolak, err=%v", err)
	}
}

func TestLoadConfigRejectsUnsafeValues(t *testing.T) {
	cases := []struct {
		name    string
		mutate  func(t *testing.T, env map[string]string)
		wantErr string
	}{
		{"apply tanpa host", func(t *testing.T, e map[string]string) { delete(e, "ROUTEROS_API_HOST") }, "ROUTEROS_API_HOST"},
		{"host hostname", func(t *testing.T, e map[string]string) { e["ROUTEROS_API_HOST"] = "router.local" }, "ROUTEROS_API_HOST"},
		{"host dengan zone", func(t *testing.T, e map[string]string) { e["ROUTEROS_API_HOST"] = "fe80::1%eth0" }, "ROUTEROS_API_HOST"},
		{"token hash contoh", func(t *testing.T, e map[string]string) { e["ADMIN_TOKEN_SHA256"] = strings.Repeat("a", 64) }, "ADMIN_TOKEN_SHA256"},
		{"token hash pendek", func(t *testing.T, e map[string]string) { e["ADMIN_TOKEN_SHA256"] = "abcd" }, "ADMIN_TOKEN_SHA256"},
		{"token hash non hex", func(t *testing.T, e map[string]string) { e["ADMIN_TOKEN_SHA256"] = strings.Repeat("z", 64) }, "ADMIN_TOKEN_SHA256"},
		{"token kosong", func(t *testing.T, e map[string]string) { delete(e, "ADMIN_TOKEN_SHA256") }, "ADMIN_TOKEN_SHA256"},
		{"password pendek", func(t *testing.T, e map[string]string) { e["ROUTEROS_API_PASSWORD"] = "pendek" }, "ROUTEROS_API_PASSWORD"},
		{"password contoh", func(t *testing.T, e map[string]string) {
			e["ROUTEROS_API_PASSWORD"] = "GANTI-password-api-32-karakter-acak"
		}, "ROUTEROS_API_PASSWORD"},
		{"password kontrol", func(t *testing.T, e map[string]string) {
			e["ROUTEROS_API_PASSWORD"] = "password-api-acak-32-karakter\nxyz"
		}, "ROUTEROS_API_PASSWORD"},
		{"pin hilang", func(t *testing.T, e map[string]string) { e["ROUTEROS_API_TLS_PIN_SHA256"] = "" }, "ROUTEROS_API_TLS_PIN_SHA256"},
		{"pin pendek", func(t *testing.T, e map[string]string) { e["ROUTEROS_API_TLS_PIN_SHA256"] = strings.Repeat("b", 63) }, "ROUTEROS_API_TLS_PIN_SHA256"},
		{"pin non hex", func(t *testing.T, e map[string]string) { e["ROUTEROS_API_TLS_PIN_SHA256"] = strings.Repeat("g", 64) }, "ROUTEROS_API_TLS_PIN_SHA256"},
		{"user kosong", func(t *testing.T, e map[string]string) { e["ROUTEROS_API_USER"] = "" }, "ROUTEROS_API_USER"},
		{"apply flag invalid", func(t *testing.T, e map[string]string) { e["APPLY_ENABLED"] = "mungkin" }, "APPLY_ENABLED"},
		{"tls flag invalid", func(t *testing.T, e map[string]string) { e["ROUTEROS_API_TLS"] = "x" }, "ROUTEROS_API_TLS"},
		{"port invalid", func(t *testing.T, e map[string]string) { e["ROUTEROS_API_PORT"] = "70000" }, "ROUTEROS_API_PORT"},
		{"dial timeout invalid", func(t *testing.T, e map[string]string) { e["ROUTEROS_API_DIAL_TIMEOUT"] = "cepat" }, "ROUTEROS_API_DIAL_TIMEOUT"},
		{"dial timeout negatif", func(t *testing.T, e map[string]string) { e["ROUTEROS_API_DIAL_TIMEOUT"] = "-1s" }, "ROUTEROS_API_DIAL_TIMEOUT"},
		{"api timeout nol", func(t *testing.T, e map[string]string) { e["ROUTEROS_API_TIMEOUT"] = "0s" }, "ROUTEROS_API_TIMEOUT"},
		{"addr tanpa port", func(t *testing.T, e map[string]string) { e["APP_ADDR"] = "localhost" }, "APP_ADDR"},
		{"addr hostname", func(t *testing.T, e map[string]string) { e["APP_ADDR"] = "localhost:8080" }, "APP_ADDR"},
		{"base tanpa slash", func(t *testing.T, e map[string]string) { e["APP_BASE_PATH"] = "burstcalc" }, "APP_BASE_PATH"},
		{"base dotdot", func(t *testing.T, e map[string]string) { e["APP_BASE_PATH"] = "/a/../b" }, "APP_BASE_PATH"},
		{"base double slash", func(t *testing.T, e map[string]string) { e["APP_BASE_PATH"] = "/a//b" }, "APP_BASE_PATH"},
		{"log level invalid", func(t *testing.T, e map[string]string) { e["LOG_LEVEL"] = "verbose" }, "LOG_LEVEL"},
		{"cidr invalid", func(t *testing.T, e map[string]string) { e["TRUSTED_CIDRS"] = "10.0.0.1" }, "TRUSTED_CIDRS"},
		{"body nol", func(t *testing.T, e map[string]string) { e["MAX_BODY_BYTES"] = "0" }, "MAX_BODY_BYTES"},
		{"body terlalu besar", func(t *testing.T, e map[string]string) { e["MAX_BODY_BYTES"] = "99999999" }, "MAX_BODY_BYTES"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := applyEnv(t)
			tc.mutate(t, env)
			_, err := LoadConfig(envMap(env))
			if err == nil {
				t.Fatalf("harus gagal")
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("error %q tidak memuat %q", err.Error(), tc.wantErr)
			}
		})
	}
}

func TestLoadConfigErrorDoesNotLeakSecrets(t *testing.T) {
	env := applyEnv(t)
	secretPass := "sangat-rahasia-tapi-pendek"
	env["ROUTEROS_API_PASSWORD"] = secretPass
	env["ADMIN_TOKEN_SHA256"] = "hash-rahasia-tidak-valid"
	_, err := LoadConfig(envMap(env))
	if err == nil {
		t.Fatal("harus gagal")
	}
	if strings.Contains(err.Error(), secretPass) || strings.Contains(err.Error(), "hash-rahasia-tidak-valid") {
		t.Fatalf("error membocorkan secret: %v", err)
	}
}

func TestLoadConfigBasePathAndCIDRVariants(t *testing.T) {
	for in, want := range map[string]string{"": "/", "/": "/", "/app": "/app/", "/app/": "/app/", " /a/b ": "/a/b/"} {
		got, err := normalizeBasePath(in)
		if err != nil || got != want {
			t.Fatalf("normalizeBasePath(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	env := applyEnv(t)
	env["ROUTEROS_API_HOST"] = "fd00::1"
	env["APP_ADDR"] = "[::1]:8080"
	cfg, err := LoadConfig(envMap(env))
	if err != nil {
		t.Fatalf("IPv6 literal harus diterima: %v", err)
	}
	if cfg.RouterOS.Host != "fd00::1" || cfg.Addr != "[::1]:8080" {
		t.Fatalf("IPv6 cfg = %+v", cfg)
	}
}
