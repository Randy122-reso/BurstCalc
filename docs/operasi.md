# Operasi BurstCalc 1.0.0 — Deploy Manual Tar

Dokumen ini menjelaskan deploy container manual `file=image.tar`, update dan rollback tar, rotasi secret, backup data pengguna, serta troubleshooting BurstCalc. Semua perintah RouterOS dijalankan dari terminal RouterOS (SSH/WebFig) pada RB5009 target.

> Jalur utama adalah container manual. YAML App RouterOS hanya **Lampiran A opsional** di `deploy/optional/routeros-app.yaml` dan tidak boleh dijalankan bersamaan dengan container manual karena port `8081`, env, dan target apply akan ganda.

## 1. Identitas dan endpoint

| Item | Nilai |
| --- | --- |
| Repo | `burst-calc` |
| Image lokal | `burst-calc:1.0.0` |
| Artefak deploy | `burst-calc-1.0.0-arm64.tar` (docker-archive, 1 arsitektur `linux/arm64`) |
| Container | `burst-calc` |
| Proses | `/burst-calc` |
| VETH | `veth-burst-calc`, alamat `172.17.0.2/24`, gateway `172.17.0.1` |
| Bridge | `bridge-burst-calc`, alamat router `172.17.0.1/24` |
| Subnet container | `172.17.0.0/24` (wajib kosong dan tidak bentrok) |
| Env list | `BURSTCALC` pada `/container/envs` |
| Root-dir contoh | `usb1/burst-calc/root` |
| Path tar contoh | `usb1/burst-calc/burst-calc-1.0.0-arm64.tar` |
| Port container | `8080/tcp` |
| Port host / DNAT | `8081/tcp` ke `172.17.0.2:8080` |
| Endpoint ZeroTier | `http://10.2.187.15:8081/` lewat interface `zt1` |
| Endpoint LAN contoh | `http://192.168.88.1:8081/` hanya dari subnet admin |
| Network container | Bridge manual khusus; container offline kecuali API-SSL router `172.17.0.1:8729` |
| API host | `172.17.0.1` (deterministik pada `bridge-burst-calc`) |
| Volume / data server | Tidak ada pada 1.0.0 |
| Batas ukuran | Binary arm64 ≤ 9 MiB; tar arm64 ≤ 10 MiB |
| Budget runtime | `GOMEMLIMIT=12MiB`, `GOGC=50`; target RAM idle ≤ 16 MiB, CPU idle < 1% |

Tidak ada database atau volume persisten. Preset, journal, dan pengaturan kecil tersimpan di `localStorage` browser pada origin `http://10.2.187.15:8081/`. Log server JSON ke stdout memakai UTC tanpa env `TZ`; waktu yang ditampilkan UI dan journal memakai jam browser.

## 2. Prasyarat infra

- RB5009UG ARM64 dengan RouterOS 7.24, package `container` dan `zerotier` aktif.
- Device-mode container aktif dan disk eksternal memiliki ruang bebas minimum **128 MiB** untuk tar, root-dir, tar rollback, dan ruang ekstrak sementara. Jalur ini tidak membuat swap file.
- Interface `zt1` berstatus running dengan IP ZeroTier RB5009 `10.2.187.15/24`; IP ZeroTier HP yang dipakai admin dipin di ZeroTier Central (contoh penulisan rule `10.2.187.20`, ganti dengan IP aktual).
- Subnet `172.17.0.0/24` kosong dan tidak bentrok dengan alamat atau route existing.
- NTP aktif (drift waktu maksimum 60 detik).
- Akses transfer file ke router lewat WinBox, SCP, atau SFTP untuk mengupload tar. Router **tidak butuh DNS atau akses registry** untuk deploy manual.
- Certificate API-SSL di `/certificate` dan fingerprint SHA-256-nya jika memakai TLS (disarankan, port 8729).
- User RouterOS khusus `burstcalc` dengan policy `read,write,api` dan `address=172.17.0.2/32`.
- Backup konfigurasi RouterOS (`/export`) sebelum apply pertama. File export memuat env list dan dianggap file privat.

