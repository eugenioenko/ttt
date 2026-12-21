# Makefile for ttt - terminal text editor

.PHONY: all test build run contributors shortcuts clean fmt fmt-check lint chaos chaos-docker chaos-docker-build profiler bench-editor bench-diff bench-log bench-code

all: build

VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)

GOFMT_GO_VERSION := 1.26.11
GOFMT = "$$(GOTOOLCHAIN=go$(GOFMT_GO_VERSION) go env GOROOT)/bin/gofmt"

build:
	go build -ldflags="-s -w -X main.version=$(VERSION)" -o bin/ttt ./cmd/ttt

test:
	go test ./...

run: build
	./bin/ttt

# Regenerate the About dialog's contributor and issue reporter lists from GitHub (needs gh and jq).
contributors:
	scripts/update-contributors.sh

# Regenerate the printable reference. uv installs the script dependencies in isolation.
shortcuts:
	go test ./internal/config -run '^TestDefaultKeybindingsMirror$$'
	uv run --script scripts/shortcuts.py

# Editor benchmarks through the full app. BENCH_LANG picks one language
# (go, ts, cpp, python). To compare against another checkout the way CI does
# on pull requests: BASE_DIR=../ttt-main node scripts/bench-compare.mjs
BENCH_TIME ?= 1s
BENCH_LANG ?=
BENCH_FLAGS ?=
bench-editor:
	go test -run '^$$' -bench 'Editor/$(BENCH_LANG)' -benchmem -benchtime $(BENCH_TIME) $(BENCH_FLAGS) ./tests/e2e/

# Diff view benchmarks (split, unified, wrap, open changes, commit detail).
bench-diff:
	go test -run '^$$' -bench 'Diff/$(BENCH_LANG)' -benchmem -benchtime $(BENCH_TIME) $(BENCH_FLAGS) ./tests/e2e/

# Opens real logs in the built binary, with word wrap off and on (_wrap), and
# edits a committed 128 MiB log (_edit); reports time and peak RSS.
LOG_BENCH_TIME ?= 1x
BENCH_LOG_SIZE ?= 1MiB|128MiB|256MiB
bench-log:
	go test -run '^$$' -bench '^BenchmarkLog$$/^($(BENCH_LOG_SIZE))(_wrap|_edit)?$$' -benchtime $(LOG_BENCH_TIME) $(BENCH_FLAGS) ./tests/bench/

# Opens, types, and presses Enter in a 64 MiB Go file in the built binary; reports time and peak RSS.
bench-code:
	go test -run '^$$' -bench '^BenchmarkCode$$' -benchtime $(LOG_BENCH_TIME) $(BENCH_FLAGS) ./tests/bench/

fmt:
	$(GOFMT) -w .

fmt-check:
	@files=$$($(GOFMT) -l .) || exit 1; \
	if [ -n "$$files" ]; then echo "Not gofmt-formatted (run make fmt):"; echo "$$files"; exit 1; fi

lint: fmt-check
	bash scripts/golangci-lint.sh run

vet:
	go vet ./...

chaos: chaos-docker-build
	mkdir -p chaos-output
	docker run --rm -v $(PWD)/chaos-output:/output --entrypoint /chaos-test ttt-chaos \
		-test.run TestChaosMonkey -test.v -test.timeout 15m

chaos-docker-build:
	docker build -t ttt-chaos -f tests/chaos/Dockerfile .

chaos-docker:
	mkdir -p chaos-output
	docker run --rm -v $(PWD)/chaos-output:/output ttt-chaos

# Usage: CHAOS_REPLAY=chaos-output/crash-<seed>-<iter>.json make chaos-replay
chaos-replay: chaos-docker-build
	docker run --rm -v $(PWD)/chaos-output:/output \
		-e CHAOS_REPLAY=/output/$(notdir $(CHAOS_REPLAY)) \
		--entrypoint /chaos-test ttt-chaos -test.run TestChaosReplay -test.v

profiler:
	go build -tags profiler -ldflags="-X main.version=$(VERSION)" -o bin/ttt-profiler ./cmd/ttt

clean:
	rm -rf bin/
	find . -name '*.test' -delete
