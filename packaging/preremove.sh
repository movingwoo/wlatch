#!/bin/sh
set -eu
# dpkg passes "remove" on uninstall. rpm passes the number of versions remaining.
case "${1:-}" in
    remove|0)
        if [ -d /run/systemd/system ]; then
            systemctl disable --now wlatch-backup.timer wlatch.service
            systemctl stop wlatch-backup.service
        fi
        ;;
esac
