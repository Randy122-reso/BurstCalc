# BurstCalc 1.0.0 - 03-firewall.rsc
# DNAT dan filter untuk container manual burst-calc.
# GANTI placeholder/contoh sebelum menjalankan:
#   <bridge-lan>            -> bridge LAN, lihat /interface/bridge/print
#   <ip-zerotier-hp>        -> IP ZeroTier HP yang dipin (contoh 10.2.187.20)
#   <ip-lan-router>         -> IP LAN router (contoh 192.168.88.1)
#   <subnet-admin-lan>      -> subnet admin LAN (contoh 192.168.88.0/24)
#
# Posisi rule baru wajib SEBELUM rule drop existing pada chain yang sama.
# Jika perlu gunakan place-before=<nomor-rule-drop> lalu verifikasi urutan dengan
# /ip/firewall/filter/print dan /ip/firewall/nat/print.
# Port 8081 tidak pernah dibuka dari WAN.
#
# File ini memakai contoh IP 10.2.187.20, 192.168.88.1, 192.168.88.0/24 sesuai
# dokumentasi; ganti dengan nilai aktual hasil audit. Placeholder <...> harus
# diganti agar perintah valid.

# --- Jalur ZeroTier: hanya dari IP HP dan hanya ke IP ZeroTier router ---
/ip/firewall/nat/add chain=dstnat action=dst-nat protocol=tcp \
    in-interface=zt1 src-address=<ip-zerotier-hp> \
    dst-address=10.2.187.15 dst-port=8081 \
    to-addresses=172.17.0.2 to-ports=8080 comment=burst-calc-zt
/ip/firewall/filter/add chain=forward action=accept protocol=tcp \
    in-interface=zt1 src-address=<ip-zerotier-hp> \
    dst-address=172.17.0.2 dst-port=8080 \
    connection-state=new comment=burst-calc-zt

# --- Jalur LAN admin: hanya dari subnet admin dan hanya ke IP LAN router ---
/ip/firewall/nat/add chain=dstnat action=dst-nat protocol=tcp \
    in-interface=<bridge-lan> src-address=<subnet-admin-lan> \
    dst-address=<ip-lan-router> dst-port=8081 \
    to-addresses=172.17.0.2 to-ports=8080 comment=burst-calc-lan
/ip/firewall/filter/add chain=forward action=accept protocol=tcp \
    in-interface=<bridge-lan> src-address=<subnet-admin-lan> \
    dst-address=172.17.0.2 dst-port=8080 \
    connection-state=new comment=burst-calc-lan

# --- Balasan container dan batas keluar container ---
# Rule burst-calc-reply hanya ditambah jika belum ada rule established/related
# yang mencakup arah bridge-burst-calc -> LAN/WAN/ZeroTier.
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

# Verifikasi urutan rule (rule drop container harus sesudah rule accept API):
# /ip/firewall/filter/print where comment~"burst-calc"
# /ip/firewall/nat/print where comment~"burst-calc"
