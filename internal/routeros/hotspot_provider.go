package routeros

import (
	"context"

	"github.com/rnet/burst-calc/internal/calc"
	"github.com/rnet/burst-calc/internal/render"
)

const hotspotProfilePath = "/ip/hotspot/user/profile"

// HotspotProvider mengelola update field rate-limit pada
// /ip/hotspot/user/profile existing.
type HotspotProvider struct {
	impl *rateLimitProvider
}

var _ RouterProvider = (*HotspotProvider)(nil)

// NewHotspotProvider membuat provider profil user Hotspot.
func NewHotspotProvider(client RouterClient) *HotspotProvider {
	return &HotspotProvider{impl: &rateLimitProvider{
		kind:    "hotspot",
		path:    hotspotProfilePath,
		client:  client,
		backoff: DefaultRetryBackoff,
	}}
}

// Kind mengembalikan "hotspot".
func (p *HotspotProvider) Kind() string { return p.impl.kind }

// List membaca semua profil user Hotspot dari RouterOS.
func (p *HotspotProvider) List(ctx context.Context) ([]Target, error) {
	return p.impl.list(ctx)
}

// Apply meng-update rate-limit profil Hotspot dan memverifikasi read-back.
func (p *HotspotProvider) Apply(ctx context.Context, target Target, result calc.CalcResult) (string, error) {
	return p.impl.setAndVerify(ctx, target, render.FormatRateLimit(result))
}

// Restore mengembalikan rate-limit profil Hotspot ke nilai sebelumnya.
func (p *HotspotProvider) Restore(ctx context.Context, target Target, previousValue string) (string, error) {
	return p.impl.restore(ctx, target, previousValue)
}
