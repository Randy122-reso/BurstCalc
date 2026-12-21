# 🧾 BurstCalc: Rencana Pengembangan

> **Tagline:** *Hitung burst sekali, pakai di semua profil.*
>
> **Sub-tagline (README):** *Kalkulator rasio burst MikroTik 1 binary Go dengan UI vanilla, dideploy sebagai RouterOS App di RB5009, diakses privat dari HP lewat ZeroTier.*
>
> **Naming resmi:**
> - **Repo:** `burst-calc`
> - **Image:** `ghcr.io/rnet/burst-calc:1.0.0`
> - **Container:** `burst-calc-web`
> - **Proses:** `/burst-calc`
> - **Path data server:** tidak ada pada versi 1.0.0
> - **Volume:** tidak ada pada versi 1.0.0
> - **Endpoint utama:** `http://10.2.187.15:8081/`
> - **Tagline:** Hitung burst sekali, pakai di semua profil.
>
> **Asumsi:** BurstCalc berjalan di RB5009UG yang sama dengan interface ZeroTier `zt1` beralamat `10.2.187.15/24`, dan akses WebFig dari HP lewat ZeroTier sudah terbukti. Organisasi GHCR adalah `rnet`. Apply versi 1.0.0 hanya meng-update profil atau queue yang sudah ada, tidak membuat dan tidak menghapus objek RouterOS. Secret dipasang manual lewat environment pada YAML App dan file YAML diperlakukan sebagai file privat. IP ZeroTier HP dipin di ZeroTier Central; contoh `10.2.187.20` pada dokumen ini adalah contoh penulisan rule dan diganti IP aktual saat deploy. RouterOS target adalah 7.24 dengan package `container` dan `zerotier` aktif.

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
| Image | `ghcr.io/rnet/burst-calc:1.0.0` |
| Arsitektur image | `linux/arm64` wajib, `linux/amd64` untuk development dan CI |
| Nama App RouterOS | `burst-calc` |
| Nama container | `burst-calc-web` |
| Nama service YAML | `web` |
| Proses | `/burst-calc` |
| Port container | `8080/tcp` |
| Port host RouterOS | `8081/tcp` |
| Endpoint ZeroTier | `http://10.2.187.15:8081/` |
| Endpoint LAN contoh | `http://192.168.88.1:8081/` |
| Network App | `internal` |
| Interface ZeroTier | `zt1` |
| Path data server | Tidak ada |
| Volume | Tidak ada |
| Healthcheck | `GET /healthz` dan subcommand `/burst-calc healthcheck` |
| Readiness | `GET /readyz` |
| Penyimpanan browser | `burstcalc.presets.v1`, `burstcalc.journal.v1`, `burstcalc.settings.v1` |
| Batas image terkompresi | Maksimum 10 MiB per arsitektur |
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
- Image multi-arch ke GHCR dan YAML RouterOS App.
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
- Device-mode container aktif dan disk App dengan ruang bebas minimum 256 MiB.
- Interface `zt1` berstatus running dan IP ZeroTier RB5009 dipin pada `10.2.187.15`.
- IP ZeroTier HP dipin di ZeroTier Central.
- Firewall forward dari `zt1` ke port App hanya dari IP ZeroTier HP.
- Akses LAN ke port 8081 hanya dari subnet admin yang ditentukan.
- User RouterOS khusus `burstcalc` jika apply diaktifkan.
- Certificate API-SSL dan fingerprint SHA-256 jika mode TLS diaktifkan.
- DNS dan akses registry untuk RouterOS menarik image dari GHCR.
- NTP aktif agar log dan validasi certificate tidak drift.
- Backup konfigurasi RouterOS sebelum apply pertama.

## 4. Prinsip Desain

| Prinsip | Implementasi |
| --- | --- |
| Satu sumber hitung | Semua snippet dan apply berasal dari 1 `CalcResult` yang dihitung server |
| Integer, bukan float | Rate internal integer kbps; rasio disimpan sebagai persen integer |
| Kecil secara terukur | CI gagal jika image terkompresi di atas 10 MiB atau binary di atas 9 MiB |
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
                                              | DNAT 8081 -> container 8080  |
