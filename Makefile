VERSION ?= 1.0.0
GO ?= go
OUT ?= bin
BIN ?= $(OUT)/burst-calc
LDFLAGS := -s -w -X main.version=$(VERSION)
BINARY_LIMIT_BYTES := 9437184
TAR_LIMIT_BYTES := 10485760
TAR_NAME := burst-calc-$(VERSION)-arm64.tar
TAR := $(OUT)/$(TAR_NAME)
IMAGE ?= burst-calc:$(VERSION)
SMOKE_PORT ?= 18099
SMOKE_ADDR ?= 127.0.0.1:$(SMOKE_PORT)
SMOKE_BODY := {"profileName":"contoh-5m","upload":{"maxKbps":5000,"burstRatioPct":200},"download":{"maxKbps":10000,"burstRatioPct":200},"thresholdPct":75,"limitAtPct":50,"burstTimeSec":8,"priority":8}
GOLDEN := 5M/10M 10M/20M 3750k/7500k 8/8 8 2500k/5000k
# Nilai dummy khusus smoke test lokal; bukan secret produksi.
SMOKE_TOKEN_HASH := 0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef
SMOKE_TLS_PIN := bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb
SMOKE_PASSWORD := password-api-acak-32-karakter-xyz

.PHONY: help fmt fmt-check vet test lint build build-linux-amd64 build-arm64 size-check smoke docker-build docker-archive checksum tar-size-check ci clean

help:
	@echo "Target BurstCalc:"
	@echo "  make test            jalankan semua unit/integration test"
	@echo "  make vet             go vet ./..."
	@echo "  make fmt-check       gagal jika ada file Go belum gofmt"
	@echo "  make build           binary host ke $(BIN)"
	@echo "  make build-linux-amd64  binary statis linux/amd64"
	@echo "  make build-arm64     binary statis linux/arm64 ke $(OUT)/burst-calc-linux-arm64"
	@echo "  make size-check      gagal jika binary arm64 > 9 MiB"
	@echo "  make smoke           jalankan server lokal dan uji healthz/readyz/calc/aset gzip"
	@echo "  make docker-build    build image dev linux/amd64 $(IMAGE)-amd64 (butuh Docker BuildKit)"
	@echo "  make docker-archive  build image arm64 lalu simpan $(TAR) + checksum SHA-256"
	@echo "  make checksum        tulis ulang checksum SHA-256 untuk $(TAR) yang sudah ada"
	@echo "  make tar-size-check  gagal jika tar arm64 > 10 MiB"
	@echo "  make ci              fmt-check + vet + test + build-arm64 + size-check + smoke"

fmt:
	gofmt -w cmd internal

fmt-check:
	@out="$$(gofmt -l cmd internal)"; \
	if [ -n "$$out" ]; then echo "File berikut belum gofmt:"; echo "$$out"; exit 1; fi; \
	echo "gofmt OK"

vet:
	$(GO) vet ./...

test:
	$(GO) test ./... -count=1

lint: fmt-check vet
	@if command -v staticcheck >/dev/null 2>&1; then staticcheck ./...; else echo "staticcheck tidak terpasang; dilewati (CI menjalankan staticcheck)"; fi

build:
	@mkdir -p $(OUT)
	$(GO) build -trimpath -ldflags="$(LDFLAGS)" -o $(BIN) ./cmd/burst-calc

build-linux-amd64:
	@mkdir -p $(OUT)
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 $(GO) build -trimpath -ldflags="$(LDFLAGS)" -o $(OUT)/burst-calc-linux-amd64 ./cmd/burst-calc

build-arm64:
	@mkdir -p $(OUT)
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 $(GO) build -trimpath -ldflags="$(LDFLAGS)" -o $(OUT)/burst-calc-linux-arm64 ./cmd/burst-calc

