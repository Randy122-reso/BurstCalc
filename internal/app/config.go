// Package app merakit konfigurasi environment, dependensi, route HTTP, dan
// HTTP server BurstCalc beserta graceful shutdown.
package app

import (
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	// DefaultAddr adalah alamat bind container.
	DefaultAddr = ":8080"
	// DefaultBasePath adalah base path UI dan API.
	DefaultBasePath = "/"
	// DefaultMaxBodyBytes adalah batas body request default (16 KiB).
	DefaultMaxBodyBytes = 16384
	// DefaultDialTimeout adalah timeout dial RouterOS API default.
	DefaultDialTimeout = 3 * time.Second
	// DefaultAPITimeout adalah timeout satu panggilan RouterOS API default.
	DefaultAPITimeout = 5 * time.Second
	// DefaultMaxInFlight adalah batas request API bersamaan.
	DefaultMaxInFlight = 32
)

// sampleTokenHash adalah nilai contoh pada dokumentasi yang wajib ditolak.
var sampleTokenHash = strings.Repeat("a", 64)

// RouterOSConfig adalah konfigurasi koneksi RouterOS API.
type RouterOSConfig struct {
	Host         string
	Port         int
	TLS          bool
	TLSPinSHA256 string
	User         string
	Password     string
	DialTimeout  time.Duration
	Timeout      time.Duration
}

// Config adalah konfigurasi aplikasi hasil pembacaan environment.
type Config struct {
	AppEnv           string
	Addr             string
	BasePath         string
	LogLevel         slog.Level
	ApplyEnabled     bool
	AdminTokenSHA256 string
	RouterOS         RouterOSConfig
	TrustedCIDRs     []netip.Prefix
	MaxBodyBytes     int64
	MaxInFlight      int
}

