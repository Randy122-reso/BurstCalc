# Keamanan BurstCalc 1.0.0 — Deploy Manual Tar

Dokumen ini menjelaskan batas kepercayaan (trust boundary), kontrol keamanan yang benar-benar ada di kode BurstCalc 1.0.0, residual risk yang tidak bisa ditutup oleh aplikasi, serta pemisahan antara kontrol yang sudah teruji lokal dan kontrol yang bergantung pada infra nyata (RB5009, ZeroTier, Docker, RouterOS API).

## 1. Prinsip dan batas kepercayaan

BurstCalc berjalan sebagai satu container manual `burst-calc` dari tar docker-archive arm64, dengan runtime `scratch` tanpa shell, tanpa volume, tanpa database, dan user `65534:65534`. Container terhubung ke bridge khusus `bridge-burst-calc` lewat VETH `veth-burst-calc`; container hanya mendengarkan port `8080` dan **offline** kecuali koneksi baru ke API-SSL router di `172.17.0.1:8729`. Tidak ada masquerade keluar untuk subnet container dan tidak ada jalur publik langsung ke BurstCalc.

```text
HP di jaringan seluler
   │  (1) ZeroTier tunnel, IP HP dipin di ZeroTier Central
   ▼
RB5009: interface zt1 (10.2.187.15/24) + DNAT eksplisit dst-address=10.2.187.15
   │  (2) hanya src-address IP HP -> DNAT 8081 ke 172.17.0.2:8080
   ▼
Container burst-calc (scratch, user 65534:65534, proses /burst-calc)
   │  (3) API-SSL 172.17.0.1:8729 TLS + pinning SHA-256
   │      (plain 8728 hanya dengan keputusan tertulis, subnet container saja)
   ▼
RouterOS API user `burstcalc` (policy read,write,api, address=172.17.0.2/32)
```

Asumsi kepercayaan:

- **Firewall RouterOS adalah ingress utama.** ZeroTier Central memastikan hanya perangkat HP admin yang tergabung; firewall RouterOS wajib membatasi DNAT dan forward ke port `8081` hanya dari IP ZeroTier HP yang dipin dan tujuan `dst-address=10.2.187.15`. Port `8081` tidak pernah dibuka dari WAN.
- **Subnet `172.17.0.0/24` kosong dan khusus container.** Bridge/VETH manual mengisolasi container dari LAN dan WAN. Container hanya boleh membuka koneksi baru ke API-SSL router `172.17.0.1:8729`; koneksi baru lain ke router, LAN, ZeroTier, dan WAN ditolak.
- **Browser HP adalah perangkat tepercaya milik admin.** Preset, journal, dan pengaturan disimpan di `localStorage` origin `http://10.2.187.15:8081/`; siapa pun yang memegang browser dan origin tersebut dapat membaca data tersebut (tetapi data itu tidak pernah berisi token admin atau password API).
- **Env list `BURSTCALC` dan export konfigurasi RouterOS adalah file privat.** Secret asli hanya ada di env list router dan memori server; export `/export` yang memuat env list tidak boleh dibagikan atau di-commit. Repo, template `.rsc`, YAML opsional, dokumentasi, dan log tidak memuat secret asli.
- **Waktu server memakai UTC.** Image `scratch` tidak membawa tzdata dan tidak memakai env `TZ`; waktu yang ditampilkan UI/journal berasal dari jam browser dan ditandai waktu lokal.

## 2. Autentikasi dan otorisasi apply

