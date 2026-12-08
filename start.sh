#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")/backend"

if [ ! -f config.yaml ]; then
  if [ -f config.example.yaml ]; then
    cp config.example.yaml config.yaml
    echo "已生成 config.yaml，请按需修改管理员密码和录像目录。"
  else
    echo "缺少 config.yaml 或 config.example.yaml。" >&2
    exit 1
  fi
fi

if [ ! -x bin/nvr-server ]; then
  echo "未找到 bin/nvr-server。请下载 Linux 发布包，或按 README 的源码运行章节自行构建。" >&2
  exit 1
fi

exec ./bin/nvr-server -config config.yaml
