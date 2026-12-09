APP := whotokend
BACKEND_DIR := backend
FRONTEND_DIR := frontend
WEB_STATIC := backend/internal/web/static
PNPM ?= pnpm

VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
# 打包默认走 prod；make package:prod 等价，make package:test 等按环境文件生成。
PACKAGE_ENV ?= prod
PACKAGE_GOOS ?= linux
PACKAGE_GOARCH ?= amd64
# 递归展开：环境档案（include 在下方）可以覆盖 PACKAGE_GOOS/PACKAGE_GOARCH，
# 平台串必须在使用时求值，否则会停留在默认 linux/amd64。
PACKAGE_PLATFORM = $(PACKAGE_GOOS)-$(PACKAGE_GOARCH)
APP_FILE = $(APP)$(if $(filter windows,$(PACKAGE_GOOS)),.exe,)
DIST_DIR := dist
OUTPUT_DIR := $(DIST_DIR)/output
PACKAGE_DIR := $(DIST_DIR)/package/whotoken
PACKAGE_NAME = whotoken-$(VERSION)-$(PACKAGE_ENV)-$(PACKAGE_PLATFORM)
PACKAGE_ARCHIVE = $(OUTPUT_DIR)/$(PACKAGE_NAME).tar.gz
# 随包交付 sqlite3 命令行的官方预编译产物（public domain），便于目标机查看/备份 data/whotoken.db。
# 按目标平台从 sqlite.org 下载工具包，缓存到 dist/.cache/sqlite3/；无官方工具包的平台用 SQLITE3_BIN 自带。
SQLITE3_VERSION ?= 3510000
SQLITE3_TOOLS_YEAR ?= 2025
SQLITE3_CACHE_DIR := $(DIST_DIR)/.cache/sqlite3
SQLITE3_BIN ?=
# 递归展开：package/package:<env> 的目标级 PACKAGE_ENV 在 recipe 执行时才生效。
PACKAGE_ENV_FILE = config/environments/whotoken.$(PACKAGE_ENV).conf

# 环境配置单一真源：改 config/environment 里的 WHOTOKEN_ENV 即可切换整套端口。
# 命令行变量（如 make air WHOTOKEN_PORT=9090）优先级最高，方便临时覆盖。
include config/environment
WHOTOKEN_ENV ?= local
ENV_FILE := config/environments/whotoken.$(WHOTOKEN_ENV).conf
ifeq ($(wildcard $(ENV_FILE)),)
$(error 环境文件不存在: $(ENV_FILE)，请检查 config/environment 里的 WHOTOKEN_ENV)
endif
include $(ENV_FILE)
ifeq ($(strip $(WHOTOKEN_HOST)),)
$(error 环境文件 $(ENV_FILE) 缺少 WHOTOKEN_HOST)
endif
ifeq ($(strip $(WHOTOKEN_PORT)),)
$(error 环境文件 $(ENV_FILE) 缺少 WHOTOKEN_PORT)
endif
ifeq ($(strip $(WHOTOKEN_WEB_PORT)),)
$(error 环境文件 $(ENV_FILE) 缺少 WHOTOKEN_WEB_PORT)
endif

WHOTOKEN_LISTEN ?= $(WHOTOKEN_HOST):$(WHOTOKEN_PORT)
# 本地开发默认值。调试台 Web 是否强制登录由 WHOTOKEN_WEB_LOGIN_REQUIRED 决定，默认自动登录。
WHOTOKEN_CONFIG ?= $(CURDIR)/backend/config/portals.d
WHOTOKEN_DB ?= $(CURDIR)/backend/data/whotoken.db
# 结构化访问日志与成功链路日志默认关闭，命令行 WHOTOKEN_DEBUG=1 临时打开。
WHOTOKEN_DEBUG ?= 0
WHOTOKEN_WEB_LOGIN_REQUIRED ?= 0
# 部署包日志根目录（绝对路径）：server/access/error/debug 四类日志固定落在其下。
# 换挂载点时用 WHOTOKEN_LOG_DIR=/your/logs make package；相对路径会被运行期按 whotoken.conf 目录解析，故这里只接受绝对路径。
WHOTOKEN_LOG_DIR ?= /data/logs/whotoken
# 按天分片日志的保留天数（默认 30；<=0 仍按 30 处理）。
WHOTOKEN_LOG_RETENTION_DAYS ?= 30
WHOTOKEN_CONFIG := $(abspath $(WHOTOKEN_CONFIG))
WHOTOKEN_DB := $(abspath $(WHOTOKEN_DB))
# 打包时附带的数据快照；默认取当前开发库，可用 PACKAGE_DB=... 指定其它库。
PACKAGE_DB ?= $(WHOTOKEN_DB)
export WHOTOKEN_ENV WHOTOKEN_HOST WHOTOKEN_PORT WHOTOKEN_WEB_PORT WHOTOKEN_LISTEN WHOTOKEN_CONFIG WHOTOKEN_DB WHOTOKEN_DEBUG WHOTOKEN_WEB_LOGIN_REQUIRED

