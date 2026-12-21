package httpapi

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/rnet/burst-calc/internal/calc"
	"github.com/rnet/burst-calc/internal/render"
	"github.com/rnet/burst-calc/internal/routeros"
	"github.com/rnet/burst-calc/internal/service"
)

// Batas default.
const (
	DefaultMaxBodyBytes = 16384
	DefaultMaxInFlight  = 32
	DefaultWindow       = time.Minute
	CalcRateLimit       = 120
	ValidateRateLimit   = 120
	TargetRateLimit     = 30
	ApplyRateLimit      = 10
	StaticRateLimit     = 300
	MaxPresets          = 100
	MaxJournalEntries   = 200
	TokenIdleSeconds    = 300
)

// Options adalah dependensi handler HTTP BurstCalc.
type Options struct {
	Version       string
	ApplyEnabled  bool
	MaxBodyBytes  int64
	MaxInFlight   int
	TrustedCIDRs  []netip.Prefix
	CalcService   *service.CalcService
	TargetService *service.TargetService
	ApplyService  *service.ApplyService
	Auth          *AuthGuard
	Logger        *slog.Logger
	Now           func() time.Time
	WebFS         fs.FS
}

type handler struct {
	opts     Options
	logger   *slog.Logger
	now      func() time.Time
	limiter  *RateLimiter
	inflight *InFlightLimiter
	assets   map[string]*staticAsset
}

// staticAsset menyimpan isi file statis dan versi gzip-nya (jika lebih kecil).
type staticAsset struct {
	plain        []byte
	gzip         []byte
	contentType  string
	etag         string
	cacheControl string
}

// metaLimits diekspos ke UI agar validasi dan slider konsisten dengan server.
type metaLimits struct {
	MinMaxKbps         int   `json:"minMaxKbps"`
	MaxMaxKbps         int   `json:"maxMaxKbps"`
	MinBurstRatioPct   int   `json:"minBurstRatioPct"`
	MaxBurstRatioPct   int   `json:"maxBurstRatioPct"`
	DefaultBurstRatio  int   `json:"defaultBurstRatioPct"`
	MinThresholdPct    int   `json:"minThresholdPct"`
	MaxThresholdPct    int   `json:"maxThresholdPct"`
	DefaultThreshold   int   `json:"defaultThresholdPct"`
	MinLimitAtPct      int   `json:"minLimitAtPct"`
	MaxLimitAtPct      int   `json:"maxLimitAtPct"`
	DefaultLimitAt     int   `json:"defaultLimitAtPct"`
	MinBurstTimeSec    int   `json:"minBurstTimeSec"`
	MaxBurstTimeSec    int   `json:"maxBurstTimeSec"`
	DefaultBurstTime   int   `json:"defaultBurstTimeSec"`
	MinPriority        int   `json:"minPriority"`
	MaxPriority        int   `json:"maxPriority"`
	DefaultPriority    int   `json:"defaultPriority"`
	MaxBodyBytes       int64 `json:"maxBodyBytes"`
	MaxPresets         int   `json:"maxPresets"`
	MaxJournalEntries  int   `json:"maxJournalEntries"`
	ApplyRatePerMinute int   `json:"applyRatePerMinute"`
	TokenIdleSeconds   int   `json:"tokenIdleSeconds"`
}

type metaResponse struct {
	Version        string                  `json:"version"`
	ApplyEnabled   bool                    `json:"applyEnabled"`
	SchemaVersion  int                     `json:"schemaVersion"`
	Defaults       calc.CalcInput          `json:"defaults"`
	Limits         metaLimits              `json:"limits"`
	Formats        []string                `json:"formats"`
	DefaultPresets []calc.PresetDefinition `json:"defaultPresets"`
}

type healthResponse struct {
	Status  string `json:"status"`
	Version string `json:"version"`
}

type readyResponse struct {
	Status       string `json:"status"`
	Version      string `json:"version"`
	ApplyEnabled bool   `json:"applyEnabled"`
}

