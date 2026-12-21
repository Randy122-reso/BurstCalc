package service

import (
	"context"
	"sync"
	"time"

	"github.com/rnet/burst-calc/internal/routeros"
)

const (
	targetCacheTTL     = 10 * time.Second
	targetRetryBackoff = 250 * time.Millisecond
)

// RouterStatus adalah ringkasan koneksi RouterOS API untuk UI.
type RouterStatus struct {
	Connected bool   `json:"connected"`
	Identity  string `json:"identity,omitempty"`
	LatencyMs int64  `json:"latencyMs"`
	CheckedAt string `json:"checkedAt"`
	Error     string `json:"error,omitempty"`
}

type listCacheEntry struct {
	targets   []routeros.Target
	expiresAt time.Time
}

type statusCacheEntry struct {
	status    RouterStatus
	expiresAt time.Time
}

// TargetService menyediakan daftar target per provider dengan cache 10 detik
// dan status router dengan cache 10 detik.
type TargetService struct {
	providers    map[string]routeros.RouterProvider
	client       routeros.RouterClient
	ttl          time.Duration
	retryBackoff time.Duration
	now          func() time.Time

	mu          sync.Mutex
	cache       map[string]listCacheEntry
	statusCache *statusCacheEntry
}

// NewTargetService membuat TargetService dari daftar provider dan client API.
func NewTargetService(client routeros.RouterClient, providers []routeros.RouterProvider) *TargetService {
	byKind := make(map[string]routeros.RouterProvider, len(providers))
	for _, p := range providers {
		byKind[p.Kind()] = p
	}
	return &TargetService{
		providers:    byKind,
		client:       client,
		ttl:          targetCacheTTL,
		retryBackoff: targetRetryBackoff,
		now:          time.Now,
		cache:        make(map[string]listCacheEntry),
	}
}

func cloneTargets(in []routeros.Target) []routeros.Target {
	out := make([]routeros.Target, len(in))
	copy(out, in)
	return out
}

// List mengembalikan daftar target untuk kind tertentu. Hasil sukses di-cache
// selama TTL; error koneksi sebelum response di-retry maksimum 1 kali dengan
// backoff 250 ms.
func (s *TargetService) List(ctx context.Context, kind string) ([]routeros.Target, error) {
	provider, ok := s.providers[kind]
	if !ok {
		return nil, &OpError{Status: 404, Code: "unknown_target_kind", Message: "Jenis target tidak dikenal."}
	}

	now := s.now()
	s.mu.Lock()
	if entry, ok := s.cache[kind]; ok {
		if now.Before(entry.expiresAt) {
			targets := cloneTargets(entry.targets)
			s.mu.Unlock()
			return targets, nil
		}
		delete(s.cache, kind)
	}
	s.mu.Unlock()

	targets, err := provider.List(ctx)
	if err != nil && routeros.IsConnectError(err) {
		// Retry hanya untuk error koneksi sebelum response.
		if sleepErr := sleepCtx(ctx, s.retryBackoff); sleepErr != nil {
			return nil, sleepErr
		}
		targets, err = provider.List(ctx)
	}
	if err != nil {
		return nil, err
	}
	if targets == nil {
		targets = []routeros.Target{}
	}

	now = s.now()
	s.mu.Lock()
	s.cache[kind] = listCacheEntry{targets: cloneTargets(targets), expiresAt: now.Add(s.ttl)}
	s.mu.Unlock()
	return cloneTargets(targets), nil
}

// Invalidate menghapus cache daftar target (dipakai setelah apply berhasil).
func (s *TargetService) Invalidate(kind string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if kind == "" {
		s.cache = make(map[string]listCacheEntry)
		return
	}
	delete(s.cache, kind)
}

// Status mengembalikan status koneksi RouterOS API dengan cache 10 detik.
func (s *TargetService) Status(ctx context.Context) RouterStatus {
	now := s.now()
	s.mu.Lock()
	if s.statusCache != nil && now.Before(s.statusCache.expiresAt) {
		status := s.statusCache.status
		s.mu.Unlock()
		return status
	}
	s.mu.Unlock()

	start := time.Now()
	records, err := s.client.Call(ctx, []string{"/system/identity/print"})
	latency := time.Since(start)
	checkedAt := s.now().UTC().Format(time.RFC3339)

	status := RouterStatus{LatencyMs: latency.Milliseconds(), CheckedAt: checkedAt}
	if err != nil {
		status.Connected = false
		status.Error = routerErrorMessage(err)
	} else {
		status.Connected = true
		if len(records) > 0 {
			status.Identity = records[0]["name"]
		}
	}

	now = s.now()
	s.mu.Lock()
	s.statusCache = &statusCacheEntry{status: status, expiresAt: now.Add(s.ttl)}
	s.mu.Unlock()
	return status
}

// routerErrorMessage memetakan error RouterOS ke pesan aman untuk UI.
func routerErrorMessage(err error) string {
	switch {
	case err == nil:
		return ""
	case routeros.IsKind(err, routeros.KindTimeout):
		return "RouterOS API timeout"
	case routeros.IsKind(err, routeros.KindAuth):
		return "Autentikasi RouterOS API gagal"
	case routeros.IsKind(err, routeros.KindTLSPin):
		return "Fingerprint certificate RouterOS API tidak cocok"
	case routeros.IsKind(err, routeros.KindUnavailable):
		return "RouterOS API tidak terjangkau"
	case routeros.IsKind(err, routeros.KindAPI):
		return "RouterOS API menolak perintah"
	case routeros.IsKind(err, routeros.KindProtocol):
		return "Balasan RouterOS API tidak valid"
	default:
		return "RouterOS API tidak tersedia"
	}
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return &OpError{Status: 504, Code: "routeros_timeout", Message: "RouterOS API timeout.", Err: ctx.Err()}
	case <-t.C:
		return nil
	}
}
