# 🧾 BurstCalc: Rencana Pengembangan

> **Tagline:** *Hitung burst sekali, pakai di semua profil.*
>
> **Sub-tagline (README):** *Kalkulator rasio burst MikroTik 1 binary Go dengan UI vanilla, dideploy sebagai container manual `file=image.tar` di RB5009, diakses privat dari HP lewat ZeroTier.*
>
> **Naming resmi:**
> - **Repo:** `burst-calc`
> - **Image lokal:** `burst-calc:1.0.0`
> - **Artefak deploy:** `burst-calc-1.0.0-arm64.tar` (docker-archive, 1 arsitektur)
> - **Container:** `burst-calc`
> - **VETH / bridge / env list:** `veth-burst-calc` / `bridge-burst-calc` / `BURSTCALC`
> - **Subnet container:** `172.17.0.0/24`, router `172.17.0.1`, container `172.17.0.2`
> - **Proses:** `/burst-calc`
> - **Path data server:** tidak ada pada versi 1.0.0
> - **Volume:** tidak ada pada versi 1.0.0
> - **Endpoint utama:** `http://10.2.187.15:8081/`
> - **Tagline:** Hitung burst sekali, pakai di semua profil.
>
> **Asumsi:** BurstCalc berjalan di RB5009UG yang sama dengan interface ZeroTier `zt1` beralamat `10.2.187.15/24`, dan akses WebFig dari HP lewat ZeroTier sudah terbukti. Deploy utama adalah container manual dari `burst-calc-1.0.0-arm64.tar`; YAML App hanya lampiran opsional dan tidak dijalankan bersamaan dengan container manual. Apply versi 1.0.0 hanya meng-update profil atau queue yang sudah ada, tidak membuat dan tidak menghapus objek RouterOS. Secret dipasang manual lewat `/container/envs` list `BURSTCALC`; export konfigurasi RouterOS yang memuat env list itu diperlakukan sebagai file privat. IP ZeroTier HP dipin di ZeroTier Central; contoh `10.2.187.20` pada dokumen ini adalah contoh penulisan rule dan diganti IP aktual saat deploy. Contoh disk eksternal ditulis `usb1`, contoh IP LAN router `192.168.88.1`, dan contoh subnet admin `192.168.88.0/24`; ketiganya diganti nilai aktual hasil audit sebelum script dijalankan. RouterOS target adalah 7.24 dengan package `container` dan `zerotier` aktif.

> **Revisi 1.1, koreksi dari rencana sebelumnya:**
> - Deploy utama diganti dari YAML App plus registry menjadi container manual `file=image.tar`; fitur BurstCalc tidak berubah, yang berubah hanya lapisan pengelolaan deploy.
> - Kontrak disk App 256 MiB dihapus. Jalur manual tidak membuat swap file 1 GiB dan hanya butuh ruang bebas minimum 128 MiB di disk eksternal.
> - DNAT tidak lagi mengandalkan sistem App. Rule DNAT ditulis eksplisit dengan `dst-address=10.2.187.15` dan `src-address` IP ZeroTier HP.
> - API host tidak lagi ditebak dari subnet App. Gateway bridge manual `172.17.0.1` adalah alamat API yang deterministik.
> - Container dibuat offline: tidak ada masquerade keluar, container hanya boleh membuka koneksi baru ke API-SSL router `172.17.0.1:8729`.
> - `APPLY_ENABLED=false` menjadi default deploy pertama. Apply diaktifkan sebagai tahap 2 setelah checklist verifikasi lulus.
> - `TRUSTED_CIDRS` diisi IP HP dan subnet admin sebagai lapis kedua setelah firewall, bukan dikosongkan.
> - User API dibatasi `address=172.17.0.2/32`, bukan 1 subnet.
> - Dockerfile ditambah `HEALTHCHECK` exec form dan `ARG VERSION`; env `TZ` dihapus karena image `scratch` tidak membawa tzdata.
> - Artefak rilis adalah tar arm64 plus checksum SHA-256. Publish ke GHCR menjadi opsional di lampiran, bukan syarat Definition of Done.

Dokumen ini adalah sintesis domain PPPoE rumahan dan Hotspot menjadi satu perencanaan terpadu bernama BurstCalc. Keduanya memakai model hitung yang sama, menghasilkan `rate-limit` yang sama, lalu dibedakan hanya pada renderer snippet dan provider apply.

## 1. Analisis Sintesis Domain

### 1.1 Kesamaan (common ground)

| Aspek | Domain A: PPPoE | Domain B: Hotspot | Keputusan BurstCalc |
| --- | --- | --- | --- |
| Input paket | Upload dan download pelanggan | Upload dan download pengguna | Input terpisah per arah, satuan internal kbps |
| Arah output | `rx` adalah upload, `tx` adalah download | `rx` adalah upload, `tx` adalah download | Output selalu upload lalu download |
| Burst | `burst-limit`, `burst-threshold`, `burst-time` | Sama | Satu rumus untuk kedua domain |
| Jaminan minimum | `rate-min` pada string profil | `rate-min` pada string profil | Diturunkan dari rasio `limit-at` |
| Prioritas | 1 sampai 8, 1 tertinggi | 1 sampai 8, 1 tertinggi | Default 8 |
| Hasil utama | String `rate-limit` profil PPP | String `rate-limit` profil Hotspot | Satu `CalcResult` menjadi sumber semua output |
| Apply | Update profil PPP existing | Update profil Hotspot existing | Provider berbeda, kontrak apply sama |

Format `rate-limit` RouterOS memang dibaca dari sudut pandang router, sehingga `rx` adalah upload pengguna dan `tx` adalah download pengguna.

### 1.2 Perbedaan yang perlu dijembatani

| Aspek | Domain A: PPPoE | Domain B: Hotspot | Keputusan BurstCalc |
| --- | --- | --- | --- |
| Lokasi profil | `/ppp/profile` | `/ip/hotspot/user/profile` | Provider apply terpisah |
| Identitas target | Nama profil PPP | Nama profil Hotspot | Target dipilih dari daftar API, bukan diketik bebas saat apply |
| IP statis | `remote-address` pada PPP secret | DHCP lease statis berbasis MAC | Snippet terpisah, tidak di-apply otomatis |
| RADIUS | Atribut `Mikrotik-Rate-Limit` | Atribut `Mikrotik-Rate-Limit` | Snippet saja, BurstCalc bukan RADIUS server |
| Queue dinamis | Dibuat RouterOS saat user login | Dibuat RouterOS saat user login | BurstCalc tidak mengelola queue dinamis |
| Simple Queue manual | Target IP atau subnet | Target IP atau subnet | Provider ketiga untuk queue existing |
| Risiko salah target | Semua user pada profil ikut berubah | Semua user pada profil ikut berubah | Modal konfirmasi wajib menampilkan nama target dan diff |

### 1.3 Strategi unifikasi

1. Satu model `CalcInput` dan satu model `CalcResult` untuk PPPoE, Hotspot, Simple Queue, RADIUS, dan IP statis.
2. Semua nilai rate disimpan sebagai integer kbps dengan satuan desimal, `1M = 1000k`.
3. Renderer snippet tidak menghitung ulang; renderer hanya memformat `CalcResult`.
4. Provider apply tidak menerima string bebas dari browser; provider menerima `CalcResult` hasil hitung ulang di server.
5. Perbedaan domain diisolasi pada renderer dan provider, bukan pada rumus.
6. Akses remote tidak dibangun ke dalam app; akses privat disediakan ZeroTier dan firewall RouterOS.

## 2. Identitas & Naming (resmi)

| Item | Nilai |
| --- | --- |
| Nama proyek | BurstCalc |
| Repo | `burst-calc` |
| Image lokal | `burst-calc:1.0.0` |
| Artefak deploy | `burst-calc-1.0.0-arm64.tar`, docker-archive 1 arsitektur |
| Arsitektur image | `linux/arm64` wajib untuk RB5009, `linux/amd64` hanya untuk development dan CI |
| Nama container | `burst-calc` |
| VETH | `veth-burst-calc`, alamat `172.17.0.2/24`, gateway `172.17.0.1` |
| Bridge container | `bridge-burst-calc`, alamat router `172.17.0.1/24` |
| Env list | `BURSTCALC` pada `/container/envs` |
| Root-dir contoh | `usb1/burst-calc/root` |
| Path tar contoh | `usb1/burst-calc/burst-calc-1.0.0-arm64.tar` |
| Proses | `/burst-calc` |
| Port container | `8080/tcp` |
| Port host RouterOS | `8081/tcp` |
| Endpoint ZeroTier | `http://10.2.187.15:8081/` |
| Endpoint LAN contoh | `http://192.168.88.1:8081/` |
| Network container | Bridge manual khusus, container offline kecuali API-SSL router |
| Interface ZeroTier | `zt1` |
| Path data server | Tidak ada |
| Volume | Tidak ada |
| Healthcheck | `GET /healthz` dan subcommand `/burst-calc healthcheck` |
| Readiness | `GET /readyz` |
| Penyimpanan browser | `burstcalc.presets.v1`, `burstcalc.journal.v1`, `burstcalc.settings.v1` |
| Batas tar deploy | Maksimum 10 MiB untuk tar arm64 |
| Batas RAM idle | Maksimum 16 MiB |
| Batas CPU idle | Di bawah 1 persen |

## 3. Ruang Lingkup

### In scope

- Kalkulator burst PPPoE rumahan dan Hotspot dengan input upload dan download terpisah.
- Preset bawaan 5M/10M, 10M/20M, 15M/30M, dan 25M/50M dalam format upload/download.
- Preset pengguna dan journal hasil hitung di `localStorage` browser.
- Output string `rate-limit`.
- Snippet profil PPP, profil Hotspot, Simple Queue, RADIUS, PPP secret IP statis, dan DHCP lease statis.
- Salin snippet ke clipboard dan unduh snippet sebagai file `.rsc` atau `.txt` dari browser.
- Apply opsional lewat RouterOS API untuk meng-update profil PPP existing.
- Apply opsional lewat RouterOS API untuk meng-update profil Hotspot existing.
- Apply opsional lewat RouterOS API untuk meng-update Simple Queue existing.
- Read-back verification setelah apply dan tombol pulihkan nilai sebelumnya.
- UI mobile-first untuk browser HP, tanpa framework dan tanpa CDN.
- Artefak `burst-calc-1.0.0-arm64.tar` format docker-archive, checksum SHA-256, dan script deploy container manual.
- Akses privat lewat ZeroTier pada `10.2.187.15:8081`.

### Out of scope / prasyarat eksternal