.PHONY: all env air dev build build-web package package-env run test check tidy clean \
        package\:linux package\:mac package\:linux-arm64 package\:win package\:localDevMac

all: check build

# 打印当前生效的环境配置，用于确认切换结果。
env:
	@echo "环境: $(WHOTOKEN_ENV)（$(ENV_FILE)）"
	@echo "后端: $(WHOTOKEN_LISTEN)"
	@echo "调试台: http://$(WHOTOKEN_HOST):$(WHOTOKEN_WEB_PORT)/whotoken/"
	@echo "配置库: $(WHOTOKEN_DB)"
	@echo "日志 debug: $(WHOTOKEN_DEBUG)（1/true 打开结构化日志）"
	@echo "部署包日志根目录: $(WHOTOKEN_LOG_DIR)（按天分片，保留 $(WHOTOKEN_LOG_RETENTION_DAYS) 天）"

# 后端热重载：装了 air 就用 air，没有则回退 go run（保证开箱即用）。
air:
	@if command -v air >/dev/null 2>&1; then \
		echo "[air] 环境 $(WHOTOKEN_ENV)，热重载后端 $(WHOTOKEN_LISTEN)"; \
		cd $(BACKEND_DIR) && CGO_ENABLED=0 air; \
	else \
		echo "[air] 未安装 air，回退 go run（安装：go install github.com/air-verse/air@latest）"; \
		cd $(BACKEND_DIR) && CGO_ENABLED=0 go run ./cmd/whotokend; \
	fi

# 前端 pnpm + React dev server（端口取所选环境的 WHOTOKEN_WEB_PORT），/whotoken/v1 代理到同环境后端。
dev:
	cd $(FRONTEND_DIR) && $(PNPM) install && $(PNPM) dev

build: build-web
	CGO_ENABLED=0 go build -o $(APP) ./backend/cmd/whotokend

build-web:
	cd $(FRONTEND_DIR) && $(PNPM) install && $(PNPM) build
	mkdir -p $(WEB_STATIC)
	find $(WEB_STATIC) -mindepth 1 ! -name '.gitkeep' -exec rm -rf {} +
	cp -R $(FRONTEND_DIR)/dist/. $(WEB_STATIC)/

# 自包含部署包（默认 prod）：单个二进制 + 单个 whotoken.conf + web/ + portals.d/ + data/；
# 日志不落包内，固定写 WHOTOKEN_LOG_DIR（默认 /data/logs/whotoken）。
# make package 等价 make package:prod；make package:test 使用 whotoken.test.conf；其它环境用 make package:<env>。
package: PACKAGE_ENV=prod
package: package-env
package\:prod: PACKAGE_ENV=prod
package\:prod: package-env
package\:test: PACKAGE_ENV=test
package\:test: package-env
# 本机开发测试档：端口来自 whotoken.localDevMac.conf；平台按本机 Mac 固定 darwin/arm64。
package\:localDevMac:
	$(MAKE) package PACKAGE_ENV=localDevMac PACKAGE_GOOS=darwin PACKAGE_GOARCH=arm64