+-------------------+        LAN admin        |                              |
| Browser laptop    | ----------------------> | +--------------------------+ |
+-------------------+                         | | burst-calc-web           | |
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
| Bind container | App bind `0.0.0.0:8080` di dalam container |
| Port host | RouterOS meneruskan `8081/tcp` ke container `8080/tcp` |
| Network App | `network=internal`, container berada di belakang NAT App |
| HTTPS App | `use-https=no`, akses memakai HTTP di dalam tunnel ZeroTier |
| Auto-update | `auto-update=no`, update image manual per tag |
| Firewall ZeroTier | Forward `zt1` ke App hanya dari IP ZeroTier HP, tujuan akhir container port 8080 |
| Firewall LAN | Port 8081 hanya dari subnet admin; tidak dibuka dari WAN |
| Firewall container keluar | Container hanya perlu mencapai RouterOS API; forward container ke WAN dan LAN ditolak kecuali established dan related |
| Volume | Tidak ada volume dan tidak ada required mount |
| Disk App | Ruang bebas minimum 256 MiB, storage eksternal direkomendasikan |
| RAM | Budget container maksimum 32 MiB, target idle maksimum 16 MiB |
| CPU | Target idle di bawah 1 persen, burst hitung di bawah 50 ms per request |
| DNS | App tidak butuh DNS keluar; RouterOS butuh DNS untuk menarik image GHCR |
| NTP | Waktu RouterOS tersinkron dengan drift maksimum 60 detik |
| RouterOS API | API-SSL `8729/tcp` direkomendasikan; API plain `8728/tcp` hanya untuk network internal App |
| User API | User khusus `burstcalc`, policy `read,write,api`, address dibatasi subnet internal App |
| API host | Diisi IP router pada network `internal` dari `/app/network/print`, bukan ditebak dari subnet |
| Backup | Backup RouterOS dan export preset serta journal sebelum update mayor |
| Rollback | Tag image sebelumnya tetap tersedia di GHCR minimum 180 hari |

RouterOS App mendukung arsitektur arm64 dan x86, membutuhkan package container, dan merekomendasikan storage eksternal. Properti `network=internal` menempatkan app di belakang NAT, sedangkan `use-https` mengatur URL aplikasi memakai HTTPS atau tidak.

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
| Build image | Docker Buildx multi-arch |
| Registry | GHCR |
| CI | GitHub Actions |
| Lint | `go vet` dan Staticcheck 2025.x |
| Vulnerability scan | `govulncheck` dan Trivy |
| SBOM | Syft format SPDX JSON |
| Signing image | Cosign keyless |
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
│   └── routeros-app.yaml           # YAML App tanpa secret asli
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
TZ=Asia/Jakarta

# ── Runtime budget ──
GOMEMLIMIT=12MiB
GOGC=50

# ── Apply dan token admin ──
APPLY_ENABLED=true
ADMIN_TOKEN_SHA256=aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa

# ── RouterOS API ──
ROUTEROS_API_HOST=172.18.0.1
ROUTEROS_API_PORT=8729
ROUTEROS_API_TLS=true
ROUTEROS_API_TLS_PIN_SHA256=bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb
ROUTEROS_API_USER=burstcalc
ROUTEROS_API_PASSWORD=ganti-password-api-32-karakter-acak
ROUTEROS_API_DIAL_TIMEOUT=3s
ROUTEROS_API_TIMEOUT=5s