- Billing, invoice, pembayaran, QRIS, dan manajemen pelanggan.
- RADIUS server, CoA, Disconnect-Message, dan accounting.
- Pembuatan atau penghapusan profil PPP, profil Hotspot, user, secret, dan queue.
- Worker, cron bisnis, queue job, dan scheduler di server.
- Database server dan volume persisten.
- Tunnel, VPN server, reverse proxy publik, dan domain publik di dalam app.
- Instalasi package RouterOS, pembuatan network ZeroTier, dan otorisasi member ZeroTier.
- Pembuatan user RouterOS, certificate API-SSL, dan rule firewall dasar.
- Monitoring trafik pelanggan dan penegakan burst; keduanya tetap perilaku native RouterOS.

### Infra wajib menyediakan

- RB5009UG ARM64 dengan RouterOS 7.24, package `container`, dan package `zerotier`.
- Device-mode container aktif dan disk eksternal dengan ruang bebas minimum 128 MiB untuk tar, root-dir, tar rollback, dan ruang ekstrak sementara.
- Interface `zt1` berstatus running dan IP ZeroTier RB5009 dipin pada `10.2.187.15`.
- IP ZeroTier HP dipin di ZeroTier Central.
- Subnet `172.17.0.0/24` kosong dan tidak bentrok dengan alamat atau route existing.
- Rule DNAT dan firewall forward dari `zt1` ke container hanya dari IP ZeroTier HP.
- Akses LAN ke port 8081 hanya dari subnet admin yang ditentukan.
- User RouterOS khusus `burstcalc` jika apply diaktifkan.
- Certificate API-SSL dan fingerprint SHA-256 jika mode TLS diaktifkan.
- Akses transfer file ke router lewat WinBox, SCP, atau SFTP untuk mengupload tar; router tidak butuh akses registry dan tidak butuh DNS untuk deploy.
- NTP aktif agar log dan validasi certificate tidak drift.
- Backup konfigurasi RouterOS sebelum apply pertama.

## 4. Prinsip Desain

| Prinsip | Implementasi |
| --- | --- |
| Satu sumber hitung | Semua snippet dan apply berasal dari 1 `CalcResult` yang dihitung server |
| Integer, bukan float | Rate internal integer kbps; rasio disimpan sebagai persen integer |
| Kecil secara terukur | CI gagal jika tar arm64 di atas 10 MiB atau binary di atas 9 MiB |
| Ringan saat idle | `GOMEMLIMIT=12MiB`, `GOGC=50`, cache dibatasi, tidak ada goroutine polling |
| Tanpa state server | Preset dan journal di browser; restart container tidak menghapus data pengguna |
| Apply tidak destruktif | Hanya update objek existing; tidak ada create dan delete pada versi 1.0.0 |
| Konfirmasi berbasis diff | UI menampilkan nilai lama, nilai baru, nama target, dan jumlah field berubah |
| Optimistic concurrency | Apply membawa nilai lama yang diharapkan; server menolak jika target sudah berubah |
| Secret tidak masuk UI | Browser hanya memegang token admin di memori; password API tidak pernah dikirim ke browser |
| Remote di lapisan network | ZeroTier dan firewall membatasi ingress; app tidak membuka tunnel sendiri |
| Gagal secara eksplisit | Error API, timeout, dan mismatch read-back ditampilkan sebagai status gagal, bukan sukses semu |
| Tanpa dependensi eksternal Go | Hanya standard library Go; `go.mod` tidak punya require pihak ketiga |

## 5. Arsitektur Terpadu

```text
+-------------------+        ZeroTier         +------------------------------+
| Browser HP        | ----------------------> | RB5009UG                     |
| preset + journal  |  http 10.2.187.15:8081  | interface zt1                |
+-------------------+                         | firewall forward sempit      |
                                              | DNAT 8081 ke 172.17.0.2:8080 |
+-------------------+        LAN admin        |                              |
| Browser laptop    | ----------------------> | +--------------------------+ |
+-------------------+                         | | burst-calc               | |
                                              | | Go binary /burst-calc    | |
                                              | | UI + calc + renderer     | |
                                              | | apply service            | |
                                              | +-------------+------------+ |
                                              |               | API-SSL 8729 |
                                              |               v              |
                                              | RouterOS API                 |
                                              | PPP profile                  |
                                              | Hotspot profile              |
                                              | Simple Queue                 |
                                              +---------------+--------------+
                                                              |
                                                              v
                                              +------------------------------+
                                              | Queue native RouterOS        |
                                              | burst dijalankan router      |
                                              +------------------------------+
```

**Alur request/data utama:**

1. Browser memuat UI dari container dan membaca preset serta journal dari `localStorage`.
2. Browser mengirim `CalcInput` ke `POST /api/v1/calc` dengan debounce 150 ms setelah input berubah.
3. Server memvalidasi input, menghitung `CalcResult`, lalu renderer membuat semua snippet dari hasil yang sama.
4. Pengguna menyalin snippet, mengunduh file, menyimpan preset, atau mencatat journal.
5. Jika apply dipilih, browser mengirim token admin, target, nilai lama yang diharapkan, dan `CalcInput`; server menghitung ulang, meng-update target lewat RouterOS API, lalu read-back untuk verifikasi.

Yang TIDAK diurus aplikasi: billing, RADIUS server, CoA, pembuatan profil, tunnel remote, database, dan eksekusi burst pada trafik pelanggan.

## 6. Kontrak Infra

| Kebutuhan | Kontrak untuk infra |
| --- | --- |
| Runtime | RouterOS 7.24 pada RB5009UG ARM64, package `container` aktif |
| ZeroTier | Interface `zt1` running, network MikroTik-Remote, IP RB5009 `10.2.187.15/24` dipin |
| Member HP | IP ZeroTier HP dipin, contoh penulisan rule `10.2.187.20` |
| Bind container | Proses bind `0.0.0.0:8080` di dalam container |
| Port host | DNAT manual `8081/tcp` ke `172.17.0.2:8080`, `dst-address` eksplisit per jalur masuk |
| Network container | VETH `veth-burst-calc` pada bridge khusus `bridge-burst-calc`, subnet `172.17.0.0/24` |
| Swap | Tidak dibuat dan tidak disyaratkan; container memakai `swap-max=0` agar tidak memakai swap yang mungkin sudah ada dari App lain |
| Update | Manual per versi tar, auto-update tidak ada pada jalur ini |
| Firewall ZeroTier | DNAT `in-interface=zt1`, `src-address` hanya IP HP, `dst-address=10.2.187.15`, `dst-port=8081`; forward hanya ke `172.17.0.2:8080` |
| Firewall LAN | DNAT hanya dari subnet admin ke IP LAN router port 8081; tidak dibuka dari WAN |
| Firewall container keluar | Container hanya boleh koneksi baru ke `172.17.0.1:8729`; koneksi baru lain ke router, LAN, ZeroTier, dan WAN ditolak; tidak ada masquerade keluar |
| Volume | Tidak ada volume dan tidak ada mount |
| Disk eksternal | Ruang bebas minimum 128 MiB; tar, root-dir, dan tmpdir di disk eksternal, bukan storage internal |
| RAM | `memory-high=24M`, `memory-max=32M`, target idle maksimum 16 MiB |
| CPU | Target idle di bawah 1 persen, burst hitung di bawah 50 ms per request |
| DNS | BurstCalc tidak butuh DNS keluar karena API host adalah IP literal; router tidak butuh DNS registry untuk deploy manual |
| NTP | Waktu RouterOS tersinkron dengan drift maksimum 60 detik |
| RouterOS API | API-SSL `8729/tcp` direkomendasikan; API plain `8728/tcp` hanya di subnet container manual dan hanya dengan keputusan tertulis |
| User API | User khusus `burstcalc`, policy `read,write,api`, `address=172.17.0.2/32` |
| API host | `172.17.0.1`, yaitu IP router pada `bridge-burst-calc` yang dibuat sendiri, bukan tebakan subnet |
| Backup | Backup RouterOS, export preset serta journal, dan simpan tar versi berjalan sebelum update |
| Rollback | Tar versi sebelumnya disimpan di disk router dan di PC minimum 180 hari, lengkap dengan checksum |

Jalur manual dipilih karena DNAT, firewall, env, dan batas memori dikontrol eksplisit, deploy bisa offline, dan tidak ada swap file yang dibuatkan sistem App. Harga yang dibayar adalah update dan rollback dilakukan manual dengan mengganti container, seperti dirinci pada bagian 16.

## 7. Stack & Dependensi

| Komponen | Pilihan |
| --- | --- |
| Bahasa server | Go 1.24 |
| HTTP server | `net/http` standard library |
| Router | `http.ServeMux` standard library |
| JSON | `encoding/json` standard library |
| Embed UI | `embed.FS` standard library |
| Logging | `log/slog` format JSON ke stdout |
| Hash dan compare secret | `crypto/sha256` dan `crypto/subtle` |
| TLS client API | `crypto/tls` dengan pinning fingerprint SHA-256 |
| RouterOS API client | Implementasi sendiri di repo, tanpa library eksternal |
| Frontend | HTML5, CSS vanilla, JavaScript ES2022 |
| State browser | `localStorage` dengan schema version 1 |
| Database | Tidak ada |
| Base image runtime | `scratch` |
| Build image | Docker Buildx atau Podman, export docker-archive 1 arsitektur arm64 |
| Registry | Tidak wajib; GHCR hanya untuk lampiran YAML App opsional |
| CI | GitHub Actions |
| Lint | `go vet` dan Staticcheck 2025.x |
| Vulnerability scan | `govulncheck` dan Trivy |
| SBOM | Syft format SPDX JSON |
| Integritas artefak | Checksum SHA-256 tar; tanda tangan blob opsional |
| Target RouterOS | RouterOS 7.24 |
| Akses remote | ZeroTier package RouterOS dan aplikasi ZeroTier di HP |

Catatan build: `CGO_ENABLED=0`, `GOOS=linux`, `GOARCH` mengikuti target, `-trimpath`, dan `-ldflags="-s -w"`. Tidak ada native dependency, tidak ada compiler C, dan tidak ada asset dari CDN. Asset UI digzip saat build dan disajikan dengan `Content-Encoding: gzip` bila browser mendukung.

## 8. Struktur Repo Final