| Kontrol | Implementasi | Lokasi |
| --- | --- | --- |
| Token admin tidak disimpan di server | Server hanya menerima `ADMIN_TOKEN_SHA256` (hex 64 karakter). Token asli dikirim browser sebagai `Authorization: Bearer <token>`. | `internal/app/config.go`, `internal/service/apply_service.go` |
| Perbandingan constant-time | SHA-256 token dibandingkan dengan `subtle.ConstantTimeCompare`; token tidak pernah ditulis ke log atau response. | `internal/service/apply_service.go` |
| Validasi secret sejak start pertama | Server menolak start bila `ADMIN_TOKEN_SHA256` kosong/contoh `aaaa…`/bukan 64 hex, password API `< 24` karakter atau mengandung `ganti-`, `ROUTEROS_API_USER` kosong, `ROUTEROS_API_HOST` kosong/bukan IP literal, atau pin TLS tidak valid. Validasi berlaku juga saat `APPLY_ENABLED=false`. | `internal/app/config.go` |
| Token tidak persisten di browser | Token hanya ada di variabel memori JavaScript; dihapus setelah 5 menit idle, tidak ditulis ke `localStorage`, journal, preset, atau export. | `web/app.js` |
| Lockout brute force | 5 kegagalan token per IP dalam jendela 1 menit; kegagalan ke-6 mengembalikan HTTP 429 `token_locked` dan mengunci apply dari IP tersebut selama 5 menit. | `internal/httpapi/auth.go`, `internal/httpapi/middleware.go` |
| Tanpa cookie/sesi | Tidak ada cookie, sesi, atau CSRF token; apply wajib header `Authorization`, sehingga CSRF dari origin lain tidak membawa kredensial. | `internal/httpapi/handlers.go` |
| Tanpa CORS | Tidak ada header `Access-Control-Allow-*`; API hanya same-origin. | `internal/httpapi/middleware.go` |
| Default aman | `APPLY_ENABLED=false` secara default; semua route target/apply/restore mengembalikan HTTP 503 `apply_disabled` sebelum auth. Tahap 2 hanya diaktifkan setelah verifikasi deploy tahap 1 lulus. | `internal/app/config.go`, `internal/httpapi/middleware.go` |
| Batas laju | Route target/status 30 req/menit/IP, apply/restore 10 req/menit/IP, calc/validate 120 req/menit/IP, aset statis 300 req/menit/IP. | `internal/httpapi/middleware.go` |

Catatan: `APPLY_ENABLED=false` tidak menghapus kemampuan hitung/snippet; hanya menutup route target, apply, dan restore.

## 3. Integritas apply (optimistic concurrency, read-back, restore)

- **Hanya update objek existing.** Provider `ppp`, `hotspot`, dan `queue` hanya memanggil `/set` pada target dengan `.id` yang sudah ada. Tidak ada `/add` dan tidak ada `/remove`; target yang hilang → `target_not_found` (404), bukan pembuatan objek.
- **Field whitelist.** PPP dan Hotspot hanya mengubah `rate-limit`. Simple Queue hanya mengubah 6 field: `max-limit`, `burst-limit`, `burst-threshold`, `burst-time`, `limit-at`, `priority`. Field lain (termasuk komentar, target, parent, dan nama) tidak dikirim.
- **Target matching.** Sebelum `/set`, provider membaca ulang target dan memverifikasi nama, `.id`, dan nilai lama yang diharapkan. Nama/`.id` tidak cocok → `target_mismatch` (409); nilai lama berbeda → `stale_target` (409) tanpa sentence `/set`. Target dinamis ditolak (`target_dynamic`, 409).
- **Read-back verification.** Setelah `/set`, provider membaca ulang target dan membandingkan nilainya persis dengan nilai yang di-set. Bila berbeda → `verify_failed` (502), dan UI menawarkan **restore nilai lama**. Timeout setelah `/set` diverifikasi dengan read-back; hanya sukses bila nilai baru terbukti terpasang.
- **Idempotensi.** `clientRequestId` dari browser (UUID) disimpan di cache memori maksimum 128 entri, TTL 600 detik. Request ID sama dengan payload sama mengembalikan hasil cache (`replayed:true`) tanpa memanggil RouterOS lagi. Request ID sama dengan hash payload berbeda → HTTP 409 `idempotency_conflict`. Kegagalan tidak di-cache.
- **Serialisasi apply.** Semaphore apply concurrency 1 dengan antrean tunggu maksimum 2 detik; request berlebih → HTTP 429 `apply_busy`, sehingga dua apply tidak saling menimpa. Request in-flight di atas 32 → HTTP 503 `server_busy`.
- **Restore.** Restore memakai optimistic concurrency yang sama (nama, `.id`, nilai saat ini harus cocok) dan read-back. Restore hanya ke nilai lama yang tercatat di journal browser.
- **Audit lokal.** Journal browser mencatat target kind/nama, nilai lama, nilai baru, status verifikasi, dan request ID (maksimum 200 entri FIFO).

## 4. Keamanan transport dan kredensial RouterOS API

