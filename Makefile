SHELL := /bin/bash
export PATH := $(CURDIR)/.local/tools/go/bin:$(CURDIR)/.local/bin:$(PATH)
export GOBIN := $(CURDIR)/.local/bin
# macOS Make 3.81 looks up bare recipe commands on its original PATH.
# Let env find the checkout's Go SDK on the exported PATH instead.
.PHONY: dev start setup bootstrap build db stop test unit check web e2e voice start-voice
bootstrap:
	scripts/toolchain
	env go mod download
	npm --prefix web ci --ignore-scripts --no-fund --no-audit
db:
	scripts/db start
web:
	npm --prefix web run build
build: web
	env go build -trimpath -o .local/bin/ensemble ./cmd/ensemble
setup: db build
	eval "$$(scripts/db env)" && ensemble init
start: setup
	eval "$$(scripts/db env)" && unset ENSEMBLE_ADMIN_URL && ensemble serve
voice:
	scripts/voice
start-voice: setup voice
	eval "$$(scripts/db env)" && unset ENSEMBLE_ADMIN_URL && ENSEMBLE_VOICE_BIN="$(CURDIR)/.local/voice/build/bin/whisper-cli" ENSEMBLE_VOICE_MODEL="$(CURDIR)/.local/voice/ggml-tiny.en.bin" ensemble serve
dev: bootstrap start
.PHONY: alpha alpha-device
alpha: db build
	python3 -B scripts/alpha.py
alpha-device: db build device
	python3 -B scripts/alpha.py --device
stop:
	scripts/db stop
unit:
	env go test -short ./...
test:
	scripts/scale test
check:
	python3 -B scripts/selection_audit.py
	python3 -B scripts/reading_audit.py
	python3 -B scripts/reader_size.py
	python3 -B scripts/fact_reader.py
	python3 -B scripts/ordered_reader.py
	python3 -B scripts/intent_reader.py
	python3 -B scripts/sufficient_reader.py
	python3 -B scripts/examples_reader.py
	env go vet ./...
	set -o pipefail; go list -deps ./cmd/ensemble | awk '/^github[.]com\/eoisa\/ensemble\/internal\/testkit(\/|$$)/ { exit 1 }'
	test -z "$$(gofmt -l cmd internal examples)"
	npm --prefix web run check
e2e: build .local/inference/invitecheck.wasm
	scripts/scale e2e

.PHONY: recovery retirement
retirement:
	scripts/retirement

recovery:
	scripts/recovery

.PHONY: stage-capacity
stage-capacity:
	go build -trimpath -o .local/bin/ensemble ./cmd/ensemble
	python3 -B scripts/stage_capacity.py .local/bin/ensemble

.PHONY: stage-check stage-smoke stage-admission stage-schedule stage-publisher
stage-publisher:
	go build -trimpath -o .local/bin/ensemble ./cmd/ensemble
	python3 -I scripts/stage-admission --publication
stage-schedule:
	go build -trimpath -o .local/bin/ensemble ./cmd/ensemble
	python3 -I scripts/stage-admission --schedule
stage-admission:
	go build -trimpath -o .local/bin/ensemble ./cmd/ensemble
	python3 -I scripts/stage-admission
stage-check:
	scripts/check-stage
stage-smoke: build .local/inference/invitecheck.wasm
	ENSEMBLE_STAGE_TEST=yes go test -count=1 -race -v -timeout=5m ./cmd/ensemble -run '^TestStaged(Policy|Split)?Processes$$'

.PHONY: hosted-selection hosted-selection-model
hosted-selection:
	scripts/scale hosted-selection
hosted-selection-model: device
	scripts/with-device scripts/scale hosted-selection-model

.PHONY: hosted-processes hosted-publisher-crash pilot-process-binaries
pilot-process-binaries: .local/inference/invitecheck.wasm
	go build -trimpath -o .local/bin/ensemble ./cmd/ensemble
	# Use the same compiler mode as the service. Run race checks separately.
	go test -c -trimpath -o .local/bin/pilot-worker.test ./cmd/ensemble
.PHONY: hosted-model-crash
hosted-model-crash: pilot-process-binaries
	ENSEMBLE_TEST_CHILD_BINARY="$(CURDIR)/.local/bin/pilot-worker.test" ENSEMBLE_HOSTED_SPLIT=yes ENSEMBLE_OWNER_CASE=passed ENSEMBLE_TEST_CRASH_MODELS=yes scripts/scale hosted-holdout
