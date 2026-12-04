#!/bin/sh
set -eu

ROOT_DIR=$(CDPATH= cd "$(dirname "$0")" && pwd)

if [ -z "${WHOTOKEN_TOKEN:-}" ]; then
  echo "WHOTOKEN_TOKEN 未设置：请显式指定服务 token，例如 WHOTOKEN_TOKEN=change-me ./start.sh" >&2
  exit 1
fi

WHOTOKEN_LISTEN=${WHOTOKEN_LISTEN:-127.0.0.1:19080}
WHOTOKEN_CONFIG="$ROOT_DIR/config/portals.d"
WHOTOKEN_WEB_DIR="$ROOT_DIR/web"
export WHOTOKEN_TOKEN WHOTOKEN_LISTEN WHOTOKEN_CONFIG WHOTOKEN_WEB_DIR

exec "$ROOT_DIR/bin/whotokend" "$@"
