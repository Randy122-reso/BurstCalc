package render

import (
	"fmt"

	"github.com/rnet/burst-calc/internal/calc"
)

// RadiusRenderer merender snippet atribut RADIUS FreeRADIUS
// (Mikrotik-Rate-Limit). BurstCalc bukan RADIUS server; snippet hanya untuk
// disalin manual.
type RadiusRenderer struct{}

// ID mengembalikan ID format radius.
func (RadiusRenderer) ID() string { return FormatIDRadius }

// Render menghasilkan snippet SQL radgroupreply FreeRADIUS.
func (RadiusRenderer) Render(result calc.CalcResult) (string, error) {
	return fmt.Sprintf("# FreeRADIUS radgroupreply: atribut Mikrotik-Rate-Limit\nINSERT INTO radgroupreply (groupname, attribute, op, value) VALUES ('%s', 'Mikrotik-Rate-Limit', ':=', '%s');",
		result.Input.ProfileName, FormatRateLimit(result)), nil
}
