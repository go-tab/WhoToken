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
    echo "日志目录：$(conf_value WHOTOKEN_LOG_DIR || echo './logs')"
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
        return 0
    fi

    echo "$APP_NAME 启动失败。" >&2
    rm -f "$PID_FILE"
    if [[ -f "$APP_DIR/logs/server.log" ]]; then
        echo "最近日志：" >&2
        tail -n 20 "$APP_DIR/logs/server.log" >&2 || true
    fi
    exit 1
}

stop() {
    local pid

    if ! check_running; then
        echo "$APP_NAME 未运行"
        rm -f "$PID_FILE"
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
}

status() {
    if check_running; then
        echo "$APP_NAME 正在运行（进程号：$(get_pid)）"
        print_runtime_info
        return 0
    fi
    echo "$APP_NAME 未运行"
    return 0
}

case "${1:-}" in
    start) start ;;
    stop) stop ;;
    restart)
        stop
        start
        ;;
    status) status ;;
    *)
        echo "用法：$0 {start|stop|restart|status}" >&2
        exit 1
        ;;
esac
