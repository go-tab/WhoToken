// Package logging 把运行日志分到 server/access/error/debug 四类，路径由配置文件给出。
//
// 未配置日志目录（本地直接 go run）时只写 stderr，不落盘；配置了目录则同时写文件与 stderr。
// 文件按天分片（如 server_20261208.log），并按保留天数清理超期文件。
package logging

import (
	"io"
	"log"
	"os"
)

var (
	infoLog   = log.New(os.Stderr, "", log.LstdFlags)
	accessLog = log.New(io.Discard, "", log.LstdFlags)
	errorLog  = log.New(os.Stderr, "", log.LstdFlags)
	debugLog  = log.New(io.Discard, "", log.LstdFlags)

	closers []io.Closer
	debugOn bool
)

// Init 打开配置指定的日志文件；返回的函数用于进程退出前关闭句柄。
// retentionDays 为按天分片文件的保留天数，<=0 时按 30 天处理。
func Init(serverPath, accessPath, errorPath, debugPath string, debug bool, retentionDays int) (func(), error) {
	debugOn = debug
	if retentionDays <= 0 {
		retentionDays = defaultRetentionDays
	}
	closeAll := func() {
		for _, closer := range closers {
			_ = closer.Close()
		}
		closers = nil
	}

	open := func(path string) (io.Writer, error) {
		if path == "" {
			return nil, nil
		}
		writer := newDailyWriter(path, retentionDays)
		// 启动时先打开当天文件：目录不可写要在启动阶段就失败，而不是等第一条日志。
		if err := writer.open(writer.now().Format("20060102")); err != nil {
			return nil, err
		}
		closers = append(closers, writer)
		return writer, nil
	}

	serverFile, err := open(serverPath)
	if err != nil {
		closeAll()
		return nil, err
	}
	accessFile, err := open(accessPath)
	if err != nil {
		closeAll()
		return nil, err
	}
	errorFile, err := open(errorPath)
	if err != nil {
		closeAll()
		return nil, err
	}
	debugFile, err := open(debugPath)
	if err != nil {
		closeAll()
		return nil, err
	}

	infoLog = log.New(teeOrStderr(serverFile), "", log.LstdFlags)
	errorLog = log.New(teeOrStderr(errorFile), "", log.LstdFlags)
	accessLog = log.New(teeOrDiscard(accessFile), "", log.LstdFlags)
	debugLog = log.New(teeOrDiscard(debugFile), "", log.LstdFlags)
	return closeAll, nil
}

func teeOrStderr(writer io.Writer) io.Writer {
	if writer == nil {
		return os.Stderr
	}
	return io.MultiWriter(os.Stderr, writer)
}

func teeOrDiscard(writer io.Writer) io.Writer {
	if writer == nil {
		return io.Discard
	}
	return io.MultiWriter(os.Stderr, writer)
}

// Infof 记录启动/运行期常规日志。
func Infof(format string, args ...any) { infoLog.Printf(format, args...) }

// Accessf 记录请求访问日志（仅 WHOTOKEN_DEBUG 打开时调用）。
func Accessf(format string, args ...any) { accessLog.Printf(format, args...) }

// Errorf 记录错误日志。
func Errorf(format string, args ...any) { errorLog.Printf(format, args...) }

// Debugf 仅在调试开关打开时记录。
func Debugf(format string, args ...any) {
	if debugOn {
		debugLog.Printf(format, args...)
	}
}

// SwapAccessWriter 仅用于测试：把 access 日志临时改写到 writer，返回恢复函数。
func SwapAccessWriter(writer io.Writer) func() {
	previous := accessLog
	accessLog = log.New(writer, "", log.LstdFlags)
	return func() { accessLog = previous }
}

// SwapDebugWriter 仅用于测试：把 debug 日志临时改写到 writer 并强制打开调试，返回恢复函数。
func SwapDebugWriter(writer io.Writer) func() {
	previousLogger := debugLog
	previousDebug := debugOn
	debugLog = log.New(writer, "", log.LstdFlags)
	debugOn = true
	return func() {
		debugLog = previousLogger
		debugOn = previousDebug
	}
}