```text
burst-calc/
├── cmd/
│   └── burst-calc/
│       └── main.go                 # entrypoint server dan healthcheck
├── internal/
│   ├── app/
│   │   ├── config.go               # baca dan validasi environment
│   │   ├── server.go               # HTTP server, timeout, graceful shutdown
│   │   └── routes.go               # registrasi route
│   ├── calc/
│   │   ├── model.go                # CalcInput, CalcResult, validasi
│   │   ├── calculator.go           # rumus burst integer kbps
│   │   ├── format.go               # format 7500k, 10M, parsing rate
│   │   └── calculator_test.go      # golden test rumus
│   ├── render/
│   │   ├── renderer.go             # interface Renderer
│   │   ├── ratelimit.go            # renderer string rate-limit
│   │   ├── ppp.go                  # snippet profil PPP dan secret
│   │   ├── hotspot.go              # snippet profil Hotspot dan lease
│   │   ├── queue.go                # snippet Simple Queue
│   │   └── radius.go               # snippet FreeRADIUS
│   ├── routeros/
│   │   ├── client.go               # koneksi API dan login
│   │   ├── sentence.go             # encode dan decode sentence API
│   │   ├── provider.go             # interface provider target
│   │   ├── ppp_provider.go         # list dan update profil PPP
│   │   ├── hotspot_provider.go     # list dan update profil Hotspot
│   │   └── queue_provider.go       # list dan update Simple Queue
│   ├── service/
│   │   ├── calc_service.go         # orkestrasi hitung dan render
│   │   ├── apply_service.go        # token, diff, idempotensi, verify
│   │   └── target_service.go       # cache daftar target 10 detik
│   └── httpapi/
│       ├── handlers.go             # handler JSON API
│       ├── middleware.go           # request ID, rate limit, recovery
│       ├── auth.go                 # Bearer token admin
│       └── errors.go               # format error konsisten
├── web/
│   ├── index.html                  # shell UI 1 halaman
│   ├── app.css                     # CSS mobile-first
│   ├── app.js                      # state UI, preset, journal
│   ├── manifest.webmanifest        # metadata tambah ke home screen
│   └── icon.svg                    # ikon aplikasi
├── deploy/
│   ├── manual/
│   │   ├── 01-network.rsc          # VETH, bridge, alamat container
│   │   ├── 02-env-template.rsc     # env list placeholder, tanpa secret asli
│   │   ├── 03-firewall.rsc         # DNAT dan filter, placeholder IP aktual
│   │   └── 04-container.rsc        # /container/add file=... versi tar
│   └── optional/
│       └── routeros-app.yaml       # lampiran YAML App, bukan jalur utama
├── docs/
│   ├── operasi.md                  # update, rollback, rotasi secret
│   └── keamanan.md                 # batas trust dan residual risk
├── .github/
│   └── workflows/
│       └── ci.yml                  # test, build, scan, publish
├── Dockerfile                      # multi-stage ke scratch
├── go.mod                          # module tanpa dependensi eksternal
├── Makefile                        # test, build, size-check, smoke
└── README.md                       # ringkasan dan endpoint
```

Estimasi: ± 34 file source, ± 6800 LOC termasuk test dan UI.

## 9. Environment Variables / Konfigurasi

```dotenv
# ── Core ──
APP_ENV=production
APP_ADDR=:8080
APP_BASE_PATH=/
LOG_LEVEL=info

# ── Runtime budget ──
GOMEMLIMIT=12MiB
GOGC=50

# ── Apply dan token admin ──
APPLY_ENABLED=false
ADMIN_TOKEN_SHA256=aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa

# ── RouterOS API ──
ROUTEROS_API_HOST=172.17.0.1
ROUTEROS_API_PORT=8729
ROUTEROS_API_TLS=true
ROUTEROS_API_TLS_PIN_SHA256=bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb
ROUTEROS_API_USER=burstcalc
ROUTEROS_API_PASSWORD=ganti-password-api-32-karakter-acak
ROUTEROS_API_DIAL_TIMEOUT=3s
ROUTEROS_API_TIMEOUT=5s

# ── Keamanan HTTP ──
TRUSTED_CIDRS=10.2.187.20/32,192.168.88.0/24
MAX_BODY_BYTES=16384
```

**Aturan:**

- `ADMIN_TOKEN_SHA256` adalah hash SHA-256 token admin dalam hex 64 karakter; token asli tidak disimpan di repo, template env, atau dokumen ini.
- Server menolak start jika apply aktif tetapi hash token masih nilai contoh, password API mengandung kata `ganti-`, atau password API kurang dari 24 karakter.
- Jika `ROUTEROS_API_TLS=true`, `ROUTEROS_API_TLS_PIN_SHA256` wajib 64 karakter hex dan certificate server harus cocok.
- Jika `ROUTEROS_API_TLS=false`, port wajib 8728 dan server menulis log peringatan setiap start.
- `ROUTEROS_API_HOST` wajib IP literal `172.17.0.1` pada jalur manual; hostname tidak diterima. Jika subnet container diganti karena bentrok, nilai ini, rule firewall, dan `address` user API wajib diganti bersamaan.
- `APPLY_ENABLED=false` membuat semua route apply dan daftar target mengembalikan HTTP 503 dengan kode `apply_disabled`.
- `TRUSTED_CIDRS` wajib diisi IP ZeroTier HP `/32` dan subnet admin LAN; request di luar CIDR ditolak HTTP 403. Nilai kosong hanya boleh untuk smoke test lokal di PC, bukan deploy RB5009.
- Secret tidak boleh masuk log, response API, journal, preset, repo, atau template `.rsc`. Secret asli hanya ada di env list router dan export konfigurasi privat.
- Perubahan environment dilakukan dengan `/container/envs/set` lalu restart container; tidak ada reload konfigurasi runtime.
- Deploy pertama wajib `APPLY_ENABLED=false`. Mengubahnya menjadi `true` adalah tahap 2 setelah verifikasi bagian 16.10 lulus.
- Env `TZ` sengaja tidak ada. Image `scratch` tidak membawa tzdata, log server memakai UTC, dan waktu yang ditampilkan ke pengguna berasal dari browser HP.

## 10. Skema Data / State Model

Tidak ada database. State server hanya cache terbatas di memori, sedangkan preset dan journal memakai schema browser version 1.

```go
package calc

type DirectionInput struct {
    MaxKbps       int `json:"maxKbps"`       // 64..10000000
    BurstRatioPct int `json:"burstRatioPct"` // 100..400, default 200
}

type CalcInput struct {
    ProfileName   string         `json:"profileName"`   // pola A-Za-z0-9._-, 1..64
    Upload        DirectionInput `json:"upload"`
    Download      DirectionInput `json:"download"`
    ThresholdPct  int            `json:"thresholdPct"`  // 10..95, default 75
    LimitAtPct    int            `json:"limitAtPct"`    // 1..100, default 50
    BurstTimeSec  int            `json:"burstTimeSec"`  // 1..60, default 8
    Priority      int            `json:"priority"`      // 1..8, default 8
    Username      string         `json:"username"`      // opsional, pola aman
    TargetIPv4    string         `json:"targetIpv4"`    // opsional
    MACAddress    string         `json:"macAddress"`    // opsional
}

type DirectionResult struct {
    MaxKbps       int `json:"maxKbps"`
    BurstKbps     int `json:"burstKbps"`
    ThresholdKbps int `json:"thresholdKbps"`
    LimitAtKbps   int `json:"limitAtKbps"`
}

type SnippetSet struct {
    RateLimit      string `json:"rateLimit"`
    PPPProfile     string `json:"pppProfile"`
    HotspotProfile string `json:"hotspotProfile"`
    SimpleQueue    string `json:"simpleQueue"`
    Radius         string `json:"radius"`
    StaticIP       string `json:"staticIp"`
}

type CalcResult struct {
    Input     CalcInput       `json:"input"`
    Upload    DirectionResult `json:"upload"`
    Download  DirectionResult `json:"download"`
    Snippets  SnippetSet      `json:"snippets"`
    Warnings  []string        `json:"warnings"`
    ResultID  string          `json:"resultId"` // SHA-256 JSON kanonik input
}

type Preset struct {
    SchemaVersion int       `json:"schemaVersion"` // wajib 1
    ID            string    `json:"id"`            // UUID
    Name          string    `json:"name"`          // unik case-insensitive
    Input         CalcInput `json:"input"`
    UpdatedAt     string    `json:"updatedAt"`     // RFC3339
}

type JournalEntry struct {
    SchemaVersion int        `json:"schemaVersion"` // wajib 1
    ID            string     `json:"id"`            // UUID
    CreatedAt     string     `json:"createdAt"`     // RFC3339
    Kind          string     `json:"kind"`          // calc, apply, restore
    Summary       string     `json:"summary"`       // maksimum 160 karakter
    Result        CalcResult `json:"result"`
    TargetKind    string     `json:"targetKind"`    // ppp, hotspot, queue, kosong
    TargetName    string     `json:"targetName"`
    PreviousValue string     `json:"previousValue"`
    AppliedValue  string     `json:"appliedValue"`
}
```

Rumus per arah memakai aritmetika integer dengan pembulatan setengah ke atas:

```text
burstKbps     = (maxKbps * burstRatioPct + 50) / 100
thresholdKbps = (maxKbps * thresholdPct + 50) / 100
limitAtKbps   = (maxKbps * limitAtPct + 50) / 100
```

Contoh upload 5M, download 10M, rasio burst 200 persen, threshold 75 persen, limit-at 50 persen, burst-time 8 detik, priority 8 menghasilkan:

```text
5M/10M 10M/20M 3750k/7500k 8/8 8 2500k/5000k
```

**Kunci integritas**

| Kunci | Aturan | Tujuan |
| --- | --- | --- |
| `ResultID` | SHA-256 dari JSON kanonik `CalcInput` | Snippet dan apply terbukti berasal dari input yang sama |
| Nama preset ternormalisasi | Unik case-insensitive di `localStorage` | Mencegah preset ganda yang membingungkan |
| ID journal | UUID unik, maksimum 200 entri FIFO | Riwayat tidak tumbuh tanpa batas |
| ID preset | UUID unik, maksimum 100 preset | Batas storage browser terukur |
| `clientRequestId` apply | UUID dari browser, cache server 128 entri selama 600 detik | Klik ganda tidak meng-apply dua kali |
| Hash payload apply | Request ID sama dengan payload berbeda ditolak HTTP 409 | Mencegah replay dengan isi berubah |
| Nama dan `.id` target | Keduanya harus cocok saat read sebelum set | Mencegah update objek yang salah |
| Nilai lama yang diharapkan | Harus sama dengan nilai RouterOS saat apply | Optimistic concurrency |
| Read-back value | Harus sama persis dengan nilai yang di-set | Apply hanya sukses jika terverifikasi |

## 11. Kontrak Service Layer

### 11.1 Interface utama

