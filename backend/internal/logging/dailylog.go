package logging

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// defaultRetentionDays 未配置时的按天日志保留天数。
const defaultRetentionDays = 30

// dailyWriter 按天切换日志文件的 io.Writer。
//
// 文件名规则：把配置里的基础路径插入日期，例如 /data/logs/whotoken/server.log
// 实际写 /data/logs/whotoken/server_20261208.log。每次 Write 检查日期，跨天时
// 关闭旧文件、打开新文件，并顺带清理超过保留天数的同前缀文件。
type dailyWriter struct {
	mu       sync.Mutex
	base     string
	keepDays int
	now      func() time.Time
	file     *os.File
	day      string
}

func newDailyWriter(base string, keepDays int) *dailyWriter {
	return &dailyWriter{base: base, keepDays: keepDays, now: time.Now}
}

func (w *dailyWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	day := w.now().Format("20060102")
	if w.file == nil || w.day != day {
		if err := w.open(day); err != nil {
			return 0, err
		}
	}
	return w.file.Write(p)
}

func (w *dailyWriter) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.file == nil {
		return nil
	}
	err := w.file.Close()
	w.file = nil
	return err
}

// open 打开指定日期的文件；启动时也会调用一次，让目录不可写尽早暴露。
func (w *dailyWriter) open(day string) error {
	if w.file != nil {
		_ = w.file.Close()
		w.file = nil
	}
	path := datedLogPath(w.base, day)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("创建日志目录 %s 失败: %w", filepath.Dir(path), err)
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return fmt.Errorf("打开日志文件 %s 失败: %w", path, err)
	}
	w.file = file
	w.day = day
	w.cleanup(day)
	return nil
}

// datedLogPath 把日期插到扩展名前：server.log + 20261208 -> server_20261208.log。
func datedLogPath(base, day string) string {
	ext := filepath.Ext(base)
	if ext == "" {
		return base + "_" + day
	}
	return strings.TrimSuffix(base, ext) + "_" + day + ext
}

// cleanup 删除同前缀、日期早于保留窗口的日志文件；失败不影响写入。
func (w *dailyWriter) cleanup(day string) {
	if w.keepDays <= 0 {
		return
	}
	today, err := time.ParseInLocation("20060102", day, time.Local)
	if err != nil {
		return
	}
	cutoff := today.AddDate(0, 0, -(w.keepDays - 1))

	dir := filepath.Dir(w.base)
	ext := filepath.Ext(w.base)
	prefix := strings.TrimSuffix(filepath.Base(w.base), ext) + "_"

	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasPrefix(name, prefix) || !strings.HasSuffix(name, ext) {
			continue
		}
		stamp := strings.TrimSuffix(strings.TrimPrefix(name, prefix), ext)
		if len(stamp) != 8 {
			continue
		}
		stampDay, err := time.ParseInLocation("20060102", stamp, time.Local)
		if err != nil || !stampDay.Before(cutoff) {
			continue
		}
		_ = os.Remove(filepath.Join(dir, name))
	}
}
