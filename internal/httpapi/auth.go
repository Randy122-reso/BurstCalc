package httpapi

import (
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	// AuthFailureLimit adalah jumlah kegagalan token maksimum dalam satu
	// window sebelum IP dikunci.
	AuthFailureLimit = 5
	// AuthFailureWindow adalah panjang window penghitungan kegagalan.
	AuthFailureWindow = time.Minute
	// AuthLockDuration adalah lama penguncian apply dari IP tersebut.
	AuthLockDuration = 5 * time.Minute
)

// TokenVerifier memverifikasi token admin secara constant-time (lihat
// service.ApplyService.VerifyToken).
type TokenVerifier interface {
	VerifyToken(token string) bool
}

// TokenLockedError menandakan IP sedang dikunci karena kegagalan token.
type TokenLockedError struct {
	RetryAfter time.Duration
}

func (e *TokenLockedError) Error() string { return "token_locked" }

type authFailureState struct {
	windowStart time.Time
	failures    int
	lockedUntil time.Time
	lastSeen    time.Time
}

// AuthGuard melindungi route router dengan Bearer token admin dan lockout
// per IP: 5 kegagalan per menit, kegagalan ke-6 mengunci 5 menit.
type AuthGuard struct {
	verifier TokenVerifier
	now      func() time.Time
	logger   *slog.Logger

	mu          sync.Mutex
	states      map[string]*authFailureState
	lastCleanup time.Time
}

// NewAuthGuard membuat AuthGuard.
func NewAuthGuard(verifier TokenVerifier, now func() time.Time, logger *slog.Logger) *AuthGuard {
	if now == nil {
		now = time.Now
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &AuthGuard{
		verifier:    verifier,
		now:         now,
		logger:      logger,
		states:      make(map[string]*authFailureState),
		lastCleanup: now(),
	}
}

func (g *AuthGuard) cleanupLocked(now time.Time) {
	if now.Sub(g.lastCleanup) < time.Minute {
		return
	}
	for ip, st := range g.states {
		if now.Before(st.lockedUntil) {
			continue
		}
		if now.Sub(st.windowStart) >= AuthFailureWindow && now.Sub(st.lastSeen) >= AuthFailureWindow {
			delete(g.states, ip)
		}
	}
	g.lastCleanup = now
}

// CheckLock melaporkan apakah IP sedang dikunci tanpa mengubah state.
func (g *AuthGuard) CheckLock(ip string) (time.Duration, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.now()
	g.cleanupLocked(now)
	st, ok := g.states[ip]
	if !ok {
		return 0, false
	}
	if now.Before(st.lockedUntil) {
		return st.lockedUntil.Sub(now), true
	}
	return 0, false
}

// recordFailure mencatat satu kegagalan dan mengembalikan retryAfter > 0
// jika kegagalan ini memicu penguncian.
func (g *AuthGuard) recordFailure(ip string) (locked bool, retryAfter time.Duration) {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.now()
	g.cleanupLocked(now)
	st, ok := g.states[ip]
	if !ok {
		st = &authFailureState{windowStart: now}
		g.states[ip] = st
	}
	// Jika masih terkunci (misalnya balapan), jangan reset counter.
	if now.Before(st.lockedUntil) {
		return true, st.lockedUntil.Sub(now)
	}
	if now.Sub(st.windowStart) >= AuthFailureWindow {
		st.windowStart = now
		st.failures = 0
	}
	st.failures++
	st.lastSeen = now
	if st.failures >= AuthFailureLimit+1 {
		st.lockedUntil = now.Add(AuthLockDuration)
		st.failures = 0
		st.windowStart = now
		return true, AuthLockDuration
	}
	return false, 0
}

func (g *AuthGuard) recordSuccess(ip string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.states, ip)
}

func parseBearer(header string) (string, bool) {
	header = strings.TrimSpace(header)
	if header == "" {
		return "", false
	}
	scheme, rest, ok := strings.Cut(header, " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return "", false
	}
	token := strings.TrimSpace(rest)
	if token == "" || strings.ContainsAny(token, " \t\r\n") {
		return "", false
	}
	return token, true
}

// Require adalah middleware yang mewajibkan Authorization: Bearer <token>.
// Semua kegagalan (token hilang/salah) dihitung untuk lockout per IP.
func (g *AuthGuard) Require(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ip := clientIPString(r)
		if retryAfter, locked := g.CheckLock(ip); locked {
			sec := setRetryAfter(w, retryAfter)
			WriteError(w, r, http.StatusTooManyRequests, CodeTokenLocked,
				"Terlalu banyak percobaan token yang gagal. Coba lagi setelah "+itoa(sec)+" detik.",
				map[string]any{"retryAfterSeconds": sec})
			return
		}

		token, ok := parseBearer(r.Header.Get("Authorization"))
		if !ok || g.verifier == nil || !g.verifier.VerifyToken(token) {
			locked, retryAfter := g.recordFailure(ip)
			if locked {
				g.logger.Warn("token admin dikunci sementara",
					"request_id", RequestIDFromContext(r.Context()),
					"remote_ip", ip,
					"retry_after_seconds", retryAfterSeconds(retryAfter),
				)
				sec := setRetryAfter(w, retryAfter)
				WriteError(w, r, http.StatusTooManyRequests, CodeTokenLocked,
					"Terlalu banyak percobaan token yang gagal. Coba lagi setelah "+itoa(sec)+" detik.",
					map[string]any{"retryAfterSeconds": sec})
				return
			}
			w.Header().Set("WWW-Authenticate", `Bearer realm="burstcalc"`)
			WriteError(w, r, http.StatusUnauthorized, CodeUnauthorized, "Token admin diperlukan atau tidak valid.", nil)
			return
		}

		g.recordSuccess(ip)
		next(w, r)
	}
}

// itoa kecil untuk pesan error tanpa import strconv di banyak tempat.
func itoa(n int) string {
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
