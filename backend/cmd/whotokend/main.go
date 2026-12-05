// whotokend 是独立验真工具：默认只监听回环，不启用自身鉴权。
package main

import (
	"log"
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
	listen := env("WHOTOKEN_LISTEN", "127.0.0.1:19080")
	handler := httpapi.New(web.FS, os.Getenv("WHOTOKEN_WEB_DIR"))
	log.Printf("whotokend 监听 %s（工具模式：未启用自身鉴权）", listen)
	log.Fatal(http.ListenAndServe(listen, handler))
}