# ── Keamanan HTTP ──
TRUSTED_CIDRS=
MAX_BODY_BYTES=16384
```

**Aturan:**

- `ADMIN_TOKEN_SHA256` adalah hash SHA-256 token admin dalam hex 64 karakter; token asli tidak disimpan di YAML.
- Server menolak start jika apply aktif tetapi hash token masih nilai contoh, password API mengandung kata `ganti-`, atau password API kurang dari 24 karakter.
- Jika `ROUTEROS_API_TLS=true`, `ROUTEROS_API_TLS_PIN_SHA256` wajib 64 karakter hex dan certificate server harus cocok.
- Jika `ROUTEROS_API_TLS=false`, port wajib 8728 dan server menulis log peringatan setiap start.
- `ROUTEROS_API_HOST` wajib IP literal hasil `/app/network/print` untuk network `internal`; hostname tidak diterima.
- `APPLY_ENABLED=false` membuat semua route apply dan daftar target mengembalikan HTTP 503 dengan kode `apply_disabled`.
- `TRUSTED_CIDRS` kosong berarti app percaya pada firewall RouterOS; jika diisi, request di luar CIDR ditolak HTTP 403.
- Secret tidak boleh masuk log, response API, journal, preset, atau file `.rsc`.
- Perubahan environment membutuhkan restart container; tidak ada reload konfigurasi runtime.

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
3. Paket masuk lewat `zt1`, melewati firewall forward sempit, lalu DNAT App meneruskan ke container port 8080.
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
| Password API | User khusus, policy minimum, address dibatasi subnet internal App |
| API TLS | API-SSL 8729 dengan pinning fingerprint SHA-256 |
| API plain | Hanya jika eksplisit `ROUTEROS_API_TLS=false`, port 8728, network internal saja |
| Replay apply | `clientRequestId` dan hash payload, cache 600 detik |
| Mismatch target | Nama, `.id`, dan nilai lama harus cocok sebelum set |
| Unknown reference | Target tidak ditemukan menghasilkan HTTP 404 dan tidak membuat objek baru |
| Input validation | Rentang numerik, pola nama, IPv4, dan MAC divalidasi server |
| Injection snippet | Username dan nama profil memakai whitelist karakter; quote dan newline ditolak |
| SQL injection | N/A: alasan tidak ada database dan tidak ada query SQL |
| Korupsi localStorage | Schema version, validasi import, batas entri, opsi unduh sebelum reset |
| Secret handling | Token asli tidak disimpan; password API hanya di environment dan memori server |
| Log | JSON ke stdout, request ID, tanpa token, password, dan header Authorization |
| Log rotation | Ditangani runtime container dan RouterOS; app tidak menulis file log |
| Container privilege | User `65534:65534`, filesystem scratch, tanpa shell, tanpa volume |
| Resource exhaustion | Body 16384 byte, in-flight 32, apply concurrency 1, cache terbatas |
| Time drift | NTP infra; journal memakai waktu browser dan ditandai sebagai waktu lokal |
| Audit | Journal lokal mencatat target, nilai lama, nilai baru, dan status verify |
| Update image | Tag eksplisit, auto-update mati, rollback ke tag sebelumnya |
| Residual risk API | Policy write RouterOS tidak bisa dibatasi per menu; kompensasinya token app, user khusus, dan address restriction |

## 16. Build, Deploy, CI/CD

### 16.1 Dockerfile

```dockerfile
FROM golang:1.24-alpine AS build
ARG TARGETARCH
WORKDIR /src
COPY go.mod ./
COPY cmd ./cmd
COPY internal ./internal
COPY web ./web
RUN CGO_ENABLED=0 GOOS=linux GOARCH=$TARGETARCH \
    go build -trimpath -ldflags="-s -w -X main.version=1.0.0" \
    -o /out/burst-calc ./cmd/burst-calc

FROM scratch
COPY --from=build /out/burst-calc /burst-calc
USER 65534:65534
EXPOSE 8080
ENTRYPOINT ["/burst-calc"]
```

### 16.2 Manifest RouterOS App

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
      TZ: Asia/Jakarta
      GOMEMLIMIT: 12MiB
      GOGC: "50"
      APPLY_ENABLED: "true"
      ADMIN_TOKEN_SHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
      ROUTEROS_API_HOST: "172.18.0.1"
      ROUTEROS_API_PORT: "8729"
      ROUTEROS_API_TLS: "true"
      ROUTEROS_API_TLS_PIN_SHA256: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
      ROUTEROS_API_USER: burstcalc
      ROUTEROS_API_PASSWORD: "ganti-password-api-32-karakter-acak"
      ROUTEROS_API_DIAL_TIMEOUT: 3s
      ROUTEROS_API_TIMEOUT: 5s
      TRUSTED_CIDRS: ""
      MAX_BODY_BYTES: "16384"
```

Properti App di luar YAML dikunci sebagai kontrak: `network=internal`, `use-https=no`, dan `auto-update=no`. YAML custom app RouterOS memakai field `name`, `descr`, `page`, `category`, `services`, `image`, `ports`, dan `command` pada contoh resmi. Field `container_name`, `environment`, `volumes`, dan `restart` juga dikenal pada schema App. BurstCalc sengaja tidak memakai `volumes`.

Update image dilakukan dengan mengganti tag pada YAML, menarik image baru, restart App, lalu memeriksa `/healthz`, `/readyz`, dan 1 kalkulasi golden. Rollback memakai tag sebelumnya dan YAML environment yang sama. Secret tidak ikut berubah saat update image.

