#!/usr/bin/env bash
set -Eeuo pipefail

main_folder="${XUI_MAIN_FOLDER:-/usr/local/x-ui}"
cli_path="${XUI_CLI_PATH:-/usr/bin/x-ui}"
data_folder="${XUI_DATA_FOLDER:-/etc/x-ui}"
unit_path="${XUI_UNIT_PATH:-/etc/systemd/system/x-ui.service}"

[[ $EUID -eq 0 ]] || { echo "node uninstall: root access is required" >&2; exit 1; }

systemctl disable --now x-ui > /dev/null 2>&1 || true
rm -f -- "${unit_path:?}"
rm -rf -- "${unit_path:?}.d"
systemctl daemon-reload || true
rm -rf -- "${main_folder:?}"
rm -f -- "${cli_path:?}"
if [[ -d "$data_folder" ]]; then
    backup="$data_folder.removed-$(date +%Y%m%d-%H%M%S)"
    mv -- "$data_folder" "$backup"
    echo "node uninstall: panel data is kept in $backup"
fi
echo "node uninstall: done"
