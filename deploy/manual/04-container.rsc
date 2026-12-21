# BurstCalc 1.0.0 - 04-container.rsc
# Tambah container manual burst-calc dari docker-archive arm64.
# Prasyarat:
#   - tar sudah ditransfer ke usb1/burst-calc/burst-calc-1.0.0-arm64.tar dan
#     ukuran file sudah dicocokkan dengan checksum SHA-256 dari PC.
#   - 01-network.rsc, 02-env-template.rsc (dengan secret asli), 03-firewall.rsc,
#     user API, serta certificate API-SSL sudah dipasang.
#   - Tidak ada container lain bernama burst-calc.
#
# PENTING: catat nilai tmpdir global sebelum mengubahnya.
#   /container/config/print
#   /container/config/set tmpdir=usb1/burst-calc/tmp
#   /file/print where name~"burst-calc"
#
# Jika RouterOS menolak swap-max=0, hapus parameter itu dari perintah /container/add
# dan catat hasilnya pada spike bagian 16.14. Script ini tidak idempoten.

/container/config/set tmpdir=usb1/burst-calc/tmp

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

# Tunggu ekstraksi selesai dan status container stopped, lalu start:
/container/print detail where name=burst-calc
# /container/start burst-calc
# /container/print detail where name=burst-calc
# /log/print follow-only where topics~"container"