## 3. Audit RouterOS sebelum menjalankan script

Script di `deploy/manual/` hanya dijalankan **1 kali** dan tidak idempoten. Audit dulu kondisi router:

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

Ganti semua placeholder dan nilai contoh dengan nilai aktual:

| Placeholder contoh | Arti | Sumber nilai aktual |
| --- | --- | --- |
| `usb1` | Disk eksternal | `/disk/print` |
| `172.17.0.0/24` | Subnet container | Pastikan kosong di `/ip/address/print` dan `/ip/route/print` |
| `10.2.187.20` | IP ZeroTier HP | ZeroTier Central, sudah dipin |
| `192.168.88.1` | IP LAN router | `/ip/address/print` |
| `192.168.88.0/24` | Subnet admin LAN | Kebijakan LAN setempat |
| `<bridge-lan>` | Bridge LAN | `/interface/bridge/print` |
| `<nama-sertifikat>` | Certificate API-SSL | `/certificate/print` |
| `<hash-sha256-token-admin>` | Hash SHA-256 token admin | Dibuat di PC dari token acak |
| `<fingerprint-sha256-sertifikat>` | Fingerprint SHA-256 certificate API-SSL | `/certificate/print detail` |
| `<password-api-acak-minimum-24-karakter>` | Password acak user API | Password manager, minimal 24 karakter |

Posisi rule firewall baru wajib **sebelum** rule drop existing pada chain yang sama. Jika perlu gunakan `place-before=<nomor-rule-drop>`, lalu verifikasi urutan dengan `/ip/firewall/filter/print` dan `/ip/firewall/nat/print`. Jangan pernah membuka port `8081` dari WAN.

## 4. Build dan artefak arm64

Tar deploy wajib berformat **docker-archive 1 arsitektur `linux/arm64`**, bukan multi-arch OCI layout dan bukan `.tar.gz`. Gate ukuran: binary arm64 ≤ 9 MiB (`9.437.184` byte), tar arm64 ≤ 10 MiB (`10.485.760` byte), dan checksum SHA-256 dicatat bersama ukuran byte.

Jalur Docker Buildx:

```sh
VERSION=1.0.0
docker buildx build --platform linux/arm64 \
  --build-arg VERSION="$VERSION" \
  --load -t "burst-calc:$VERSION" .
mkdir -p dist
docker save "burst-calc:$VERSION" -o "dist/burst-calc-$VERSION-arm64.tar"
(cd dist && sha256sum "burst-calc-$VERSION-arm64.tar" > "burst-calc-$VERSION-arm64.tar.sha256")
tar -tf "dist/burst-calc-$VERSION-arm64.tar" | head
ls -l "dist/burst-calc-$VERSION-arm64.tar"
```

Jalur Podman:

```sh
podman build --platform linux/arm64 --build-arg VERSION=1.0.0 -t burst-calc:1.0.0 .
podman save --format docker-archive -o burst-calc-1.0.0-arm64.tar burst-calc:1.0.0
sha256sum burst-calc-1.0.0-arm64.tar > burst-calc-1.0.0-arm64.tar.sha256
```

Dengan `Makefile`: `make build-arm64`, `make size-check`, `make docker-archive`, `make tar-size-check`, `make checksum`, dan `make smoke` (smoke lokal memakai env dummy valid; bukan secret produksi).

Isi tar yang diharapkan memuat `manifest.json`, file config JSON, dan layer tar. Jika import di RouterOS gagal dengan error layer, archive kemungkinan masih berbentuk OCI layout; tulis ulang menjadi docker-archive 1 platform dengan Skopeo, lalu periksa isi tar lagi sebelum transfer ulang. Skopeo hanya menulis ulang format archive dan memilih platform; tidak mengonversi binary antar-arsitektur.

## 5. Deploy pertama — tahap 1 (`APPLY_ENABLED=false`)

