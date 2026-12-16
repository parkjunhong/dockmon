APP_NAME := dockmon
PKG_MAIN := ./cmd/dockmon
BIN_DIR := bin
DIST_DIR := dist

VERSION ?= v2.0.3-dev
BUILD_DATE ?= $(shell date +%Y.%m.%d)
COMMIT ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo unknown)
LDFLAGS := -s -w -X main.Version=$(VERSION) -X main.BuildDate=$(BUILD_DATE) -X main.Commit=$(COMMIT)

PLATFORMS := linux/amd64 linux/arm64 darwin/arm64 darwin/amd64

.PHONY: all build test race cover vet check cross-build verify-static clean help

all: build

build: ## 현재 플랫폼용 정적 바이너리 빌드 (CGO_ENABLED=0)
	@mkdir -p $(BIN_DIR)
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o $(BIN_DIR)/$(APP_NAME) $(PKG_MAIN)

test: ## 단위 테스트 실행
	go test ./...

race: ## 데이터 레이스 검출 포함 전체 테스트 실행
	go test -race -count=1 ./...

cover: ## 테스트 커버리지 측정
	go test -race -coverprofile=coverage.out ./...
	go tool cover -func=coverage.out

vet: ## 정적 분석 실행
	go vet ./...

check: vet race ## 품질 게이트 실행 (vet + race)

cross-build: ## 4개 표준 타겟(linux/darwin x amd64/arm64) 정적 크로스 빌드 및 SHA256SUMS 생성
	@mkdir -p $(DIST_DIR)
	@rm -f $(DIST_DIR)/$(APP_NAME)-* $(DIST_DIR)/SHA256SUMS
	@for platform in $(PLATFORMS); do \
		os="$${platform%/*}"; \
		arch="$${platform#*/}"; \
		out="$(DIST_DIR)/$(APP_NAME)-$${os}-$${arch}"; \
		echo "Building $${out} ..."; \
		CGO_ENABLED=0 GOOS="$${os}" GOARCH="$${arch}" \
			go build -trimpath -ldflags "$(LDFLAGS)" -o "$${out}" $(PKG_MAIN) || exit 1; \
	done
	@(cd $(DIST_DIR) && (sha256sum $(APP_NAME)-* > SHA256SUMS 2>/dev/null || shasum -a 256 $(APP_NAME)-* > SHA256SUMS))
	@cat $(DIST_DIR)/SHA256SUMS

verify-static: ## Linux 바이너리의 정적 링크 여부 검증
	@targets=""; \
	[ -f "$(BIN_DIR)/$(APP_NAME)" ] && targets="$$targets $(BIN_DIR)/$(APP_NAME)"; \
	for f in $(DIST_DIR)/$(APP_NAME)-linux-*; do [ -f "$$f" ] && targets="$$targets $$f"; done; \
	if [ -z "$$targets" ]; then \
		echo "검증할 Linux 바이너리가 없습니다. 먼저 'make build' 또는 'make cross-build'를 실행하세요." >&2; \
		exit 1; \
	fi; \
	for bin in $$targets; do \
		out="$$(LC_ALL=C ldd "$$bin" 2>&1 || true)"; \
		echo "$$bin: $$out"; \
		echo "$$out" | grep -qiE "not a dynamic executable|statically linked" || { echo "FAIL: $$bin is dynamically linked" >&2; exit 1; }; \
	done

clean: ## 빌드 산출물 및 커버리지 파일 정리
	rm -rf $(BIN_DIR) $(DIST_DIR) coverage.out

help: ## 사용 가능한 Makefile 타겟 출력
	@awk 'BEGIN {FS = ":.*## "} /^[a-zA-Z0-9_-]+:.*## / {printf "  %-16s %s\n", $$1, $$2}' $(MAKEFILE_LIST)
