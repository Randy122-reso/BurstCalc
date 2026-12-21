# BurstCalc 1.0.0

> **Hitung burst sekali, pakai di semua profil.**

Kalkulator rasio burst MikroTik dalam **satu binary Go stdlib-only** dengan UI vanilla yang di-embed. Dideploy sebagai **container manual `file=image.tar`** di RB5009UG ARM64 dan diakses privat dari HP lewat ZeroTier. Tidak ada database, volume, CDN, swap file, atau dependensi Go eksternal.

## Identitas resmi

| Item | Nilai |
| --- | --- |
| Repo | `burst-calc` |
| Module Go | `github.com/rnet/burst-calc` (`go 1.24`, tanpa `require`) |
| Image lokal | `burst-calc:1.0.0` |
| Artefak deploy | `burst-calc-1.0.0-arm64.tar` (docker-archive, 1 arsitektur `linux/arm64`) |
| Container | `burst-calc` |
| Proses | `/burst-calc` |
| User container | `65534:65534`, runtime `scratch` tanpa shell |
| VETH / bridge | `veth-burst-calc` `172.17.0.2/24` / `bridge-burst-calc` `172.17.0.1/24` |
| Env list | `BURSTCALC` pada `/container/envs` |
| Root-dir / path tar contoh | `usb1/burst-calc/root` / `usb1/burst-calc/burst-calc-1.0.0-arm64.tar` |
| Endpoint utama | `http://10.2.187.15:8081/` (lewat interface ZeroTier `zt1`) |
| Endpoint LAN contoh | `http://192.168.88.1:8081/` (hanya subnet admin) |
| Port | host `8081/tcp` → container `8080/tcp` |
| Network container | Bridge manual khusus; offline kecuali API-SSL `172.17.0.1:8729` |
| Volume / data server | Tidak ada pada 1.0.0 |
| Ukuran binary arm64 | 6.815.928 byte (6,50 MiB), batas 9 MiB |
| Batas tar arm64 | 10 MiB, disertai checksum SHA-256 |
| Budget runtime | `GOMEMLIMIT=12MiB`, `GOGC=50`; target RAM idle ≤ 16 MiB, CPU idle < 1% |
| Disk eksternal | Ruang bebas minimum 128 MiB; tidak membuat swap file |

Jalur utama tidak butuh registry atau DNS router saat deploy; tar ditransfer lewat WinBox/SCP/SFTP. YAML App RouterOS hanya **Lampiran A opsional** di `deploy/optional/routeros-app.yaml` dan tidak dijalankan bersamaan dengan container manual.

## Fitur

- **Hitung burst integer kbps** untuk unggah (`upload`) dan unduh (`download`):

  ```text
  burstKbps     = (maxKbps * burstRatioPct + 50) / 100
  thresholdKbps = (maxKbps * thresholdPct + 50) / 100
  limitAtKbps   = (maxKbps * limitAtPct + 50) / 100
  ```

  Contoh golden `5M/10M 10M/20M 3750k/7500k 8/8 8 2500k/5000k` (upload 5M, download 10M, rasio 200%, threshold 75%, limit-at 50%, burst-time 8s, priority 8). `rx` = upload, `tx` = download.

- **Format rate RouterOS:** `999 → 999k`, `1000 → 1M`, `7500 → 7500k`, `10000 → 10M`; rate utama dan burst memakai `NM` untuk kelipatan 1000, selain itu `Nk`; threshold dan limit-at selalu `Nk` (`5000 → 5000k`).

- **Semua snippet dari satu `CalcResult`:** rate-limit, profil PPP (plus secret), profil Hotspot (plus lease), Simple Queue, atribut RADIUS, dan static IP. `resultId` = SHA-256 JSON kanonik input.

- **Preset & journal lokal:** `localStorage` versioned (`burstcalc.presets.v1`, `burstcalc.journal.v1`, `burstcalc.settings.v1`); maksimum 100 preset (nama unik case-insensitive) dan 200 journal FIFO. Export/import backup JSON (schema version 1, maksimum 2 MiB). Data rusak/schema tak dikenal tidak ditimpa; UI menawarkan unduh data lama sebelum reset.

