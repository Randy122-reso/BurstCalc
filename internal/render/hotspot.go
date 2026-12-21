package render

import (
	"fmt"

	"github.com/rnet/burst-calc/internal/calc"
)

// HotspotProfileRenderer merender perintah update profil user Hotspot
// existing.
type HotspotProfileRenderer struct{}

// ID mengembalikan ID format hotspot-profile.
func (HotspotProfileRenderer) ID() string { return FormatIDHotspotProfile }

// Render menghasilkan snippet /ip hotspot user profile set untuk profil
// bernama ProfileName. Hanya field rate-limit yang diubah.
func (HotspotProfileRenderer) Render(result calc.CalcResult) (string, error) {
	return fmt.Sprintf(`/ip hotspot user profile set [find name="%s"] rate-limit="%s"`,
		result.Input.ProfileName, FormatRateLimit(result)), nil
}

// DHCPLeaseSnippet membentuk baris RouterOS untuk mengatur address DHCP lease
// statis berbasis MAC. Baris hanya dibuat jika macAddress dan targetIpv4
// tersedia.
func DHCPLeaseSnippet(result calc.CalcResult) (string, bool) {
	return dhcpLeaseSnippet(result.Input)
}

func dhcpLeaseSnippet(input calc.CalcInput) (string, bool) {
	if input.MACAddress == "" || input.TargetIPv4 == "" {
		return "", false
	}
	return fmt.Sprintf(`/ip dhcp-server lease set [find mac-address="%s"] address=%s`, input.MACAddress, input.TargetIPv4), true
}