- `ROUTEROS_API_HOST` wajib IP literal (bukan hostname) untuk mencegah SSRF/hostname confusion. Pada jalur manual nilainya deterministik `172.17.0.1`, yaitu IP router pada bridge `bridge-burst-calc`.
- `ROUTEROS_API_TLS=true` (default) memakai port `8729` dan mewajibkan `ROUTEROS_API_TLS_PIN_SHA256` (SHA-256 certificate, 64 hex, boleh dengan `:`). Client memverifikasi fingerprint certificate yang dipresentasikan server terhadap pin tersebut; fingerprint berbeda → error TLS pin, koneksi ditolak. Ini melindungi dari MITM aktif di jaringan lokal sekalipun sertifikat tidak dipercaya CA manapun.
- `ROUTEROS_API_TLS=false` hanya diizinkan dengan port `8728`, wajib eksplisit, dan setiap start menulis log `WARN`. Ditujukan hanya untuk subnet container manual `bridge-burst-calc` (bukan network App), dan sebaiknya hanya dengan keputusan tertulis sementara.
- Login RouterOS API mendukung metode modern (`/login` dengan nama+password) dan fallback legacy MD5 challenge-response. Password tidak pernah ditulis ke log, error, response API, journal, atau export.
- Password API minimal 24 karakter dan tidak boleh memakai placeholder `ganti-...` atau karakter `<`/`>`; pelanggaran membuat server gagal start.
- Timeout dial default 3 detik dan timeout panggilan API default 5 detik; koneksi dibuka per panggilan dan ditutup setelahnya.
- User RouterOS khusus `burstcalc` memakai policy `read,write,api` dengan `address=172.17.0.2/32`, hanya satu alamat container. Ini mengurangi dampak bila kredensial API bocor.
- Service API-SSL dibatasi `address=172.17.0.2/32` dan certificate yang dipin; rule firewall input hanya mengizinkan container ke `172.17.0.1:8729`.

## 5. Keamanan HTTP dan browser

- **Security headers** pada semua response: CSP ketat (`default-src 'none'`, script/style/img/font/connect hanya `'self'`, `frame-ancestors 'none'`, `base-uri 'none'`, `form-action 'none'`), `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer`, `X-Frame-Options: DENY`, `Permissions-Policy` minimal. Tidak ada CDN, font eksternal, inline script, atau inline style; UI sepenuhnya embedded dan CSP-compatible.
- **Request ID** 24 karakter hex dibuat server untuk setiap request, dikembalikan di header `X-Request-Id` dan body error (`requestId`), sehingga log bisa dikorelasikan tanpa memuat data sensitif.
- **Batas body dan header.** Body request maksimum `MAX_BODY_BYTES` (default 16384 byte) dan header maksimum 16384 byte (`MaxHeaderBytes`). Body lebih besar → HTTP 413 `payload_too_large`.
- **In-flight dan recovery.** Maksimum 32 request bersamaan; middleware recovery menangkap panic dan mengembalikan HTTP 500 JSON tanpa stack trace ke client.
- **Cache-Control.** Response API memakai `Cache-Control: no-store`. Aset statis memakai ETag/304, digzip saat startup, dan disajikan dengan `Content-Encoding: gzip` bila browser mendukung.
- **Trust CIDR lapis kedua.** `TRUSTED_CIDRS` wajib diisi IP ZeroTier HP `/32` dan subnet admin LAN pada deploy RB5009. Request dari IP di luar daftar ditolak HTTP 403 `ip_not_allowed`, kecuali `/healthz` dan `/readyz`. Nilai kosong hanya boleh untuk smoke test lokal di PC dan server menulis log `WARN` saat start; jangan mengosongkannya di RB5009.
- **Validasi input ketat.** Semua field numerik divalidasi rentangnya di server (HTTP 422 dengan detail per field). Nama profil, username, dan nama preset memakai whitelist karakter; quote, spasi, newline, dan karakter kontrol ditolak, sehingga snippet `.rsc` dan RADIUS tidak bisa disisipi perintah.
- **Optimalisasi localStorage.** Schema version wajib 1; data dengan schema tidak dikenal atau korup tidak ditimpa, UI menawarkan unduh data lama sebelum reset. Import backup memvalidasi schema, jumlah entri (preset ≤ 100, journal ≤ 200), keunikan nama preset case-insensitive, dan rentang input sebelum menulis. Ukuran file import dibatasi 2 MiB di browser.
- **Rate format dan konsistensi hasil.** `resultId` adalah SHA-256 JSON kanonik input; snippet selalu dirender server dari satu `CalcResult`, bukan dirakit ulang di browser.

