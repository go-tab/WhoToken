package runtimeconfig

import (
	"os"
	"path/filepath"
	"testing"
)

func clearConfigEnv(t *testing.T) {
	t.Helper()
	for _, key := range []string{
		"WHOTOKEN_CONF",
		"WHOTOKEN_LISTEN",
		"WHOTOKEN_HOST",
		"WHOTOKEN_PORT",
		"WHOTOKEN_WEB_DIR",
		"WHOTOKEN_CONFIG",
		"WHOTOKEN_DB",
		"WHOTOKEN_LOG_DIR",
		"WHOTOKEN_SERVER_LOG",
		"WHOTOKEN_ACCESS_LOG",
		"WHOTOKEN_ERROR_LOG",
		"WHOTOKEN_DEBUG_LOG",
		"WHOTOKEN_LOG_RETENTION_DAYS",
		"WHOTOKEN_DEBUG",
		"WHOTOKEN_WEB_LOGIN_REQUIRED",
	} {
		t.Setenv(key, "")
	}
}

func TestLoadReadsConfigFileAndResolvesRelativePaths(t *testing.T) {
	dir := t.TempDir()
	conf := filepath.Join(dir, "whotoken.conf")
	content := `# test config
WHOTOKEN_LISTEN=127.0.0.1:19010
WHOTOKEN_WEB_DIR=./web
WHOTOKEN_CONFIG=./config/portals.d
WHOTOKEN_DB=./data/whotoken.db
WHOTOKEN_LOG_DIR=./logs
WHOTOKEN_DEBUG=1
WHOTOKEN_WEB_LOGIN_REQUIRED=1
`
	if err := os.WriteFile(conf, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	clearConfigEnv(t)
	t.Setenv("WHOTOKEN_CONF", conf)

	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Listen != "127.0.0.1:19010" {
		t.Fatalf("Listen = %q", cfg.Listen)
	}
	if cfg.DBPath != filepath.Join(dir, "data", "whotoken.db") {
		t.Fatalf("DBPath = %q", cfg.DBPath)
	}
	if cfg.ConfigDir != filepath.Join(dir, "config", "portals.d") {
		t.Fatalf("ConfigDir = %q", cfg.ConfigDir)
	}
	if cfg.WebDir != filepath.Join(dir, "web") {
		t.Fatalf("WebDir = %q", cfg.WebDir)
	}
	if cfg.ServerLog != filepath.Join(dir, "logs", "server.log") {
		t.Fatalf("ServerLog = %q", cfg.ServerLog)
	}
	if cfg.AccessLog != filepath.Join(dir, "logs", "access.log") {
		t.Fatalf("AccessLog = %q", cfg.AccessLog)
	}
	if cfg.ErrorLog != filepath.Join(dir, "logs", "error.log") {
		t.Fatalf("ErrorLog = %q", cfg.ErrorLog)
	}
	if !cfg.Debug {
		t.Fatal("Debug 应为 true")
	}
	if !cfg.WebLoginRequired {
		t.Fatal("WebLoginRequired 应为 true")
	}
	if cfg.LogRetentionDays != 30 {
		t.Fatalf("未配置保留天数时应默认 30，实际 %d", cfg.LogRetentionDays)
	}
}

func TestLoadLogRetentionDays(t *testing.T) {
	dir := t.TempDir()
	conf := filepath.Join(dir, "whotoken.conf")
	if err := os.WriteFile(conf, []byte("WHOTOKEN_LISTEN=127.0.0.1:19010\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	clearConfigEnv(t)
	t.Setenv("WHOTOKEN_CONF", conf)

	for _, tc := range []struct {
		raw  string
		want int
	}{
		{"7", 7},
		{"abc", 30},
		{"0", 30},
		{"-3", 30},
	} {
		t.Setenv("WHOTOKEN_LOG_RETENTION_DAYS", tc.raw)
		cfg, err := Load()
		if err != nil {
			t.Fatal(err)
		}
		if cfg.LogRetentionDays != tc.want {
			t.Fatalf("WHOTOKEN_LOG_RETENTION_DAYS=%q 时 RetentionDays = %d，期望 %d", tc.raw, cfg.LogRetentionDays, tc.want)
		}
	}
}

func TestLoadEnvOverridesConfigFile(t *testing.T) {
	dir := t.TempDir()
	conf := filepath.Join(dir, "whotoken.conf")
	if err := os.WriteFile(conf, []byte("WHOTOKEN_LISTEN=127.0.0.1:19010\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	clearConfigEnv(t)
	t.Setenv("WHOTOKEN_CONF", conf)
	t.Setenv("WHOTOKEN_LISTEN", "127.0.0.1:19999")

	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Listen != "127.0.0.1:19999" {
		t.Fatalf("环境变量应优先，Listen = %q", cfg.Listen)
	}
}
