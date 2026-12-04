// whotokend 是独立验真服务：默认只监听回环，Bearer token 未设置时拒绝启动。
package main

import (
	"log"
	"net/http"
	"os"

	"github.com/go-tab/whotoken/backend/internal/httpapi"
	"github.com/go-tab/whotoken/backend/internal/portal"
	"github.com/go-tab/whotoken/backend/internal/web"
)

func env(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func main() {
	listen := env("WHOTOKEN_LISTEN", "127.0.0.1:19080")
	token := os.Getenv("WHOTOKEN_TOKEN")
	if token == "" {
		log.Fatal("WHOTOKEN_TOKEN 未设置：拒绝以无鉴权模式启动")
	}
	portals, err := portal.LoadEnabled()
	if err != nil {
		log.Fatalf("加载门户配置失败: %v", err)
	}
	handler := httpapi.New(portals, token, web.FS, os.Getenv("WHOTOKEN_WEB_DIR"))
	log.Printf("whotokend 监听 %s（已启用 %d 个门户）", listen, len(portals))
	log.Fatal(http.ListenAndServe(listen, handler))
}
