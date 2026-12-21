package app

import (
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/rnet/burst-calc/internal/calc"
	"github.com/rnet/burst-calc/internal/httpapi"
	"github.com/rnet/burst-calc/internal/routeros"
	"github.com/rnet/burst-calc/internal/service"
	"github.com/rnet/burst-calc/web"
)

// buildHandler merakit layanan dan handler HTTP lengkap (termasuk base path).
func buildHandler(cfg Config, version string, logger *slog.Logger, now func() time.Time) (http.Handler, error) {
	calcSvc := service.NewCalcService(calc.NewCalculator())

	var (
		targetSvc *service.TargetService
		applySvc  *service.ApplyService
		authGuard *httpapi.AuthGuard
	)
	if cfg.ApplyEnabled {
		client, err := routeros.NewClient(routeros.ClientConfig{
			Host:         cfg.RouterOS.Host,
			Port:         cfg.RouterOS.Port,
			TLS:          cfg.RouterOS.TLS,
			TLSPinSHA256: cfg.RouterOS.TLSPinSHA256,
			User:         cfg.RouterOS.User,
			Password:     cfg.RouterOS.Password,
			DialTimeout:  cfg.RouterOS.DialTimeout,
			Timeout:      cfg.RouterOS.Timeout,
		})
		if err != nil {
			return nil, err
		}
		providers := []routeros.RouterProvider{
			routeros.NewPPPProvider(client),
			routeros.NewHotspotProvider(client),
			routeros.NewSimpleQueueProvider(client),
		}
		targetSvc = service.NewTargetService(client, providers)
		applySvc, err = service.NewApplyService(calcSvc, providers, cfg.AdminTokenSHA256)
		if err != nil {
			return nil, err
		}
		authGuard = httpapi.NewAuthGuard(applySvc, now, logger)
	}

	inner, err := httpapi.NewHandler(httpapi.Options{
		Version:       version,
		ApplyEnabled:  cfg.ApplyEnabled,
		MaxBodyBytes:  cfg.MaxBodyBytes,
		MaxInFlight:   cfg.MaxInFlight,
		TrustedCIDRs:  cfg.TrustedCIDRs,
		CalcService:   calcSvc,
		TargetService: targetSvc,
		ApplyService:  applySvc,
		Auth:          authGuard,
		Logger:        logger,
		Now:           now,
		WebFS:         web.Files,
	})
	if err != nil {
		return nil, err
	}
	return wrapBasePath(cfg.BasePath, inner), nil
}

// wrapBasePath memasang handler di bawah base path (default "/").
func wrapBasePath(basePath string, inner http.Handler) http.Handler {
	if basePath == "" || basePath == "/" {
		return inner
	}
	// basePath sudah dinormalkan dengan akhiran "/".
	noSlash := strings.TrimSuffix(basePath, "/")
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		if p == noSlash {
			target := basePath
			if r.URL.RawQuery != "" {
				target += "?" + r.URL.RawQuery
			}
			http.Redirect(w, r, target, http.StatusPermanentRedirect)
			return
		}
		if !strings.HasPrefix(p, basePath) {
			http.NotFound(w, r)
			return
		}
		clone := r.Clone(r.Context())
		clone.URL.Path = "/" + strings.TrimPrefix(p, basePath)
		clone.URL.RawPath = ""
		inner.ServeHTTP(w, clone)
	})
}