Deploy pertama selalu `APPLY_ENABLED=false`. Meskipun apply nonaktif, server tetap memvalidasi seluruh secret dan koneksi API sejak start pertama; placeholder harus sudah diganti nilai asli agar tahap 2 cukup mengubah flag `APPLY_ENABLED`.

### 5.1 Network container

Jalankan `deploy/manual/01-network.rsc` setelah audit subnet kosong:

```routeros
/interface/bridge/add name=bridge-burst-calc protocol-mode=none comment=burst-calc
/ip/address/add address=172.17.0.1/24 interface=bridge-burst-calc comment=burst-calc
/interface/veth/add name=veth-burst-calc address=172.17.0.2/24 gateway=172.17.0.1 comment=burst-calc
/interface/bridge/port/add bridge=bridge-burst-calc interface=veth-burst-calc comment=burst-calc
```

Tidak ada rule masquerade untuk subnet container. Container tidak butuh internet, DNS, LAN, atau akses service router selain API-SSL `172.17.0.1:8729`. Jika subnet `172.17.0.0/24` diganti karena bentrok, ubah bersamaan alamat gateway/veth, `ROUTEROS_API_HOST`, rule firewall, dan `address` user API.

### 5.2 Env list `BURSTCALC`

Salin `deploy/manual/02-env-template.rsc`, ganti semua placeholder, lalu jalankan:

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

`TRUSTED_CIDRS` wajib diisi IP ZeroTier HP `/32` dan subnet admin LAN sebagai lapis kedua setelah firewall. Nilai kosong hanya untuk smoke test lokal di PC, bukan deploy RB5009. Nilai secret asli hanya ada di env list router dan export privat; jangan di-commit ke repo.

`ADMIN_TOKEN_SHA256` adalah hash SHA-256 token admin dalam hex 64 karakter; token asli dibuat acak dan tidak disimpan di server, repo, template, atau dokumen. Password API minimal 24 karakter, tanpa awalan `ganti-`, dan tanpa `<`/`>`. Jika `ROUTEROS_API_TLS=true`, pin wajib 64 karakter hex dan certificate harus cocok. Jika `ROUTEROS_API_TLS=false`, port wajib `8728` dan server menulis log peringatan setiap start; mode plain hanya boleh di subnet container manual ini.

### 5.3 User dan service API

```routeros
/user/group/add name=burstcalc-api policy=read,write,api comment=burst-calc
/user/add name=burstcalc group=burstcalc-api password="<password-api-acak>" address=172.17.0.2/32 comment=burst-calc
/ip/service/set api-ssl disabled=no certificate=<nama-sertifikat> address=172.17.0.2/32
/certificate/print detail where name="<nama-sertifikat>"
```

Ambil fingerprint SHA-256 certificate dari output terakhir dan isi ke `ROUTEROS_API_TLS_PIN_SHA256`. Policy `write` RouterOS tidak bisa dibatasi per menu; kompensasinya adalah user khusus, `address` `/32` hanya container, token admin, modal diff, dan `APPLY_ENABLED=false` sampai verifikasi selesai.

### 5.4 DNAT dan firewall

Jalankan `deploy/manual/03-firewall.rsc` setelah mengganti placeholder. Ringkasan rule:

