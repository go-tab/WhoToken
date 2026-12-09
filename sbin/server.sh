#!/bin/bash
# WhoToken 部署包启停脚本（与 go-table1/sbin/server.sh 同语义）。
#
# 用法：./sbin/server.sh {start|stop|restart|status}
#
# 目录约定（发布包）：一个 whotokend 二进制 + 一个 whotoken.conf
#   whotoken/bin/whotokend      后端二进制
#   whotoken/whotoken.conf      唯一运行配置（相对路径按本文件所在目录解析）
#   whotoken/server.pid         运行期 PID（本脚本维护）
# 配置优先级：WHOTOKEN_CONF 环境变量 > 发布包根目录 whotoken.conf。
# 需要临时覆盖监听地址时直接加环境变量，例如：WHOTOKEN_LISTEN=127.0.0.1:19009 ./sbin/server.sh start

set -euo pipefail

APP_NAME="whotoken"
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
APP_DIR="$(cd "$SCRIPT_DIR/.." && pwd)"
BIN_PATH="$APP_DIR/bin/whotokend"
PID_FILE="$APP_DIR/server.pid"
CONF_PATH="${WHOTOKEN_CONF:-$APP_DIR/whotoken.conf}"

if [[ "$(pwd -P)" == "$SCRIPT_DIR" ]]; then
    echo "[提示] 当前目录为 sbin/；规范写法：./sbin/server.sh ${*:-<命令>}（路径按脚本位置解析，本次执行等价）。" >&2
fi

get_pid() {
    local pid
    [[ -f "$PID_FILE" ]] || return 0
    pid="$(cat "$PID_FILE" 2>/dev/null || true)"
    [[ "$pid" =~ ^[0-9]+$ ]] && printf '%s\n' "$pid"
}

# PID 可能被系统复用：只靠 kill -0 会把别的进程误认成本服务。
pid_is_our_process() {
    local pid="$1"
    local cmdline

    [[ "$pid" =~ ^[0-9]+$ ]] || return 1
    kill -0 "$pid" 2>/dev/null || return 1

    if [[ -r "/proc/$pid/cmdline" ]]; then
        cmdline="$(tr '\0' ' ' < "/proc/$pid/cmdline" 2>/dev/null || true)"
    elif command -v ps >/dev/null 2>&1; then
        cmdline="$(ps -p "$pid" -o command= 2>/dev/null || true)"
    fi
    # 受限环境拿不到命令行时退回存活判断，避免误报未运行。
    [[ -z "$cmdline" ]] && return 0

    [[ "$cmdline" == *"$BIN_PATH"* || "$cmdline" == *"whotokend"* ]]
}

check_running() {
    local pid
    pid="$(get_pid || true)"
    [[ -n "$pid" ]] && pid_is_our_process "$pid"
}

ensure_runtime() {
    if [[ ! -f "$BIN_PATH" ]]; then
        echo "[错误] 未找到后端可执行文件：$BIN_PATH" >&2
        echo "[错误] 请在发布包根目录执行：./sbin/server.sh start" >&2
        exit 1
    fi
    [[ -x "$BIN_PATH" ]] || chmod +x "$BIN_PATH"

    if [[ ! -f "$CONF_PATH" ]]; then
        echo "[错误] 未找到运行配置：$CONF_PATH" >&2
        echo "[错误] 可用 WHOTOKEN_CONF 指定配置文件。" >&2
        exit 1
    fi
    export WHOTOKEN_CONF="$CONF_PATH"
}

conf_value() {
    local key="$1"
    [[ -f "$CONF_PATH" ]] || return 1
    awk -F= -v wanted="$key" '
        { sub(/\r$/, "", $0) }
        $0 ~ /^[[:space:]]*#/ { next }
        $1 == wanted {
            sub(/^[[:space:]]+/, "", $2)
            sub(/[[:space:]]+$/, "", $2)
            print $2
            exit
        }
    ' "$CONF_PATH"
}

print_runtime_info() {
    local listen
    listen="$(conf_value WHOTOKEN_LISTEN || true)"
    if [[ -z "$listen" ]]; then
        local host port
        host="$(conf_value WHOTOKEN_HOST || true)"
        port="$(conf_value WHOTOKEN_PORT || true)"
        [[ -n "$host" && -n "$port" ]] && listen="$host:$port"
    fi
    echo "运行目录：$APP_DIR"
    echo "配置文件：$CONF_PATH"
    echo "监听地址：${listen:-<未在配置中声明，按程序默认>}"
}

