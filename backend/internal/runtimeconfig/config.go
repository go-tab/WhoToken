// Package runtimeconfig 负责读取部署包里的单一配置文件，并把相对路径按配置文件所在目录解析。
//
// 部署形态：一个 whotokend 二进制 + 一个 whotoken.conf。配置是纯 KEY=VALUE：
//
//	WHOTOKEN_LISTEN=0.0.0.0:9009
//	WHOTOKEN_WEB_DIR=./web
//	WHOTOKEN_CONFIG=./config/portals.d
//	WHOTOKEN_DB=./data/whotoken.db
//	WHOTOKEN_LOG_DIR=./logs
//	WHOTOKEN_LOG_RETENTION_DAYS=30
//	WHOTOKEN_WEB_LOGIN_REQUIRED=0
//
// 进程环境变量优先于配置文件（方便容器或临时覆盖）。未指定配置文件时行为与旧版一致，
// 只读环境变量并回落到内置默认值。
package runtimeconfig

import (
	"bufio"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Config 是后端启动需要的全部运行期路径与开关。
type Config struct {
	Listen    string
	WebDir    string
	ConfigDir string
	DBPath    string
	LogDir    string
	ServerLog string
	AccessLog string
	ErrorLog  string
	DebugLog  string
	Debug     bool
	// LogRetentionDays 为按天分片日志的保留天数，默认 30。
	LogRetentionDays int
	// WebLoginRequired 为 true 时，调试台 Web 必须浏览器登录；
	// 默认 false，登录页预填并提交 admin/admin9986，成功后进入调试台。
	WebLoginRequired bool
}

// Load 读取配置文件并把未设置的环境变量补齐，返回已解析为绝对路径的配置。
func Load() (Config, error) {
	confPath := resolveConfPath()
	baseDir := "."
	if confPath != "" {
		if err := loadEnvFile(confPath); err != nil {
			return Config{}, err
		}
		baseDir = filepath.Dir(confPath)
	}

	listen := strings.TrimSpace(os.Getenv("WHOTOKEN_LISTEN"))
	if listen == "" {
		host := strings.TrimSpace(os.Getenv("WHOTOKEN_HOST"))
		port := strings.TrimSpace(os.Getenv("WHOTOKEN_PORT"))
		if host != "" && port != "" {
			listen = net.JoinHostPort(host, port)
		}
	}
	if listen == "" {
		listen = "127.0.0.1:9009"
	}

	logDir := resolvePath(baseDir, strings.TrimSpace(os.Getenv("WHOTOKEN_LOG_DIR")))
	cfg := Config{
		Listen:           listen,
		WebDir:           resolvePath(baseDir, strings.TrimSpace(os.Getenv("WHOTOKEN_WEB_DIR"))),
		ConfigDir:        resolvePath(baseDir, defaultIfEmpty(strings.TrimSpace(os.Getenv("WHOTOKEN_CONFIG")), "config/portals.d")),
		DBPath:           resolvePath(baseDir, defaultIfEmpty(strings.TrimSpace(os.Getenv("WHOTOKEN_DB")), "data/whotoken.db")),
		LogDir:           logDir,
		Debug:            isTruthy(os.Getenv("WHOTOKEN_DEBUG")),
		WebLoginRequired: isTruthy(os.Getenv("WHOTOKEN_WEB_LOGIN_REQUIRED")),
	}
	cfg.ServerLog = resolveLogPath(baseDir, logDir, os.Getenv("WHOTOKEN_SERVER_LOG"), "server.log")
	cfg.AccessLog = resolveLogPath(baseDir, logDir, os.Getenv("WHOTOKEN_ACCESS_LOG"), "access.log")
	cfg.ErrorLog = resolveLogPath(baseDir, logDir, os.Getenv("WHOTOKEN_ERROR_LOG"), "error.log")
	cfg.DebugLog = resolveLogPath(baseDir, logDir, os.Getenv("WHOTOKEN_DEBUG_LOG"), "debug.log")
	cfg.LogRetentionDays = parseRetentionDays(os.Getenv("WHOTOKEN_LOG_RETENTION_DAYS"))

	// portal 等内部包直接读环境变量：这里回填解析后的绝对路径，避免相对路径按进程 cwd 解析。
	os.Setenv("WHOTOKEN_CONFIG", cfg.ConfigDir)
	os.Setenv("WHOTOKEN_DB", cfg.DBPath)
	if cfg.WebDir != "" {
		os.Setenv("WHOTOKEN_WEB_DIR", cfg.WebDir)
	}
	return cfg, nil
}

func resolveConfPath() string {
	if value := strings.TrimSpace(os.Getenv("WHOTOKEN_CONF")); value != "" {
		return value
	}
	for _, candidate := range []string{"whotoken.conf", filepath.Join("config", "whotoken.conf")} {
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate
		}
	}
	return ""
}

func loadEnvFile(path string) error {
	file, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("读取配置文件失败: %w", err)
	}
	defer file.Close()

	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		if key == "" || strings.ContainsAny(key, " \t") {
			continue
		}
		if existing, exists := os.LookupEnv(key); exists && strings.TrimSpace(existing) != "" {
			continue
		}
		value = strings.TrimSpace(value)
		value = strings.Trim(value, `"'`)
		if err := os.Setenv(key, value); err != nil {
			return fmt.Errorf("设置配置项 %s 失败: %w", key, err)
		}
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("读取配置文件失败: %w", err)
	}
	return nil
}

func resolvePath(baseDir, value string) string {
	if value == "" {
		return ""
	}
	if filepath.IsAbs(value) {
		return filepath.Clean(value)
	}
	return filepath.Clean(filepath.Join(baseDir, value))
}

func resolveLogPath(baseDir, logDir, value, name string) string {
	if trimmed := strings.TrimSpace(value); trimmed != "" {
		return resolvePath(baseDir, trimmed)
	}
	if logDir == "" {
		return ""
	}
	return filepath.Join(logDir, name)
}

func defaultIfEmpty(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}

// defaultLogRetentionDays 未配置时的按天分片日志保留天数。
const defaultLogRetentionDays = 30

// parseRetentionDays 解析保留天数；空值、非法值或 <=0 一律按默认 30 天处理。
func parseRetentionDays(raw string) int {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return defaultLogRetentionDays
	}
	days, err := strconv.Atoi(raw)
	if err != nil || days <= 0 {
		return defaultLogRetentionDays
	}
	return days
}

func isTruthy(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}