```routeros
# Jalur ZeroTier: hanya dari IP HP dan hanya ke IP ZeroTier router.
/ip/firewall/nat/add chain=dstnat action=dst-nat protocol=tcp \
    in-interface=zt1 src-address=10.2.187.20 \
    dst-address=10.2.187.15 dst-port=8081 \
    to-addresses=172.17.0.2 to-ports=8080 comment=burst-calc-zt
/ip/firewall/filter/add chain=forward action=accept protocol=tcp \
    in-interface=zt1 src-address=10.2.187.20 \
    dst-address=172.17.0.2 dst-port=8080 \
    connection-state=new comment=burst-calc-zt

# Jalur LAN admin: hanya dari subnet admin dan hanya ke IP LAN router.
/ip/firewall/nat/add chain=dstnat action=dst-nat protocol=tcp \
    in-interface=<bridge-lan> src-address=192.168.88.0/24 \
    dst-address=192.168.88.1 dst-port=8081 \
    to-addresses=172.17.0.2 to-ports=8080 comment=burst-calc-lan
/ip/firewall/filter/add chain=forward action=accept protocol=tcp \
    in-interface=<bridge-lan> src-address=192.168.88.0/24 \
    dst-address=172.17.0.2 dst-port=8080 \
    connection-state=new comment=burst-calc-lan

# Balasan container dan batas keluar container.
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

Rule `burst-calc-reply` hanya ditambah jika belum ada rule established/related yang mencakup arah `bridge-burst-calc` ke LAN/WAN/ZeroTier. Rule drop container wajib sesudah rule accept API pada chain input. Semua rule baru wajib sebelum rule drop umum existing.

### 5.5 Transfer tar dan buat container

1. Transfer `burst-calc-1.0.0-arm64.tar` ke `usb1/burst-calc/` lewat WinBox/SCP/SFTP. Jangan hapus tar versi berjalan saat update.
2. Cocokkan checksum SHA-256 dan ukuran byte dengan catatan di PC.
3. Catat nilai `tmpdir` lama sebelum mengubahnya karena `tmpdir` adalah konfigurasi global container, lalu buat container sesuai `deploy/manual/04-container.rsc`:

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
```

Jika RouterOS menolak `swap-max=0`, hapus parameter itu dari perintah dan catat hasilnya pada spike verifikasi. Parameter itu tidak membuat swap; tujuannya memastikan container tidak memakai swap milik App lain jika swap sudah ada.

4. Tunggu ekstraksi selesai dan status container stopped, lalu start:

```routeros
/container/print detail where name=burst-calc
/container/start burst-calc
/container/print detail where name=burst-calc
/log/print follow-only where topics~"container"
```

### 5.6 Verifikasi sebelum apply diaktifkan

Semua baris ini wajib lulus saat `APPLY_ENABLED=false`. Tanda `(infra)` berarti harus diuji pada RB5009/ZeroTier nyata.

- [ ] `(infra)` `/container/print detail` menunjukkan `arch=arm64`, status running, dan healthcheck healthy.
- [ ] `GET /healthz` dan `GET /readyz` menjawab dari LAN admin.
- [ ] `GET /api/v1/meta` menunjukkan versi `1.0.0` dan apply nonaktif.
- [ ] Contoh golden 5M/10M menghasilkan `5M/10M 10M/20M 3750k/7500k 8/8 8 2500k/5000k` dari UI HP lewat ZeroTier.
- [ ] `(infra)` UI terbuka dari HP data seluler dengan WiFi mati.
- [ ] `(infra)` Member ZeroTier selain HP tidak bisa mencapai port 8081.
- [ ] `(infra)` Port 8081 tidak terjangkau dari WAN.
- [ ] `(infra)` Container tidak bisa membuka koneksi baru ke LAN, WAN, dan service router selain API-SSL 8729.
- [ ] `(infra)` `memory-current` idle maksimum 16 MiB setelah 10 menit.
- [ ] `(infra)` Tidak ada swap file baru pada `/disk/print` dan `/file/print where name~"swap"`.
- [ ] `(infra)` Restart router membuat container kembali running karena `start-on-boot=yes`.

Contoh uji dari LAN/ZeroTier:

```sh
curl -fsS http://10.2.187.15:8081/healthz
curl -fsS http://10.2.187.15:8081/readyz
curl -fsS -X POST -H 'Content-Type: application/json' \
  -d '{"profileName":"contoh-5m","upload":{"maxKbps":5000,"burstRatioPct":200},"download":{"maxKbps":10000,"burstRatioPct":200},"thresholdPct":75,"limitAtPct":50,"burstTimeSec":8,"priority":8}' \
  http://10.2.187.15:8081/api/v1/calc
```