// LoadConfig membaca environment lewat getenv dan memvalidasinya. Kesalahan
// tidak pernah memuat nilai secret (token atau password).
func LoadConfig(getenv func(string) string) (Config, error) {
	if getenv == nil {
		getenv = os.Getenv
	}
	var errs []error
	fail := func(format string, args ...any) {
		errs = append(errs, fmt.Errorf(format, args...))
	}

	cfg := Config{}

	cfg.AppEnv = strings.TrimSpace(getenv("APP_ENV"))
	if cfg.AppEnv == "" {
		cfg.AppEnv = "production"
	}

	cfg.Addr = strings.TrimSpace(getenv("APP_ADDR"))
	if cfg.Addr == "" {
		cfg.Addr = DefaultAddr
	}
	if err := validateAddr(cfg.Addr); err != nil {
		fail("APP_ADDR: %v", err)
	}

	basePath, err := normalizeBasePath(getenv("APP_BASE_PATH"))
	if err != nil {
		fail("APP_BASE_PATH: %v", err)
	}
	cfg.BasePath = basePath

	level, err := parseLogLevel(getenv("LOG_LEVEL"))
	if err != nil {
		fail("LOG_LEVEL: %v", err)
	}
	cfg.LogLevel = level

	applyEnabled, err := parseBoolEnv(getenv("APPLY_ENABLED"), false)
	if err != nil {
		fail("APPLY_ENABLED: %v", err)
	}
	cfg.ApplyEnabled = applyEnabled

	cfg.AdminTokenSHA256 = strings.ToLower(strings.TrimSpace(getenv("ADMIN_TOKEN_SHA256")))

	ros := RouterOSConfig{}
	ros.Host = strings.TrimSpace(getenv("ROUTEROS_API_HOST"))
	tlsRaw := strings.TrimSpace(getenv("ROUTEROS_API_TLS"))
	tlsEnabled, err := parseBoolEnv(tlsRaw, true)
	if err != nil {
		fail("ROUTEROS_API_TLS: %v", err)
	}
	ros.TLS = tlsEnabled

	portDefault := 8728
	if ros.TLS {
		portDefault = 8729
	}
	port, err := parseIntEnv(getenv("ROUTEROS_API_PORT"), portDefault)
	if err != nil {
		fail("ROUTEROS_API_PORT: %v", err)
	}
	if port < 1 || port > 65535 {
		fail("ROUTEROS_API_PORT: harus di antara 1 dan 65535")
	}
	ros.Port = port

	ros.TLSPinSHA256 = strings.TrimSpace(getenv("ROUTEROS_API_TLS_PIN_SHA256"))
	ros.User = strings.TrimSpace(getenv("ROUTEROS_API_USER"))
	ros.Password = getenv("ROUTEROS_API_PASSWORD")

	dialTimeout, err := parseDurationEnv(getenv("ROUTEROS_API_DIAL_TIMEOUT"), DefaultDialTimeout)
	if err != nil {
		fail("ROUTEROS_API_DIAL_TIMEOUT: %v", err)
	}
	ros.DialTimeout = dialTimeout
	apiTimeout, err := parseDurationEnv(getenv("ROUTEROS_API_TIMEOUT"), DefaultAPITimeout)
	if err != nil {
		fail("ROUTEROS_API_TIMEOUT: %v", err)
	}
	ros.Timeout = apiTimeout

	// Host wajib IP literal (hostname tidak diterima).
	if ros.Host == "" {
		fail("ROUTEROS_API_HOST: wajib diisi")
	} else if addr, perr := netip.ParseAddr(ros.Host); perr != nil || addr.Zone() != "" {
		fail("ROUTEROS_API_HOST: wajib berupa alamat IP literal (hostname tidak diterima)")
	}

	if !ros.TLS && ros.Port != 8728 {
		fail("ROUTEROS_API_PORT: wajib 8728 saat ROUTEROS_API_TLS=false")
	}

	// Secret dan koneksi API divalidasi sejak start pertama, terlepas dari
	// APPLY_ENABLED. Placeholder pada template env karena itu tidak pernah
	// lolos, dan tahap 2 (APPLY_ENABLED=true) cukup mengubah flag tersebut.
	if cfg.AdminTokenSHA256 == "" {
		fail("ADMIN_TOKEN_SHA256: wajib diisi")
	} else if cfg.AdminTokenSHA256 == sampleTokenHash {
		fail("ADMIN_TOKEN_SHA256: masih memakai nilai contoh; ganti dengan hash token admin anda")
	} else if !isHexSHA256(cfg.AdminTokenSHA256) {
		fail("ADMIN_TOKEN_SHA256: harus 64 karakter hex SHA-256")
	}
	if ros.User == "" {
		fail("ROUTEROS_API_USER: wajib diisi")
	} else if hasControlChars(ros.User) {
		fail("ROUTEROS_API_USER: memuat karakter kontrol")
	}
	if len(ros.Password) < 24 {
		fail("ROUTEROS_API_PASSWORD: minimal 24 karakter")
	} else if strings.Contains(strings.ToLower(ros.Password), "ganti-") {
		fail("ROUTEROS_API_PASSWORD: masih memakai nilai contoh; ganti dengan password acak")
	} else if hasControlChars(ros.Password) {
		fail("ROUTEROS_API_PASSWORD: memuat karakter kontrol")
	} else if strings.ContainsAny(ros.Password, "<>") {
		fail("ROUTEROS_API_PASSWORD: masih memakai placeholder atau karakter '<'/'>' tidak diizinkan")
	}
	if ros.TLS {
		pin, perr := normalizePin(ros.TLSPinSHA256)
		if perr != nil {
			fail("ROUTEROS_API_TLS_PIN_SHA256: %v", perr)
		}
		ros.TLSPinSHA256 = pin
	} else {
		ros.TLSPinSHA256 = ""
	}
	cfg.RouterOS = ros

	prefixes, err := parseTrustedCIDRs(getenv("TRUSTED_CIDRS"))
	if err != nil {
		fail("TRUSTED_CIDRS: %v", err)
	}
	cfg.TrustedCIDRs = prefixes

	maxBody, err := parseInt64Env(getenv("MAX_BODY_BYTES"), DefaultMaxBodyBytes)
	if err != nil {
		fail("MAX_BODY_BYTES: %v", err)
	}
	if maxBody < 1 || maxBody > 1048576 {
		fail("MAX_BODY_BYTES: harus di antara 1 dan 1048576")
	}
	cfg.MaxBodyBytes = maxBody
	cfg.MaxInFlight = DefaultMaxInFlight

	// Durasi harus positif.
	if ros.DialTimeout <= 0 {
		fail("ROUTEROS_API_DIAL_TIMEOUT: harus lebih besar dari 0")
	}
	if ros.Timeout <= 0 {
		fail("ROUTEROS_API_TIMEOUT: harus lebih besar dari 0")
	}

	if len(errs) > 0 {
		return Config{}, errors.Join(errs...)
	}
	return cfg, nil
}