```go
type Calculator interface {
    Calculate(input CalcInput) (CalcResult, error)
}

type Renderer interface {
    ID() string
    Render(result CalcResult) (string, error)
}

type Target struct {
    ID           string `json:"id"`
    Kind         string `json:"kind"` // ppp, hotspot, queue
    Name         string `json:"name"`
    CurrentValue string `json:"currentValue"`
    Disabled     bool   `json:"disabled"`
    Dynamic      bool   `json:"dynamic"`
}

type RouterProvider interface {
    Kind() string
    List(ctx context.Context) ([]Target, error)
    Apply(ctx context.Context, target Target, result CalcResult) (string, error)
    Restore(ctx context.Context, target Target, previousValue string) (string, error)
}

type RouterClient interface {
    Call(ctx context.Context, words []string) ([]map[string]string, error)
}
```

### 11.2 Provider dan implementasi

| Provider | Objek RouterOS | Field yang diubah | Create | Delete |
| --- | --- | --- | --- | --- |
| `ppp` | `/ppp/profile` | `rate-limit` | Tidak | Tidak |
| `hotspot` | `/ip/hotspot/user/profile` | `rate-limit` | Tidak | Tidak |
| `queue` | `/queue/simple` | `max-limit`, `burst-limit`, `burst-threshold`, `burst-time`, `limit-at`, `priority` | Tidak | Tidak |
| `radius` | Tidak ada, snippet saja | Tidak ada | Tidak | Tidak |
| `static-ip` | Tidak ada, snippet saja | Tidak ada | Tidak | Tidak |

RouterOS API memakai port 8728 untuk plain dan 8729 untuk secure, dan service API harus diaktifkan sebelum koneksi dibuat.

### 11.3 Domain service

| File | Tanggung jawab |
| --- | --- |
| `internal/calc/calculator.go` | Validasi dan rumus burst |
| `internal/calc/format.go` | Format dan parse rate RouterOS |
| `internal/render/ratelimit.go` | String `rate-limit` kanonik |
| `internal/render/ppp.go` | Snippet PPP profile dan PPP secret |
| `internal/render/hotspot.go` | Snippet Hotspot profile dan DHCP lease |
| `internal/render/queue.go` | Snippet Simple Queue |
| `internal/render/radius.go` | Snippet atribut RADIUS |
| `internal/routeros/client.go` | Login, sentence API, timeout, TLS pinning |
| `internal/service/apply_service.go` | Auth token, idempotensi, diff, verify, restore |
| `internal/service/target_service.go` | Daftar target dan cache 10 detik |
| `internal/httpapi/middleware.go` | Request ID, rate limit, body limit, recovery |

### 11.4 Pipeline inti

```text
HTTP request
  -> request ID
  -> body limit 16384 byte
  -> rate limit per IP
  -> validasi JSON dan CalcInput
  -> Calculator.Calculate
  -> Renderer membuat SnippetSet
  -> response CalcResult

Apply request
  -> Bearer token admin
  -> idempotensi clientRequestId
  -> hitung ulang CalcInput di server
  -> baca target dari RouterOS
  -> cocokkan nama, .id, dan nilai lama
  -> set field yang diizinkan
  -> read-back dan bandingkan
  -> response sukses atau gagal terverifikasi
```

Kondisi error pipeline: JSON tidak valid menghasilkan HTTP 400, validasi gagal HTTP 422, token salah HTTP 401, target berubah HTTP 409, RouterOS tidak terjangkau HTTP 502, timeout RouterOS HTTP 504.

### 11.5 Retry dan scheduler

| Task | Jadwal atau interval | Aksi |
| --- | --- | --- |
| Cleanup idempotensi | Setiap 60 detik | Hapus entri berumur di atas 600 detik |
| Cleanup rate limiter | Setiap 60 detik | Hapus bucket idle di atas 10 menit |
| Cache daftar target | TTL 10 detik | List berikutnya membaca RouterOS lagi |
| Cache status router | TTL 10 detik | Status tidak memukul API setiap request |
| Retry list target | Maksimum 1 retry, backoff 250 ms | Hanya untuk error koneksi sebelum response |
| Retry apply set | 0 retry otomatis | Timeout ambigu diverifikasi dengan read-back |
| Retry read-back | Maksimum 1 retry, backoff 250 ms | Membaca nilai akhir target |
| Cron bisnis | Tidak ada | BurstCalc tidak menjalankan pekerjaan terjadwal |

## 12. Routes & API / Entry Points

| Route atau entry | Fungsi |
| --- | --- |
| `GET /` | UI kalkulator |
| `GET /assets/app.css` | CSS embedded |
| `GET /assets/app.js` | JavaScript embedded |
| `GET /assets/icon.svg` | Ikon embedded |
| `GET /manifest.webmanifest` | Metadata home screen |
| `GET /favicon.ico` | Ikon browser |
| `GET /healthz` | Liveness proses |
| `HEAD /healthz` | Liveness tanpa body |
| `GET /readyz` | Kesiapan konfigurasi |
| `GET /api/v1/meta` | Versi, fitur apply, default hitung |
| `POST /api/v1/calc` | Hitung `CalcResult` dan semua snippet |
| `POST /api/v1/validate` | Validasi input tanpa journal |
| `GET /api/v1/presets/defaults` | Preset bawaan server |
| `POST /api/v1/snippet/render` | Render 1 format dari input tervalidasi |
| `GET /api/v1/router/status` | Status koneksi API RouterOS |
| `GET /api/v1/router/ppp-profiles` | Daftar profil PPP existing |
| `GET /api/v1/router/hotspot-profiles` | Daftar profil Hotspot existing |
| `GET /api/v1/router/simple-queues` | Daftar Simple Queue non-dinamis |
| `POST /api/v1/router/apply/ppp-profile` | Update `rate-limit` profil PPP |
| `POST /api/v1/router/apply/hotspot-profile` | Update `rate-limit` profil Hotspot |
| `POST /api/v1/router/apply/simple-queue` | Update field burst Simple Queue |
| `POST /api/v1/router/restore` | Pulihkan nilai sebelumnya |
| `#/calc` | View kalkulator di browser |
| `#/presets` | View preset di browser |
| `#/journal` | View journal di browser |
| `#/apply` | View apply di browser |
| `#/help` | View bantuan format dan arah rx tx |

Rate limit per IP sumber:

- `POST /api/v1/calc` maksimum 120 request per menit.
- `POST /api/v1/validate` maksimum 120 request per menit.
- Route daftar target maksimum 30 request per menit.
- Route apply dan restore maksimum 10 request per menit.
- Kegagalan token maksimum 5 kali per menit; kegagalan ke-6 mengunci apply dari IP itu selama 5 menit.
- Asset statis maksimum 300 request per menit.
- Body maksimum 16384 byte dan header maksimum 16384 byte.
- Request bersamaan maksimum 32; apply bersamaan maksimum 1 dengan antrean tunggu maksimum 2 detik.

## 13. Alur Inti (Core Flows)

### 13.1 Hitung dan hasilkan snippet

1. Pengguna mengubah upload, download, rasio burst, threshold, limit-at, burst-time, atau priority.
2. `web/app.js` menunggu 150 ms lalu mengirim `CalcInput` ke `POST /api/v1/calc`.
3. `calc_service.go` memanggil `Calculator.Calculate` dan menolak input di luar rentang dengan HTTP 422.
4. Renderer PPP, Hotspot, Queue, RADIUS, dan Static IP membaca `CalcResult` yang sama.
5. UI menampilkan ringkasan upload dan download, peringatan, tab snippet, tombol salin, dan tombol unduh.
6. Jika server tidak terjangkau, UI mempertahankan input terakhir dan menampilkan status koneksi gagal tanpa menghapus preset.

### 13.2 Apply update profil existing

```text
Browser                 BurstCalc                 RouterOS API
   |  token + target       |                           |
   |  input + nilai lama   |                           |
   |---------------------->| hitung ulang CalcResult   |
   |                       | baca target               |
   |                       |-------------------------->|
   |                       | cocokkan nama dan .id     |
   |                       | cocokkan nilai lama       |
   |                       | set rate-limit            |
   |                       |-------------------------->|
   |                       | read-back                 |
   |                       |-------------------------->|
   |  sukses terverifikasi |                           |
   |<----------------------|                           |
```

1. Pengguna membuka view apply dan memasukkan token admin; token hanya disimpan di variabel memori JavaScript dan dihapus setelah 5 menit idle.
2. UI meminta daftar target sesuai jenis provider dan menampilkan nama, nilai saat ini, status disabled, dan status dynamic.
3. Target dynamic dan target tanpa nama tidak bisa dipilih.
4. Pengguna memilih target; UI membuka modal diff berisi nama target, nilai lama, nilai baru, dan peringatan bahwa semua user pada profil ikut terpengaruh.
5. Untuk profil bernama `default`, UI mewajibkan checkbox konfirmasi tambahan.
6. Browser mengirim `clientRequestId`, target, nilai lama yang diharapkan, dan `CalcInput`.
7. `apply_service.go` memverifikasi token, idempotensi, lalu menghitung ulang hasil di server.
8. Provider membaca target dari RouterOS dan menolak HTTP 409 jika nama, `.id`, atau nilai lama tidak cocok.
9. Provider meng-set hanya field yang diizinkan, lalu membaca ulang target.
10. Jika read-back sama dengan nilai baru, response sukses dan journal lokal mencatat nilai lama serta nilai baru.
11. Jika set timeout, server melakukan read-back 1 kali; status hanya sukses jika nilai baru terbukti terpasang.
12. Jika read-back berbeda, response gagal dan UI menawarkan restore nilai lama.

### 13.3 Preset dan journal lokal

1. Pengguna menyimpan preset dengan nama 1 sampai 64 karakter.
2. UI menormalisasi nama untuk cek unik case-insensitive dan menolak duplikat dengan pesan eksplisit.
3. Preset disimpan ke `burstcalc.presets.v1` dengan schema version 1 dan maksimum 100 entri.
4. Setiap hitung yang ditandai pengguna, apply sukses, apply gagal, dan restore dicatat ke `burstcalc.journal.v1`.
5. Journal maksimum 200 entri; entri tertua dihapus lebih dulu saat batas tercapai.
6. Export preset dan journal menghasilkan 1 file JSON dari browser; import memvalidasi schema version, jumlah entri, dan rentang input sebelum menulis.
7. Data schema tidak dikenal tidak ditimpa; UI menawarkan unduh data lama sebelum reset.

### 13.4 Akses HP lewat ZeroTier