size-check: build-arm64
	@size=$$(wc -c < $(OUT)/burst-calc-linux-arm64 | tr -d ' '); \
	echo "binary arm64: $$size byte (limit $(BINARY_LIMIT_BYTES) byte / 9 MiB)"; \
	if [ "$$size" -gt "$(BINARY_LIMIT_BYTES)" ]; then echo "GAGAL: binary arm64 melebihi 9 MiB"; exit 1; fi; \
	echo "size-check binary OK"

smoke: build
	@set -e; \
	APP_ENV=production APP_ADDR=$(SMOKE_ADDR) APPLY_ENABLED=false LOG_LEVEL=error \
	ADMIN_TOKEN_SHA256="$(SMOKE_TOKEN_HASH)" \
	ROUTEROS_API_HOST=172.17.0.1 ROUTEROS_API_PORT=8729 ROUTEROS_API_TLS=true \
	ROUTEROS_API_TLS_PIN_SHA256="$(SMOKE_TLS_PIN)" \
	ROUTEROS_API_USER=burstcalc ROUTEROS_API_PASSWORD="$(SMOKE_PASSWORD)" \
	TRUSTED_CIDRS= \
	./$(BIN) >/dev/null 2>&1 & pid=$$!; \
	trap 'kill $$pid 2>/dev/null || true; wait $$pid 2>/dev/null || true' EXIT; \
	i=0; \
	until curl -fsS "http://$(SMOKE_ADDR)/healthz" >/dev/null 2>&1; do \
		i=$$((i+1)); \
		if [ $$i -gt 50 ]; then echo "GAGAL: server tidak siap dalam 5 detik"; exit 1; fi; \
		sleep 0.1; \
	done; \
	curl -fsS "http://$(SMOKE_ADDR)/healthz" | grep -q '"status":"ok"'; \
	curl -fsS "http://$(SMOKE_ADDR)/readyz" | grep -q '"applyEnabled":false'; \
	curl -fsS -X POST -H 'Content-Type: application/json' -d '$(SMOKE_BODY)' "http://$(SMOKE_ADDR)/api/v1/calc" | grep -q '$(GOLDEN)'; \
	curl -fsS --compressed -H 'Accept-Encoding: gzip' "http://$(SMOKE_ADDR)/assets/app.js" | grep -q 'BurstCalc UI'; \
	curl -fsS "http://$(SMOKE_ADDR)/" | grep -q 'assets/app.js'; \
	echo "smoke OK"

# Image development linux/amd64; bukan artefak deploy RB5009.
docker-build:
	docker buildx build --platform linux/amd64 --build-arg VERSION=$(VERSION) --load -t $(IMAGE)-amd64 .

# Artefak deploy utama: docker-archive 1 arsitektur linux/arm64.
docker-archive:
	@mkdir -p $(OUT)
	docker buildx build --platform linux/arm64 --build-arg VERSION=$(VERSION) --load -t $(IMAGE) .
	docker save $(IMAGE) -o $(TAR)
	@cd $(OUT) && sha256sum "$(TAR_NAME)" > "$(TAR_NAME).sha256"
	@echo "tar arm64: $(TAR)"; cat "$(TAR).sha256"

checksum:
	@test -f "$(TAR)" || { echo "GAGAL: $(TAR) tidak ada; jalankan make docker-archive dulu"; exit 1; }
	@cd $(OUT) && sha256sum "$(TAR_NAME)" > "$(TAR_NAME).sha256"
	@cat "$(TAR).sha256"

tar-size-check:
	@test -f "$(TAR)" || { echo "GAGAL: $(TAR) tidak ada; jalankan make docker-archive dulu"; exit 1; }
	@size=$$(wc -c < "$(TAR)" | tr -d ' '); \
	echo "tar arm64: $$size byte (limit $(TAR_LIMIT_BYTES) byte / 10 MiB)"; \
	if [ "$$size" -gt "$(TAR_LIMIT_BYTES)" ]; then echo "GAGAL: tar arm64 melebihi 10 MiB"; exit 1; fi; \
	echo "size-check tar OK"

ci: fmt-check vet test build-arm64 size-check smoke

clean:
	rm -rf $(OUT)
