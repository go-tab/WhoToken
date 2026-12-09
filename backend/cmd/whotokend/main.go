// whotokend 是独立验真工具：默认只监听回环；调试台 Web 是否强制登录由配置决定，宿主验真链路保持无鉴权。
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
	closeLogs, err := logging.Init(cfg.ServerLog, cfg.AccessLog, cfg.ErrorLog, cfg.DebugLog, cfg.Debug, cfg.LogRetentionDays)
	if err != nil {
		logging.Errorf("初始化日志失败: %v", err)
		os.Exit(1)
	}
	defer closeLogs()

	handler := httpapi.New(web.FS, cfg.WebDir)
	webLoginMode := "登录页自动登录（admin/admin9986）"
	if cfg.WebLoginRequired {
		webLoginMode = "强制浏览器登录"
	}
	logging.Infof("whotokend 监听 %s（调试台 Web：%s；宿主验真链路无鉴权）", cfg.Listen, webLoginMode)
	if err := http.ListenAndServe(cfg.Listen, handler); err != nil {
		logging.Errorf("whotokend 退出: %v", err)
		os.Exit(1)
	}
}