# 按目标平台打包（环境仍由 PACKAGE_ENV 决定，默认 prod）：
#   make package:linux        linux/amd64，发布到服务器
#   make package:mac          darwin/arm64，本机验证
#   make package:localDevMac  本机开发测试档（端口 19009，darwin/arm64）
#   make package:linux-arm64  linux/arm64（无官方 sqlite3 工具包，需 SQLITE3_BIN=...）
#   make package:win          windows/amd64
# 其它组合直接覆盖变量：make package PACKAGE_GOOS=<os> PACKAGE_GOARCH=<arch>
# 用递归 make 传参，保证 PACKAGE_PLATFORM / 归档名按新平台重新展开。
package\:linux:
	$(MAKE) package PACKAGE_GOOS=linux PACKAGE_GOARCH=amd64
package\:mac:
	$(MAKE) package PACKAGE_GOOS=darwin PACKAGE_GOARCH=arm64
package\:linux-arm64:
	$(MAKE) package PACKAGE_GOOS=linux PACKAGE_GOARCH=arm64
package\:win:
	$(MAKE) package PACKAGE_GOOS=windows PACKAGE_GOARCH=amd64

package-env: build-web
	@test -f $(PACKAGE_ENV_FILE) || { echo "环境文件不存在: $(PACKAGE_ENV_FILE)"; exit 1; }
	@echo "[package] env=$(PACKAGE_ENV) platform=$(PACKAGE_PLATFORM) -> $(PACKAGE_ARCHIVE)"
	rm -rf $(PACKAGE_DIR)
	mkdir -p $(PACKAGE_DIR)/bin $(PACKAGE_DIR)/web $(PACKAGE_DIR)/config/portals.d $(PACKAGE_DIR)/data $(OUTPUT_DIR)
	GOOS=$(PACKAGE_GOOS) GOARCH=$(PACKAGE_GOARCH) CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o $(PACKAGE_DIR)/bin/$(APP_FILE) ./backend/cmd/whotokend
	@set -e; \
	bin_dir="$(PACKAGE_DIR)/bin"; \
	sqlite_name=$$( [ "$(PACKAGE_GOOS)" = "windows" ] && echo sqlite3.exe || echo sqlite3 ); \
	if [ -n "$(SQLITE3_BIN)" ]; then \
		cp "$(SQLITE3_BIN)" "$$bin_dir/$$sqlite_name"; \
		echo "[package] sqlite3 使用指定二进制：$(SQLITE3_BIN)"; \
	else \
		case "$(PACKAGE_GOOS)/$(PACKAGE_GOARCH)" in \
			linux/amd64) tools=sqlite-tools-linux-x64-$(SQLITE3_VERSION);; \
			darwin/arm64) tools=sqlite-tools-osx-arm64-$(SQLITE3_VERSION);; \
			darwin/amd64) tools=sqlite-tools-osx-x64-$(SQLITE3_VERSION);; \
			windows/amd64) tools=sqlite-tools-win-x64-$(SQLITE3_VERSION);; \
			*) tools=;; \
		esac; \
		if [ -z "$$tools" ]; then \
			echo "[package] 警告：$(PACKAGE_PLATFORM) 没有官方 sqlite3 工具包，请用 SQLITE3_BIN=/path/to/sqlite3 自带" >&2; \
		else \
			zip="$(SQLITE3_CACHE_DIR)/$$tools.zip"; \
			out_dir="$(SQLITE3_CACHE_DIR)/$$tools"; \
			mkdir -p "$(SQLITE3_CACHE_DIR)"; \
			if [ ! -f "$$zip" ]; then \
				echo "[package] 下载 sqlite3 工具包：https://www.sqlite.org/$(SQLITE3_TOOLS_YEAR)/$$tools.zip"; \
				curl -fsSL -o "$$zip" "https://www.sqlite.org/$(SQLITE3_TOOLS_YEAR)/$$tools.zip"; \
			fi; \
			rm -rf "$$out_dir"; \
			mkdir -p "$$out_dir"; \
			unzip -q -o "$$zip" -d "$$out_dir"; \
			src=$$(find "$$out_dir" -maxdepth 1 -type f -name "$$sqlite_name" | head -n1); \
			[ -n "$$src" ] || { echo "[package] sqlite3 解包失败：$$zip" >&2; exit 1; }; \
			cp "$$src" "$$bin_dir/$$sqlite_name"; \
			echo "[package] sqlite3 取自官方工具包：$$tools"; \
		fi; \
	fi
	cp -R $(FRONTEND_DIR)/dist/. $(PACKAGE_DIR)/web/
	cp $(BACKEND_DIR)/config/portals.d/example.yaml $(PACKAGE_DIR)/config/portals.d/
	@if [ -f "$(PACKAGE_DB)" ]; then \
		echo "[package] 打包数据库快照: $(PACKAGE_DB)"; \
		rm -f "$(PACKAGE_DIR)/data/whotoken.db"; \
		if command -v sqlite3 >/dev/null 2>&1; then \
			sqlite3 -cmd ".timeout 5000" "$(PACKAGE_DB)" "VACUUM INTO '$(PACKAGE_DIR)/data/whotoken.db'"; \
		else \
			echo "[package] 未找到 sqlite3，直接复制；请确保打包时服务已停止"; \
			cp "$(PACKAGE_DB)" "$(PACKAGE_DIR)/data/whotoken.db"; \
			[ -f "$(PACKAGE_DB)-wal" ] && cp "$(PACKAGE_DB)-wal" "$(PACKAGE_DIR)/data/whotoken.db-wal" || true; \
			[ -f "$(PACKAGE_DB)-shm" ] && cp "$(PACKAGE_DB)-shm" "$(PACKAGE_DIR)/data/whotoken.db-shm" || true; \
		fi; \
	else \
		echo "[package] 未找到 $(PACKAGE_DB)，data/ 保持为空"; \
	fi
	unset WHOTOKEN_LISTEN WHOTOKEN_HOST WHOTOKEN_PORT WHOTOKEN_WEB_PORT; \
	set -a; . $(PACKAGE_ENV_FILE); set +a; \
	printf '%s\n' \
	  '# WhoToken 运行配置（部署包唯一配置文件；相对路径按本文件所在目录解析）' \
	  "WHOTOKEN_LISTEN=$${WHOTOKEN_LISTEN:-$${WHOTOKEN_HOST}:$${WHOTOKEN_PORT}}" \
	  'WHOTOKEN_WEB_DIR=./web' \
	  'WHOTOKEN_CONFIG=./config/portals.d' \
	  'WHOTOKEN_DB=./data/whotoken.db' \
	  '# 四类日志固定落在该绝对根目录下，按天分片为 <name>_YYYYMMDD.log' \
	  "WHOTOKEN_LOG_DIR=$(WHOTOKEN_LOG_DIR)" \
	  "WHOTOKEN_LOG_RETENTION_DAYS=$(WHOTOKEN_LOG_RETENTION_DAYS)" \
	  'WHOTOKEN_DEBUG=0' \
	  "WHOTOKEN_WEB_LOGIN_REQUIRED=$${WHOTOKEN_WEB_LOGIN_REQUIRED:-0}" \
	  > $(PACKAGE_DIR)/whotoken.conf
	cp scripts/start.sh $(PACKAGE_DIR)/start.sh
	mkdir -p $(PACKAGE_DIR)/sbin
	cp sbin/server.sh $(PACKAGE_DIR)/sbin/server.sh
	cp LICENSE $(PACKAGE_DIR)/LICENSE
	chmod +x $(PACKAGE_DIR)/bin/$(APP_FILE) $(PACKAGE_DIR)/start.sh $(PACKAGE_DIR)/sbin/server.sh
	@if [ -f "$(PACKAGE_DIR)/bin/sqlite3" ]; then chmod +x "$(PACKAGE_DIR)/bin/sqlite3"; fi
	find $(PACKAGE_DIR) -name '._*' -delete
	find $(PACKAGE_DIR) -name '.DS_Store' -delete
	TAR_NO_MAC_FLAGS=""; tar --version 2>/dev/null | head -1 | grep -qi bsdtar && TAR_NO_MAC_FLAGS="--no-xattrs --no-mac-metadata"; \
	COPYFILE_DISABLE=1 tar $$TAR_NO_MAC_FLAGS -czf $(PACKAGE_ARCHIVE) -C $(DIST_DIR)/package whotoken
	@echo "[package] 完成：$(PACKAGE_ARCHIVE)"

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
