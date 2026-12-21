package render

import (
	"fmt"

	"github.com/rnet/burst-calc/internal/calc"
)

// PPPProfileRenderer merender perintah update profil PPP existing.
type PPPProfileRenderer struct{}

// ID mengembalikan ID format ppp-profile.
func (PPPProfileRenderer) ID() string { return FormatIDPPPProfile }

// Render menghasilkan snippet /ppp profile set untuk profil bernama
// ProfileName. Hanya field rate-limit yang diubah.
func (PPPProfileRenderer) Render(result calc.CalcResult) (string, error) {
	return fmt.Sprintf(`/ppp profile set [find name="%s"] rate-limit="%s"`,
		result.Input.ProfileName, FormatRateLimit(result)), nil
}