### 16.3 CI/CD pipeline

- Trigger pull request: `go test ./...`, `go vet ./...`, Staticcheck, dan build `linux/amd64`.
- Trigger push ke `main`: test, build multi-arch, smoke test container, dan laporan ukuran image.
- Trigger tag `v1.0.0`: test, build `linux/arm64` dan `linux/amd64`, publish `ghcr.io/rnet/burst-calc:1.0.0`.
- Size gate: CI gagal jika image terkompresi per arsitektur di atas 10 MiB.
- Binary gate: CI gagal jika binary arm64 di atas 9 MiB.
- Smoke gate: container harus menjawab `/healthz` dalam 5 detik dan `/api/v1/calc` untuk contoh golden.
- Security gate: `govulncheck` dan Trivy tidak boleh menemukan temuan critical atau high yang belum diterima tertulis.
- Release artifact: SBOM SPDX JSON, checksum image digest, dan tanda tangan Cosign.
- Tag `latest` boleh diterbitkan untuk development, tetapi YAML produksi wajib memakai tag versi eksplisit.

## 17. Testing Checklist

### Unit dan service

- [x] Contoh 5M/10M menghasilkan `5M/10M 10M/20M 3750k/7500k 8/8 8 2500k/5000k`.
- [x] Rasio 100 persen menghasilkan burst sama dengan max dan warning tidak ada burst efektif.
- [x] Threshold 75 persen dihitung dari max, bukan dari burst.
- [x] Limit-at 50 persen dihitung dari max per arah.
- [x] Pembulatan integer memakai setengah ke atas untuk nilai ganjil.
- [x] Format 999k, 1000k menjadi 1M, 7500k tetap 7500k, dan 10000k menjadi 10M.
- [x] Input di luar rentang menghasilkan error validasi per field.
- [x] Nama profil dengan quote, spasi, dan newline ditolak.

### Integration

- [x] Fake RouterOS API menerima login dan sentence list profil PPP.
- [x] Apply profil PPP meng-set hanya `rate-limit`.
- [x] Apply profil Hotspot meng-set hanya `rate-limit`.
- [x] Apply Simple Queue meng-set 6 field yang diizinkan dan tidak mengubah target queue.
- [x] Nilai lama tidak cocok menghasilkan HTTP 409 dan tidak ada sentence set.
- [x] Timeout setelah set diverifikasi dengan read-back.
- [x] `clientRequestId` sama dan payload sama mengembalikan hasil cache.
- [x] `clientRequestId` sama dan payload berbeda menghasilkan HTTP 409.

### Smoke dan staging

- [ ] Image arm64 berjalan di RB5009 sebagai App `burst-calc`. (infra: butuh Docker/GHCR/RB5009 nyata; Dockerfile, YAML, dan workflow CI sudah disiapkan)
- [ ] `http://10.2.187.15:8081/healthz` menjawab dari HP lewat ZeroTier. (infra: diuji lokal di loopback, belum di RB5009/ZeroTier)
- [ ] UI terbuka dari HP data seluler dengan WiFi mati. (infra: UI sudah diuji di browser desktop lokal)
- [ ] Kalkulasi golden tampil benar di browser HP. (infra: golden sudah diuji di browser desktop lokal dan unit test)
- [ ] Preset tersimpan dan tetap ada setelah browser ditutup. (infra: penyimpanan `localStorage` dan pemuatan ulang sudah diuji lokal di browser desktop; persistensi di browser HP belum diuji)
- [ ] Journal apply tercatat setelah apply uji ke profil non-produksi. (infra: alur apply + journal sudah diuji lokal memakai fake RouterOS API)
- [ ] RAM idle terukur maksimum 16 MiB setelah 10 menit. (infra: belum diukur di RB5009)
- [ ] CPU idle terukur di bawah 1 persen selama 10 menit. (infra: belum diukur di RB5009)

### Security

