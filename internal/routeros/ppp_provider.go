package routeros

import (
	"context"

	"github.com/rnet/burst-calc/internal/calc"
	"github.com/rnet/burst-calc/internal/render"
)

const pppProfilePath = "/ppp/profile"

// PPPProvider mengelola update field rate-limit pada /ppp/profile existing.
type PPPProvider struct {
	impl *rateLimitProvider
}

var _ RouterProvider = (*PPPProvider)(nil)

// NewPPPProvider membuat provider profil PPP.
func NewPPPProvider(client RouterClient) *PPPProvider {
	return &PPPProvider{impl: &rateLimitProvider{
		kind:    "ppp",
		path:    pppProfilePath,
		client:  client,
		backoff: DefaultRetryBackoff,
	}}
}

// Kind mengembalikan "ppp".
func (p *PPPProvider) Kind() string { return p.impl.kind }

// List membaca semua profil PPP dari RouterOS.
func (p *PPPProvider) List(ctx context.Context) ([]Target, error) {
	return p.impl.list(ctx)
}

// Apply meng-update rate-limit profil PPP dan memverifikasi read-back.
func (p *PPPProvider) Apply(ctx context.Context, target Target, result calc.CalcResult) (string, error) {
	return p.impl.setAndVerify(ctx, target, render.FormatRateLimit(result))
}

// Restore mengembalikan rate-limit profil PPP ke nilai sebelumnya.
func (p *PPPProvider) Restore(ctx context.Context, target Target, previousValue string) (string, error) {
	return p.impl.restore(ctx, target, previousValue)
}