1. HP mengaktifkan aplikasi ZeroTier dan bergabung ke network MikroTik-Remote.
2. Browser HP membuka `http://10.2.187.15:8081/`.
3. Paket masuk lewat `zt1`, cocok dengan rule DNAT manual `dst-address=10.2.187.15` dan `src-address` IP HP, melewati firewall forward sempit, lalu diteruskan ke `172.17.0.2:8080`.
4. UI dimuat dari container; preset dan journal dibaca dari `localStorage` origin `http://10.2.187.15:8081`.
5. Kalkulasi berjalan seperti alur 13.1 dan apply berjalan seperti alur 13.2.
6. Jika ZeroTier mati, alamat itu tidak terjangkau; app tidak menyediakan jalur publik cadangan.

## 14. UI / Views / Presentasi

| View atau asset | Sumber | Catatan |
| --- | --- | --- |
| Kalkulator | `web/index.html` dan `web/app.js` | Mobile-first, 1 kolom di bawah 720 px |
| Input upload | `CalcInput.upload` | Satuan Mbps di UI, kbps di API |
| Input download | `CalcInput.download` | Satuan Mbps di UI, kbps di API |
| Slider rasio burst | `burstRatioPct` | 100 sampai 400 persen, langkah 5 persen |
| Slider threshold | `thresholdPct` | 10 sampai 95 persen, default 75 |
| Slider limit-at | `limitAtPct` | 1 sampai 100 persen, default 50 |
| Ringkasan hasil | `CalcResult` | Menampilkan max, burst, threshold, limit-at per arah |
| Tab snippet | `SnippetSet` | Rate-limit, PPP, Hotspot, Queue, RADIUS, Static IP |
| Preset | `localStorage` | Maksimum 100, cari berdasarkan nama |
| Journal | `localStorage` | Maksimum 200, filter calc, apply, restore |
| Apply | API target dan apply | Token di memori, modal diff wajib |
| Bantuan | Konten statis embedded | Menjelaskan rx upload dan tx download |
| Manifest | `web/manifest.webmanifest` | Nama BurstCalc, display standalone |
| Ikon | `web/icon.svg` | Tanpa font atau gambar eksternal |
| File `.rsc` | Dibuat browser dari snippet | Nama file memakai nama profil dan timestamp |
| File export JSON | Dibuat browser | Preset dan journal untuk backup manual |

Target sentuh minimum 44 px, label form selalu terlihat, fokus keyboard terlihat, dan warna tidak menjadi satu-satunya penanda error. Tema mengikuti `prefers-color-scheme`.

## 15. Security & Reliability

| Area | Tindakan |
| --- | --- |
| Ingress | Hanya ZeroTier dan LAN admin; port 8081 tidak dibuka dari WAN |
| Firewall member lain | Forward `zt1` hanya dari IP ZeroTier HP, bukan seluruh subnet ZeroTier |
| Token admin | Bearer token, server menyimpan hash SHA-256, compare constant-time |
| Brute force token | Maksimum 5 gagal per menit, kunci 5 menit, log tanpa token |
| CSRF | Tidak ada cookie sesi; apply wajib header `Authorization` |
| CORS | Tidak ada header CORS; API hanya same-origin |
| Password API | User khusus, policy minimum, `address=172.17.0.2/32` |
| API TLS | API-SSL 8729 dengan pinning fingerprint SHA-256 |
| API plain | Hanya jika eksplisit `ROUTEROS_API_TLS=false`, port 8728, subnet container manual saja |
| Replay apply | `clientRequestId` dan hash payload, cache 600 detik |
| Mismatch target | Nama, `.id`, dan nilai lama harus cocok sebelum set |
| Unknown reference | Target tidak ditemukan menghasilkan HTTP 404 dan tidak membuat objek baru |
| Input validation | Rentang numerik, pola nama, IPv4, dan MAC divalidasi server |
| Injection snippet | Username dan nama profil memakai whitelist karakter; quote dan newline ditolak |
| SQL injection | N/A: alasan tidak ada database dan tidak ada query SQL |
| Korupsi localStorage | Schema version, validasi import, batas entri, opsi unduh sebelum reset |
| Secret handling | Token asli tidak disimpan; password API hanya di env list router dan memori server; export konfigurasi diperlakukan sebagai file privat |
| Log | JSON ke stdout, request ID, tanpa token, password, dan header Authorization |
| Log rotation | Ditangani runtime container dan RouterOS; app tidak menulis file log |
| Container privilege | User `65534:65534`, filesystem scratch, tanpa shell, tanpa volume |
| Resource exhaustion | Body 16384 byte, in-flight 32, apply concurrency 1, cache terbatas |
| Time drift | NTP infra; journal memakai waktu browser dan ditandai sebagai waktu lokal |
| Audit | Journal lokal mencatat target, nilai lama, nilai baru, dan status verify |
| Update image | Tar versi eksplisit plus checksum, update manual, rollback ke tar sebelumnya |
| Residual risk API | Policy write RouterOS tidak bisa dibatasi per menu; kompensasinya token app, user khusus, dan address restriction |

## 16. Build, Deploy Manual Tar, CI/Release

### 16.1 Keputusan deploy utama

Deploy utama BurstCalc adalah container manual:

```text
build di PC -> export docker-archive arm64 -> checksum -> transfer tar ke RB5009
-> /container/add file=... -> VETH, bridge, env, DNAT, firewall dibuat eksplisit
-> container burst-calc berjalan, tampil di /container, tidak tampil di /app
```

YAML App pada Lampiran A adalah jalur alternatif yang terpisah. YAML App membaca `image:` dari registry, membuatkan wiring otomatis, dan membuat swap file 1 GiB saat App pertama di-enable. Kedua jalur tidak dijalankan bersamaan karena port 8081, env, dan target apply akan ganda. Fitur di dalam binary sama persis pada kedua jalur; yang berbeda hanya pengelolaan deploy.

| Hal | Manual tar, jalur utama | YAML App, lampiran opsional |
| --- | --- | --- |
| Sumber image | File tar yang ditransfer sendiri | Registry, ditarik router |
| Swap 1 GiB | Tidak dibuatkan | Dibuat saat App pertama enable |
| DNAT ZeroTier | Eksplisit `dst-address` dan `src-address` | Mengikuti wiring sistem App |
| API host | `172.17.0.1` deterministik | IP router pada network App, wajib dibaca dari router |
| Offline | Bisa, tanpa registry | Butuh akses registry saat install dan update |
| Update | Transfer tar baru, ganti container | Ganti tag, update App |
| Tampil di menu App | Tidak | Ya |

### 16.2 Dockerfile

```dockerfile
FROM golang:1.24-alpine AS build
ARG TARGETARCH
ARG VERSION=dev
WORKDIR /src
COPY go.mod ./
COPY cmd ./cmd
COPY internal ./internal
COPY web ./web
RUN CGO_ENABLED=0 GOOS=linux GOARCH=$TARGETARCH \
    go build -trimpath -ldflags="-s -w -X main.version=$VERSION" \
    -o /out/burst-calc ./cmd/burst-calc

FROM scratch
COPY --from=build /out/burst-calc /burst-calc
USER 65534:65534
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=3s --start-period=5s --retries=3 \
    CMD ["/burst-calc", "healthcheck"]
ENTRYPOINT ["/burst-calc"]
```

Subcommand `healthcheck` wajib berbentuk exec form karena image `scratch` tidak punya shell. Subcommand itu membuka `GET http://127.0.0.1:8080/healthz` dengan timeout 2 detik dan keluar dengan kode 0 hanya jika status HTTP 200.

### 16.3 Build dan export tar arm64

Tar deploy wajib docker-archive 1 arsitektur arm64. Tar multi-arch format OCI dan file `.tar.gz` tidak dipakai untuk `file=`.

Jalur Docker:

```bash
VERSION=1.0.0
docker buildx build --platform linux/arm64 \
  --build-arg VERSION=$VERSION \
  --output type=docker -t burst-calc:$VERSION .
docker save burst-calc:$VERSION -o burst-calc-$VERSION-arm64.tar
sha256sum burst-calc-$VERSION-arm64.tar > burst-calc-$VERSION-arm64.tar.sha256
tar -tf burst-calc-$VERSION-arm64.tar | head
ls -lh burst-calc-$VERSION-arm64.tar
```

Jalur Podman:

```bash
podman build --platform linux/arm64 --build-arg VERSION=1.0.0 -t burst-calc:1.0.0 .
podman save --format docker-archive -o burst-calc-1.0.0-arm64.tar burst-calc:1.0.0
sha256sum burst-calc-1.0.0-arm64.tar > burst-calc-1.0.0-arm64.tar.sha256
```

Isi tar yang diharapkan adalah `manifest.json`, file config JSON, dan layer tar. Jika import di RouterOS gagal dengan error layer, archive kemungkinan masih berbentuk OCI layout; tulis ulang menjadi docker-archive 1 platform dengan Skopeo, lalu periksa isi tar lagi sebelum transfer ulang. Skopeo hanya menulis ulang format archive dan memilih platform, Skopeo tidak mengonversi binary antar-arsitektur.

Gate ukuran sebelum transfer:

- Binary arm64 maksimum 9 MiB.
- Tar arm64 maksimum 10 MiB.
- Checksum SHA-256 dicatat dan ukuran file byte-per-byte dicatat untuk dicocokkan setelah transfer.

### 16.4 Audit RouterOS sebelum script dijalankan

Script deploy hanya dijalankan 1 kali dan tidak idempoten. Audit dulu, ganti semua placeholder, dan pastikan tidak ada objek bernama sama:

```routeros
/system/resource/print
/system/package/print
/system/device-mode/print
/disk/print
/file/print
/ip/address/print
/ip/route/print
/interface/bridge/print
/interface/veth/print
/container/print
/container/envs/print
/ip/firewall/filter/print
/ip/firewall/nat/print
/interface/zerotier/print
```

Placeholder yang wajib diganti nilai aktual:

| Placeholder contoh | Arti | Sumber nilai aktual |
| --- | --- | --- |
| `usb1` | Disk eksternal | `/disk/print` |
| `172.17.0.0/24` | Subnet container | Pastikan kosong di `/ip/address/print` dan `/ip/route/print` |
| `10.2.187.20` | IP ZeroTier HP | ZeroTier Central, sudah dipin |
| `192.168.88.1` | IP LAN router | `/ip/address/print` |
| `192.168.88.0/24` | Subnet admin LAN | Kebijakan LAN setempat |
| `<bridge-lan>` | Bridge LAN | `/interface/bridge/print` |
| `<nama-sertifikat>` | Sertifikat API-SSL | `/certificate/print` |

