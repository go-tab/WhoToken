// whotokend 是独立验真工具：默认只监听回环，不启用自身鉴权。
package main

import (
	"log"
	"net"
	"net/http"
	"os"

	"github.com/go-tab/whotoken/backend/internal/httpapi"
	"github.com/go-tab/whotoken/backend/internal/web"
)

func env(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func main() {
	// 启动入口（Makefile / start.sh）按所选环境注入 WHOTOKEN_LISTEN；
	// 单独运行二进制时可用 WHOTOKEN_HOST / WHOTOKEN_PORT 指定，最后才是无配置兜底。
	listen := os.Getenv("WHOTOKEN_LISTEN")
	if listen == "" {
		listen = net.JoinHostPort(env("WHOTOKEN_HOST", "127.0.0.1"), env("WHOTOKEN_PORT", "9010"))
	}
	handler := httpapi.New(web.FS, os.Getenv("WHOTOKEN_WEB_DIR"))
	log.Printf("whotokend 监听 %s（工具模式：未启用自身鉴权）", listen)
	log.Fatal(http.ListenAndServe(listen, handler))
}
