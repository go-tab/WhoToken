// whotokend 是独立验真工具：默认只监听回环，不启用自身鉴权。
package main

import (
	"net/http"
	"os"

	"github.com/go-tab/whotoken/backend/internal/httpapi"
	"github.com/go-tab/whotoken/backend/internal/logging"
	"github.com/go-tab/whotoken/backend/internal/runtimeconfig"
	"github.com/go-tab/whotoken/backend/internal/web"
)

func main() {
	cfg, err := runtimeconfig.Load()
	if err != nil {
		logging.Errorf("读取配置失败: %v", err)
		os.Exit(1)
	}
	closeLogs, err := logging.Init(cfg.ServerLog, cfg.AccessLog, cfg.ErrorLog, cfg.DebugLog, cfg.Debug)
	if err != nil {
		logging.Errorf("初始化日志失败: %v", err)
		os.Exit(1)
	}
	defer closeLogs()

	handler := httpapi.New(web.FS, cfg.WebDir)
	logging.Infof("whotokend 监听 %s（工具模式：未启用自身鉴权）", cfg.Listen)
	if err := http.ListenAndServe(cfg.Listen, handler); err != nil {
		logging.Errorf("whotokend 退出: %v", err)
		os.Exit(1)
	}
}
