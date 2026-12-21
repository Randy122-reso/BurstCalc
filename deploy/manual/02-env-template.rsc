# BurstCalc 1.0.0 - 02-env-template.rsc
# Template env list BURSTCALC. Tanpa secret asli; GANTI semua placeholder <...>
# dan contoh IP/subnet sebelum menjalankan. Jangan commit file berisi nilai asli.
#
# Wajib diganti dengan nilai aktual:
#   <hash-sha256-token-admin>          -> SHA-256 hex 64 karakter token admin
#   <fingerprint-sha256-sertifikat>    -> fingerprint SHA-256 certificate API-SSL
#   <password-api-acak-minimum-24-karakter> -> password acak minimal 24 karakter
#   10.2.187.20                        -> IP ZeroTier HP yang dipin (contoh)
#   192.168.88.0/24                    -> subnet admin LAN (contoh)
#
# Deploy pertama selalu APPLY_ENABLED=false. Rahasia tetap harus valid sejak start
# pertama karena server memvalidasinya tanpa menunggu APPLY_ENABLED=true.
# Tahap 2 (bagian 16.11): ubah APPLY_ENABLED menjadi true setelah verifikasi 16.10.
# Tidak ada env TZ; image scratch tidak membawa tzdata dan log server memakai UTC.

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

# Verifikasi: /container/envs/print where list=BURSTCALC