# 与 whotokend 一致：相对路径按配置文件所在目录解析。
resolve_conf_relative() {
    local value="$1"
    if [[ "$value" = /* ]]; then
        printf '%s\n' "$value"
    else
        printf '%s\n' "$(cd "$(dirname "$CONF_PATH")" && pwd)/${value#./}"
    fi
}

log_root() {
    local dir
    dir="$(conf_value WHOTOKEN_LOG_DIR || true)"
    [[ -n "$dir" ]] || dir="$APP_DIR/logs"
    resolve_conf_relative "$dir"
}

log_base() {
    local key="$1" name="$2" value
    value="$(conf_value "$key" || true)"
    if [[ -n "$value" ]]; then
        resolve_conf_relative "$value"
    else
        printf '%s/%s\n' "$(log_root)" "$name"
    fi
}

# 日期插在扩展名前：server.log + 20261208 -> server_20261208.log。
log_dated() {
    local base="$1" day="$2" dir file stem ext
    dir="$(dirname "$base")"
    file="$(basename "$base")"
    if [[ "$file" == *.* ]]; then
        stem="${file%.*}"
        ext=".${file##*.}"
    else
        stem="$file"
        ext=""
    fi
    printf '%s/%s_%s%s\n' "$dir" "$stem" "$day" "$ext"
}

log_retention() {
    local days
    days="$(conf_value WHOTOKEN_LOG_RETENTION_DAYS || true)"
    [[ -n "$days" ]] || days=30
    printf '%s\n' "$days"
}

# start/stop/restart/status 都打印同一份解析结果，避免只能靠猜或翻文档找日志。
print_log_info() {
    local server_base today server_today
    server_base="$(log_base WHOTOKEN_SERVER_LOG server.log)"
    today="$(date +%Y%m%d)"
    server_today="$(log_dated "$server_base" "$today")"
    echo "日志根目录：$(log_root)（按天分片，保留 $(log_retention) 天）"
    echo "  服务日志：$(log_dated "$server_base" YYYYMMDD)"
    echo "  访问日志：$(log_dated "$(log_base WHOTOKEN_ACCESS_LOG access.log)" YYYYMMDD)"
    echo "  错误日志：$(log_dated "$(log_base WHOTOKEN_ERROR_LOG error.log)" YYYYMMDD)"
    echo "  调试日志：$(log_dated "$(log_base WHOTOKEN_DEBUG_LOG debug.log)" YYYYMMDD)"
    echo "查看日志：tail -n 100 \"$server_today\"（实时跟踪加 -f；访问/调试日志需 WHOTOKEN_DEBUG=1）"
}

start() {
    local pid
    ensure_runtime

    if check_running; then
        echo "$APP_NAME 已在运行（进程号：$(get_pid)）"
        return 0
    fi

    rm -f "$PID_FILE"
    echo "正在启动 $APP_NAME..."
    cd "$APP_DIR"
    # 应用日志由 whotoken.conf 的 WHOTOKEN_SERVER_LOG/ACCESS_LOG 等负责，
    # 这里不重复保存 nohup 输出，避免出现第二份 server.log。
    nohup "$BIN_PATH" >/dev/null 2>&1 &
    pid=$!
    echo "$pid" >"$PID_FILE"

    for _ in 1 2 3 4 5 6 7 8 9 10; do
        if ! kill -0 "$pid" 2>/dev/null; then
            break
        fi
        sleep 0.3
    done

    if check_running; then
        echo "$APP_NAME 启动成功（进程号：${pid}）"
        print_runtime_info
        print_log_info
        return 0
    fi

    echo "$APP_NAME 启动失败。" >&2
    rm -f "$PID_FILE"
    print_log_info >&2
    local server_log
    server_log="$(log_dated "$(log_base WHOTOKEN_SERVER_LOG server.log)" "$(date +%Y%m%d)")"
    if [[ -f "$server_log" ]]; then
        echo "最近日志：" >&2
        tail -n 20 "$server_log" >&2 || true
    fi
    exit 1
}

stop() {
    local pid

    if ! check_running; then
        echo "$APP_NAME 未运行"
        rm -f "$PID_FILE"
        [[ -n "${WHOTOKEN_RESTARTING:-}" ]] || print_log_info
        return 0
    fi

    pid="$(get_pid)"
    echo "正在停止 ${APP_NAME}（进程号：${pid}）..."
    kill "$pid" 2>/dev/null || true

    for _ in 1 2 3 4 5 6 7 8 9 10; do
        kill -0 "$pid" 2>/dev/null || break
        sleep 0.5
    done

    # 等待期间 PID 也可能被复用，强制结束前再核对一次命令行。
    if kill -0 "$pid" 2>/dev/null && pid_is_our_process "$pid"; then
        echo "正在强制停止 ${APP_NAME}（进程号：${pid}）..."
        kill -9 "$pid" 2>/dev/null || true
    fi

    rm -f "$PID_FILE"
    echo "$APP_NAME 已停止"
    [[ -n "${WHOTOKEN_RESTARTING:-}" ]] || print_log_info
}

status() {
    if check_running; then
        echo "$APP_NAME 正在运行（进程号：$(get_pid)）"
        print_runtime_info
        print_log_info
        return 0
    fi
    echo "$APP_NAME 未运行"
    print_log_info
    return 0
}

case "${1:-}" in
    start) start ;;
    stop) stop ;;
    restart)
        # stop 阶段不重复打印日志位置，统一由随后的 start 提示。
        WHOTOKEN_RESTARTING=1
        stop
        unset WHOTOKEN_RESTARTING
        start
        ;;
    status) status ;;
    *)
        echo "用法：$0 {start|stop|restart|status}" >&2
        exit 1
        ;;
esac
