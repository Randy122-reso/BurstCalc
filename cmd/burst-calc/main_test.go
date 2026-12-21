package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestHealthcheckTimeout(t *testing.T) {
	if healthcheckTimeout != 2*time.Second {
		t.Fatalf("healthcheckTimeout = %v, want 2s", healthcheckTimeout)
	}
}

func envOf(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestHealthcheckURL(t *testing.T) {
	cases := []struct {
		name string
		env  map[string]string
		want string
	}{
		{"default", nil, "http://127.0.0.1:8080/healthz"},
		{"bind all", map[string]string{"APP_ADDR": "0.0.0.0:9000"}, "http://127.0.0.1:9000/healthz"},
		{"base path", map[string]string{"APP_ADDR": "0.0.0.0:9000", "APP_BASE_PATH": "/burstcalc/"}, "http://127.0.0.1:9000/burstcalc/healthz"},
		{"base tanpa slash", map[string]string{"APP_BASE_PATH": "/app"}, "http://127.0.0.1:8080/app/healthz"},
		{"ipv6 all", map[string]string{"APP_ADDR": "[::]:8081"}, "http://[::1]:8081/healthz"},
		{"ipv6 loopback", map[string]string{"APP_ADDR": "[::1]:8081"}, "http://[::1]:8081/healthz"},
		{"ip spesifik", map[string]string{"APP_ADDR": "10.2.187.15:8081"}, "http://10.2.187.15:8081/healthz"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := healthcheckURL(envOf(tc.env))
			if err != nil {
				t.Fatalf("healthcheckURL: %v", err)
			}
			if got != tc.want {
				t.Fatalf("healthcheckURL = %q, want %q", got, tc.want)
			}
		})
	}
	for _, bad := range []string{"localhost", ":abc", "http://x:8080", ":99999"} {
		if _, err := healthcheckURL(envOf(map[string]string{"APP_ADDR": bad})); err == nil {
			t.Fatalf("APP_ADDR %q seharusnya error", bad)
		}
	}
	for _, bad := range []string{"tanpa-slash", "/a/../b", "/a b"} {
		if _, err := healthcheckURL(envOf(map[string]string{"APP_BASE_PATH": bad})); err == nil {
			t.Fatalf("APP_BASE_PATH %q seharusnya error", bad)
		}
	}
}

func TestRunHealthcheckSubcommand(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})
	mux.HandleFunc("/base/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("/rusak/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	})
	ts := httptest.NewServer(mux)
	defer ts.Close()
	addr := strings.TrimPrefix(ts.URL, "http://")

	var out, errBuf bytes.Buffer
	if code := run([]string{"healthcheck"}, envOf(map[string]string{"APP_ADDR": addr}), &out, &errBuf); code != 0 {
		t.Fatalf("healthcheck OK exit=%d stderr=%s", code, errBuf.String())
	}
	errBuf.Reset()
	if code := run([]string{"healthcheck"}, envOf(map[string]string{"APP_ADDR": addr, "APP_BASE_PATH": "/base"}), &out, &errBuf); code != 0 {
		t.Fatalf("healthcheck base path exit=%d stderr=%s", code, errBuf.String())
	}
	errBuf.Reset()
	if code := run([]string{"healthcheck"}, envOf(map[string]string{"APP_ADDR": addr, "APP_BASE_PATH": "/rusak"}), &out, &errBuf); code != 1 {
		t.Fatalf("healthcheck 503 exit=%d stderr=%s", code, errBuf.String())
	}
	if !strings.Contains(errBuf.String(), "503") {
		t.Fatalf("stderr healthcheck 503 = %q", errBuf.String())
	}
	errBuf.Reset()
	if code := run([]string{"perintah-asing"}, envOf(nil), &out, &errBuf); code != 2 {
		t.Fatalf("argumen asing exit=%d", code)
	}
	errBuf.Reset()
	if code := run([]string{"healthcheck"}, envOf(map[string]string{"APP_ADDR": "localhost"}), &out, &errBuf); code != 1 {
		t.Fatalf("APP_ADDR invalid exit=%d", code)
	}
}

func TestRunRejectsInvalidConfigWithoutLeakingSecrets(t *testing.T) {
	secret := "password-rahasia-pendek"
	env := map[string]string{
		"APPLY_ENABLED":         "true",
		"ADMIN_TOKEN_SHA256":    "bukan-hash-rahasia",
		"ROUTEROS_API_HOST":     "172.17.0.1",
		"ROUTEROS_API_USER":     "burstcalc",
		"ROUTEROS_API_PASSWORD": secret,
	}
	var out, errBuf bytes.Buffer
	code := run(nil, envOf(env), &out, &errBuf)
	if code != 2 {
		t.Fatalf("exit=%d, want 2", code)
	}
	if strings.Contains(errBuf.String(), secret) || strings.Contains(errBuf.String(), "bukan-hash-rahasia") {
		t.Fatalf("stderr membocorkan secret: %s", errBuf.String())
	}
	if !strings.Contains(errBuf.String(), "konfigurasi tidak valid") {
		t.Fatalf("stderr tidak memuat pesan konfigurasi: %s", errBuf.String())
	}
}