`/healthz` menjawab `{"status":"ok","version":"1.0.0"}` dan `/readyz` memuat `"applyEnabled":false`.

## 6. Mengaktifkan apply — tahap 2

Setelah seluruh verifikasi tahap 1 lulus dan backup konfigurasi RouterOS dibuat:

```routeros
/container/envs/set [find list=BURSTCALC key=APPLY_ENABLED] value=true
/container/restart burst-calc
/container/print detail where name=burst-calc
```

`/readyz` sekarang menunjukkan `"applyEnabled":true`. Apply pertama wajib ke profil atau queue **non-produksi**. Verifikasi daftar target terbaca, diff benar, read-back cocok, journal tercatat, dan restore mengembalikan nilai lama. Jika 1 saja gagal, kembalikan `APPLY_ENABLED=false` dan restart container sebelum investigasi:

```routeros
/container/envs/set [find list=BURSTCALC key=APPLY_ENABLED] value=false
/container/restart burst-calc
```

## 7. Healthcheck dan readiness

- `GET /healthz` (dan `HEAD /healthz`): liveness proses, `{"status":"ok","version":"..."}`.
- `GET /readyz`: kesiapan konfigurasi, `{"status":"ready","version":"...","applyEnabled":true|false}`.
- Docker `HEALTHCHECK` memakai exec form `["/burst-calc", "healthcheck"]` dan RouterOS container memakai `healthcheck-cmd="CMD,/burst-calc,healthcheck"`, karena image `scratch` tidak punya shell.
- Subcommand `healthcheck` menurunkan URL dari `APP_ADDR` dan `APP_BASE_PATH` (bind `0.0.0.0`/`:` diterjemahkan ke loopback) serta memeriksa `GET /healthz` dengan timeout **2 detik**.
- Kedua endpoint tidak membutuhkan token dan dikecualikan dari `TRUSTED_CIDRS`.

## 8. Update manual tar

Update tidak mengubah VETH, bridge, env list, DNAT, dan firewall. Yang diganti hanya definisi container dan root-dir hasil ekstrak tar baru. Preset dan journal aman karena ada di browser HP.

1. Build tar versi baru, catat checksum SHA-256 dan ukuran byte; pastikan binary ≤ 9 MiB dan tar ≤ 10 MiB.
2. Upload tar baru ke `usb1/burst-calc/` tanpa menghapus tar versi berjalan.
3. Backup konfigurasi RouterOS dan export preset serta journal dari browser.
4. Stop container dan tunggu status stopped.
5. Remove definisi container lama.
6. Add container dari tar baru dengan parameter yang sama persis seperti bagian 5.5, hanya nama file tar yang berubah.
7. Tunggu ekstraksi selesai, start container, lalu ulangi verifikasi bagian 5.6.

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

Update tidak menghapus data pengguna karena data ada di browser, bukan di container. Cache idempotensi dan cache target hanya di memori dan hilang saat restart.

## 9. Rollback manual tar

Rollback memakai urutan yang sama dengan file tar versi sebelumnya:

1. Pastikan tar versi sebelumnya dan checksum-nya masih ada di `usb1/burst-calc/` atau upload ulang dari PC.
2. Jalankan urutan stop, remove definisi, add dengan `file=` tar lama, tunggu ekstraksi, lalu start.
3. Jangan mengubah env dan firewall. Jika `add` tar baru gagal, add kembali tar lama, start, dan verifikasi.
4. Periksa `/healthz`, `/readyz`, dan kalkulasi golden. Jika rollback terjadi saat ada operasi apply, pastikan target RouterOS berada pada nilai yang diharapkan (gunakan nilai lama dari UI atau restore dari journal) sebelum mengulang apply.

Simpan minimum 2 tar terakhir di router dan semua tar rilis di PC minimum 180 hari lengkap dengan checksum SHA-256.

## 10. Rotasi token admin

