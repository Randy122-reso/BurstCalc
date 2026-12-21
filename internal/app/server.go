package app

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"time"
)

// NewLogger membuat logger JSON ke w (stdout) pada level tertentu.
func NewLogger(level slog.Level, w io.Writer) *slog.Logger {
	if w == nil {
		w = io.Discard
	}
	return slog.New(slog.NewJSONHandler(w, &slog.HandlerOptions{Level: level}))
}

// Server membungkus konfigurasi, handler, dan http.Server.
type Server struct {
	cfg        Config
	version    string
	logger     *slog.Logger
	handler    http.Handler
	httpServer *http.Server
}

// New memvalidasi dependensi lalu membuat Server siap dijalankan.
func New(cfg Config, version string, logger *slog.Logger) (*Server, error) {
	if version == "" {
		version = "1.0.0"
	}
	if logger == nil {
		logger = slog.New(slog.NewJSONHandler(io.Discard, nil))
	}
	handler, err := buildHandler(cfg, version, logger, time.Now)
	if err != nil {
		return nil, err
	}

	writeTimeout := 15 * time.Second
	if cfg.ApplyEnabled {
		// Apply bisa memakai hingga 4 panggilan RouterOS API berurutan
		// (baca target, set, read-back, retry read-back) ditambah backoff.
		if wt := 5*cfg.RouterOS.Timeout + 5*time.Second; wt > writeTimeout {
			writeTimeout = wt
		}
	}

	s := &Server{
		cfg:     cfg,
		version: version,
		logger:  logger,
		handler: handler,
	}
	s.httpServer = &http.Server{
		Addr:              cfg.Addr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      writeTimeout,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    16384,
		ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelWarn),
	}
	return s, nil
}

// Handler mengembalikan handler HTTP (dipakai test).
func (s *Server) Handler() http.Handler { return s.handler }

// Run menjalankan listener TCP dan melayani request sampai ctx dibatalkan,
// lalu melakukan graceful shutdown.
func (s *Server) Run(ctx context.Context) error {
	ln, err := net.Listen("tcp", s.cfg.Addr)
	if err != nil {
		return err
	}
	logAttrs := []any{
		"version", s.version,
		"addr", ln.Addr().String(),
		"env", s.cfg.AppEnv,
		"base_path", s.cfg.BasePath,
		"apply_enabled", s.cfg.ApplyEnabled,
		"trusted_cidrs", len(s.cfg.TrustedCIDRs),
	}
	if !s.cfg.RouterOS.TLS {
		s.logger.Warn("ROUTEROS_API_TLS=false: koneksi API RouterOS memakai plain 8728; hanya untuk subnet container manual di bridge internal")
	}
	if len(s.cfg.TrustedCIDRs) == 0 {
		s.logger.Warn("TRUSTED_CIDRS kosong: hanya untuk smoke test lokal; deploy RB5009 wajib mengisi IP HP dan subnet admin")
	}
	if s.cfg.ApplyEnabled {
		logAttrs = append(logAttrs,
			"routeros_host", s.cfg.RouterOS.Host,
			"routeros_port", s.cfg.RouterOS.Port,
			"routeros_tls", s.cfg.RouterOS.TLS,
		)
	}
	s.logger.Info("burst-calc siap melayani", logAttrs...)

	serveErr := make(chan error, 1)
	go func() {
		serveErr <- s.httpServer.Serve(ln)
	}()

	select {
	case err := <-serveErr:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	case <-ctx.Done():
		s.logger.Info("sinyal berhenti diterima; graceful shutdown")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := s.httpServer.Shutdown(shutdownCtx); err != nil {
			_ = s.httpServer.Close()
			return err
		}
		err := <-serveErr
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		s.logger.Info("server berhenti")
		return nil
	}
}
