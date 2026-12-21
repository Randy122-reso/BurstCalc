package httpapi

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// ContentSecurityPolicy ketat: tanpa inline script/style, tanpa CDN.
const ContentSecurityPolicy = "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; connect-src 'self'; font-src 'self'; object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'"

// responseRecorder mencatat status dan jumlah byte yang ditulis handler.
type responseRecorder struct {
	http.ResponseWriter
	status int
	bytes  int
	wrote  bool
}

func (r *responseRecorder) WriteHeader(status int) {
	if r.wrote {
		return
	}
	r.status = status
	r.wrote = true
	r.ResponseWriter.WriteHeader(status)
}

func (r *responseRecorder) Write(p []byte) (int, error) {
	if !r.wrote {
		r.status = http.StatusOK
		r.wrote = true
	}
	n, err := r.ResponseWriter.Write(p)
	r.bytes += n
	return n, err
}

// Unwrap mendukung http.ResponseController.
func (r *responseRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

func (r *responseRecorder) statusCode() int {
	if r.status == 0 {
		return http.StatusOK
	}
	return r.status
}

var requestIDFallback atomic.Uint64

func newRequestID() string {
	var buf [12]byte
	if _, err := rand.Read(buf[:]); err == nil {
		return hex.EncodeToString(buf[:])
	}
	return fmt.Sprintf("%016x%08x", time.Now().UnixNano(), requestIDFallback.Add(1))
}

// RequestIDMiddleware memberi setiap request ID acak yang dikembalikan lewat
// header X-Request-Id dan context (dipakai di body error dan log).
func RequestIDMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := newRequestID()
		w.Header().Set("X-Request-Id", id)
		ctx := context.WithValue(r.Context(), requestIDKey{}, id)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// SecurityHeadersMiddleware memasang header keamanan dasar dan CSP ketat.
// Tidak ada header CORS: API hanya untuk same-origin.
func SecurityHeadersMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), payment=()")
		h.Set("Content-Security-Policy", ContentSecurityPolicy)
		// Pastikan tidak ada header CORS yang dipasang.
		h.Del("Access-Control-Allow-Origin")
		next.ServeHTTP(w, r)
	})
}

// RecoveryMiddleware mengubah panic menjadi response 500 JSON tanpa
// membocorkan detail internal ke client; detail dicatat ke log.
func RecoveryMiddleware(logger *slog.Logger, next http.Handler) http.Handler {
	if logger == nil {
		logger = slog.Default()
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec, ok := w.(*responseRecorder)
		if !ok {
			rec = &responseRecorder{ResponseWriter: w}
		}
		defer func() {
			if p := recover(); p != nil {
				if p == http.ErrAbortHandler {
					panic(p)
				}
				logger.Error("panic tertangkap",
					"request_id", RequestIDFromContext(r.Context()),
					"method", r.Method,
					"path", r.URL.Path,
					"panic", fmt.Sprint(p),
					"stack", string(debug.Stack()),
				)
				if !rec.wrote {
					WriteError(rec, r, http.StatusInternalServerError, CodeInternalError, "Terjadi kesalahan internal.", nil)
				}
			}
		}()
		next.ServeHTTP(rec, r)
	})
}

// statusRecorder membungkus ResponseWriter untuk logging bila belum dibungkus.
// LoggingMiddleware selalu membuat recorder sendiri sehingga status 500 dari
// RecoveryMiddleware (yang berada di dalam) ikut tercatat.
func LoggingMiddleware(logger *slog.Logger, next http.Handler) http.Handler {
	if logger == nil {
		logger = slog.Default()
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &responseRecorder{ResponseWriter: w}
		defer func() {
			status := rec.statusCode()
			attrs := []any{
				"request_id", RequestIDFromContext(r.Context()),
				"method", r.Method,
				"path", r.URL.Path,
				"status", status,
				"bytes", rec.bytes,
				"duration_ms", time.Since(start).Milliseconds(),
				"remote_ip", clientIPString(r),
			}
			switch {
			case r.URL.Path == "/healthz" || r.URL.Path == "/readyz":
				logger.Debug("http", attrs...)
			case status >= 500:
				logger.Error("http", attrs...)
			case status >= 400:
				logger.Warn("http", attrs...)
			default:
				logger.Info("http", attrs...)
			}
		}()
		next.ServeHTTP(rec, r)
	})
}

// clientIP mengembalikan IP sumber dari RemoteAddr (tanpa mempercayai header
// proxy seperti X-Forwarded-For).
func clientIP(r *http.Request) (netip.Addr, bool) {
	host := r.RemoteAddr
	if h, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return netip.Addr{}, false
	}
	return addr.Unmap(), true
}

func clientIPString(r *http.Request) string {
	if addr, ok := clientIP(r); ok {
		return addr.String()
	}
	return "unknown"
}

