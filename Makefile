APP := whotokend
BACKEND_DIR := backend
FRONTEND_DIR := frontend
WEB_STATIC := backend/internal/web/static
PNPM ?= pnpm

VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
PLATFORM ?= $(shell go env GOOS | tr '[:upper:]' '[:lower:]')-$(shell go env GOARCH | tr '[:upper:]' '[:lower:]')
DIST_DIR := dist
OUTPUT_DIR := $(DIST_DIR)/output
PACKAGE_DIR := $(DIST_DIR)/package/whotoken
PACKAGE_NAME := whotoken-$(VERSION)-$(PLATFORM)
PACKAGE_ARCHIVE := $(OUTPUT_DIR)/$(PACKAGE_NAME).tar.gz

# 本地开发默认值。WhoToken 当前是内部工具，不启用自身鉴权。
WHOTOKEN_LISTEN ?= 127.0.0.1:19080
WHOTOKEN_CONFIG ?= $(CURDIR)/backend/config/portals.d
WHOTOKEN_DB ?= $(CURDIR)/backend/data/whotoken.db
export WHOTOKEN_LISTEN WHOTOKEN_CONFIG WHOTOKEN_DB

.PHONY: all air dev build build-web package run test check tidy clean

all: check build

# 后端热重载：装了 air 就用 air，没有则回退 go run（保证开箱即用）。
air:
	@if command -v air >/dev/null 2>&1; then \
		echo "[air] 热重载后端 $(WHOTOKEN_LISTEN)"; \
		cd $(BACKEND_DIR) && CGO_ENABLED=0 air; \
	else \
		echo "[air] 未安装 air，回退 go run（安装：go install github.com/air-verse/air@latest）"; \
		cd $(BACKEND_DIR) && CGO_ENABLED=0 go run ./cmd/whotokend; \
	fi

# 前端 pnpm + React dev server（:15180，基座 /whotoken/），/v1 代理到后端 :19080。
dev:
	cd $(FRONTEND_DIR) && $(PNPM) install && $(PNPM) dev

build: build-web
	CGO_ENABLED=0 go build -o $(APP) ./backend/cmd/whotokend

build-web:
	cd $(FRONTEND_DIR) && $(PNPM) install && $(PNPM) build
	mkdir -p $(WEB_STATIC)
	cp -R $(FRONTEND_DIR)/dist/. $(WEB_STATIC)/

# 自包含部署包：二进制、前端静态页、配置样例、数据目录与启动脚本，解压即用。
package: build
	@echo "[package] $(PACKAGE_ARCHIVE)"
	rm -rf $(PACKAGE_DIR)
	mkdir -p $(PACKAGE_DIR)/bin $(PACKAGE_DIR)/web $(PACKAGE_DIR)/config/portals.d $(PACKAGE_DIR)/data $(OUTPUT_DIR)
	cp $(APP) $(PACKAGE_DIR)/bin/$(APP)
	cp -R $(FRONTEND_DIR)/dist/. $(PACKAGE_DIR)/web/
	cp $(BACKEND_DIR)/config/portals.d/example.yaml $(PACKAGE_DIR)/config/portals.d/
	cp scripts/start.sh $(PACKAGE_DIR)/start.sh
	cp LICENSE $(PACKAGE_DIR)/LICENSE
	chmod +x $(PACKAGE_DIR)/bin/$(APP) $(PACKAGE_DIR)/start.sh
	find $(PACKAGE_DIR) -name '._*' -delete
	find $(PACKAGE_DIR) -name '.DS_Store' -delete
	TAR_NO_MAC_FLAGS=""; tar --version 2>/dev/null | head -1 | grep -qi bsdtar && TAR_NO_MAC_FLAGS="--no-xattrs --no-mac-metadata"; \
	COPYFILE_DISABLE=1 tar $$TAR_NO_MAC_FLAGS -czf $(PACKAGE_ARCHIVE) -C $(DIST_DIR)/package whotoken

run:
	cd $(BACKEND_DIR) && CGO_ENABLED=0 go run ./cmd/whotokend

test:
	go test ./...

check:
	go vet ./...
	go test ./...
	cd $(FRONTEND_DIR) && $(PNPM) install && $(PNPM) run type-check

tidy:
	go mod tidy

clean:
	rm -f $(APP)
	rm -rf $(FRONTEND_DIR)/dist $(DIST_DIR)
	find $(WEB_STATIC) -mindepth 1 ! -name .gitkeep -delete