func validateAddr(addr string) error {
	host, portStr, err := net.SplitHostPort(addr)
	if err != nil {
		return errors.New("harus format host:port, contoh :8080")
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 0 || port > 65535 {
		return errors.New("port tidak valid")
	}
	if host != "" {
		if _, err := netip.ParseAddr(host); err != nil {
			return errors.New("host harus IP literal atau kosong")
		}
	}
	return nil
}

func normalizeBasePath(raw string) (string, error) {
	p := strings.TrimSpace(raw)
	if p == "" {
		return DefaultBasePath, nil
	}
	if !strings.HasPrefix(p, "/") {
		return "", errors.New("harus diawali '/'")
	}
	if strings.ContainsAny(p, " \t\r\n\\?#") || strings.Contains(p, "..") || strings.Contains(p, "//") {
		return "", errors.New("memuat karakter atau segmen yang tidak diizinkan")
	}
	if !strings.HasSuffix(p, "/") {
		p += "/"
	}
	return p, nil
}

func parseLogLevel(raw string) (slog.Level, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "info":
		return slog.LevelInfo, nil
	case "debug":
		return slog.LevelDebug, nil
	case "warn", "warning":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	default:
		return 0, errors.New("harus salah satu dari debug, info, warn, error")
	}
}

func parseBoolEnv(raw string, def bool) (bool, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return def, nil
	}
	v, err := strconv.ParseBool(s)
	if err != nil {
		return false, errors.New("harus bernilai true atau false")
	}
	return v, nil
}

func parseIntEnv(raw string, def int) (int, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return def, nil
	}
	v, err := strconv.Atoi(s)
	if err != nil {
		return 0, errors.New("harus berupa angka")
	}
	return v, nil
}

func parseInt64Env(raw string, def int64) (int64, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return def, nil
	}
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return 0, errors.New("harus berupa angka")
	}
	return v, nil
}

func parseDurationEnv(raw string, def time.Duration) (time.Duration, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return def, nil
	}
	d, err := time.ParseDuration(s)
	if err != nil {
		return 0, errors.New("harus durasi Go yang valid, contoh 3s atau 500ms")
	}
	return d, nil
}

func isHexSHA256(s string) bool {
	if len(s) != 64 {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

func normalizePin(s string) (string, error) {
	clean := strings.ReplaceAll(strings.TrimSpace(s), ":", "")
	if len(clean) != 64 {
		return "", errors.New("wajib 64 karakter hex (boleh dengan pemisah titik dua)")
	}
	if _, err := hex.DecodeString(clean); err != nil {
		return "", errors.New("harus karakter hex yang valid")
	}
	return strings.ToLower(clean), nil
}

func hasControlChars(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < 0x20 || s[i] == 0x7f {
			return true
		}
	}
	return false
}

func parseTrustedCIDRs(raw string) ([]netip.Prefix, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	parts := strings.Split(raw, ",")
	out := make([]netip.Prefix, 0, len(parts))
	for _, part := range parts {
		item := strings.TrimSpace(part)
		if item == "" {
			continue
		}
		p, err := netip.ParsePrefix(item)
		if err != nil {
			return nil, fmt.Errorf("entri %q bukan CIDR yang valid", item)
		}
		out = append(out, p.Masked())
	}
	return out, nil
}