Token asli tidak pernah disimpan di server; server hanya menyimpan hash SHA-256 di env list `BURSTCALC` key `ADMIN_TOKEN_SHA256`.

1. Buat token acak baru yang panjang (32+ karakter acak dari password manager).
2. Hitung hash SHA-256 hex 64 karakter:

```sh
printf '%s' 'TOKEN-BARU' | sha256sum
```

Di Windows PowerShell:

```powershell
$sha = [System.Security.Cryptography.SHA256]::Create()
($sha.ComputeHash([System.Text.Encoding]::UTF8.GetBytes('TOKEN-BARU')) | ForEach-Object { $_.ToString('x2') }) -join ''
```

3. Ganti nilai env list dan restart container:

```routeros
/container/envs/set [find list=BURSTCALC key=ADMIN_TOKEN_SHA256] value="<hash-baru-64-hex>"
/container/restart burst-calc
```

4. Verifikasi: token lama ditolak HTTP 401 (`unauthorized`), token baru berhasil memuat target. Jika token salah dimasukkan berulang, IP tersebut dikunci 5 menit (`token_locked`, HTTP 429).
5. Bagikan token baru hanya ke admin berwenang. Token disimpan UI hanya di memori JavaScript dan dihapus otomatis setelah 5 menit tanpa aktivitas.

## 11. Rotasi password API RouterOS

1. Buat password acak baru minimal 24 karakter, tanpa awalan `ganti-`, tanpa karakter kontrol dan tanpa `<`/`>`.
2. Ubah password user `burstcalc` di RouterOS:

```routeros
/user/set burstcalc password="<password-baru-minimal-24-karakter>"
```

3. Segera ganti `ROUTEROS_API_PASSWORD` pada env list dan restart container:

```routeros
/container/envs/set [find list=BURSTCALC key=ROUTEROS_API_PASSWORD] value="<password-baru-minimal-24-karakter>"
/container/restart burst-calc
```

Selama jeda, `/api/v1/router/status` akan melaporkan `routeros_unavailable`/autentikasi gagal.

4. Verifikasi `/api/v1/router/status` dengan token admin menunjukkan `connected: true`, daftar target berhasil dimuat, dan apply uji ke target non-produksi berhasil terverifikasi read-back.
5. Jika gagal, kembalikan password user di RouterOS dan env list ke nilai lama lalu restart.

Password API hanya ada di env list container dan memori server; tidak pernah dikirim ke browser, journal, export, atau log.

## 12. Rotasi certificate API-SSL / pin

1. Perbarui certificate API-SSL di RouterOS, lalu salin fingerprint SHA-256 baru:

```routeros
/certificate/print detail where name~"api"
```

Fingerprint berupa 64 karakter hex (boleh ditulis dengan `:`).

2. Ganti `ROUTEROS_API_TLS_PIN_SHA256` pada env list dan restart container:

```routeros
/container/envs/set [find list=BURSTCALC key=ROUTEROS_API_TLS_PIN_SHA256] value="<fingerprint-baru-64-hex>"
/container/restart burst-calc
```

3. Uji `/api/v1/router/status`. Jika pin salah, error TLS pin muncul (`fingerprint certificate RouterOS API tidak cocok`) dan apply ditolak.
4. Untuk kembali ke API plain hanya jika mendesak: set `ROUTEROS_API_TLS=false`, `ROUTEROS_API_PORT=8728`, kosongkan pin. Server menulis log peringatan; gunakan hanya di subnet container manual `bridge-burst-calc` dan segera kembali ke TLS.

## 13. Backup dan restore data pengguna

