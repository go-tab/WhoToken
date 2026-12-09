package logging

import (
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDailyWriterRotatesAcrossDays(t *testing.T) {
	dir := t.TempDir()
	base := filepath.Join(dir, "server.log")
	clock := time.Date(2026, 12, 5, 10, 0, 0, 0, time.Local)
	w := newDailyWriter(base, 30)
	w.now = func() time.Time { return clock }
	defer w.Close()

	if _, err := w.Write([]byte("day1\n")); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte("day1-again\n")); err != nil {
		t.Fatal(err)
	}
	clock = clock.AddDate(0, 0, 1)
	if _, err := w.Write([]byte("day2\n")); err != nil {
		t.Fatal(err)
	}

	first, err := os.ReadFile(filepath.Join(dir, "server_20261205.log"))
	if err != nil {
		t.Fatal(err)
	}
	if string(first) != "day1\nday1-again\n" {
		t.Fatalf("首日日志内容异常: %q", first)
	}
	second, err := os.ReadFile(filepath.Join(dir, "server_20261206.log"))
	if err != nil {
		t.Fatal(err)
	}
	if string(second) != "day2\n" {
		t.Fatalf("次日日志内容异常: %q", second)
	}
}

func TestDailyWriterAppendsToExistingFile(t *testing.T) {
	dir := t.TempDir()
	base := filepath.Join(dir, "server.log")
	path := filepath.Join(dir, "server_20261206.log")
	if err := os.WriteFile(path, []byte("existing\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	w := newDailyWriter(base, 30)
	w.now = func() time.Time { return time.Date(2026, 12, 6, 10, 0, 0, 0, time.Local) }
	defer w.Close()

	if _, err := w.Write([]byte("new\n")); err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(content) != "existing\nnew\n" {
		t.Fatalf("应以追加方式写入: %q", content)
	}
}

func TestDailyWriterPrunesExpiredFiles(t *testing.T) {
	dir := t.TempDir()
	base := filepath.Join(dir, "server.log")
	// 保留 3 天（含当天）：20261208 当天，cutoff 为 20261206。
	for _, name := range []string{
		"server_20261205.log", // 超期，应删除
		"server_20261206.log", // 边界，保留
		"server_20261207.log", // 保留
		"access_20261205.log", // 前缀不同，保留
		"server_notdate.log",  // 非日期，保留
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	w := newDailyWriter(base, 3)
	w.now = func() time.Time { return time.Date(2026, 12, 8, 9, 0, 0, 0, time.Local) }
	defer w.Close()
	if _, err := w.Write([]byte("today\n")); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(filepath.Join(dir, "server_20261205.log")); !os.IsNotExist(err) {
		t.Fatalf("超期文件应被删除，err = %v", err)
	}
	for _, name := range []string{
		"server_20261206.log",
		"server_20261207.log",
		"access_20261205.log",
		"server_notdate.log",
		"server_20261208.log",
	} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Fatalf("%s 应保留: %v", name, err)
		}
	}
}

func TestInitWritesDatedFilesAndPrunes(t *testing.T) {
	dir := t.TempDir()
	old := filepath.Join(dir, "server_20260101.log")
	if err := os.WriteFile(old, []byte("old\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	closeLogs, err := Init(
		filepath.Join(dir, "server.log"),
		filepath.Join(dir, "access.log"),
		filepath.Join(dir, "error.log"),
		filepath.Join(dir, "debug.log"),
		false,
		2,
	)
	if err != nil {
		t.Fatal(err)
	}
	Infof("hello")
	closeLogs()
	defer func() {
		infoLog = log.New(os.Stderr, "", log.LstdFlags)
		accessLog = log.New(io.Discard, "", log.LstdFlags)
		errorLog = log.New(os.Stderr, "", log.LstdFlags)
		debugLog = log.New(io.Discard, "", log.LstdFlags)
		debugOn = false
	}()

	day := time.Now().Format("20060102")
	content, err := os.ReadFile(filepath.Join(dir, "server_"+day+".log"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(content), "hello") {
		t.Fatalf("当天日志内容异常: %q", content)
	}
	for _, name := range []string{"access", "error", "debug"} {
		if _, err := os.Stat(filepath.Join(dir, name+"_"+day+".log")); err != nil {
			t.Fatalf("%s 当天文件应创建: %v", name, err)
		}
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatalf("超期文件应在启动时清理，err = %v", err)
	}
}
