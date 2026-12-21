// Package render memformat CalcResult menjadi string rate-limit dan snippet
// RouterOS/RADIUS. Renderer tidak pernah menghitung ulang; semua angka berasal
// dari CalcResult yang sama.
package render

import (
	"errors"
	"strings"

	"github.com/rnet/burst-calc/internal/calc"
)

// ID format snippet yang didukung.
const (
	FormatIDRateLimit      = "rate-limit"
	FormatIDPPPProfile     = "ppp-profile"
	FormatIDHotspotProfile = "hotspot-profile"
	FormatIDSimpleQueue    = "simple-queue"
	FormatIDRadius         = "radius"
	FormatIDStaticIP       = "static-ip"
)

// ErrUnknownRenderer dikembalikan jika format snippet tidak dikenal.
var ErrUnknownRenderer = errors.New("render: format snippet tidak dikenal")

// Renderer memformat satu bentuk output dari CalcResult.
type Renderer interface {
	ID() string
	Render(result calc.CalcResult) (string, error)
}

var (
	_ Renderer = RateLimitRenderer{}
	_ Renderer = PPPProfileRenderer{}
	_ Renderer = HotspotProfileRenderer{}
	_ Renderer = SimpleQueueRenderer{}
	_ Renderer = RadiusRenderer{}
	_ Renderer = StaticIPRenderer{}
)

// AllRenderers mengembalikan semua renderer dalam urutan tampilan UI.
func AllRenderers() []Renderer {
	return []Renderer{
		RateLimitRenderer{},
		PPPProfileRenderer{},
		HotspotProfileRenderer{},
		SimpleQueueRenderer{},
		RadiusRenderer{},
		StaticIPRenderer{},
	}
}

// FormatIDs mengembalikan daftar ID format yang didukung.
func FormatIDs() []string {
	renderers := AllRenderers()
	ids := make([]string, 0, len(renderers))
	for _, r := range renderers {
		ids = append(ids, r.ID())
	}
	return ids
}

// RenderAll merender semua snippet dari satu CalcResult.
func RenderAll(result calc.CalcResult) (calc.SnippetSet, error) {
	rateLimit, err := RateLimitRenderer{}.Render(result)
	if err != nil {
		return calc.SnippetSet{}, err
	}
	pppProfile, err := PPPProfileRenderer{}.Render(result)
	if err != nil {
		return calc.SnippetSet{}, err
	}
	hotspotProfile, err := HotspotProfileRenderer{}.Render(result)
	if err != nil {
		return calc.SnippetSet{}, err
	}
	simpleQueue, err := SimpleQueueRenderer{}.Render(result)
	if err != nil {
		return calc.SnippetSet{}, err
	}
	radius, err := RadiusRenderer{}.Render(result)
	if err != nil {
		return calc.SnippetSet{}, err
	}
	staticIP, err := StaticIPRenderer{}.Render(result)
	if err != nil {
		return calc.SnippetSet{}, err
	}
	return calc.SnippetSet{
		RateLimit:      rateLimit,
		PPPProfile:     pppProfile,
		HotspotProfile: hotspotProfile,
		SimpleQueue:    simpleQueue,
		Radius:         radius,
		StaticIP:       staticIP,
	}, nil
}

// RenderByID merender satu format berdasarkan ID renderer.
func RenderByID(id string, result calc.CalcResult) (string, error) {
	for _, r := range AllRenderers() {
		if r.ID() == id {
			return r.Render(result)
		}
	}
	return "", ErrUnknownRenderer
}

// StaticIPRenderer menggabungkan snippet PPP secret IP statis dan DHCP lease
// statis. Kedua snippet hanya dirender jika field opsionalnya lengkap.
type StaticIPRenderer struct{}

// ID mengembalikan ID format static-ip.
func (StaticIPRenderer) ID() string { return FormatIDStaticIP }

// Render menghasilkan snippet IP statis.
func (StaticIPRenderer) Render(result calc.CalcResult) (string, error) {
	parts := make([]string, 0, 2)
	if line, ok := pppSecretSnippet(result.Input); ok {
		parts = append(parts, "# PPP secret IP statis (remote-address)\n"+line)
	}
	if line, ok := dhcpLeaseSnippet(result.Input); ok {
		parts = append(parts, "# DHCP lease statis berbasis MAC\n"+line)
	}
	if len(parts) == 0 {
		return "# Lengkapi username + targetIpv4 (PPP secret) dan/atau macAddress + targetIpv4 (DHCP lease) untuk snippet IP statis.", nil
	}
	if len(parts) == 1 && strings.HasPrefix(parts[0], "# PPP secret") {
		// Tetap informatif: DHCP lease belum bisa dibuat.
		parts = append(parts, "# DHCP lease statis: lengkapi macAddress + targetIpv4.")
	} else if len(parts) == 1 && strings.HasPrefix(parts[0], "# DHCP lease") {
		parts = append(parts, "# PPP secret IP statis: lengkapi username + targetIpv4.")
	}
	return strings.Join(parts, "\n\n"), nil
}