- **Apply update objek existing (opsional, default nonaktif):**
  - Hanya `/set` field yang diizinkan: PPP & Hotspot → `rate-limit`; Simple Queue → `max-limit`, `burst-limit`, `burst-threshold`, `burst-time`, `limit-at`, `priority`. Tidak pernah membuat atau menghapus objek.
  - Token admin Bearer (server hanya menyimpan hash SHA-256), lockout 5 kegagalan/menit → kunci 5 menit, token hanya di memori JS dan kedaluwarsa setelah 5 menit idle.
  - Modal diff wajib; profil `default` butuh checkbox konfirmasi tambahan.
  - Optimistic concurrency (nama, `.id`, nilai lama harus cocok), read-back verification, idempotensi `clientRequestId` (cache 128 entri, TTL 600 detik, payload beda → 409), restore nilai lama jika verifikasi gagal.

- **Keamanan HTTP:** CSP ketat tanpa inline script/style, `Cache-Control: no-store` untuk API, body maksimum 16384 byte (header juga 16384 byte), in-flight 32, rate limit per IP, `TRUSTED_CIDRS` sebagai lapis kedua, request ID, recovery panic, aset di-gzip saat startup.

## Endpoint

Base path default `/`. Semua route API berada di bawah `/api/v1`.

| Method & path | Fungsi |
| --- | --- |
| `GET /` | UI satu halaman (hash view `#/calc`, `#/presets`, `#/journal`, `#/apply`, `#/help`) |
| `GET /assets/app.css`, `/assets/app.js`, `/assets/icon.svg` | Aset embedded (gzip + ETag) |
| `GET /manifest.webmanifest`, `/favicon.ico` | Metadata home screen dan ikon |
| `GET /healthz`, `HEAD /healthz` | Liveness, `{"status":"ok","version":"1.0.0"}` |
| `GET /readyz` | Kesiapan, `{"status":"ready","applyEnabled":...}` |
| `GET /api/v1/meta` | Versi, status apply, default hitung |
| `POST /api/v1/calc` | Hitung `CalcResult` + semua snippet |
| `POST /api/v1/validate` | Validasi input tanpa journal |
| `POST /api/v1/snippet/render` | Render satu format snippet |
| `GET /api/v1/presets/defaults` | Preset bawaan server |
| `GET /api/v1/router/status` | Status koneksi RouterOS API (Bearer) |
| `GET /api/v1/router/ppp-profiles` | Daftar profil PPP existing (Bearer) |
| `GET /api/v1/router/hotspot-profiles` | Daftar profil Hotspot existing (Bearer) |
| `GET /api/v1/router/simple-queues` | Daftar Simple Queue non-dinamis (Bearer) |
| `POST /api/v1/router/apply/ppp-profile` | Update `rate-limit` profil PPP (Bearer) |
| `POST /api/v1/router/apply/hotspot-profile` | Update `rate-limit` profil Hotspot (Bearer) |
| `POST /api/v1/router/apply/simple-queue` | Update field burst Simple Queue (Bearer) |
| `POST /api/v1/router/restore` | Pulihkan nilai lama (Bearer) |

Rate limit per IP: `calc` 120/menit, `validate` 120/menit, daftar target/status 30/menit, apply/restore 10/menit, aset statis 300/menit. Header `Authorization: Bearer <token>` wajib untuk route router. Error memakai envelope `{"error":{"code","message","requestId","details"}}`.

Contoh:

```sh
curl -fsS -X POST -H 'Content-Type: application/json' \
  -d '{"profileName":"contoh-5m","upload":{"maxKbps":5000,"burstRatioPct":200},"download":{"maxKbps":10000,"burstRatioPct":200},"thresholdPct":75,"limitAtPct":50,"burstTimeSec":8,"priority":8}' \
  http://10.2.187.15:8081/api/v1/calc
```

## Konfigurasi environment

