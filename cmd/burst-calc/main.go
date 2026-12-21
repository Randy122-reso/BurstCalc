// Command burst-calc menjalankan server web BurstCalc atau subcommand
// healthcheck untuk container/Docker HEALTHCHECK.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/rnet/burst-calc/internal/app"
)

// version diisi saat build: -ldflags "-X main.version=1.0.0".
var version = "1.0.0"

// healthcheckTimeout adalah batas waktu subcommand healthcheck ke /healthz.
const healthcheckTimeout = 2 * time.Second

func main() {
	os.Exit(run(os.Args[1:], os.Getenv, os.Stdout, os.Stderr))
}

func run(args []string, getenv func(string) string, stdout, stderr io.Writer) int {
	if len(args) > 0 {
		if len(args) == 1 && args[0] == "healthcheck" {
			if err := runHealthcheck(getenv); err != nil {
				fmt.Fprintln(stderr, "healthcheck gagal:", err)
				return 1
			}
			return 0
		}
		fmt.Fprintln(stderr, "pemakaian: burst-calc [healthcheck]")
		return 2
	}

	cfg, err := app.LoadConfig(getenv)
	if err != nil {
		fmt.Fprintln(stderr, "konfigurasi tidak valid:")
		fmt.Fprintln(stderr, err.Error())
		return 2
	}
	logger := app.NewLogger(cfg.LogLevel, stdout)
	srv, err := app.New(cfg, version, logger)
	if err != nil {
		logger.Error("gagal membangun server", "error", err.Error())
		return 1
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := srv.Run(ctx); err != nil {
		logger.Error("server berhenti dengan error", "error", err.Error())
		return 1
	}
	return 0
}

// healthcheckURL menurunkan URL /healthz dari APP_ADDR dan APP_BASE_PATH.
func healthcheckURL(getenv func(string) string) (string, error) {
	addr := strings.TrimSpace(getenv("APP_ADDR"))
	if addr == "" {
		addr = app.DefaultAddr
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return "", errors.New("APP_ADDR harus format host:port")
	}
	if port == "" {
		return "", errors.New("APP_ADDR tidak memuat port")
	}
	portNum, err := strconv.Atoi(port)
	if err != nil || portNum < 1 || portNum > 65535 {
		return "", errors.New("APP_ADDR memuat port tidak valid")
	}
	if host == "" || host == "0.0.0.0" {
		host = "127.0.0.1"
	} else if host == "::" {
		host = "::1"
	} else if _, err := netip.ParseAddr(host); err != nil {
		return "", errors.New("APP_ADDR host harus IP literal")
	}
	base := strings.TrimSpace(getenv("APP_BASE_PATH"))
	if base == "" {
		base = "/"
	}
	if !strings.HasPrefix(base, "/") || strings.ContainsAny(base, " \t\r\n\\?#") || strings.Contains(base, "..") {
		return "", errors.New("APP_BASE_PATH tidak valid")
	}
	if !strings.HasSuffix(base, "/") {
		base += "/"
	}
	return "http://" + net.JoinHostPort(host, port) + base + "healthz", nil
}

func runHealthcheck(getenv func(string) string) error {
	url, err := healthcheckURL(getenv)
	if err != nil {
		return err
	}
	client := &http.Client{
		Timeout: healthcheckTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	resp, err := client.Get(url)
	if err != nil {
		return fmt.Errorf("GET /healthz gagal: %w", err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("GET /healthz mengembalikan HTTP %d", resp.StatusCode)
	}
	return nil
}
