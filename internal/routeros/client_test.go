package routeros

import (
	"context"
	"crypto/tls"
	"encoding/hex"
	"net"
	"strings"
	"testing"
	"time"
)

func testClient(t *testing.T, f *fakeRouter, mutate func(*ClientConfig)) *Client {
	t.Helper()
	cfg := ClientConfig{
		Host:        "127.0.0.1",
		Port:        f.port(),
		User:        f.user,
		Password:    f.password,
		DialTimeout: time.Second,
		Timeout:     2 * time.Second,
	}
	if mutate != nil {
		mutate(&cfg)
	}
	c, err := NewClient(cfg)
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	return c
}

func TestClientCallModernLogin(t *testing.T) {
	f := newFakeRouter(t)
	id := f.add(pppProfilePath, map[string]string{"name": "default", "rate-limit": "5M/10M"})
	f.add(pppProfilePath, map[string]string{"name": "paket-10m", "rate-limit": "", "disabled": "true"})

	c := testClient(t, f, nil)
	recs, err := c.Call(t.Context(), []string{"/ppp/profile/print"})
	if err != nil {
		t.Fatalf("Call gagal: %v", err)
	}
	if len(recs) != 2 {
		t.Fatalf("records = %d, want 2", len(recs))
	}
	if recs[0]["id"] != id || recs[0]["name"] != "default" || recs[0]["rate-limit"] != "5M/10M" {
		t.Errorf("record[0] = %+v", recs[0])
	}
	if recs[1]["disabled"] != "true" {
		t.Errorf("record[1] = %+v", recs[1])
	}
	f.mu.Lock()
	login := f.logins[0]
	f.mu.Unlock()
	if len(login) != 3 || login[0] != "/login" || login[1] != "=name=burstcalc" || login[2] != "=password="+f.password {
		t.Errorf("sentence login = %v", login)
	}
}

func TestClientAuthFailureDoesNotLeakPassword(t *testing.T) {
	f := newFakeRouter(t)
	wrong := "password-salah-yang-sangat-panjang-123"
	c := testClient(t, f, func(cfg *ClientConfig) { cfg.Password = wrong })
	_, err := c.Call(t.Context(), []string{"/ppp/profile/print"})
	if err == nil {
		t.Fatal("seharusnya gagal login")
	}
	if !IsKind(err, KindAuth) {
		t.Fatalf("kind error = %v, want auth (%v)", err, err)
	}
	if strings.Contains(err.Error(), wrong) || strings.Contains(err.Error(), f.password) {
		t.Errorf("pesan error membocorkan password: %v", err)
	}
}

func TestClientLegacyChallengeLogin(t *testing.T) {
	f := newFakeRouter(t)
	f.legacy = true
	f.add(pppProfilePath, map[string]string{"name": "default"})
	c := testClient(t, f, nil)
	recs, err := c.Call(t.Context(), []string{"/ppp/profile/print"})
	if err != nil {
		t.Fatalf("legacy login gagal: %v", err)
	}
	if len(recs) != 1 {
		t.Fatalf("records = %+v", recs)
	}
	if f.loginCount() != 2 {
		t.Errorf("login count = %d, want 2 (challenge + response)", f.loginCount())
	}
}

func TestClientAPIError(t *testing.T) {
	f := newFakeRouter(t)
	c := testClient(t, f, nil)
	_, err := c.Call(t.Context(), []string{"/tidak/ada"})
	if !IsKind(err, KindAPI) {
		t.Fatalf("error = %v, want KindAPI", err)
	}
	if !strings.Contains(err.Error(), "no such command") {
		t.Errorf("pesan trap tidak diteruskan: %v", err)
	}
}

func TestClientRejectsInvalidCommand(t *testing.T) {
	f := newFakeRouter(t)
	c := testClient(t, f, nil)
	if _, err := c.Call(t.Context(), nil); !IsKind(err, KindProtocol) {
		t.Errorf("perintah kosong error = %v", err)
	}
	if _, err := c.Call(t.Context(), []string{"ppp/print"}); !IsKind(err, KindProtocol) {
		t.Errorf("perintah tanpa slash error = %v", err)
	}
}

