# BurstCalc 1.0.0 - 01-network.rsc
# Network container manual: bridge-burst-calc, veth-burst-calc, gateway 172.17.0.1.
# Jalankan 1 kali; script ini tidak idempoten. Audit dulu (bagian 16.4):
#   /ip/address/print ; /ip/route/print ; /interface/bridge/print ;
#   /interface/veth/print ; /container/print
# Pastikan subnet 172.17.0.0/24 kosong dan tidak bentrok dengan alamat/route existing.
# Jika subnet diganti, ubah juga alamat gateway/veth di sini, ROUTEROS_API_HOST,
# address user API, dan rule DNAT/firewall secara bersamaan.
# Tidak ada rule masquerade untuk subnet container.

/interface/bridge/add name=bridge-burst-calc protocol-mode=none comment=burst-calc
/ip/address/add address=172.17.0.1/24 interface=bridge-burst-calc comment=burst-calc
/interface/veth/add name=veth-burst-calc address=172.17.0.2/24 gateway=172.17.0.1 comment=burst-calc
/interface/bridge/port/add bridge=bridge-burst-calc interface=veth-burst-calc comment=burst-calc

# Verifikasi:
# /interface/bridge/print where name=bridge-burst-calc
# /interface/veth/print where name=veth-burst-calc
# /ip/address/print where interface=bridge-burst-calc