hosted-publisher-crash: pilot-process-binaries
	ENSEMBLE_TEST_CHILD_BINARY="$(CURDIR)/.local/bin/pilot-worker.test" ENSEMBLE_HOSTED_SPLIT=yes ENSEMBLE_OWNER_CASE=passed ENSEMBLE_TEST_CRASH_ISSUE=yes scripts/scale hosted-holdout
hosted-processes: pilot-process-binaries
	for mode in rejected changed passed; do ENSEMBLE_TEST_CRASH_ISSUE=no ENSEMBLE_TEST_CHILD_BINARY="$(CURDIR)/.local/bin/pilot-worker.test" ENSEMBLE_HOSTED_SPLIT=yes ENSEMBLE_OWNER_CASE=$$mode scripts/scale hosted-holdout || exit 1; done

.PHONY: hosted-holdout hosted-holdout-model hosted-split hosted-split-model
hosted-split:
	ENSEMBLE_HOSTED_SPLIT=yes $(MAKE) hosted-holdout

hosted-split-model:
	ENSEMBLE_HOSTED_SPLIT=yes $(MAKE) hosted-holdout-model

hosted-holdout-model: device
	go build -trimpath -o .local/bin/ensemble ./cmd/ensemble
	for mode in rejected changed passed; do ENSEMBLE_HOSTED_INFERENCE=yes ENSEMBLE_OWNER_CASE=$$mode scripts/with-device scripts/scale hosted-holdout || exit 1; done

hosted-holdout: .local/inference/invitecheck.wasm
	go build -trimpath -o .local/bin/ensemble ./cmd/ensemble
	for mode in rejected changed passed; do ENSEMBLE_OWNER_CASE=$$mode scripts/scale hosted-holdout || exit 1; done

.PHONY: hosted hosted-model hosted-portfolio hosted-portfolio-model hosted-pair hosted-pair-model hosted-joint-model
hosted-portfolio hosted-pair: .local/inference/invitecheck.wasm
	go build -trimpath -o .local/bin/ensemble ./cmd/ensemble
	scripts/scale $@

.PHONY: hosted-processes-mixed
hosted-processes-mixed: pilot-process-binaries
	scripts/fetch-device --two-models
	ENSEMBLE_TEST_CRASH_ISSUE=no ENSEMBLE_TEST_CHILD_BINARY="$(CURDIR)/.local/bin/pilot-worker.test" scripts/with-device --two-models scripts/scale hosted-split-mixed

.PHONY: hosted-split-mixed
hosted-split-mixed: .local/inference/invitecheck.wasm
	scripts/fetch-device --two-models
	go build -trimpath -o .local/bin/ensemble ./cmd/ensemble
	scripts/with-device --two-models scripts/scale hosted-split-mixed

.PHONY: hosted-joint-mixed
hosted-joint-mixed: .local/inference/invitecheck.wasm
	scripts/fetch-device --two-models
	go build -trimpath -o .local/bin/ensemble ./cmd/ensemble
	scripts/with-device --two-models scripts/scale hosted-joint-model

hosted-portfolio-model hosted-pair-model hosted-joint-model: device
	go build -trimpath -o .local/bin/ensemble ./cmd/ensemble
	scripts/with-device scripts/scale $@

hosted-model: device
	scripts/with-device scripts/scale hosted-model

hosted:
	scripts/scale hosted

.PHONY: isolation
isolation:
	go build -trimpath -o .local/bin/ensemble ./cmd/ensemble
	scripts/scale isolation

.PHONY: settlement settlement-wide settlement-large settlement-sustained settlement-stop settlement-stop-large settlement-stop-held settlement-stop-held-large settlement-stop-cancel
settlement settlement-wide settlement-large settlement-sustained settlement-stop settlement-stop-large settlement-stop-held settlement-stop-held-large settlement-stop-cancel:
	scripts/scale $@

.PHONY: grade-backlog
grade-backlog:
	scripts/scale grade-backlog

.PHONY: scale review-bands
scale:
	scripts/scale growth
	scripts/scale

review-bands:
	scripts/scale reviews

.PHONY: stagger steady forum-load forum-window forum-isolated
stagger steady forum-load forum-window forum-isolated:
	scripts/residents $@

.PHONY: residents residents-window
residents residents-window:
	scripts/residents $(if $(filter residents-window,$@),window,quick)

