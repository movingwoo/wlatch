#!/bin/sh
set -eu
getent group wlatch >/dev/null || groupadd --system wlatch
id -u wlatch >/dev/null 2>&1 || useradd --system --gid wlatch --no-create-home \
    --home-dir /var/lib/wlatch --shell /usr/sbin/nologin wlatch