type validateResponse struct {
	Valid    bool           `json:"valid"`
	Input    calc.CalcInput `json:"input"`
	ResultID string         `json:"resultId"`
}

type presetsResponse struct {
	Presets []calc.PresetDefinition `json:"presets"`
}

type snippetRenderRequest struct {
	Format string         `json:"format"`
	Input  calc.CalcInput `json:"input"`
}

type snippetRenderResponse struct {
	Format   string `json:"format"`
	Snippet  string `json:"snippet"`
	ResultID string `json:"resultId"`
}

type targetsResponse struct {
	Kind    string            `json:"kind"`
	Targets []routeros.Target `json:"targets"`
}

// apiRouteMethods dipakai fallback /api/ untuk membedakan 404 dan 405.
var apiRouteMethods = map[string]string{
	"/api/v1/meta":                         http.MethodGet,
	"/api/v1/calc":                         http.MethodPost,
	"/api/v1/validate":                     http.MethodPost,
	"/api/v1/presets/defaults":             http.MethodGet,
	"/api/v1/snippet/render":               http.MethodPost,
	"/api/v1/router/status":                http.MethodGet,
	"/api/v1/router/ppp-profiles":          http.MethodGet,
	"/api/v1/router/hotspot-profiles":      http.MethodGet,
	"/api/v1/router/simple-queues":         http.MethodGet,
	"/api/v1/router/apply/ppp-profile":     http.MethodPost,
	"/api/v1/router/apply/hotspot-profile": http.MethodPost,
	"/api/v1/router/apply/simple-queue":    http.MethodPost,
	"/api/v1/router/restore":               http.MethodPost,
}

