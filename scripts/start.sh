#!/bin/sh
set -eu

ROOT_DIR=$(CDPATH= cd "$(dirname "$0")" && pwd)
CONFIG_DIR="$ROOT_DIR/config"

# 逐行加载纯 KEY=VALUE 文件；调用方已显式设置的变量优先，文件不覆盖。
load_env_file() {
  env_file=$1
  if [ ! -f "$env_file" ]; then
    echo "环境文件不存在: $env_file" >&2
    exit 1
  fi
  while IFS='=' read -r key value || [ -n "$key" ]; do
    case "$key" in
      ''|\#*) continue ;;
    esac
    key=$(printf '%s' "$key" | tr -d '[:space:]')
    case "$key" in
      [A-Za-z_]*) ;;
      *) continue ;;
    esac
    case "$key" in
      *[!A-Za-z0-9_]*) continue ;;
    esac
    value=$(printf '%s' "$value" | sed 's/[[:space:]]*#.*$//; s/^[[:space:]]*//; s/[[:space:]]*$//; s/^"\(.*\)"$/\1/; s/^'"'"'\(.*\)'"'"'$/\1/')
    if printenv "$key" >/dev/null 2>&1; then
      continue
    fi
    export "$key=$value"
  done < "$env_file"
}

# 只改 config/environment 就能切换整套端口；环境文件与开发态 Makefile 读的是同一份。
load_env_file "$CONFIG_DIR/environment"
: "${WHOTOKEN_ENV:?环境选择文件缺少 WHOTOKEN_ENV}"
load_env_file "$CONFIG_DIR/environments/$WHOTOKEN_ENV.env"

: "${WHOTOKEN_HOST:?环境文件缺少 WHOTOKEN_HOST}"
: "${WHOTOKEN_PORT:?环境文件缺少 WHOTOKEN_PORT}"
: "${WHOTOKEN_WEB_PORT:=}"
: "${WHOTOKEN_LISTEN:="$WHOTOKEN_HOST:$WHOTOKEN_PORT"}"
: "${WHOTOKEN_CONFIG:="$ROOT_DIR/config/portals.d"}"
: "${WHOTOKEN_WEB_DIR:="$ROOT_DIR/web"}"
: "${WHOTOKEN_DB:="$ROOT_DIR/data/whotoken.db"}"

# 环境文件里写相对路径时，统一以部署包根目录为基准。
case "$WHOTOKEN_CONFIG" in /*) ;; *) WHOTOKEN_CONFIG="$ROOT_DIR/$WHOTOKEN_CONFIG" ;; esac
case "$WHOTOKEN_WEB_DIR" in /*) ;; *) WHOTOKEN_WEB_DIR="$ROOT_DIR/$WHOTOKEN_WEB_DIR" ;; esac
case "$WHOTOKEN_DB" in /*) ;; *) WHOTOKEN_DB="$ROOT_DIR/$WHOTOKEN_DB" ;; esac

export WHOTOKEN_ENV WHOTOKEN_HOST WHOTOKEN_PORT WHOTOKEN_WEB_PORT WHOTOKEN_LISTEN WHOTOKEN_CONFIG WHOTOKEN_WEB_DIR WHOTOKEN_DB

exec "$ROOT_DIR/bin/whotokend" "$@"