## 6. Container dan supply chain

- **Runtime `scratch`:** image akhir hanya berisi binary `/burst-calc`. Tidak ada shell, package manager, curl, atau file sistem tambahan. Tidak ada volume dan tidak ada mount.
- **User non-root:** `USER 65534:65534` pada Dockerfile. Proses tidak membutuhkan volume atau filesystem writable.
- **Healthcheck tanpa shell:** Dockerfile memakai exec form `HEALTHCHECK ... CMD ["/burst-calc", "healthcheck"]`; RouterOS memakai `healthcheck-cmd="CMD,/burst-calc,healthcheck"`. Subcommand membaca `GET /healthz` di loopback berdasarkan `APP_ADDR`/`APP_BASE_PATH` dengan timeout 2 detik.
- **Tanpa dependensi eksternal Go:** `go.mod` hanya berisi `module` dan `go 1.24`; tidak ada `require`. `CGO_ENABLED=0`, binary statis, `-trimpath`, `-ldflags="-s -w -X main.version=1.0.0"`. Tidak ada import `time/tzdata` atau env `TZ`.
- **Nama resmi dan artefak:** image lokal `burst-calc:1.0.0`, artefak `burst-calc-1.0.0-arm64.tar` (docker-archive 1 arsitektur), container `burst-calc`, proses `/burst-calc`, VETH `veth-burst-calc`, bridge `bridge-burst-calc`, env list `BURSTCALC`.
- **Supply chain:** tar deploy dibangun dari source di repo dan dibatasi ukuran binary arm64 ≤ 9 MiB serta tar arm64 ≤ 10 MiB; checksum SHA-256 disimpan bersama tar. CI utama tidak bergantung pada registry dan tidak mewajibkan publikasi GHCR.
- **CI/CD (`.github/workflows/ci.yml`):** PR menjalankan test, vet, staticcheck, build `linux/amd64`; push `main` menambah build arm64 + gate binary ≤ 9 MiB, tar arm64 + checksum + gate ≤ 10 MiB, smoke container amd64 (`/healthz` dalam 5 detik, golden calc, aset gzip), `govulncheck`, dan Trivy; tag `v*` mempublikasikan artefak rilis berisi tar, checksum, dan SBOM SPDX JSON. Workflow `.github/workflows/optional-ghcr.yml` hanya `workflow_dispatch` untuk Lampiran A (YAML App opsional), bukan gate rilis utama.

## 7. Residual risk dan batas yang tidak ditutup aplikasi

