#!/usr/bin/env bash
set -euo pipefail

compose_dir="${1:-$PWD}"
unit_dir="${XUI_UNIT_DIR:-/etc/systemd/system}"
image="ghcr.io/oxsidee/3x-ui"
source_label="org.opencontainers.image.source=https://github.com/oxsidee/3x-ui"

fail() {
    echo "x-ui auto update: $1" >&2
    exit 1
}

command -v systemctl > /dev/null || fail "systemd is required"
docker=$(command -v docker) || fail "docker is not installed"
cd "$compose_dir" 2> /dev/null || fail "no such folder: $compose_dir"
compose_dir=$(pwd)

config=$("$docker" compose config) || fail "no docker compose project in $compose_dir"
service=$(awk -v image="$image" '
    /^[^ ]/ { inside = ($0 == "services:"); next }
    inside && /^  [^ ]/ { name = $1; sub(/:$/, "", name); next }
    inside && /^    image: / && ($2 == image || index($2, image ":") == 1) { print name; exit }
' <<< "$config")
[[ -n "$service" ]] || fail "no service runs $image. Replace the build block of the panel with: image: $image:latest"
[[ -w "$unit_dir" ]] || fail "no write access to $unit_dir, run as root"

cat > "$unit_dir/x-ui-image-update.service" << UNIT
[Unit]
Description=Pull the newest 3x-ui image and restart the panel
Requires=docker.service
After=docker.service network-online.target
Wants=network-online.target

[Service]
Type=oneshot
WorkingDirectory=$compose_dir
ExecStart=$docker compose pull $service
ExecStart=$docker compose up -d $service
ExecStartPost=$docker image prune -f --filter label=$source_label
UNIT

cat > "$unit_dir/x-ui-image-update.timer" << UNIT
[Unit]
Description=Check for a new 3x-ui image

[Timer]
OnCalendar=*:0/30
RandomizedDelaySec=120
Persistent=true

[Install]
WantedBy=timers.target
UNIT

systemctl daemon-reload
systemctl enable --now x-ui-image-update.timer
systemctl start x-ui-image-update.service
echo "x-ui auto update: enabled for service $service in $compose_dir"