// NewHandler membangun handler HTTP lengkap dengan middleware dan route.
func NewHandler(opts Options) (http.Handler, error) {
	if opts.WebFS == nil {
		return nil, errors.New("httpapi: WebFS wajib diisi")
	}
	if opts.CalcService == nil {
		return nil, errors.New("httpapi: CalcService wajib diisi")
	}
	if opts.ApplyEnabled && (opts.TargetService == nil || opts.ApplyService == nil || opts.Auth == nil) {
		return nil, errors.New("httpapi: layanan router wajib diisi saat apply aktif")
	}
	if opts.MaxBodyBytes <= 0 {
		opts.MaxBodyBytes = DefaultMaxBodyBytes
	}
	if opts.MaxInFlight <= 0 {
		opts.MaxInFlight = DefaultMaxInFlight
	}
	if opts.Version == "" {
		opts.Version = "1.0.0"
	}
	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	opts.Logger = logger
	opts.Now = now

	h := &handler{
		opts:     opts,
		logger:   logger,
		now:      now,
		limiter:  NewRateLimiter(),
		inflight: NewInFlightLimiter(opts.MaxInFlight),
	}
	h.limiter.now = now

	assets, err := loadStaticAssets(opts.WebFS)
	if err != nil {
		return nil, err
	}
	h.assets = assets

	mux := http.NewServeMux()

	// UI dan asset statis (rate limit aset statis 300/menit).
	mux.HandleFunc("GET /{$}", h.limited("static", StaticRateLimit, h.serveStatic("index.html")))
	mux.HandleFunc("GET /index.html", h.limited("static", StaticRateLimit, h.serveStatic("index.html")))
	mux.HandleFunc("GET /assets/app.css", h.limited("static", StaticRateLimit, h.serveStatic("app.css")))
	mux.HandleFunc("GET /assets/app.js", h.limited("static", StaticRateLimit, h.serveStatic("app.js")))
	mux.HandleFunc("GET /assets/icon.svg", h.limited("static", StaticRateLimit, h.serveStatic("icon.svg")))
	mux.HandleFunc("GET /favicon.ico", h.limited("static", StaticRateLimit, h.serveStatic("icon.svg")))
	mux.HandleFunc("GET /manifest.webmanifest", h.limited("static", StaticRateLimit, h.serveStatic("manifest.webmanifest")))

	// Health dan readiness: dikecualikan dari rate limit, CIDR, dan auth.
	mux.HandleFunc("GET /healthz", h.handleHealthz)
	mux.HandleFunc("GET /readyz", h.handleReadyz)

	// API publik (tanpa token).
	mux.HandleFunc("GET /api/v1/meta", h.api(h.handleMeta))
	mux.HandleFunc("POST /api/v1/calc", h.api(h.limited("calc", CalcRateLimit, h.handleCalc)))
	mux.HandleFunc("POST /api/v1/validate", h.api(h.limited("validate", ValidateRateLimit, h.handleValidate)))
	mux.HandleFunc("GET /api/v1/presets/defaults", h.api(h.handlePresetsDefaults))
	mux.HandleFunc("POST /api/v1/snippet/render", h.api(h.handleSnippetRender))

	// API router: semua butuh apply aktif, token admin, lalu rate limit per IP.
	mux.HandleFunc("GET /api/v1/router/status", h.routerRoute("target", TargetRateLimit, h.handleRouterStatus))
	mux.HandleFunc("GET /api/v1/router/ppp-profiles", h.routerRoute("target", TargetRateLimit, h.handlePPPProfiles))
	mux.HandleFunc("GET /api/v1/router/hotspot-profiles", h.routerRoute("target", TargetRateLimit, h.handleHotspotProfiles))
	mux.HandleFunc("GET /api/v1/router/simple-queues", h.routerRoute("target", TargetRateLimit, h.handleSimpleQueues))
	mux.HandleFunc("POST /api/v1/router/apply/ppp-profile", h.routerRoute("apply", ApplyRateLimit, h.handleApply("ppp")))
	mux.HandleFunc("POST /api/v1/router/apply/hotspot-profile", h.routerRoute("apply", ApplyRateLimit, h.handleApply("hotspot")))
	mux.HandleFunc("POST /api/v1/router/apply/simple-queue", h.routerRoute("apply", ApplyRateLimit, h.handleApply("queue")))
	mux.HandleFunc("POST /api/v1/router/restore", h.routerRoute("apply", ApplyRateLimit, h.handleRestore))

	// Fallback.
	mux.HandleFunc("/api/", h.api(h.handleAPINotFound))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	})

	var chain http.Handler = mux
	chain = TrustedCIDRsMiddleware(opts.TrustedCIDRs, chain)
	chain = RecoveryMiddleware(logger, chain)
	chain = LoggingMiddleware(logger, chain)
	chain = SecurityHeadersMiddleware(chain)
	chain = RequestIDMiddleware(chain)
	return chain, nil
}

func loadStaticAssets(webFS fs.FS) (map[string]*staticAsset, error) {
	specs := []struct {
		key         string
		file        string
		contentType string
	}{
		{"index.html", "index.html", "text/html; charset=utf-8"},
		{"app.css", "app.css", "text/css; charset=utf-8"},
		{"app.js", "app.js", "text/javascript; charset=utf-8"},
		{"icon.svg", "icon.svg", "image/svg+xml"},
		{"manifest.webmanifest", "manifest.webmanifest", "application/manifest+json"},
	}
	out := make(map[string]*staticAsset, len(specs))
	for _, sp := range specs {
		data, err := fs.ReadFile(webFS, sp.file)
		if err != nil {
			return nil, fmt.Errorf("httpapi: gagal membaca asset %s: %w", sp.file, err)
		}
		sum := sha256.Sum256(data)
		a := &staticAsset{
			plain:        data,
			contentType:  sp.contentType,
			etag:         `"` + hex.EncodeToString(sum[:8]) + `"`,
			cacheControl: "no-cache",
		}
		var buf bytes.Buffer
		zw, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
		if _, err := zw.Write(data); err == nil {
			if err := zw.Close(); err == nil && buf.Len() < len(data) {
				a.gzip = append([]byte(nil), buf.Bytes()...)
			}
		}
		out[sp.key] = a
	}
	return out, nil
}