Posisi rule firewall baru wajib sebelum rule drop existing pada chain yang sama. Jika perlu, pakai `place-before` menunjuk nomor rule drop, lalu verifikasi urutan dengan `print` setelah rule dibuat.

### 16.5 Network container manual

```routeros
/interface/bridge/add name=bridge-burst-calc protocol-mode=none comment=burst-calc
/ip/address/add address=172.17.0.1/24 interface=bridge-burst-calc comment=burst-calc
/interface/veth/add name=veth-burst-calc address=172.17.0.2/24 gateway=172.17.0.1 comment=burst-calc
/interface/bridge/port/add bridge=bridge-burst-calc interface=veth-burst-calc comment=burst-calc
```

Tidak ada rule masquerade untuk subnet container. Container tidak butuh internet, tidak butuh DNS, dan tidak butuh akses LAN. Satu-satunya koneksi baru yang boleh dibuka container adalah ke API-SSL router pada `172.17.0.1:8729`. Balasan UI ke HP berjalan lewat conntrack DNAT, bukan lewat NAT keluar.

### 16.6 Env list

Deploy pertama selalu `APPLY_ENABLED=false`. Nilai secret di bawah adalah placeholder dan wajib diganti nilai asli saat dipasang di router, termasuk hash token, password API, dan fingerprint sertifikat, supaya validasi konfigurasi lulus sejak start pertama dan tahap 2 tinggal mengubah `APPLY_ENABLED`. Secret asli tidak pernah di-commit ke repo:

```routeros
/container/envs/add list=BURSTCALC key=APP_ENV value=production
/container/envs/add list=BURSTCALC key=APP_ADDR value=":8080"
/container/envs/add list=BURSTCALC key=LOG_LEVEL value=info
/container/envs/add list=BURSTCALC key=GOMEMLIMIT value=12MiB
/container/envs/add list=BURSTCALC key=GOGC value=50
/container/envs/add list=BURSTCALC key=APPLY_ENABLED value=false
/container/envs/add list=BURSTCALC key=ADMIN_TOKEN_SHA256 value="<hash-sha256-token-admin>"
/container/envs/add list=BURSTCALC key=ROUTEROS_API_HOST value=172.17.0.1
/container/envs/add list=BURSTCALC key=ROUTEROS_API_PORT value=8729
/container/envs/add list=BURSTCALC key=ROUTEROS_API_TLS value=true
/container/envs/add list=BURSTCALC key=ROUTEROS_API_TLS_PIN_SHA256 value="<fingerprint-sha256-sertifikat>"
/container/envs/add list=BURSTCALC key=ROUTEROS_API_USER value=burstcalc
/container/envs/add list=BURSTCALC key=ROUTEROS_API_PASSWORD value="<password-api-acak-minimum-24-karakter>"
/container/envs/add list=BURSTCALC key=ROUTEROS_API_DIAL_TIMEOUT value=3s
/container/envs/add list=BURSTCALC key=ROUTEROS_API_TIMEOUT value=5s
/container/envs/add list=BURSTCALC key=TRUSTED_CIDRS value="10.2.187.20/32,192.168.88.0/24"
/container/envs/add list=BURSTCALC key=MAX_BODY_BYTES value=16384
```

Mengubah 1 nilai env dan me-restart container:

```routeros
/container/envs/set [find list=BURSTCALC key=APPLY_ENABLED] value=true
/container/restart burst-calc
```

### 16.7 User dan service API

```routeros
/user/group/add name=burstcalc-api policy=read,write,api comment=burst-calc
/user/add name=burstcalc group=burstcalc-api password="<password-api-acak>" address=172.17.0.2/32 comment=burst-calc
/ip/service/set api-ssl disabled=no certificate=<nama-sertifikat> address=172.17.0.2/32
/certificate/print detail where name="<nama-sertifikat>"
```

Fingerprint SHA-256 sertifikat dari output terakhir diisi ke `ROUTEROS_API_TLS_PIN_SHA256`. Policy `write` RouterOS tidak bisa dibatasi per menu, jadi kompensasinya adalah user khusus, `address` `/32`, token admin app, modal diff, dan `APPLY_ENABLED=false` sampai tahap verifikasi selesai.

### 16.8 DNAT dan firewall

Jalur ZeroTier, hanya dari IP HP dan hanya ke IP ZeroTier router:

```routeros
/ip/firewall/nat/add chain=dstnat action=dst-nat protocol=tcp \
    in-interface=zt1 src-address=10.2.187.20 \
    dst-address=10.2.187.15 dst-port=8081 \
    to-addresses=172.17.0.2 to-ports=8080 comment=burst-calc-zt
/ip/firewall/filter/add chain=forward action=accept protocol=tcp \
    in-interface=zt1 src-address=10.2.187.20 \
    dst-address=172.17.0.2 dst-port=8080 \
    connection-state=new comment=burst-calc-zt
```

Jalur LAN admin, hanya dari subnet admin dan hanya ke IP LAN router:

```routeros
/ip/firewall/nat/add chain=dstnat action=dst-nat protocol=tcp \
    in-interface=<bridge-lan> src-address=192.168.88.0/24 \
    dst-address=192.168.88.1 dst-port=8081 \
    to-addresses=172.17.0.2 to-ports=8080 comment=burst-calc-lan
/ip/firewall/filter/add chain=forward action=accept protocol=tcp \
    in-interface=<bridge-lan> src-address=192.168.88.0/24 \
    dst-address=172.17.0.2 dst-port=8080 \
    connection-state=new comment=burst-calc-lan
```

Balasan dari container dan batas keluar container:

```routeros
/ip/firewall/filter/add chain=forward action=accept \
    in-interface=bridge-burst-calc src-address=172.17.0.2 \
    connection-state=established,related comment=burst-calc-reply
/ip/firewall/filter/add chain=input action=accept protocol=tcp \
    in-interface=bridge-burst-calc src-address=172.17.0.2 \
    dst-address=172.17.0.1 dst-port=8729 \
    connection-state=new comment=burst-calc-api
/ip/firewall/filter/add chain=input action=drop \
    in-interface=bridge-burst-calc src-address=172.17.0.0/24 \
    comment=burst-calc-drop-input
/ip/firewall/filter/add chain=forward action=drop \
    in-interface=bridge-burst-calc src-address=172.17.0.0/24 \
    connection-state=new comment=burst-calc-drop-forward
```

Rule `burst-calc-reply` hanya ditambah jika belum ada rule established dan related yang mencakup arah itu. Rule drop container wajib sesudah rule accept API pada chain input, dan semua rule baru wajib sebelum rule drop umum existing. Port 8081 tidak pernah dibuka dari WAN.

### 16.9 Install container pertama

Transfer tar ke `usb1/burst-calc/`, cocokkan ukuran file dengan catatan checksum di PC, lalu buat container. Catat nilai `tmpdir` lama sebelum mengubahnya karena `tmpdir` adalah konfigurasi global container:

```routeros
/container/config/print
/container/config/set tmpdir=usb1/burst-calc/tmp
/file/print where name~"burst-calc"
/container/add file=usb1/burst-calc/burst-calc-1.0.0-arm64.tar \
    interface=veth-burst-calc root-dir=usb1/burst-calc/root \
    envlists=BURSTCALC name=burst-calc hostname=burst-calc \
    logging=yes start-on-boot=yes \
    restart-policy=on-failure restart-interval=1m restart-max-count=5 \
    memory-high=24M memory-max=32M swap-max=0 shm-size=4MiB \
    healthcheck-cmd="CMD,/burst-calc,healthcheck" \
    healthcheck-interval=30s healthcheck-timeout=3s \
    healthcheck-start-period=5s healthcheck-retries=3 \
    user=65534:65534 comment=burst-calc
/container/print detail where name=burst-calc
```

Tunggu status ekstraksi selesai dan container berstatus stopped, baru start:

```routeros
/container/start burst-calc
/container/print detail where name=burst-calc
/log/print follow-only where topics~"container"
```

Jika RouterOS menolak `swap-max=0`, hapus parameter itu dari perintah dan catat hasilnya pada spike bagian 16.14. Tanpa swap file, parameter itu tidak berpengaruh; tujuannya hanya memastikan BurstCalc tidak memakai swap milik App lain jika swap itu sudah terlanjur ada.

### 16.10 Verifikasi deploy sebelum apply diaktifkan

Semua baris ini wajib lulus saat `APPLY_ENABLED=false`:

- [ ] `/container/print detail` menunjukkan `arch=arm64`, status running, dan healthcheck healthy. (infra: butuh RB5009/Docker nyata)
- [ ] `GET /healthz` dan `GET /readyz` menjawab dari LAN admin. (infra: butuh RB5009; endpoint yang sama sudah lulus smoke lokal)
- [ ] `GET /api/v1/meta` menunjukkan versi `1.0.0` dan apply nonaktif. (infra: butuh RB5009; sudah diuji lokal lewat `TestMetaPresetsHealthAndFallbacks`)
- [ ] Contoh golden 5M/10M menghasilkan string yang tepat dari UI HP lewat ZeroTier. (infra: butuh RB5009/ZeroTier/HP; golden sudah lulus lokal)
- [ ] UI terbuka dari HP data seluler dengan WiFi mati. (infra: butuh HP/ZeroTier nyata)
- [ ] Member ZeroTier selain HP tidak bisa mencapai port 8081. (infra: butuh ZeroTier/RB5009 nyata)
- [ ] Port 8081 tidak terjangkau dari WAN. (infra: butuh RB5009/WAN nyata)
- [ ] Container tidak bisa membuka koneksi baru ke LAN, WAN, dan service router selain API-SSL 8729. (infra: butuh RB5009; aturan sudah disiapkan di `03-firewall.rsc`)
- [ ] `memory-current` idle maksimum 16 MiB setelah 10 menit. (infra: butuh pengukuran di RB5009)
- [ ] Tidak ada swap file baru yang dibuat oleh deploy ini pada `/disk/print` dan `/file/print where name~"swap"`. (infra: butuh RB5009; script manual tidak membuat swap)
- [ ] Restart router membuat container kembali running karena `start-on-boot=yes`. (infra: butuh RB5009)

### 16.11 Mengaktifkan apply sebagai tahap 2

Setelah bagian 16.10 lulus dan backup konfigurasi RouterOS dibuat:

```routeros
/container/envs/set [find list=BURSTCALC key=APPLY_ENABLED] value=true
/container/restart burst-calc
/container/print detail where name=burst-calc
```