- Data pengguna (preset maksimum 100, journal maksimum 200) hanya ada di `localStorage` browser. Tidak ada backup otomatis di server.
- Export backup JSON dari view **Preset** atau **Journal** (satu file berisi `schemaVersion`, `exportedAt`, `presets`, `journal`).
- Import backup memvalidasi schema version 1, jumlah entri, rentang input, keunikan nama preset, dan ukuran file (maksimum 2 MiB) sebelum mengganti data.
- Data dengan schema tidak dikenal atau rusak tidak ditimpa; UI menawarkan tombol **Unduh data lama** sebelum reset.
- Sebelum update mayor atau apply pertama, backup konfigurasi RouterOS (`/export`) dan export data browser. File `/export` memuat env list berisi hash token/password API sehingga wajib diperlakukan sebagai file privat.
- Mengganti origin (host, port, atau base path) membuat `localStorage` lama tidak terlihat; pertahankan `http://10.2.187.15:8081/`.

## 14. Logging dan monitoring

- Log JSON ke stdout container dengan level `LOG_LEVEL` (`debug`, `info`, `warn`, `error`) dan waktu UTC (tanpa env `TZ`; image `scratch` tidak membawa tzdata).
- Setiap request memiliki `X-Request-Id` (24 hex) dan body error memuat `requestId` yang sama.
- Log tidak pernah memuat token admin, header `Authorization`, atau password API.
- Log container dapat dilihat dengan `/log/print where topics~"container"` atau log runtime RouterOS; aplikasi tidak menulis file log sendiri.
- Status router dan daftar target di-cache 10 detik; error koneksi menampilkan pesan aman tanpa detail kredensial.
- Yang perlu dipantau: status container running/healthy, `/healthz`/`/readyz`, log level `WARN`/`ERROR`, serta kode HTTP 401/429/502/504 pada log.

## 15. Troubleshooting

| Gejala | Kode / HTTP | Penyebab umum | Tindakan |
| --- | --- | --- | --- |
| Fitur apply tidak tersedia | `apply_disabled` / 503 | `APPLY_ENABLED=false` (default tahap 1) | Selesaikan verifikasi tahap 1, lalu set `true` dan restart container |
| Token ditolak | `unauthorized` / 401 | Token salah atau belum dimasukkan | Masukkan token benar; token dihapus dari memori |
| Akses dikunci | `token_locked` / 429 | 5 kegagalan token dalam 1 menit | Tunggu 5 menit atau perbaiki token |
| IP ditolak | `ip_not_allowed` / 403 | IP sumber di luar `TRUSTED_CIDRS` | Isi IP HP `/32` dan subnet admin yang benar; jangan kosongkan di RB5009 |
| Body terlalu besar | `payload_too_large` / 413 | Body > `MAX_BODY_BYTES` (default 16384) | Perkecil request; header juga dibatasi 16384 byte |
| Terlalu sering | `rate_limited` / 429 | Rate limit per IP terlampaui | Tunggu sesuai `Retry-After` |
| Router tidak terjangkau | `routeros_unavailable` / 502 | Host/port/firewall/user/address salah, API mati | Cek `/api/v1/router/status`, rule accept API `172.17.0.1:8729`, user `burstcalc` `address=172.17.0.2/32` |
| Router timeout | `routeros_timeout` / 504 | API lambat/tidak merespons | Cek latensi jaringan bridge dan beban router |
| TLS pin gagal | error pin TLS | Pin tidak cocok certificate API-SSL | Perbarui pin dari `/certificate/print detail`, restart container |
| Nilai target berubah | `stale_target` / 409 | Nilai RouterOS berbeda dari nilai lama yang diharapkan | Muat ulang target lalu tinjau diff lagi |
| Target dynamic | `target_dynamic` / 409 | Target dibuat dinamis oleh RouterOS | Pilih target existing non-dinamis |
| Target tidak ditemukan / mismatch | `target_not_found` / `target_mismatch` / 409/404 | Objek dihapus atau `.id`/nama berubah | Muat ulang daftar; BurstCalc tidak membuat objek |
| Verifikasi gagal | `verify_failed` / 502 | Read-back tidak sama dengan nilai yang di-set | Periksa nilai aktual, gunakan restore nilai lama, cek RouterOS |
| Idempotensi bentrok | `idempotency_conflict` / 409 | `clientRequestId` sama dengan payload berbeda | Muat ulang lalu ulangi apply (UI membuat UUID baru) |
| Container tidak mau start | exit code 2 | Hash token contoh/kurang 64 hex, password API < 24/`ganti-`/`<>`, pin tidak valid, hostname, port plain bukan 8728, `TRUSTED_CIDRS` salah | Perbaiki env list; secret tetap divalidasi walau `APPLY_ENABLED=false`; pesan error tidak memuat secret |
| `/container/add` gagal | error import layer/parameter | Tar OCI/multi-arch/salah arsitektur, `swap-max=0` ditolak, atau disk/tmpdir bermasalah | Pastikan docker-archive arm64, coba tanpa `swap-max=0`, cek `/disk/print` dan ruang bebas ≥ 128 MiB |
| Healthcheck tidak healthy | status container unhealthy | Proses belum siap, `APP_ADDR`/base path salah, atau timeout loopback | Cek `/log/print where topics~"container"`, `/container/print detail`, dan `/burst-calc healthcheck` |

