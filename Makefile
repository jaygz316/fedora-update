.PHONY: build install test vet lint verify clean

BINARY := bin/update
BUILD_NUM := $(shell git rev-list --count HEAD 2>/dev/null)
GIT_COMMIT := $(shell git rev-parse --short HEAD 2>/dev/null)
GIT_DATE := $(shell git show -s --format=%cs HEAD 2>/dev/null)
LDFLAGS := -s -w \
	-X github.com/jaygz316/fedora-update/internal/version.BuildNum=$(BUILD_NUM) \
	-X github.com/jaygz316/fedora-update/internal/version.Commit=$(GIT_COMMIT) \
	-X github.com/jaygz316/fedora-update/internal/version.BuildDate=$(GIT_DATE)

build:
	@mkdir -p bin
	go build -ldflags="$(LDFLAGS)" -o $(BINARY) ./cmd/update

install: build
	./$(BINARY) install

test:
	go test -race ./...

vet:
	go vet ./...

lint:
	golangci-lint run

verify: build
	@test -z "$$(gofmt -l .)" || (echo "Unformatted files:"; gofmt -l .; exit 1)
	go vet ./...
	golangci-lint run
	go test -race ./...
	@./$(BINARY) --version | grep -qE '^fedora-update v2'
	@./$(BINARY) --dry-run > /dev/null
	@./$(BINARY) --only=core --dry-run > /dev/null
	@./$(BINARY) --skip=dnf,flatpak --dry-run > /dev/null
	@./$(BINARY) --app rustdesk --dry-run > /dev/null
	@./$(BINARY) --app antigravity-desktop --dry-run > /dev/null
	@./$(BINARY) --app inputactions --dry-run > /dev/null
	@./$(BINARY) --app bambu-studio --dry-run > /dev/null
	@./$(BINARY) --app hostlink --dry-run > /dev/null
	@./$(BINARY) --app custom-plugins --dry-run > /dev/null
	@if ./$(BINARY) --app antigravity-ide --dry-run > /dev/null 2>&1; then echo "Expected antigravity-ide to fail"; exit 1; fi
	@if ./$(BINARY) --app claude-desktop --dry-run > /dev/null 2>&1; then echo "Expected claude-desktop to fail"; exit 1; fi
	@echo "1" | UPDATE_NO_FZF=1 ./$(BINARY) --app --dry-run > /dev/null
	@./$(BINARY) -r --only=self --dry-run 2>&1 | grep -q "FORCE MODE"
	@steps=$$(./$(BINARY) --dry-run 2>&1 | sed 's/\x1b\[[0-9;]*m//g' | grep -oE '^\[[+-]\] \[[0-9]+/[0-9]+\]' | grep -oE '[0-9]+/[0-9]+'); \
		total=$$(echo "$$steps" | head -n1 | cut -d/ -f2); \
		expected=$$(seq 1 "$$total" | tr '\n' ' '); \
		actual=$$(echo "$$steps" | cut -d/ -f1 | tr '\n' ' '); \
		test "$$actual" = "$$expected" || (echo "Step numbering mismatch: got [$$actual] expected [$$expected]"; exit 1); \
		echo "[OK] All verification checks passed (steps 1..$$total)"

clean:
	rm -rf bin/