Apply pertama wajib ke profil atau queue non-produksi. Verifikasi daftar target terbaca, diff benar, read-back cocok, journal tercatat, dan restore mengembalikan nilai lama. Jika 1 saja gagal, kembalikan `APPLY_ENABLED=false` dan restart container sebelum investigasi.

### 16.12 Update dan rollback manual

Update tidak mengubah VETH, bridge, env list, DNAT, dan firewall. Yang diganti hanya definisi container dan root-dir hasil ekstrak tar baru. Preset dan journal aman karena ada di browser HP.

Urutan update:

1. Build tar versi baru, catat checksum dan ukuran file.
2. Upload tar baru ke `usb1/burst-calc/` tanpa menghapus tar versi berjalan.
3. Backup konfigurasi RouterOS dan export preset serta journal dari browser.
4. Stop container dan tunggu status stopped.
5. Remove definisi container lama.
6. Add container dari tar baru dengan parameter yang sama persis seperti bagian 16.9, hanya nama file tar yang berubah.
7. Tunggu ekstraksi selesai, start container, lalu ulangi verifikasi bagian 16.10.

```routeros
/container/stop burst-calc
/container/print where name=burst-calc
/container/remove burst-calc
/container/add file=usb1/burst-calc/burst-calc-1.0.1-arm64.tar \
    interface=veth-burst-calc root-dir=usb1/burst-calc/root \
    envlists=BURSTCALC name=burst-calc hostname=burst-calc \
    logging=yes start-on-boot=yes \
    restart-policy=on-failure restart-interval=1m restart-max-count=5 \
    memory-high=24M memory-max=32M swap-max=0 shm-size=4MiB \
    healthcheck-cmd="CMD,/burst-calc,healthcheck" \
    healthcheck-interval=30s healthcheck-timeout=3s \
    healthcheck-start-period=5s healthcheck-retries=3 \
    user=65534:65534 comment=burst-calc
/container/start burst-calc
```

Rollback adalah urutan yang sama dengan file tar versi sebelumnya. Jika `add` tar baru gagal, jangan mengubah env dan firewall; add kembali tar lama, start, dan verifikasi. Simpan minimum 2 tar terakhir di router dan semua tar rilis di PC.

### 16.13 CI dan artefak rilis

- Trigger pull request: `go test ./...`, `go vet ./...`, Staticcheck, dan build `linux/amd64`.
- Trigger push ke `main`: test, build arm64 dan amd64, smoke test container amd64, dan laporan ukuran binary serta tar.
- Trigger tag `v1.0.0`: test, build `burst-calc-1.0.0-arm64.tar`, checksum SHA-256, SBOM SPDX JSON, dan publish ketiganya sebagai artefak rilis.
- Size gate: CI gagal jika tar arm64 di atas 10 MiB atau binary arm64 di atas 9 MiB.
- Smoke gate: container harus menjawab `/healthz` dalam 5 detik dan `/api/v1/calc` untuk contoh golden.
- Security gate: `govulncheck` dan Trivy tidak boleh menemukan temuan critical atau high yang belum diterima tertulis.
- Nama file tar produksi wajib memuat versi dan arsitektur. Nama tanpa versi seperti `burst-calc.tar` hanya untuk percobaan lokal.
- Publish image ke registry tidak wajib dan tidak menjadi gate rilis jalur utama.

### 16.14 Spike verifikasi di RB5009

Hal berikut wajib dibuktikan pada perangkat target sebelum deploy dianggap proper, karena tidak bisa dibuktikan dari dokumen saja:

- [ ] Tar docker-archive arm64 hasil build ter-import tanpa error layer. (infra: butuh Docker dan RB5009)
- [ ] `swap-max=0` diterima RouterOS 7.24, atau dicatat bahwa parameter itu harus dihilangkan. (infra: butuh RB5009 RouterOS 7.24)
- [ ] Healthcheck exec form `CMD,/burst-calc,healthcheck` mencapai status healthy. (infra: butuh Docker/RB5009; `healthcheck` sudah lulus smoke lokal)
- [ ] DNAT `dst-address=10.2.187.15` dari HP benar-benar sampai ke container dan IP sumber yang terlihat app adalah IP ZeroTier HP. (infra: butuh RB5009/ZeroTier/HP)
- [ ] Container bisa membuka API-SSL ke `172.17.0.1:8729` dan fingerprint sertifikat cocok. (infra: butuh RB5009/API-SSL nyata; pinning sudah diuji lokal dengan fake TLS server)
- [ ] `restart-policy=on-failure` menghidupkan ulang container setelah proses keluar dengan kode non-zero. (infra: butuh RB5009)
- [ ] `memory-current` idle dan saat apply berada di bawah batas bagian 6. (infra: butuh pengukuran RAM di RB5009)
- [ ] Update tar dan rollback tar masing-masing pernah dicoba 1 kali pada versi uji. (infra: butuh Docker/RB5009)

## 17. Testing Checklist

### Unit dan service

- [x] Contoh 5M/10M menghasilkan `5M/10M 10M/20M 3750k/7500k 8/8 8 2500k/5000k`. (lokal: `TestGoldenExampleNumbers`, `TestGoldenRateLimitString`, smoke)
- [x] Rasio 100 persen menghasilkan burst sama dengan max dan warning tidak ada burst efektif. (lokal: `TestBurstRatio100Percent`, `TestWarningOnlyForBurstRatio100`)
- [x] Threshold 75 persen dihitung dari max, bukan dari burst. (lokal: `TestThresholdComputedFromMaxNotBurst`)
- [x] Limit-at 50 persen dihitung dari max per arah. (lokal: `TestLimitAtComputedFromMaxPerDirection`)
- [x] Pembulatan integer memakai setengah ke atas untuk nilai ganjil. (lokal: `TestRoundingHalfUpForOddValues`)
- [x] Format 999k, 1000k menjadi 1M, 7500k tetap 7500k, dan 10000k menjadi 10M. (lokal: `TestFormatRate`)
- [x] Input di luar rentang menghasilkan error validasi per field. (lokal: `TestValidationOutOfRangePerField`)
- [x] Nama profil dengan quote, spasi, dan newline ditolak. (lokal: `TestProfileNameRejectsUnsafeCharacters`)

### Integration

- [x] Fake RouterOS API menerima login dan sentence list profil PPP. (lokal: `TestClientCallModernLogin`, `TestPPPProviderList`)
- [x] Apply profil PPP meng-set hanya `rate-limit`. (lokal: `TestPPPApplySetsOnlyRateLimit`)
- [x] Apply profil Hotspot meng-set hanya `rate-limit`. (lokal: `TestHotspotApplySetsOnlyRateLimit`)
- [x] Apply Simple Queue meng-set 6 field yang diizinkan dan tidak mengubah target queue. (lokal: `TestQueueApplySetsSixFieldsOnly`)
- [x] Nilai lama tidak cocok menghasilkan HTTP 409 dan tidak ada sentence set. (lokal: `TestStaleTargetReturns409NoSet`, `TestQueueStaleNoSet`)
- [x] Timeout setelah set diverifikasi dengan read-back. (lokal: `TestSetTimeoutVerifiedByReadBack`, `TestSetTimeoutUnverifiedReturnsVerifyError`)
- [x] `clientRequestId` sama dan payload sama mengembalikan hasil cache. (lokal: `TestApplyServiceApplySuccessAndReplay`)
- [x] `clientRequestId` sama dan payload berbeda menghasilkan HTTP 409. (lokal: `TestApplyServiceIdempotencyConflict409`)

### Smoke dan staging

- [ ] Tar arm64 ter-import dan container manual `burst-calc` berjalan di RB5009 dengan healthcheck healthy. (infra: butuh Docker/RB5009)
- [ ] Deploy tidak membuat swap file baru dan tidak butuh akses registry. (infra: butuh RB5009; script manual tidak membuat swap dan tidak menarik registry)
- [ ] `http://10.2.187.15:8081/healthz` menjawab dari HP lewat ZeroTier. (infra: butuh RB5009/ZeroTier/HP; server lokal sudah menjawab `/healthz`)
- [ ] UI terbuka dari HP data seluler dengan WiFi mati. (infra: butuh HP/ZeroTier/RB5009)
- [ ] Kalkulasi golden tampil benar di browser HP. (infra: butuh HP/RB5009/ZeroTier; golden sudah lulus lokal lewat HTTP dan browser pengembangan)
- [ ] Preset tersimpan dan tetap ada setelah browser ditutup. (infra: verifikasi di browser HP setelah deploy staging)
- [ ] Journal apply tercatat setelah apply uji ke profil non-produksi. (infra: butuh RB5009/profil non-produksi nyata)
- [ ] RAM idle terukur maksimum 16 MiB setelah 10 menit. (infra: butuh pengukuran RB5009)
- [ ] CPU idle terukur di bawah 1 persen selama 10 menit. (infra: butuh pengukuran RB5009)
- [ ] Update ke tar versi uji dan rollback ke tar sebelumnya berhasil tanpa mengubah env dan firewall. (infra: butuh Docker/RB5009)

### Security

- [ ] Port 8081 tidak terjangkau dari WAN. (infra: butuh RB5009/WAN nyata)
- [ ] Member ZeroTier selain HP tidak bisa mencapai port 8081. (infra: butuh ZeroTier/RB5009 nyata)
- [x] Apply tanpa token menghasilkan HTTP 401. (lokal: `TestRouterAuthLockoutAndRecovery`, `TestAppE2EApplyEnabledAuthWiring`)
- [x] Token salah 6 kali dalam 1 menit memicu kunci 5 menit. (lokal: `TestRouterAuthLockoutAndRecovery`; kegagalan ke-6 HTTP 429 `token_locked`, `Retry-After: 300`)
- [x] Password API tidak muncul di response, log, journal, dan file export. (lokal: test anti-bocor di `client_test.go`, `config_test.go`, `main_test.go`; password hanya di env server dan tidak pernah dikirim ke UI/journal/export)
- [x] Body di atas 16384 byte ditolak HTTP 413. (lokal: `TestDecodeJSONStrictAndPayloadTooLarge`)
- [x] Certificate API-SSL dengan fingerprint berbeda ditolak. (lokal: `TestClientTLSFingerprintPinning`)
- [ ] Container berjalan sebagai user 65534 dan tidak punya shell. (infra: butuh Docker/RB5009; Dockerfile sudah `FROM scratch` dan `USER 65534:65534`)

## 18. Timeline