| Variabel | Default | Keterangan |
| --- | --- | --- |
| `APP_ENV` | `production` | Label environment di log |
| `APP_ADDR` | `:8080` | Alamat bind container |
| `APP_BASE_PATH` | `/` | Base path UI + API |
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error` (JSON ke stdout, waktu UTC) |
| `APPLY_ENABLED` | `false` | Harus tetap `false` pada deploy pertama; `true` adalah tahap 2 setelah verifikasi |
| `ADMIN_TOKEN_SHA256` | kosong (wajib) | Hash SHA-256 token admin (64 hex); nilai contoh `aaaa…` ditolak, divalidasi sejak start pertama |
| `ROUTEROS_API_HOST` | kosong (wajib) | IP literal router; pada jalur manual `172.17.0.1` (hostname ditolak) |
| `ROUTEROS_API_PORT` | `8729` | `8729` untuk TLS, `8728` hanya bila `ROUTEROS_API_TLS=false` |
| `ROUTEROS_API_TLS` | `true` | TLS + pinning SHA-256 certificate |
| `ROUTEROS_API_TLS_PIN_SHA256` | kosong (wajib saat TLS) | Fingerprint SHA-256 certificate API-SSL (64 hex, boleh dengan `:`) |
| `ROUTEROS_API_USER` | `burstcalc` (wajib) | User RouterOS API khusus, `address=172.17.0.2/32` |
| `ROUTEROS_API_PASSWORD` | kosong (wajib) | Minimal 24 karakter, tanpa awalan `ganti-`, tanpa `<`/`>` |
| `ROUTEROS_API_DIAL_TIMEOUT` | `3s` | Timeout dial |
| `ROUTEROS_API_TIMEOUT` | `5s` | Timeout satu panggilan API |
| `TRUSTED_CIDRS` | kosong (khusus smoke lokal) | Deploy RB5009 wajib diisi IP ZeroTier HP `/32` + subnet admin LAN; di luar daftar → 403 kecuali `/healthz` & `/readyz` |
| `MAX_BODY_BYTES` | `16384` | Batas body request; lebih besar → 413 |
| `GOMEMLIMIT`, `GOGC` | `12MiB`, `50` | Budget runtime; diatur di env list container |

Env `TZ` sengaja tidak ada: image `scratch` tidak membawa tzdata, log server memakai UTC, dan waktu UI/journal berasal dari jam browser. Server menolak start (exit code 2) bila konfigurasi tidak aman: hash token kosong/contoh/bukan 64 hex, password API < 24 karakter atau mengandung `ganti-`/`<>`, `ROUTEROS_API_USER` kosong, `ROUTEROS_API_HOST` kosong/bukan IP literal, port plain bukan 8728, atau pin TLS tidak valid. **Validasi secret berlaku juga saat `APPLY_ENABLED=false`** sehingga placeholder pada template env tidak pernah lolos. Pesan error tidak memuat nilai secret.

## Build dan test lokal

Prasyarat: Go 1.24+ (tanpa dependensi eksternal). Target `make` membutuhkan shell POSIX (`sh`, `make`, `curl`); di Windows gunakan Git Bash/WSL untuk `make`, atau jalankan perintah `go` langsung. Target Docker membutuhkan Docker Buildx/Podman.

```sh
go test ./... -count=1
go vet ./...
gofmt -l cmd internal

# Binary statis arm64
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath \
  -ldflags="-s -w -X main.version=1.0.0" -o bin/burst-calc-linux-arm64 ./cmd/burst-calc

