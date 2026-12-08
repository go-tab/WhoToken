#!/bin/sh
set -eu

# 部署包启动入口：二进制自己读取 whotoken.conf，并把相对路径按配置文件所在目录解析。
# 需要临时覆盖时，直接在命令行前加环境变量即可（环境变量优先于配置文件）。
ROOT_DIR=$(CDPATH= cd "$(dirname "$0")" && pwd)
CONF="${WHOTOKEN_CONF:-$ROOT_DIR/whotoken.conf}"

if [ ! -f "$CONF" ]; then
  echo "配置文件不存在: $CONF" >&2
  exit 1
fi

export WHOTOKEN_CONF="$CONF"
cd "$ROOT_DIR"
exec "$ROOT_DIR/bin/whotokend" "$@"