| Residual risk | Alasan | Mitigasi / kompensasi |
| --- | --- | --- |
| Policy `write` RouterOS tidak bisa dibatasi per menu | RouterOS API tidak menyediakan granularitas tulis per menu untuk user API | User khusus `burstcalc` dengan `address=172.17.0.2/32`; service API-SSL dibatasi; kode provider hanya mengirim `/set` ke path/field whitelist; token admin, lockout, `APPLY_ENABLED=false` sampai verifikasi; review log RouterOS |
| Firewall RouterOS salah konfigurasi | App tidak bisa memverifikasi aturan firewall atau ZeroTier Central | Script DNAT/firewall eksplisit; checklist audit dan verifikasi deploy; `TRUSTED_CIDRS` wajib IP HP `/32` + subnet admin; uji dari WAN dan member ZeroTier lain |
| ZeroTier Central atau perangkat HP disusupi | Kontrol di luar aplikasi | Pin IP HP; `src-address` DNAT/forward hanya IP itu; token admin hanya di memori; lockout; rotasi token/password API berkala |
| `localStorage` dapat dibaca skrip same-origin atau pengguna lain di perangkat yang sama | Data memang disimpan di browser | Tidak ada secret yang disimpan di `localStorage`; journal hanya berisi nama target/rate dan request ID; gunakan perangkat admin yang terkunci |
| Token admin dikirim lewat HTTP di dalam tunnel ZeroTier | Tidak ada terminasi HTTPS di container versi 1.0.0 | Tunnel ZeroTier terenkripsi end-to-end antar anggota network; akses dibatasi IP HP dan subnet admin; jangan buka port 8081 ke WAN/LAN luas |
| File export konfigurasi RouterOS memuat env list rahasia | `/export` dapat memuat `ADMIN_TOKEN_SHA256` dan `ROUTEROS_API_PASSWORD` | Simpan export sebagai file privat terenkripsi, jangan commit/upload; batasi akses admin router; rotasi secret jika bocor |
| Salah edit env list atau lupa kembali ke TLS | Operator memakai CLI RouterOS langsung | Ikuti prosedur rotasi di `docs/operasi.md`; verifikasi `/readyz` dan `/api/v1/router/status`; log peringatan saat plain TLS nonaktif; backup sebelum perubahan |
| Memori / CPU / swap belum diukur di RB5009 nyata | Tidak ada hardware/RB5009 di mesin pengembangan | Budget `GOMEMLIMIT=12MiB`, `GOGC=50`, `memory-high=24M`, `memory-max=32M`, `swap-max=0`; langkah pengukuran di dokumentasi operasi; ukuran binary arm64 sudah diuji lokal |
| Tar dan container belum diuji di Docker/RB5009 nyata | Docker, git, dan RB5009 tidak tersedia di mesin pengembangan | Script deploy manual, Dockerfile, Makefile, dan CI disiapkan; item checklist terkait ditandai `(infra)` sampai dijalankan di environment ber-Docker/RB5009 |
| Time drift / waktu journal | Log server UTC dan journal memakai jam browser | Aktifkan NTP di RB5009 dan perangkat admin; journal ditandai waktu lokal; selisih waktu diverifikasi saat audit |
| Swap file dari App lain jika pernah dipakai | RouterOS App membuat swap file global saat App pertama enable | Jalur manual tidak membuat swap; container memakai `swap-max=0` bila diterima RouterOS; verifikasi `/disk/print` dan `/file/print where name~"swap"` |

## 8. Status verifikasi

**Sudah diverifikasi lokal (otomatis dan/atau browser):**

- Apply tanpa token → 401; token salah 6 kali dalam 1 menit → lock 5 menit (`token_locked` / 429) dan pulih setelah jendela berakhir.
- Body > 16384 byte → 413 (`payload_too_large`); `TRUSTED_CIDRS` menolak 403 `ip_not_allowed` kecuali health/ready.
- Rate limit per IP pada calc, target, apply, restore, dan aset statis; in-flight 32; recovery panic.
- Idempotensi `clientRequestId`: replay mengembalikan cache, payload berbeda → 409, TTL dan kapasitas cache teruji.
- Provider hanya mengirim field whitelist; stale value → 409 tanpa `/set`; timeout setelah set diverifikasi read-back; read-back mismatch → `verify_failed` dan restore berhasil.
- TLS fingerprint pinning: fingerprint berbeda ditolak; login modern dan legacy; error tidak membocorkan password.
- UI: token tidak masuk `localStorage`; modal diff wajib, checkbox tambahan untuk target `default`, restore ditawarkan dan berhasil saat `verify_failed`.
- Konfigurasi: secret dan koneksi API divalidasi juga saat `APPLY_ENABLED=false`; hostname ditolak; default `APPLY_ENABLED=false`; healthcheck memakai timeout 2 detik; smoke lokal `/healthz`, `/readyz`, golden calc, dan aset gzip.
- Binary arm64 statis ≤ 9 MiB (6.815.928 byte atau 6,50 MiB setelah tzdata dihapus).

**Belum bisa diverifikasi di mesin ini (ditandai `(infra)` di checklist revisi):**

- Build/import tar docker-archive arm64 di Docker, ukuran tar ≤ 10 MiB, checksum di CI, dan SBOM/Trivy/govulncheck di CI nyata.
- Deploy container manual `burst-calc` di RB5009, healthcheck exec form/`healthcheck-cmd`, akses dari HP via ZeroTier, isolasi firewall WAN/member ZeroTier lain, aturan keluar container, dan `restart-policy=on-failure`.
- `swap-max=0` diterima RouterOS 7.24, update tar dan rollback tar pada versi uji, serta pengukuran RAM/CPU idle di RB5009.