| Hari | Aktivitas |
| --- | --- |
| Hari 1 | Kunci model hitung, golden test, format rate, dan validasi input |
| Hari 2 | Renderer rate-limit, PPP, Hotspot, Queue, RADIUS, dan Static IP |
| Hari 3 | HTTP API, middleware, rate limit, healthcheck, dan error format |
| Hari 4 | UI kalkulator mobile-first dan tab snippet |
| Hari 5 | Preset, journal, export, import, dan manifest home screen |
| Hari 6 | RouterOS API client, login, sentence codec, dan fake server test |
| Hari 7 | Provider PPP, Hotspot, Queue, apply service, dan restore |
| Hari 8 | Dockerfile, export tar arm64, script deploy manual, CI artefak rilis, size gate, dan smoke test |
| Hari 9 | Deploy uji di RB5009, firewall ZeroTier, ukur RAM, CPU, dan ukuran image |
| Hari 10 | Perbaikan temuan, dokumentasi operasi, tagging `v1.0.0`, dan rilis tar plus checksum |

## 19. Definition of Done (BurstCalc)

- [x] Repo `burst-calc` berisi struktur final sesuai bagian 8. (lokal: struktur file repo sudah sesuai)
- [ ] Artefak `burst-calc-1.0.0-arm64.tar` format docker-archive tersedia beserta checksum SHA-256. (infra: butuh Docker; `Makefile`/CI sudah menyiapkan target build)
- [ ] Tar arm64 maksimum 10 MiB. (infra: belum ada tar hasil build Docker untuk diukur)
- [x] Binary arm64 maksimum 9 MiB. (lokal: 6.815.928 byte = 6,50 MiB)
- [ ] Container manual bernama `burst-calc` dan prosesnya `/burst-calc`. (infra: butuh RB5009/Docker; nama dan `ENTRYPOINT` sudah ditetapkan di `04-container.rsc` dan Dockerfile)
- [ ] VETH `veth-burst-calc` dan bridge `bridge-burst-calc` memakai subnet `172.17.0.0/24` yang tidak bentrok. (infra: butuh audit RB5009; script `01-network.rsc` sudah memakai subnet tersebut)
- [ ] DNAT ZeroTier eksplisit ke `10.2.187.15:8081` dan hanya dari IP HP yang dipin. (infra: butuh RB5009/ZeroTier; rule sudah disiapkan di `03-firewall.rsc`)
- [ ] Container offline kecuali API-SSL `172.17.0.1:8729`, tanpa masquerade keluar. (infra: butuh RB5009; rule accept API-SSL + drop koneksi baru sudah disiapkan)
- [ ] Deploy tidak membuat swap file dan ruang disk eksternal terpakai sesuai kontrak bagian 6. (infra: butuh RB5009; script manual tidak membuat swap)
- [x] Tidak ada volume dan tidak ada mount. (lokal: Dockerfile `scratch` tanpa `VOLUME`; `04-container.rsc` tanpa volume/mount)
- [ ] Deploy pertama `APPLY_ENABLED=false`, apply diaktifkan hanya setelah verifikasi bagian 16.10 lulus. (infra: belum ada deploy nyata; template/default sudah `false` dan teruji lokal)
- [ ] Update tar dan rollback tar pernah dicoba pada versi uji. (infra: butuh Docker/RB5009)
- [ ] Endpoint `http://10.2.187.15:8081/` terbuka dari HP lewat ZeroTier. (infra: butuh RB5009/ZeroTier/HP)
- [ ] Port 8081 tidak terbuka dari WAN. (infra: butuh RB5009/WAN nyata)
- [ ] Firewall ZeroTier hanya mengizinkan IP HP yang dipin. (infra: butuh RB5009/ZeroTier nyata)
- [x] Contoh golden 5M/10M menghasilkan string yang tepat. (lokal: `TestGoldenExampleNumbers`, smoke)
- [x] Semua snippet berasal dari 1 `CalcResult`. (lokal: `TestAllSnippetsFromSingleResult`)
- [x] Preset dan journal bekerja tanpa database server. (lokal: pengujian browser UI + `localStorage`; server tidak memakai database/volume)
- [x] Apply hanya meng-update objek existing. (lokal: `TestTargetNotFoundNoCreate`, test provider PPP/Hotspot/Queue)
- [x] Apply mewajibkan token admin dan modal diff. (lokal: test auth HTTP + pengujian browser modal diff)
- [x] Apply memakai optimistic concurrency nilai lama. (lokal: `TestStaleTargetReturns409NoSet`, `TestTargetMismatchNoSet`, `TestQueueStaleNoSet`)
- [x] Apply sukses hanya setelah read-back cocok. (lokal: `TestReadBackMismatchReturnsVerifyError`, `TestSetTimeoutVerifiedByReadBack`)
- [x] Restore nilai lama bekerja untuk PPP, Hotspot, dan Simple Queue. (lokal: `TestRateLimitRestore`, `TestHotspotRestore`, `TestQueueRestore`)
- [ ] RAM idle maksimum 16 MiB dan CPU idle di bawah 1 persen. (infra: butuh pengukuran di RB5009)
- [ ] Semua checklist bagian 17 lulus atau punya pengecualian tertulis. (infra: semua item lokal bagian 17 sudah lulus; item bertanda `(infra)` menunggu RB5009/Docker/ZeroTier/pengukuran)
- [x] README memuat endpoint, naming, batas ukuran, dan cara update serta rollback tar. (lokal: `README.md` sudah diperbarui)
- [x] Dokumen operasi memuat rotasi token, rotasi password API, update, dan rollback. (lokal: `docs/operasi.md` sudah diperbarui)

## 20. Roadmap Lanjutan + Ringkasan

| Fase | Deliverable |
| --- | --- |
| F0 | Dokumen perencanaan ini dan keputusan ZeroTier sebagai jalur remote |
| F1 | BurstCalc 1.0.0: kalkulator, snippet, preset, journal, apply update existing |
| F2 | Buat profil baru dari template terpilih dengan preview dan rollback |
| F3 | Import preset bersama lewat file JSON bertanda tangan checksum |
| F4 | Mode baca banyak router dengan target router terpisah dan token per router |
| F5 | Audit apply persisten opsional di volume, hanya jika kebutuhan audit melewati journal lokal |

**Cara menambah provider/modul baru (plug-and-play):**

| Langkah | Aksi |
| --- | --- |
| 1 | Tambahkan jenis target baru pada enum `TargetKind` dan validasi request |
| 2 | Buat provider yang mengimplementasikan `RouterProvider` tanpa mengubah calculator |
| 3 | Batasi field yang boleh di-set dalam provider dan tulis test sentence API |
| 4 | Daftarkan provider pada registry service dengan nama unik |
| 5 | Tambahkan route list dan apply dengan rate limit yang sama seperti provider lain |
| 6 | Tambahkan tab UI, journal target kind, checklist security, dan dokumentasi rollback |

**Ringkasan satu paragraf:** BurstCalc adalah kalkulator burst 1 binary Go untuk PPPoE dan Hotspot yang berjalan sebagai container manual `file=image.tar` di RB5009, memakai model integer kbps, menghasilkan semua snippet dari 1 `CalcResult`, menyimpan preset dan journal di browser, dan meng-apply perubahan hanya ke profil atau queue existing lewat RouterOS API dengan token, diff, optimistic concurrency, dan read-back. Akses HP memakai ZeroTier ke `10.2.187.15:8081` lalu DNAT manual ke container `172.17.0.2:8080`, sehingga app tidak butuh sidecar, tunnel, database, volume, registry, atau swap file, dengan target tar maksimum 10 MiB dan RAM idle maksimum 16 MiB.

## Lampiran A. YAML App Opsional, Bukan Jalur Utama

Lampiran ini hanya dipakai jika suatu saat BurstCalc sengaja dipindah ke sistem App. Jalur ini tidak dijalankan bersamaan dengan container manual bagian 16. Pindah jalur berarti menghentikan container manual, menghapus DNAT manual port 8081, lalu memasang App; port, env, dan target apply tidak boleh ganda.

Syarat dan konsekuensi jalur YAML App:

- Image wajib tersedia di registry yang bisa ditarik router, contoh `ghcr.io/rnet/burst-calc:1.0.0` multi-arch arm64 dan amd64.
- Router butuh DNS dan akses registry saat install dan update.
- Saat App pertama di-enable, sistem App membuat swap file sekitar 1 GiB di disk App. Kontrak disk jalur ini minimum 1,25 GiB bebas, bukan 128 MiB seperti jalur manual.
- Properti App dikunci `network=internal`, `use-https=no`, dan `auto-update=no` kecuali ada keputusan tertulis lain.
- `ROUTEROS_API_HOST` pada jalur ini adalah IP router pada network App dan wajib dibaca dari output router setelah App dibuat. Nilai itu tidak boleh ditebak dari contoh subnet mana pun.
- Secret pada environment YAML diperlakukan sebagai file privat. YAML berisi secret asli tidak di-commit ke repo.
- Update dilakukan dengan mengganti tag image pada YAML lalu update App. Rollback memakai tag sebelumnya.

Contoh YAML tanpa secret asli:

```yaml
name: burst-calc
descr: Kalkulator rasio burst MikroTik untuk PPPoE dan Hotspot
page: https://github.com/rnet/burst-calc
category: network
default-credential: token admin dipasang lewat environment
services:
  web:
    image: ghcr.io/rnet/burst-calc:1.0.0
    container_name: burst-calc-web
    restart: unless-stopped
    ports:
      - 8081:8080/tcp:web
    environment:
      APP_ENV: production
      APP_ADDR: ":8080"
      LOG_LEVEL: info
      GOMEMLIMIT: 12MiB
      GOGC: "50"
      APPLY_ENABLED: "false"
      ADMIN_TOKEN_SHA256: "<hash-sha256-token-admin>"
      ROUTEROS_API_HOST: "<ip-router-pada-network-app>"
      ROUTEROS_API_PORT: "8729"
      ROUTEROS_API_TLS: "true"
      ROUTEROS_API_TLS_PIN_SHA256: "<fingerprint-sha256-sertifikat>"
      ROUTEROS_API_USER: burstcalc
      ROUTEROS_API_PASSWORD: "<password-api-acak-minimum-24-karakter>"
      ROUTEROS_API_DIAL_TIMEOUT: 3s
      ROUTEROS_API_TIMEOUT: 5s
      TRUSTED_CIDRS: "10.2.187.20/32,192.168.88.0/24"
      MAX_BODY_BYTES: "16384"
```

Catatan pindah jalur: user API `address` pada jalur manual dibatasi `172.17.0.2/32`. Pada jalur App, alamat sumber container berbeda, jadi `address` user API, rule firewall, dan `ROUTEROS_API_HOST` wajib disesuaikan ulang dari nilai aktual network App sebelum apply diaktifkan.