.PHONY: pools
pools:
	command -v nats-server >/dev/null || go install github.com/nats-io/nats-server/v2@v2.15.4
	go build -o .local/bin/ensemble ./cmd/ensemble
	scripts/scale pools

.PHONY: checker device start-device pilot start-full pilot-products pilot-reports pilot-rates pilot-choices
.local/inference/invitecheck.wasm: $(wildcard examples/invitecheck/*.go) $(wildcard internal/project/*.go) go.mod go.sum
	mkdir -p .local/inference
	GOOS=wasip1 GOARCH=wasm CGO_ENABLED=0 go build -buildvcs=false -trimpath -ldflags="-s -w" -o $@ ./examples/invitecheck
.PHONY: analysis pilot-analysis pilot-repeat
.local/inference/activation.wasm: examples/activation/main.go go.mod go.sum
	mkdir -p .local/inference
	GOOS=wasip1 GOARCH=wasm CGO_ENABLED=0 go build -buildvcs=false -trimpath -o $@ ./examples/activation
analysis: .local/inference/activation.wasm
	ENSEMBLE_TEST_ACTIVATION="$(CURDIR)/$<" scripts/scale analysis
pilot-analysis: db build device .local/inference/activation.wasm
	scripts/with-device scripts/pilot --analysis
pilot-repeat: db build device .local/inference/activation.wasm
	scripts/with-device scripts/pilot --repeat
checker: .local/inference/invitecheck.wasm
	ENSEMBLE_TEST_INVITE_MODULE="$(CURDIR)/$<" go test ./internal/sandbox -run '^TestIsolated(Invitation|Function|Joint|Pair|Prepared|Corpus|Matrix|Process|Omission)Checker$$' -count=1 -v
	ENSEMBLE_TEST_INVITE_MODULE="$(CURDIR)/$<" go test ./cmd/ensemble -run '^Test(EvaluateFunction|EvaluateCompiled|TrialChecker|TrialOmissions|ReviewFunction|SolvePortfolio|SplitSnapshot|SplitSnapshotPair|LocalCorpusWASI)$$' -count=1 -v
	$(MAKE) delivery-audit
	ENSEMBLE_TEST_INVITE_MODULE="$(CURDIR)/$<" scripts/scale matrix-recovery
device: .local/inference/invitecheck.wasm
	scripts/fetch-device
pilot: db build device
	scripts/with-device scripts/pilot
pilot-choices: device
	scripts/with-device env ENSEMBLE_SELECTIONS_LIVE=yes go test ./internal/providers -run '^TestMeasureChoices$$' -count=1 -v
pilot-reports: db build device
	scripts/with-device scripts/pilot --reports
pilot-rates: db build device
	scripts/with-device scripts/pilot --rates
pilot-products: db build device
	scripts/with-device scripts/pilot --products
.PHONY: pilot-redirect
pilot-redirect: device
	scripts/with-device env ENSEMBLE_REDIRECT_LIVE=yes go test ./internal/providers -run '^TestRedirectAfterJointLossOfHelper$$' -count=1 -v
.PHONY: pilot-pair
pilot-pair: db build device
	scripts/with-device scripts/pilot --pair
.PHONY: pilot-handoff
pilot-handoff: db build device
	scripts/with-device scripts/pilot --handoff
.PHONY: pilot-voice voice-phrases
voice-phrases: voice
	python3 -B scripts/voice_trial.py
pilot-voice: db build device voice
	scripts/with-device scripts/pilot --voice
.PHONY: pilot-population
pilot-population: db build device
	scripts/with-device scripts/pilot --population

.PHONY: pilot-missions pilot-new-products mission-report mission-replay mission-controls
.PHONY: pilot-validation validation-controls
.PHONY: pilot-fieldwork fieldwork-controls
pilot-fieldwork: db build device
	scripts/with-device scripts/pilot --fieldwork
fieldwork-controls: .local/inference/invitecheck.wasm
	go build -trimpath -o .local/bin/ensemble ./cmd/ensemble
	python3 -B scripts/mission_witnesses.py --fieldwork
.PHONY: pilot-comparisons comparison-controls
pilot-comparisons: db build device
	scripts/with-device scripts/pilot --comparisons
comparison-controls: .local/inference/invitecheck.wasm
	go build -trimpath -o .local/bin/ensemble ./cmd/ensemble
	python3 -B scripts/mission_witnesses.py --comparisons
.PHONY: pilot-alternatives alternatives-controls
pilot-alternatives: db build device
	scripts/with-device scripts/pilot --alternatives
alternatives-controls: .local/inference/invitecheck.wasm
	go build -trimpath -o .local/bin/ensemble ./cmd/ensemble
	python3 -B scripts/mission_witnesses.py --alternatives
pilot-validation: db build device
	scripts/with-device scripts/pilot --validation
validation-controls: .local/inference/invitecheck.wasm
	go build -trimpath -o .local/bin/ensemble ./cmd/ensemble
	python3 -B scripts/mission_witnesses.py --validation
pilot-new-products: db build device
	scripts/with-device scripts/pilot --new-products
pilot-missions: db build device
	scripts/with-device scripts/pilot --missions
mission-report:
	python3 -B scripts/forum_traffic.py
	python3 -B scripts/forum_study.py archive
	python3 -B scripts/test_mission_bench.py
	python3 -B scripts/population_bench.py
	python3 -B scripts/mission_bench.py report docs/results/missions-first.ndjson
	python3 -B scripts/mission_bench.py report docs/results/missions-retry.ndjson
	python3 -B scripts/mission_bench.py compare docs/results/products-before.ndjson docs/results/products-after.ndjson
	python3 -B scripts/retry_study.py
	python3 -B scripts/comparison_study.py archive
	python3 -B scripts/repair_size.py --archive
	python3 -B scripts/brief_study.py
	python3 -B scripts/field_archive.py
.PHONY: field-replay
field-replay: .local/inference/invitecheck.wasm
	go build -trimpath -o .local/bin/ensemble ./cmd/ensemble
	python3 -B scripts/field_archive.py --replay
.PHONY: brief-replay
brief-replay: .local/inference/invitecheck.wasm
	go build -trimpath -o .local/bin/ensemble ./cmd/ensemble
	python3 -B scripts/brief_study.py --replay
.PHONY: forum-replay
forum-replay: .local/inference/invitecheck.wasm
	go build -trimpath -o .local/bin/ensemble ./cmd/ensemble
	python3 -B scripts/forum_study.py archive --replay
.PHONY: repair-size-replay
repair-size-replay: .local/inference/invitecheck.wasm
	go build -trimpath -o .local/bin/ensemble ./cmd/ensemble
	python3 -B scripts/repair_size.py --archive --replay
.PHONY: repair-replay
repair-replay: .local/inference/invitecheck.wasm
	go build -trimpath -o .local/bin/ensemble ./cmd/ensemble
	python3 -B scripts/comparison_study.py replay
.PHONY: menu-audit
menu-audit: .local/inference/invitecheck.wasm
	go build -trimpath -o .local/bin/ensemble ./cmd/ensemble
	python3 -B scripts/menu_audit.py --batch --expected 35a5fa99485030d9ee1317d6d672a0305e86272203b1f69425172f1cd772ad32
	python3 -B scripts/menu_audit.py --batch --fieldwork --expected 5b98804b278944b311535e33a7b5b64bb0a62e892ad7b14e9671e9a73df87685
.PHONY: retry-replay
retry-replay: .local/inference/invitecheck.wasm
	go build -trimpath -o .local/bin/ensemble ./cmd/ensemble
	python3 -B scripts/retry_study.py --replay
mission-replay: .local/inference/invitecheck.wasm
	go build -trimpath -o .local/bin/ensemble ./cmd/ensemble
	python3 -B scripts/mission_bench.py replay docs/results/missions-first.ndjson
	python3 -B scripts/mission_bench.py replay docs/results/missions-retry.ndjson
	python3 -B scripts/mission_bench.py recheck docs/results/products-before.ndjson docs/results/products-after.ndjson
mission-controls: .local/inference/invitecheck.wasm
	go build -trimpath -o .local/bin/ensemble ./cmd/ensemble
	python3 -B scripts/mission_witnesses.py
	python3 -B scripts/mission_witnesses.py --new

.PHONY: pilot-decisions
pilot-decisions: db build device
	scripts/with-device scripts/pilot --decisions
.PHONY: pilot-selection pilot-selection-shop pilot-selection-browser pilot-selection-library
.PHONY: selection-preflight pilot-selection-studio pilot-selection-league pilot-selection-welcome pilot-selection-ferry
selection-preflight: .local/inference/invitecheck.wasm
	go build -trimpath -o .local/bin/ensemble ./cmd/ensemble
	python3 -B scripts/selection_preflight.py
	python3 -B scripts/intent_reader.py --examples
pilot-selection-studio pilot-selection-league pilot-selection-welcome pilot-selection-ferry: db build device
	scripts/with-device scripts/pilot --$(patsubst pilot-%,%,$@)
pilot-selection-library: db build device
	scripts/with-device scripts/pilot --selection-library
pilot-selection-browser: db build device
	scripts/with-device scripts/pilot --selection-browser
pilot-selection-shop: db build device
	scripts/with-device scripts/pilot --selection-shop
pilot-selection: db build device
	scripts/with-device scripts/pilot --selection
.PHONY: pilot-investigate
pilot-investigate: db build device
	scripts/with-device scripts/pilot --investigate
.PHONY: pilot-clarify
pilot-clarify: db build device
	scripts/with-device scripts/pilot --clarify
.PHONY: pilot-screen pilot-screen-pair pilot-screen-browser
pilot-screen-browser: db build device
	scripts/with-device scripts/pilot --screen-browser
pilot-screen-pair: db build device
	scripts/with-device scripts/pilot --screen-pair
pilot-screen: db build device
	scripts/with-device scripts/pilot --screen
.PHONY: pilot-teams
pilot-teams: db build device
	scripts/with-device scripts/pilot --teams
.PHONY: start-checks
start-checks: setup .local/inference/invitecheck.wasm
	eval "$$(scripts/db env)" && unset ENSEMBLE_ADMIN_URL && ENSEMBLE_EVALUATOR="$(CURDIR)/.local/inference/invitecheck.wasm" ensemble serve

start-device: setup device
	eval "$$(scripts/db env)" && unset ENSEMBLE_ADMIN_URL && scripts/with-device ensemble serve

start-full: setup voice device
	eval "$$(scripts/db env)" && unset ENSEMBLE_ADMIN_URL && ENSEMBLE_VOICE_BIN="$(CURDIR)/.local/voice/build/bin/whisper-cli" ENSEMBLE_VOICE_MODEL="$(CURDIR)/.local/voice/ggml-tiny.en.bin" scripts/with-device ensemble serve

.PHONY: corpus-report corpus-scale
corpus-report corpus-scale: .local/inference/invitecheck.wasm
	go build -trimpath -o .local/bin/ensemble ./cmd/ensemble
	scripts/scale corpus $(if $(filter corpus-scale,$@),--large,)

.PHONY: policy-stop policy-stop-scale policy-stop-signal
policy-stop policy-stop-scale policy-stop-signal:
	go build -trimpath -o .local/bin/ensemble ./cmd/ensemble
	scripts/scale corpus --policy-stop $(if $(filter policy-stop-scale,$@),--large,) $(if $(filter policy-stop-signal,$@),--signal,)

.PHONY: policy-loss policy-loss-window policy-loss-rehearsal
policy-loss policy-loss-window policy-loss-rehearsal: db build device
	scripts/with-device scripts/scale corpus --policy-led --loss $(if $(filter-out policy-loss,$@),--large,) $(if $(filter policy-loss-rehearsal,$@),--selection-only,)

.PHONY: policy-loss-30k policy-loss-30k-window
policy-loss-30k policy-loss-30k-window: db build device
	scripts/with-device scripts/scale corpus --policy-led --loss --uniform --reserve $(if $(filter policy-loss-30k-window,$@),--large --ticks-992,) --slots-30000

.PHONY: policy-loss-992
policy-loss-992: db build device
	scripts/with-device scripts/scale corpus --policy-led --loss --uniform --reserve --large --ticks-992

.PHONY: policy-loss-reserve policy-loss-reserve-window
policy-loss-reserve policy-loss-reserve-window: db build device
	scripts/with-device scripts/scale corpus --policy-led --loss --uniform --reserve $(if $(filter policy-loss-reserve-window,$@),--large,)

.PHONY: policy-loss-uniform policy-loss-uniform-window
policy-loss-uniform policy-loss-uniform-window: db build device
	scripts/with-device scripts/scale corpus --policy-led --loss --uniform $(if $(filter policy-loss-uniform-window,$@),--large,)

.PHONY: policy-led-ranges policy-led-ranges-rehearsal
.PHONY: policy-led policy-led-window policy-led-rehearsal policy-led-1024 policy-led-1024-rehearsal
policy-led: db build device
	scripts/with-device scripts/scale corpus --policy-led

policy-led-rehearsal: db build device
	scripts/with-device scripts/scale corpus --policy-led --large --selection-only

policy-led-window: db build device
	scripts/with-device scripts/scale corpus --policy-led --large

policy-led-ranges policy-led-ranges-rehearsal: db build device
	scripts/with-device scripts/scale corpus --policy-led --large --jobs-33600 $(if $(filter policy-led-ranges-rehearsal,$@),--selection-only,)

policy-led-1024 policy-led-1024-rehearsal: db build device
	scripts/with-device scripts/scale corpus --policy-led --large --ticks-1024 $(if $(filter policy-led-1024-rehearsal,$@),--selection-only,)

.PHONY: policy-window-large
policy-window-large:
	go build -trimpath -o .local/bin/ensemble ./cmd/ensemble
	scripts/scale corpus --policy-window --large

.PHONY: policy-browser policy-audit policy-trial policy-scale policy-spread policy-capacity policy-reserve policy-window
.PHONY: read-trial
read-trial: build
	scripts/scale corpus --read-trial

policy-browser: build
	scripts/scale corpus --policy-browser
policy-audit:
	go build -trimpath -o .local/bin/ensemble ./cmd/ensemble
	python3 -B scripts/policy_cases.py
	python3 -B scripts/policy_turns.py --verify docs/results/policy-turns.json
	python3 -B scripts/placement_test.py
	python3 -B scripts/peer_cell_test.py
	python3 -B scripts/paired_hosts_test.py
	python3 -B scripts/pair_report.py
	python3 -B scripts/peer_cell.py reference
	python3 -B scripts/selection_receipt_test.py
	python3 -B scripts/loss_trial_test.py
	python3 -B scripts/matrix_diagnostic_test.py
	python3 -B scripts/policy_audit.py
	python3 -B scripts/read_audit.py
	python3 -B scripts/policy_stop_test.py
	python3 -B scripts/policy_stop.py
policy-trial policy-scale policy-spread policy-capacity policy-reserve policy-window:
	go build -trimpath -o .local/bin/ensemble ./cmd/ensemble
	scripts/scale corpus $(if $(filter policy-spread policy-capacity policy-reserve policy-window,$@),--$@,--policy $(if $(filter policy-scale,$@),--large,))

.PHONY: matrix matrix-window
matrix matrix-window: .local/inference/invitecheck.wasm
	go build -trimpath -o .local/bin/ensemble ./cmd/ensemble
	scripts/scale corpus --matrix $(if $(filter matrix-window,$@),--large,)

.PHONY: resilience resilience-window resilience-audit
resilience resilience-window: .local/inference/invitecheck.wasm
	go build -trimpath -o .local/bin/ensemble ./cmd/ensemble
	scripts/scale corpus --resilience $(if $(filter resilience-window,$@),--large,)

.PHONY: expansion expansion-window
expansion expansion-window: .local/inference/invitecheck.wasm
	go build -trimpath -o .local/bin/ensemble ./cmd/ensemble
	scripts/scale corpus --expansion $(if $(filter expansion-window,$@),--large,)

.PHONY: paired paired-window paired-extended
paired paired-window paired-extended: .local/inference/invitecheck.wasm
	go build -trimpath -o .local/bin/ensemble ./cmd/ensemble
	scripts/scale corpus --paired $(if $(filter paired-extended,$@),--extended,) $(if $(filter paired-window paired-extended,$@),--large,)

.PHONY: paired-audit
paired-audit:
	python3 -B scripts/test_resilience.py
	go build -trimpath -o .local/bin/ensemble ./cmd/ensemble
	python3 scripts/resilience.py paired-dip
	node scripts/verify-queue.mjs --paired-dip
	python3 scripts/resilience.py paired-window
	node scripts/verify-queue.mjs --paired-window
	python3 scripts/resilience.py paired-priority
	cmp docs/results/paired-dip/matrix.ndjson docs/results/paired-priority/matrix.ndjson
	python3 scripts/resilience.py paired-short
	cmp docs/results/paired-dip/matrix.ndjson docs/results/paired-short/matrix.ndjson
	python3 scripts/resilience.py paired-fair
	cmp docs/results/paired-dip/matrix.ndjson docs/results/paired-fair/matrix.ndjson
	python3 scripts/resilience.py paired-fair-window
	cmp docs/results/paired-window/matrix.ndjson docs/results/paired-fair-window/matrix.ndjson
	python3 scripts/resilience.py paired-extended
	python3 scripts/resilience.py paired-repeat
	cmp docs/results/paired-extended/matrix.ndjson docs/results/paired-repeat/matrix.ndjson
	node scripts/verify-queue.mjs --paired-extended

.PHONY: recall
recall: .local/inference/invitecheck.wasm
	go build -trimpath -o .local/bin/ensemble ./cmd/ensemble
	scripts/scale corpus --recall

.PHONY: recall-audit
recall-audit:
	go build -trimpath -o .local/bin/ensemble ./cmd/ensemble
	python3 scripts/recall.py
	node scripts/verify-queue.mjs --recall
	python3 scripts/recall_cost.py

.PHONY: expansion-audit
expansion-audit:
	go build -trimpath -o .local/bin/ensemble ./cmd/ensemble
	python3 scripts/resilience.py expansion-short
	node scripts/verify-queue.mjs --expansion-short
	python3 scripts/resilience.py expansion
	node scripts/verify-queue.mjs --expansion

resilience-audit:
	go build -trimpath -o .local/bin/ensemble ./cmd/ensemble
	python3 scripts/resilience.py
	node scripts/verify-queue.mjs --resilience

.PHONY: matrix-audit
matrix-audit:
	go build -trimpath -o .local/bin/ensemble ./cmd/ensemble
	python3 scripts/matrix.py
	node scripts/verify-queue.mjs

.PHONY: fleet fleet-scale
fleet fleet-scale: .local/inference/invitecheck.wasm
	go build -trimpath -o .local/bin/ensemble ./cmd/ensemble
	scripts/scale corpus --fleet $(if $(filter fleet-scale,$@),--large,)

.PHONY: delivery-audit pilot-delivery-checks pilot-delivery-browser pilot-delivery-portfolio pilot-delivery-matrix pilot-delivery-module pilot-delivery-event
pilot-delivery-event: db build device
	scripts/with-device scripts/pilot --delivery-event
pilot-delivery-module: db build device
	scripts/with-device scripts/pilot --delivery-module
pilot-delivery-matrix: db build device
	scripts/with-device scripts/pilot --delivery-matrix
pilot-delivery-portfolio: db build device
	scripts/with-device scripts/pilot --delivery-portfolio
delivery-audit: .local/inference/invitecheck.wasm
	ENSEMBLE_TEST_INVITE_MODULE="$(CURDIR)/$<" go test ./cmd/ensemble -run '^TestDeliveryArchive$$' -count=1 -v
pilot-delivery-browser: db build device
	scripts/with-device scripts/pilot --delivery-browser
pilot-delivery-checks: db build device
	scripts/with-device scripts/pilot --delivery-checks

.PHONY: community-audit
community-audit: community-controls media-controls calendar-controls
	python3 -B scripts/community_audit_test.py
	python3 -B scripts/ordinary_reports.py
	python3 -B scripts/review_limit.py
	python3 -B scripts/community_audit.py
	python3 -B scripts/calendar_edges.py

.PHONY: community-controls community-plan pilot-community media-controls media-plan pilot-media
.PHONY: calendar-controls calendar-plan pilot-calendar
.PHONY: journey-checker
journey-checker: .local/inference/invitecheck.wasm
	go build -trimpath -o .local/bin/ensemble ./cmd/ensemble
community-controls media-controls calendar-controls: journey-checker
	python3 -B scripts/journey_controls.py $(if $(filter-out community-controls,$@),--$(patsubst %-controls,%,$@))
community-plan pilot-community media-plan pilot-media calendar-plan pilot-calendar: db build device
	scripts/with-device scripts/pilot --$(patsubst pilot-%,%,$@)

.PHONY: first-day
first-day: .local/inference/invitecheck.wasm
	go build -trimpath -o .local/bin/ensemble ./cmd/ensemble
	python3 -B scripts/test_first_day.py
	python3 -B scripts/portfolio.py --walkthrough
	node web/first-day.mjs

.PHONY: portfolio-report
portfolio-report: .local/inference/invitecheck.wasm
	go build -trimpath -o .local/bin/ensemble ./cmd/ensemble
	python3 -B scripts/portfolio.py

.PHONY: product-report
product-report: .local/inference/invitecheck.wasm
	go build -trimpath -o .local/bin/ensemble ./cmd/ensemble
	scripts/pilot --replay
	scripts/pilot --replay-teams
	scripts/pilot --replay-handoff
	scripts/pilot --replay-pair

.PHONY: verify
verify:
	$(MAKE) check
	$(MAKE) test
	$(MAKE) checker
	$(MAKE) analysis
	$(MAKE) product-report
	$(MAKE) portfolio-report
	$(MAKE) corpus-report
	$(MAKE) comparison-report
	$(MAKE) community-audit
	$(MAKE) recovery
	$(MAKE) retirement
	$(MAKE) isolation
	$(MAKE) hosted
	$(MAKE) hosted-portfolio
	$(MAKE) hosted-holdout
	$(MAKE) hosted-split
	$(MAKE) hosted-processes
	$(MAKE) hosted-pair
	$(MAKE) stage-smoke
	$(MAKE) fleet
	$(MAKE) grade-backlog
	$(MAKE) scale
	$(MAKE) lifecycle
	$(MAKE) cascade
	$(MAKE) pools
	$(MAKE) e2e
	$(MAKE) policy-browser

.PHONY: inspection-drill
inspection-drill:
	scripts/scale inspection-drill

.PHONY: expense-drill
expense-drill:
	scripts/scale expense-drill

.PHONY: pace-drill
pace-drill:
	scripts/scale pace-drill

.PHONY: recall-cost
recall-cost:
	scripts/recall-cost

.PHONY: wave lifecycle
wave:
	scripts/scale wave

lifecycle:
	scripts/scale lifecycle

.PHONY: image image-test stage-cluster stage-cluster-calico stage-cluster-publisher stage-cluster-neighbors
stage-cluster-neighbors: image
	python3 -I scripts/stage-cluster --disposable --calico --neighbors "$$(cat .local/image.id)"
stage-cluster-publisher: image
	python3 -I scripts/stage-cluster --disposable --calico --publisher "$$(cat .local/image.id)"
stage-cluster-calico: image
	python3 -I scripts/stage-cluster --disposable --calico "$$(cat .local/image.id)"
stage-cluster: image
	python3 -I scripts/stage-cluster --disposable "$$(cat .local/image.id)"
image:
	mkdir -p .local
	docker build --iidfile .local/image.id .
image-test: image
	scripts/container-test "$$(cat .local/image.id)"

.PHONY: cascade
cascade:
	scripts/scale cascade

.PHONY: compare
compare: db device
	scripts/with-device scripts/compare

.PHONY: comparison-report
comparison-report: mission-report
	go test ./internal/providers -run '^TestPublished(Decisions|Selections)$$' -count=1 -v
	set -o pipefail; scripts/summarize-comparison docs/results/{decisions,measured,visible-stop,ranges,assessment,scope}.ndjson | diff -u docs/results/tables.md -
	scripts/pilot --history
	python3 scripts/fleet.py
	python3 -B scripts/screen_receipts.py
	python3 scripts/control.py
	python3 scripts/stagger.py
	python3 scripts/forum_load.py
	python3 scripts/check_storage.py
	$(MAKE) matrix-audit
	$(MAKE) resilience-audit
	$(MAKE) expansion-audit
	$(MAKE) paired-audit
	$(MAKE) policy-audit
	$(MAKE) recall-audit
	cat docs/results/tables.md

.PHONY: policy-turns
policy-turns:
	@python3 -B scripts/policy_turns.py

.PHONY: sdk sdk-test sdk-generate desktop
ENSEMBLE_TEST_POSTGRES ?= $(shell pg_config --bindir)
sdk:
	npm --prefix sdk/typescript ci --ignore-scripts --no-audit --no-fund
	npm --prefix sdk/typescript run build
sdk-generate:
	env go run ./cmd/sdkgen
sdk-test: sdk build
	env go test ./cmd/sdkgen
	test -x "$(ENSEMBLE_TEST_POSTGRES)/pg_ctl"
	GOROOT="$$(go env GOROOT)" ENSEMBLE_TEST_BINARY="$(CURDIR)/.local/bin/ensemble" ENSEMBLE_TEST_POSTGRES="$(ENSEMBLE_TEST_POSTGRES)" npm --prefix sdk/typescript test
desktop:
	scripts/toolchain
	env go build -tags ensemble_desktop -trimpath -o .local/bin/ensemble-desktop ./cmd/ensemble
	scripts/desktop-pack
.PHONY: sdk-browser
sdk-browser: sdk build
	test -x "$(ENSEMBLE_TEST_POSTGRES)/pg_ctl"
	ENSEMBLE_TEST_BROWSER=1 ENSEMBLE_TEST_BINARY="$(CURDIR)/.local/bin/ensemble" ENSEMBLE_TEST_POSTGRES="$(ENSEMBLE_TEST_POSTGRES)" node --test --test-name-pattern=Chromium sdk/typescript/test/service.test.mjs