// api membungkus handler API dengan batas request bersamaan (32).
func (h *handler) api(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		release, ok := h.inflight.Acquire()
		if !ok {
			w.Header().Set("Retry-After", "1")
			WriteError(w, r, http.StatusServiceUnavailable, CodeServerBusy, "Server sedang melayani terlalu banyak permintaan; coba lagi sebentar.", nil)
			return
		}
		defer release()
		next(w, r)
	}
}

// limited membungkus handler dengan rate limit per IP untuk grup tertentu.
func (h *handler) limited(group string, limit int, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ip := clientIPString(r)
		allowed, retryAfter := h.limiter.Allow(group+"|"+ip, limit, DefaultWindow)
		if !allowed {
			sec := setRetryAfter(w, retryAfter)
			WriteError(w, r, http.StatusTooManyRequests, CodeRateLimited,
				"Terlalu banyak permintaan. Coba lagi setelah "+strconv.Itoa(sec)+" detik.",
				map[string]any{"retryAfterSeconds": sec})
			return
		}
		next(w, r)
	}
}

// routerRoute = in-flight -> applyEnabled -> auth token + lockout -> rate limit.
func (h *handler) routerRoute(tier string, limit int, next http.HandlerFunc) http.HandlerFunc {
	protected := h.opts.Auth.Require(h.limited(tier, limit, next))
	return h.api(func(w http.ResponseWriter, r *http.Request) {
		if !h.opts.ApplyEnabled {
			WriteError(w, r, http.StatusServiceUnavailable, CodeApplyDisabled, "Fitur apply dinonaktifkan oleh konfigurasi server (APPLY_ENABLED=false).", nil)
			return
		}
		protected(w, r)
	})
}

// serveStatic menyajikan asset embedded (dengan gzip bila didukung browser).
func (h *handler) serveStatic(key string) http.HandlerFunc {
	a := h.assets[key]
	return func(w http.ResponseWriter, r *http.Request) {
		header := w.Header()
		header.Set("Content-Type", a.contentType)
		header.Set("Cache-Control", a.cacheControl)
		header.Set("ETag", a.etag)
		header.Set("Vary", "Accept-Encoding")
		if inm := r.Header.Get("If-None-Match"); inm != "" && etagMatches(inm, a.etag) {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		body := a.plain
		if a.gzip != nil && acceptsGzip(r.Header.Get("Accept-Encoding")) {
			header.Set("Content-Encoding", "gzip")
			body = a.gzip
		}
		header.Set("Content-Length", strconv.Itoa(len(body)))
		w.WriteHeader(http.StatusOK)
		if r.Method != http.MethodHead {
			_, _ = w.Write(body)
		}
	}
}

func etagMatches(header, etag string) bool {
	for _, part := range strings.Split(header, ",") {
		p := strings.TrimSpace(part)
		if p == "*" || p == etag || strings.TrimPrefix(p, "W/") == etag {
			return true
		}
	}
	return false
}

func (h *handler) handleHealthz(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	body := []byte(`{"status":"ok","version":` + strconv.Quote(h.opts.Version) + `}`)
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(body)
	}
}

func (h *handler) handleReadyz(w http.ResponseWriter, r *http.Request) {
	WriteJSON(w, http.StatusOK, readyResponse{Status: "ready", Version: h.opts.Version, ApplyEnabled: h.opts.ApplyEnabled})
}

