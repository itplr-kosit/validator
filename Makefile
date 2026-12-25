GO ?= go
JAVA ?= java
PYTHON ?= python3

.PHONY: build test race bench compare

build:
	CGO_ENABLED=0 $(GO) build -trimpath -o validator ./cmd/validator

test:
	$(GO) vet ./...
	$(GO) test ./...

race:
	$(GO) test -race ./...

bench:
	$(GO) test -run='^$$' -bench=. -benchmem .

compare: build
	@test -f "$(JAR)" || { echo 'Set JAR to the Java standalone validator JAR.' >&2; exit 1; }
	$(PYTHON) benchmarks/compare.py --java "$(JAVA)" --jar "$(JAR)" --go ./validator --html
	$(PYTHON) benchmarks/daemon.py --java "$(JAVA)" --jar "$(JAR)" --go ./validator --check-only
