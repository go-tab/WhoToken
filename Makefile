APP := whotokend
BACKEND_DIR := backend
FRONTEND_DIR := frontend
WEB_STATIC := backend/internal/web/static
PNPM ?= pnpm

# 本地开发默认值；生产部署请显式覆盖 WHOTOKEN_TOKEN。
WHOTOKEN_TOKEN ?= dev-token
WHOTOKEN_LISTEN ?= 127.0.0.1:19080
WHOTOKEN_CONFIG ?= $(CURDIR)/backend/config/portals.d
export WHOTOKEN_TOKEN WHOTOKEN_LISTEN WHOTOKEN_CONFIG

.PHONY: all air dev build build-web run test check tidy clean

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
	rm -rf $(FRONTEND_DIR)/dist
	find $(WEB_STATIC) -mindepth 1 ! -name .gitkeep -delete
