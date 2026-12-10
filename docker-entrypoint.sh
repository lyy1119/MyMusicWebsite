#!/bin/sh
# 容器入口：以 root 启动时先修正数据目录属主，再降权到 app 运行。
#
# 背景：绑定挂载的宿主机目录（-v /srv/mmw:/data）通常属于宿主机的 root，
# 而镜像内进程不是 root，导致 SQLite 无法创建/写入 app.db。
# 这里在启动瞬间把相关目录的属主改成 app，然后 su-exec 降权，
# 既让挂载目录「开箱可用」，运行时又保持非 root。
set -eu

if [ "$(id -u)" = "0" ]; then
  # 需要覆盖的目录：显式指定的 DATA_DIR、数据库所在目录、媒体目录
  for dir in "${DATA_DIR:-}" "$(dirname "${DB_PATH:-/data/app.db}")" "${MEDIA_ROOT:-/data/media}"; do
    [ -n "$dir" ] || continue
    mkdir -p "$dir" 2>/dev/null || true
    if [ -d "$dir" ]; then
      if ! chown -R app:app "$dir" 2>/dev/null; then
        echo "warn: 无法修改 $dir 的属主；若随后报目录不可写，请在宿主机执行：chown -R $(id -u app):$(id -g app) <挂载目录>" >&2
      fi
    fi
  done
  exec su-exec app:app "$@"
fi

# 已经是非 root（例如 compose 里指定了 user:），直接运行
exec "$@"