## 16. Batas ukuran dan performa

- Binary arm64 hasil cross-compile: 6.815.928 byte (6,50 MiB) pada build 1.0.0 setelah tzdata dihapus; batas CI 9 MiB.
- Tar deploy arm64 docker-archive: batas CI 10 MiB; checksum SHA-256 disimpan bersama tar.
- Budget container: `GOMEMLIMIT=12MiB`, `GOGC=50`, `memory-high=24M`, `memory-max=32M`, target RAM idle maksimum 16 MiB dan CPU idle di bawah 1 persen. Pengukuran akhir tetap dilakukan di RB5009 setelah container berjalan.
- Batas ukuran tar hanya dihitung dari file tar docker-archive 1 arsitektur arm64, bukan `.tar.gz` atau multi-arch.
- Timeout HTTP server: `ReadHeaderTimeout` 5 detik, `ReadTimeout` 15 detik, `WriteTimeout` 15 detik (atau `5*ROUTEROS_API_TIMEOUT+5 detik` saat apply aktif), `IdleTimeout` 60 detik, `MaxHeaderBytes` 16384. Graceful shutdown maksimum 10 detik.
- Healthcheck exec form membaca `/healthz` dengan timeout 2 detik.

## 17. Lampiran A: YAML App opsional

`deploy/optional/routeros-app.yaml` hanya untuk jalur alternatif jika suatu saat BurstCalc sengaja dipindah ke sistem App RouterOS. Jangan dijalankan bersamaan dengan container manual. Pindah jalur berarti menghentikan container manual dan menghapus DNAT manual port `8081` terlebih dahulu.

Konsekuensi jalur App: image wajib tersedia di registry yang bisa ditarik router (contoh `ghcr.io/rnet/burst-calc:1.0.0`, bisa dibangun manual atau lewat workflow opsional `.github/workflows/optional-ghcr.yml` dengan `workflow_dispatch`); router butuh DNS dan akses registry; sistem App membuat swap file sekitar 1 GiB saat App pertama di-enable sehingga butuh ruang bebas minimum 1,25 GiB; properti dikunci `network=internal`, `use-https=no`, `auto-update=no`; `ROUTEROS_API_HOST` wajib dibaca dari output network App setelah App dibuat; user API `address`, rule firewall, dan host wajib disesuaikan ulang dari nilai aktual network App sebelum apply diaktifkan. YAML berisi secret asli diperlakukan sebagai file privat dan tidak di-commit.

> Catatan verifikasi: langkah container, Docker, RB5009, dan ZeroTier di atas tidak dapat dijalankan di mesin pengembangan tanpa Docker/RB5009. Semua perilaku aplikasi (HTTP, UI, fake RouterOS, konfigurasi, dan ukuran binary arm64) sudah diuji lokal; checklist yang membutuhkan infra nyata ditandai `(infra)` di `Rencana-Pengembangan-BurstCalc-Revisi-Manual-Tar.md`.