func TestClientTLSFingerprintPinning(t *testing.T) {
	cert, sum := generateSelfSignedCert(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	tlsLn := tls.NewListener(ln, &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12})
	f := startFakeRouter(t, tlsLn)
	f.add(pppProfilePath, map[string]string{"name": "default"})

	pinHex := hex.EncodeToString(sum[:])
	c := testClient(t, f, func(cfg *ClientConfig) {
		cfg.TLS = true
		cfg.TLSPinSHA256 = pinHex
	})
	recs, err := c.Call(t.Context(), []string{"/ppp/profile/print"})
	if err != nil {
		t.Fatalf("TLS dengan pin benar gagal: %v", err)
	}
	if len(recs) != 1 {
		t.Fatalf("records = %+v", recs)
	}

	// Pin berbeda (satu byte diubah) harus ditolak.
	wrong := sum
	wrong[0] ^= 0xFF
	cWrong := testClient(t, f, func(cfg *ClientConfig) {
		cfg.TLS = true
		cfg.TLSPinSHA256 = hex.EncodeToString(wrong[:])
	})
	_, err = cWrong.Call(t.Context(), []string{"/ppp/profile/print"})
	if err == nil {
		t.Fatal("pin salah seharusnya ditolak")
	}
	if !IsKind(err, KindTLSPin) {
		t.Fatalf("error = %v (kind %v), want KindTLSPin", err, err)
	}
	if strings.Contains(err.Error(), f.password) {
		t.Errorf("error TLS membocorkan password: %v", err)
	}

	// Pin dengan pemisah titik dua juga diterima.
	colonPin := pinHex[0:2] + ":" + pinHex[2:4] + ":" + pinHex[4:]
	cColon, err := NewClient(ClientConfig{Host: "127.0.0.1", Port: f.port(), TLS: true, TLSPinSHA256: colonPin, User: f.user, Password: f.password})
	if err != nil {
		t.Fatalf("pin dengan titik dua seharusnya valid: %v", err)
	}
	if _, err := cColon.Call(t.Context(), []string{"/ppp/profile/print"}); err != nil {
		t.Errorf("TLS dengan pin bertitik dua gagal: %v", err)
	}
}

func TestClientUnavailable(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()

	c, err := NewClient(ClientConfig{Host: "127.0.0.1", Port: port, User: "u", Password: "p", DialTimeout: 300 * time.Millisecond, Timeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.Call(t.Context(), []string{"/ppp/profile/print"})
	if err == nil {
		t.Fatal("koneksi ke port tertutup seharusnya gagal")
	}
	if !IsKind(err, KindUnavailable) {
		t.Fatalf("error = %v, want KindUnavailable", err)
	}
	if !IsConnectError(err) {
		t.Error("IsConnectError harus true untuk kegagalan dial")
	}
	if IsTimeout(err) {
		t.Error("kegagalan dial biasa bukan timeout")
	}
}

func TestClientTimeout(t *testing.T) {
	f := newFakeRouter(t)
	f.setOnPrint(func(path string, words []string) fakePrintAction {
		return fakePrintAction{Delay: 400 * time.Millisecond}
	})
	c := testClient(t, f, func(cfg *ClientConfig) {
		cfg.Timeout = 80 * time.Millisecond
		cfg.DialTimeout = 500 * time.Millisecond
	})
	start := time.Now()
	_, err := c.Call(t.Context(), []string{"/ppp/profile/print"})
	if err == nil {
		t.Fatal("seharusnya timeout")
	}
	if !IsTimeout(err) || !IsKind(err, KindTimeout) {
		t.Fatalf("error = %v, want KindTimeout", err)
	}
	if time.Since(start) > 350*time.Millisecond {
		t.Errorf("timeout terlalu lama: %v", time.Since(start))
	}
}

func TestClientContextCanceled(t *testing.T) {
	f := newFakeRouter(t)
	f.setOnPrint(func(path string, words []string) fakePrintAction {
		return fakePrintAction{Delay: 400 * time.Millisecond}
	})
	c := testClient(t, f, func(cfg *ClientConfig) { cfg.Timeout = 2 * time.Second })
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Millisecond)
	defer cancel()
	_, err := c.Call(ctx, []string{"/ppp/profile/print"})
	if !IsTimeout(err) {
		t.Fatalf("error = %v, want timeout", err)
	}
}

func TestNewClientValidation(t *testing.T) {
	bad := []ClientConfig{
		{Host: "", Port: 8729},
		{Host: "127.0.0.1", Port: 0},
		{Host: "127.0.0.1", Port: 70000},
		{Host: "127.0.0.1", Port: 8729, TLS: true, TLSPinSHA256: "abc"},
		{Host: "127.0.0.1", Port: 8729, TLS: true, TLSPinSHA256: strings.Repeat("z", 64)},
	}
	for i, cfg := range bad {
		if _, err := NewClient(cfg); err == nil {
			t.Errorf("kasus %d seharusnya error: %+v", i, cfg)
		}
	}
	good := ClientConfig{Host: "127.0.0.1", Port: 8729, TLS: true, TLSPinSHA256: strings.Repeat("ab", 32)}
	if _, err := NewClient(good); err != nil {
		t.Errorf("konfigurasi valid error: %v", err)
	}
}