func (h *handler) handleMeta(w http.ResponseWriter, r *http.Request) {
	WriteJSON(w, http.StatusOK, metaResponse{
		Version:        h.opts.Version,
		ApplyEnabled:   h.opts.ApplyEnabled,
		SchemaVersion:  calc.SchemaVersion,
		Defaults:       calc.DefaultInput(),
		Formats:        h.opts.CalcService.Formats(),
		DefaultPresets: calc.DefaultPresets(),
		Limits: metaLimits{
			MinMaxKbps:         calc.MinMaxKbps,
			MaxMaxKbps:         calc.MaxMaxKbps,
			MinBurstRatioPct:   calc.MinBurstRatioPct,
			MaxBurstRatioPct:   calc.MaxBurstRatioPct,
			DefaultBurstRatio:  calc.DefaultBurstRatioPct,
			MinThresholdPct:    calc.MinThresholdPct,
			MaxThresholdPct:    calc.MaxThresholdPct,
			DefaultThreshold:   calc.DefaultThresholdPct,
			MinLimitAtPct:      calc.MinLimitAtPct,
			MaxLimitAtPct:      calc.MaxLimitAtPct,
			DefaultLimitAt:     calc.DefaultLimitAtPct,
			MinBurstTimeSec:    calc.MinBurstTimeSec,
			MaxBurstTimeSec:    calc.MaxBurstTimeSec,
			DefaultBurstTime:   calc.DefaultBurstTimeSec,
			MinPriority:        calc.MinPriority,
			MaxPriority:        calc.MaxPriority,
			DefaultPriority:    calc.DefaultPriority,
			MaxBodyBytes:       h.opts.MaxBodyBytes,
			MaxPresets:         MaxPresets,
			MaxJournalEntries:  MaxJournalEntries,
			ApplyRatePerMinute: ApplyRateLimit,
			TokenIdleSeconds:   TokenIdleSeconds,
		},
	})
}

func (h *handler) handlePresetsDefaults(w http.ResponseWriter, r *http.Request) {
	WriteJSON(w, http.StatusOK, presetsResponse{Presets: calc.DefaultPresets()})
}

func (h *handler) handleCalc(w http.ResponseWriter, r *http.Request) {
	var input calc.CalcInput
	if rerr := decodeJSON(w, r, h.opts.MaxBodyBytes, &input); rerr != nil {
		WriteError(w, r, rerr.Status, rerr.Code, rerr.Message, nil)
		return
	}
	result, err := h.opts.CalcService.Calculate(input)
	if err != nil {
		h.writeCalcError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusOK, result)
}

func (h *handler) handleValidate(w http.ResponseWriter, r *http.Request) {
	var input calc.CalcInput
	if rerr := decodeJSON(w, r, h.opts.MaxBodyBytes, &input); rerr != nil {
		WriteError(w, r, rerr.Status, rerr.Code, rerr.Message, nil)
		return
	}
	normalized, err := h.opts.CalcService.Validate(input)
	if err != nil {
		h.writeCalcError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusOK, validateResponse{
		Valid:    true,
		Input:    normalized,
		ResultID: calc.ResultID(normalized),
	})
}

func (h *handler) handleSnippetRender(w http.ResponseWriter, r *http.Request) {
	var req snippetRenderRequest
	if rerr := decodeJSON(w, r, h.opts.MaxBodyBytes, &req); rerr != nil {
		WriteError(w, r, rerr.Status, rerr.Code, rerr.Message, nil)
		return
	}
	if !slices.Contains(h.opts.CalcService.Formats(), req.Format) {
		WriteError(w, r, http.StatusUnprocessableEntity, CodeUnknownFormat, "Format snippet tidak dikenal.",
			[]calc.FieldError{{Field: "format", Message: "harus salah satu dari: " + strings.Join(h.opts.CalcService.Formats(), ", ")}})
		return
	}
	result, err := h.opts.CalcService.Calculate(req.Input)
	if err != nil {
		h.writeCalcError(w, r, err)
		return
	}
	snippet, err := render.RenderByID(req.Format, result)
	if err != nil {
		h.writeCalcError(w, r, err)
		return
	}
	WriteJSON(w, http.StatusOK, snippetRenderResponse{Format: req.Format, Snippet: snippet, ResultID: result.ResultID})
}

