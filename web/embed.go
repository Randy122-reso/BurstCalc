// Package web meng-embed seluruh asset UI BurstCalc ke dalam binary.
package web

import "embed"

// Files berisi asset UI: index.html, app.css, app.js, manifest.webmanifest,
// dan icon.svg. Semua file disajikan dari binary tanpa CDN atau file eksternal.
//
//go:embed index.html app.css app.js manifest.webmanifest icon.svg
var Files embed.FS