# Jalankan lokal tanpa apply (env dummy valid; secret produksi tetap wajib untuk deploy)
make smoke
```

Target `Makefile`: `make test`, `make vet`, `make fmt-check`, `make lint`, `make build`, `make build-arm64`, `make size-check` (gate binary arm64 ≤ 9 MiB), `make smoke` (healthz, readyz, golden calc, aset gzip), `make docker-archive` (build image arm64, simpan `bin/burst-calc-1.0.0-arm64.tar` + `.sha256`), `make checksum`, `make tar-size-check` (gate tar ≤ 10 MiB), `make docker-build` (image dev amd64), `make ci`.

Docker healthcheck memakai exec form `/burst-calc healthcheck`, yang membaca `GET /healthz` di loopback berdasarkan `APP_ADDR` dan `APP_BASE_PATH` dengan timeout **2 detik**.

## Deploy manual tar dan update/rollback

Panduan lengkap ada di [`docs/operasi.md`](docs/operasi.md); script siap edit ada di `deploy/manual/`.

1. **Build artefak:** `make docker-archive VERSION=1.0.0` atau `docker buildx build --platform linux/arm64 --build-arg VERSION=1.0.0 --load -t burst-calc:1.0.0 .` lalu `docker save burst-calc:1.0.0 -o burst-calc-1.0.0-arm64.tar`. Pastikan format docker-archive 1 arsitektur `linux/arm64`, binary ≤ 9 MiB, tar ≤ 10 MiB, dan buat checksum SHA-256.
2. **Audit RouterOS:** pastikan subnet `172.17.0.0/24` kosong, `zt1` running `10.2.187.15/24`, IP HP dipin di ZeroTier Central, disk eksternal bebas ≥ 128 MiB, NTP aktif, dan API-SSL + certificate tersedia.
3. **Ganti placeholder lalu jalankan script satu kali:** `deploy/manual/01-network.rsc` (bridge/VETH), `deploy/manual/02-env-template.rsc` (env list `BURSTCALC`, isi secret asli; `APPLY_ENABLED=false`), user `burstcalc` + `/ip/service/set api-ssl address=172.17.0.2/32`, `deploy/manual/03-firewall.rsc` (DNAT eksplisit + filter), transfer tar ke `usb1/burst-calc/`, lalu `deploy/manual/04-container.rsc` (`/container/add file=...`).
4. **Mulai dan verifikasi tahap 1:** `/container/start burst-calc`; cek container `arch=arm64` running/healthy, `/healthz`, `/readyz`, golden calc dari HP via `http://10.2.187.15:8081/`, isolasi WAN/member ZeroTier lain, container tidak bisa keluar selain API-SSL, RAM idle ≤ 16 MiB, tidak ada swap file baru, dan restart router menghidupkan container.
5. **Aktifkan apply tahap 2:** setelah semua verifikasi tahap 1 lulus dan backup RouterOS dibuat, set env list `APPLY_ENABLED=true` lalu `/container/restart burst-calc`. Uji apply pertama hanya ke target non-produksi; jika gagal, kembalikan `false` dan restart.

**Update:** upload tar versi baru tanpa menghapus tar lama, backup konfigurasi RouterOS dan export preset/journal browser, `/container/stop burst-calc`, `/container/remove burst-calc`, lalu `/container/add` dengan parameter sama persis hanya `file=` tar baru berubah, tunggu ekstraksi, start, dan ulangi verifikasi tahap 1. VETH, bridge, env list, DNAT, dan firewall tidak diubah.

**Rollback:** urutan sama memakai tar versi sebelumnya. Jika `add` tar baru gagal, jangan ubah env/firewall; add kembali tar lama, start, dan verifikasi. Simpan minimum 2 tar terakhir di router dan semua tar rilis di PC minimum 180 hari lengkap dengan checksum SHA-256. Preset/journal aman karena ada di browser.

Detail rotasi token admin, rotasi password API, rotasi certificate/pin, backup, logging, dan troubleshooting ada di [`docs/operasi.md`](docs/operasi.md). Batas kepercayaan dan residual risk ada di [`docs/keamanan.md`](docs/keamanan.md).

### Lampiran A: YAML App opsional

`deploy/optional/routeros-app.yaml` adalah jalur alternatif yang terpisah dan **tidak boleh dijalankan bersamaan** dengan container manual. Jalur App membutuhkan image di registry (contoh `ghcr.io/rnet/burst-calc:1.0.0`), DNS + akses registry di router, membuat swap file sekitar 1 GiB saat App pertama enable (butuh ruang bebas minimum 1,25 GiB), dan properti `network=internal`, `use-https=no`, `auto-update=no`. `ROUTEROS_API_HOST`, `address` user API, dan rule firewall wajib disesuaikan dari output network App setelah App dibuat. Workflow `.github/workflows/optional-ghcr.yml` hanya `workflow_dispatch` manual untuk mendorong image multi-arch ke GHCR; bukan bagian gate rilis utama.