func (h *handler) writeCalcError(w http.ResponseWriter, r *http.Request, err error) {
	var ve *calc.ValidationError
	if errors.As(err, &ve) {
		WriteError(w, r, http.StatusUnprocessableEntity, CodeValidationFailed, "Input tidak valid.", ve.Errors)
		return
	}
	h.logger.Error("kalkulasi gagal", "request_id", RequestIDFromContext(r.Context()), "error", err)
	WriteError(w, r, http.StatusInternalServerError, CodeInternalError, "Terjadi kesalahan internal.", nil)
}

func (h *handler) writeServiceError(w http.ResponseWriter, r *http.Request, err error) {
	op := service.MapRouterError(err)
	if op.Status >= 500 {
		h.logger.Error("operasi router gagal",
			"request_id", RequestIDFromContext(r.Context()),
			"code", op.Code,
			"error", err,
		)
	}
	WriteError(w, r, op.Status, op.Code, op.Message, op.Details)
}

func (h *handler) handleRouterStatus(w http.ResponseWriter, r *http.Request) {
	status := h.opts.TargetService.Status(r.Context())
	WriteJSON(w, http.StatusOK, status)
}

func (h *handler) handleTargets(w http.ResponseWriter, r *http.Request, kind string) {
	targets, err := h.opts.TargetService.List(r.Context(), kind)
	if err != nil {
		h.writeServiceError(w, r, err)
		return
	}
	if targets == nil {
		targets = []routeros.Target{}
	}
	WriteJSON(w, http.StatusOK, targetsResponse{Kind: kind, Targets: targets})
}

func (h *handler) handlePPPProfiles(w http.ResponseWriter, r *http.Request) {
	h.handleTargets(w, r, "ppp")
}

func (h *handler) handleHotspotProfiles(w http.ResponseWriter, r *http.Request) {
	h.handleTargets(w, r, "hotspot")
}

func (h *handler) handleSimpleQueues(w http.ResponseWriter, r *http.Request) {
	h.handleTargets(w, r, "queue")
}

func (h *handler) handleApply(kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req service.ApplyRequest
		if rerr := decodeJSON(w, r, h.opts.MaxBodyBytes, &req); rerr != nil {
			WriteError(w, r, rerr.Status, rerr.Code, rerr.Message, nil)
			return
		}
		resp, err := h.opts.ApplyService.Apply(r.Context(), kind, req)
		if err != nil {
			h.writeServiceError(w, r, err)
			return
		}
		h.opts.TargetService.Invalidate(kind)
		WriteJSON(w, http.StatusOK, resp)
	}
}

func (h *handler) handleRestore(w http.ResponseWriter, r *http.Request) {
	var req service.RestoreRequest
	if rerr := decodeJSON(w, r, h.opts.MaxBodyBytes, &req); rerr != nil {
		WriteError(w, r, rerr.Status, rerr.Code, rerr.Message, nil)
		return
	}
	resp, err := h.opts.ApplyService.Restore(r.Context(), req)
	if err != nil {
		h.writeServiceError(w, r, err)
		return
	}
	h.opts.TargetService.Invalidate(req.TargetKind)
	WriteJSON(w, http.StatusOK, resp)
}

func (h *handler) handleAPINotFound(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	if strings.HasSuffix(path, "/") && len(path) > 1 {
		path = strings.TrimSuffix(path, "/")
	}
	if method, ok := apiRouteMethods[path]; ok {
		allow := method
		if method == http.MethodGet {
			allow = "GET, HEAD"
		}
		w.Header().Set("Allow", allow)
		WriteError(w, r, http.StatusMethodNotAllowed, CodeMethodNotAllowed, "Metode HTTP tidak diizinkan untuk route ini.", nil)
		return
	}
	WriteError(w, r, http.StatusNotFound, CodeNotFound, "Route API tidak ditemukan.", nil)
}
