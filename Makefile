SHELL := /bin/bash
export PATH := $(CURDIR)/.local/tools/go/bin:$(CURDIR)/.local/bin:$(PATH)
export GOBIN := $(CURDIR)/.local/bin
.PHONY: dev start setup bootstrap build db stop test unit check web e2e voice start-voice
bootstrap:
	scripts/toolchain
	go mod download
	npm --prefix web ci --ignore-scripts --no-fund --no-audit
db:
	scripts/db start
web:
	npm --prefix web run build
build: web
	go build -trimpath -o .local/bin/isa ./cmd/isa
setup: db build
	eval "$$(scripts/db env)" && isa init
start: setup
	eval "$$(scripts/db env)" && unset ISA_ADMIN_URL && isa serve
voice:
	scripts/voice
start-voice: setup voice
	eval "$$(scripts/db env)" && unset ISA_ADMIN_URL && ISA_VOICE_BIN="$(CURDIR)/.local/voice/build/bin/whisper-cli" ISA_VOICE_MODEL="$(CURDIR)/.local/voice/ggml-tiny.en.bin" isa serve
dev: bootstrap start
stop:
	scripts/db stop
unit:
	go test -short ./...
test: db
	eval "$$(scripts/db env)" && go run ./cmd/isa migrate && go test -count=1 -race ./...
check:
	go vet ./...
	test -z "$$(gofmt -l cmd internal)"
	npm --prefix web run check
e2e: setup
	eval "$$(scripts/db env)" && cd web && npm test

.PHONY: recovery
recovery:
	scripts/recovery

.PHONY: scale
scale:
	scripts/scale

.PHONY: pools
pools: db
	command -v nats-server >/dev/null || go install github.com/nats-io/nats-server/v2@v2.15.4
	go build -o .local/bin/isa ./cmd/isa
	eval "$$(scripts/db env)" && ISA_POOLS_TEST=yes go test ./cmd/isa -run '^TestIndependentWorkerPools$$' -count=1 -timeout 2m -v