// TrustedCIDRsMiddleware menolak request dari IP di luar daftar CIDR dengan
// HTTP 403. Daftar kosong berarti kepercayaan diserahkan ke firewall RouterOS.
// /healthz dan /readyz selalu dikecualikan.
func TrustedCIDRsMiddleware(prefixes []netip.Prefix, next http.Handler) http.Handler {
	if len(prefixes) == 0 {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" || r.URL.Path == "/readyz" {
			next.ServeHTTP(w, r)
			return
		}
		addr, ok := clientIP(r)
		if ok {
			for _, p := range prefixes {
				if p.Contains(addr) {
					next.ServeHTTP(w, r)
					return
				}
			}
		}
		WriteError(w, r, http.StatusForbidden, CodeIPNotAllowed, "Akses ditolak: alamat IP sumber tidak termasuk CIDR yang diizinkan.", nil)
	})
}

// rateBucket adalah penghitung fixed-window per IP per grup.
type rateBucket struct {
	windowStart time.Time
	count       int
	lastSeen    time.Time
}

// RateLimiter membatasi request per IP dengan fixed window 1 menit dan
// membersihkan bucket idle secara lazy (tanpa goroutine polling).
type RateLimiter struct {
	mu          sync.Mutex
	buckets     map[string]*rateBucket
	now         func() time.Time
	lastCleanup time.Time
}

// NewRateLimiter membuat RateLimiter dengan jam time.Now.
func NewRateLimiter() *RateLimiter {
	now := time.Now
	return &RateLimiter{
		buckets:     make(map[string]*rateBucket),
		now:         now,
		lastCleanup: now(),
	}
}

// Allow memeriksa apakah request dengan key (grup|ip) masih di bawah limit
// untuk window berjalan. Jika ditolak, retryAfter adalah sisa waktu window.
func (l *RateLimiter) Allow(key string, limit int, window time.Duration) (allowed bool, retryAfter time.Duration) {
	if limit <= 0 {
		return true, 0
	}
	if window <= 0 {
		window = time.Minute
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	l.cleanupLocked(now)
	b, ok := l.buckets[key]
	if !ok {
		b = &rateBucket{windowStart: now}
		l.buckets[key] = b
	}
	if now.Sub(b.windowStart) >= window {
		b.windowStart = now
		b.count = 0
	}
	b.lastSeen = now
	if b.count >= limit {
		return false, b.windowStart.Add(window).Sub(now)
	}
	b.count++
	return true, 0
}

// cleanupLocked menghapus bucket idle lebih dari 10 menit, maksimum sekali
// setiap 60 detik.
func (l *RateLimiter) cleanupLocked(now time.Time) {
	if now.Sub(l.lastCleanup) < time.Minute {
		return
	}
	for k, b := range l.buckets {
		if now.Sub(b.lastSeen) > 10*time.Minute {
			delete(l.buckets, k)
		}
	}
	l.lastCleanup = now
}

// bucketCount mengembalikan jumlah bucket aktif (untuk test).
func (l *RateLimiter) bucketCount() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.buckets)
}

// InFlightLimiter membatasi jumlah request API bersamaan. Jika penuh,
// request langsung ditolak 503 tanpa antre.
type InFlightLimiter struct {
	sem chan struct{}
}

// NewInFlightLimiter membuat limiter dengan kapasitas tertentu (default 32).
func NewInFlightLimiter(max int) *InFlightLimiter {
	if max <= 0 {
		max = 32
	}
	return &InFlightLimiter{sem: make(chan struct{}, max)}
}

// Acquire mencoba mengambil slot tanpa menunggu.
func (l *InFlightLimiter) Acquire() (release func(), ok bool) {
	select {
	case l.sem <- struct{}{}:
		return func() { <-l.sem }, true
	default:
		return nil, false
	}
}

// InFlightMiddleware membungkus handler dengan batas request bersamaan.
func InFlightMiddleware(l *InFlightLimiter, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		release, ok := l.Acquire()
		if !ok {
			w.Header().Set("Retry-After", "1")
			WriteError(w, r, http.StatusServiceUnavailable, CodeServerBusy, "Server sedang melayani terlalu banyak permintaan; coba lagi sebentar.", nil)
			return
		}
		defer release()
		next.ServeHTTP(w, r)
	})
}

// acceptsGzip melaporkan apakah header Accept-Encoding menerima gzip.
func acceptsGzip(header string) bool {
	for _, part := range strings.Split(header, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		fields := strings.Split(part, ";")
		if !strings.EqualFold(strings.TrimSpace(fields[0]), "gzip") {
			continue
		}
		q := 1.0
		for _, param := range fields[1:] {
			k, v, ok := strings.Cut(strings.TrimSpace(param), "=")
			if ok && strings.EqualFold(strings.TrimSpace(k), "q") {
				if _, err := fmt.Sscanf(strings.TrimSpace(v), "%f", &q); err != nil {
					q = 0
				}
			}
		}
		if q > 0 {
			return true
		}
	}
	return false
}