## CI/CD

`.github/workflows/ci.yml` berjalan pada PR, push `main`, dan tag `v*`:

- `test` (semua trigger): `gofmt -l`, `go vet`, `go test ./... -count=1`, Staticcheck, build binary `linux/amd64`.
- `binary-size` (non-PR): build binary `linux/arm64`, gate ukuran ≤ 9 MiB, laporan ukuran.
- `tar-size` (non-PR): build image `linux/arm64` via Buildx/QEMU, `docker save` ke `burst-calc-<versi>-arm64.tar` format docker-archive, cek `manifest.json`, gate ukuran tar ≤ 10 MiB, buat checksum SHA-256.
- `smoke` (push): build image `linux/amd64`, jalankan container `burst-calc` dengan env dummy valid, `/healthz` harus menjawab dalam 5 detik, `/readyz`, `/api/v1/calc` golden, dan aset gzip.
- `security`: `govulncheck`, Trivy filesystem/konfigurasi, dan Trivy image; gagal pada temuan `CRITICAL`/`HIGH`.
- `release` (tag `v*`): setelah semua gate lulus, mengunduh tar + checksum, memverifikasi checksum, membuat SBOM SPDX JSON (Syft) dari tar arm64, dan mempublikasikan artefak rilis berisi tar, checksum, dan SBOM.
- Publikasi GHCR **tidak wajib** dan tidak menjadi gate rilis jalur utama. Workflow opsional `.github/workflows/optional-ghcr.yml` hanya dijalankan manual untuk kebutuhan Lampiran A.

## Struktur repo

```text
cmd/burst-calc/             entrypoint server + subcommand healthcheck
internal/calc/              model, validasi, kalkulator integer, format/parse rate
internal/render/            rate-limit, PPP, Hotspot, Simple Queue, RADIUS, Static IP
internal/routeros/          sentence API, client (login modern/legacy, TLS pin), provider
internal/service/           calc/validate, target cache 10s, apply/restore, idempotensi
internal/httpapi/           handler JSON, middleware, auth/lockout, rate limit, error
internal/app/               config env, wiring route, HTTP server, graceful shutdown
web/                        index.html, app.css, app.js, manifest, icon (di-embed)
deploy/manual/              01-network.rsc, 02-env-template.rsc, 03-firewall.rsc, 04-container.rsc
deploy/optional/            routeros-app.yaml (Lampiran A opsional)
docs/operasi.md             deploy manual, update/rollback, rotasi secret, troubleshooting
docs/keamanan.md            batas trust, kontrol, residual risk, status verifikasi
.github/workflows/          ci.yml (jalur utama), optional-ghcr.yml (Lampiran A)
Dockerfile, Makefile, go.mod, .dockerignore, .gitignore
Rencana-Pengembangan-BurstCalc-Revisi-Manual-Tar.md   rencana + checklist revisi 1.1
Rencana Pengembangan BurstCalc.md                     rencana lama (arsip)
Changelog.md
```

## Status verifikasi

Semua pengujian lokal lulus: `go test ./... -count=1`, `go vet ./...`, `gofmt -l cmd internal`, build binary `linux/arm64` 6.815.928 byte (6,50 MiB ≤ 9 MiB), smoke lokal (`/healthz`, `/readyz` apply nonaktif, golden calc, aset gzip), serta pengujian browser UI yang sudah dilakukan (hitung, preset, journal, backup/import, apply/restore/`verify_failed`, target `default`, lockout token, banner offline). Checklist lokal dan item `(infra)` dicatat jujur di `Rencana-Pengembangan-BurstCalc-Revisi-Manual-Tar.md`. Yang belum dapat diverifikasi di mesin pengembangan (tidak ada Docker/RB5009/ZeroTier nyata): build/import tar arm64, deploy container di RB5009, akses HP via ZeroTier, isolasi firewall/WAN, ukuran tar di CI, SBOM/Trivy/govulncheck CI, `swap-max=0`, update/rollback tar, serta pengukuran RAM/CPU idle. Lihat [`Changelog.md`](Changelog.md).