- [ ] Port 8081 tidak terjangkau dari WAN. (infra: butuh RB5009/firewall nyata)
- [ ] Member ZeroTier selain HP tidak bisa mencapai port 8081. (infra: butuh ZeroTier Central/RB5009 nyata)
- [x] Apply tanpa token menghasilkan HTTP 401.
- [x] Token salah 6 kali dalam 1 menit memicu kunci 5 menit.
- [x] Password API tidak muncul di response, log, journal, dan file export.
- [x] Body di atas 16384 byte ditolak HTTP 413.
- [x] Certificate API-SSL dengan fingerprint berbeda ditolak.
- [ ] Container berjalan sebagai user 65534 dan tidak punya shell. (infra: butuh Docker nyata; Dockerfile sudah `FROM scratch` dan `USER 65534:65534`)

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
| Hari 8 | Dockerfile, YAML App, CI multi-arch, size gate, dan smoke test |
| Hari 9 | Deploy uji di RB5009, firewall ZeroTier, ukur RAM, CPU, dan ukuran image |
| Hari 10 | Perbaikan temuan, dokumentasi operasi, tagging `v1.0.0`, dan rilis GHCR |

## 19. Definition of Done (BurstCalc)

- [x] Repo `burst-calc` berisi struktur final sesuai bagian 8. (file lengkap di `D:\BurstCalc`; publikasi ke repo GitHub/GHCR belum diuji — infra)
- [ ] Image `ghcr.io/rnet/burst-calc:1.0.0` tersedia untuk `linux/arm64`. (infra: butuh GitHub/GHCR/Docker)
- [ ] Image terkompresi arm64 maksimum 10 MiB. (infra: gate ada di CI; belum bisa di-build di mesin ini)
- [x] Binary arm64 maksimum 9 MiB. (7.274.680 byte = 6,94 MiB hasil cross-compile lokal)
- [ ] Container bernama `burst-calc-web` dan prosesnya `/burst-calc`. (infra: butuh Docker nyata; Dockerfile `ENTRYPOINT ["/burst-calc"]` dan YAML `container_name: burst-calc-web` sudah ditetapkan)
- [ ] App RouterOS memakai `network=internal`. (infra: properti App di luar YAML; kontrak terdokumentasi di `deploy/routeros-app.yaml` dan `docs/operasi.md`)
- [ ] App RouterOS memakai `use-https=no`. (infra: properti App di luar YAML; kontrak terdokumentasi di `deploy/routeros-app.yaml` dan `docs/operasi.md`)
- [ ] App RouterOS memakai `auto-update=no`. (infra: properti App di luar YAML; kontrak terdokumentasi di `deploy/routeros-app.yaml` dan `docs/operasi.md`)
- [x] Tidak ada volume pada YAML produksi.
- [ ] Endpoint `http://10.2.187.15:8081/` terbuka dari HP lewat ZeroTier. (infra)
- [ ] Port 8081 tidak terbuka dari WAN. (infra)
- [ ] Firewall ZeroTier hanya mengizinkan IP HP yang dipin. (infra)
- [x] Contoh golden 5M/10M menghasilkan string yang tepat.
- [x] Semua snippet berasal dari 1 `CalcResult`.
- [x] Preset dan journal bekerja tanpa database server.
- [x] Apply hanya meng-update objek existing.
- [x] Apply mewajibkan token admin dan modal diff.
- [x] Apply memakai optimistic concurrency nilai lama.
- [x] Apply sukses hanya setelah read-back cocok.
- [x] Restore nilai lama bekerja untuk PPP, Hotspot, dan Simple Queue.
- [ ] RAM idle maksimum 16 MiB dan CPU idle di bawah 1 persen. (infra: belum diukur di RB5009)
- [ ] Semua checklist bagian 17 lulus atau punya pengecualian tertulis. (menunggu item staging/security ber-tag `(infra)`; item lokal sudah lulus)
- [x] README memuat endpoint, naming, batas ukuran, dan cara update tag.
- [x] Dokumen operasi memuat rotasi token, rotasi password API, update, dan rollback.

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

**Ringkasan satu paragraf:** BurstCalc adalah kalkulator burst 1 binary Go untuk PPPoE dan Hotspot yang berjalan sebagai RouterOS App di RB5009, memakai model integer kbps, menghasilkan semua snippet dari 1 `CalcResult`, menyimpan preset dan journal di browser, dan meng-apply perubahan hanya ke profil atau queue existing lewat RouterOS API dengan token, diff, optimistic concurrency, dan read-back. Akses HP memakai ZeroTier ke `10.2.187.15:8081`, sehingga app tidak butuh sidecar, tunnel, database, atau volume, dengan target image maksimum 10 MiB dan RAM idle maksimum 16 MiB.