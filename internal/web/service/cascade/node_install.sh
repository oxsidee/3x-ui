#!/usr/bin/env bash
set -Eeuo pipefail

main_folder="${XUI_MAIN_FOLDER:-/usr/local/x-ui}"
cli_path="${XUI_CLI_PATH:-/usr/bin/x-ui}"
data_folder="${XUI_DATA_FOLDER:-/etc/x-ui}"
unit_path="${XUI_UNIT_PATH:-/etc/systemd/system/x-ui.service}"
repo_url="${XUI_UPDATE_BASE_URL:-https://github.com/oxsidee/3x-ui}"
tag="${XUI_RELEASE_TAG:-}"
panel_port="${XUI_PANEL_PORT:-2053}"
open_ports="${XUI_OPEN_PORTS:-}"
address="${XUI_SERVER_ADDRESS:-}"
credentials_file="${XUI_CREDENTIALS_FILE:-/root/x-ui-panel.txt}"

work=""
cleanup() {
    if [[ -n "$work" && -d "$work" ]]; then
        rm -rf -- "${work:?}"
    fi
}
trap cleanup EXIT

say() {
    echo "node install: $1"
}

fail() {
    echo "node install: $1" >&2
    exit 1
}

result() {
    echo "CASCADE_RESULT $1=$2"
}

[[ $EUID -eq 0 ]] || fail "root access is required"
command -v systemctl > /dev/null 2>&1 || fail "systemd is required"
case "$(uname -m)" in
    x86_64 | amd64) arch=amd64 ;;
    aarch64 | arm64) arch=arm64 ;;
    *) fail "unsupported CPU architecture $(uname -m)" ;;
esac

install_packages() {
    local tool missing=0
    for tool in curl tar openssl sha256sum; do
        command -v "$tool" > /dev/null 2>&1 || missing=1
    done
    [[ $missing -eq 0 ]] && return 0
    say "installing curl, tar and openssl"
    if command -v apt-get > /dev/null 2>&1; then
        DEBIAN_FRONTEND=noninteractive apt-get update -q
        DEBIAN_FRONTEND=noninteractive apt-get install -y -q curl tar openssl ca-certificates coreutils
    elif command -v dnf > /dev/null 2>&1; then
        dnf install -y -q curl tar openssl ca-certificates coreutils
    elif command -v yum > /dev/null 2>&1; then
        yum install -y -q curl tar openssl ca-certificates coreutils
    elif command -v pacman > /dev/null 2>&1; then
        pacman -Sy --noconfirm curl tar openssl ca-certificates coreutils
    else
        fail "install curl, tar and openssl on the server first"
    fi
}

port_busy() {
    command -v ss > /dev/null 2>&1 || return 1
    [[ -n "$(ss -ltnH "sport = :$1" 2> /dev/null)" ]]
}

is_fork() {
    [[ -e "$main_folder/bin/xray-speed-limit" ]] && return 0
    "$main_folder/x-ui" -v 2> /dev/null | grep -q -- '-isc\.'
}

install_packages

fresh=0
if [[ -x "$main_folder/x-ui" ]]; then
    if ! is_fork; then
        result needsFork 1
        exit 0
    fi
    say "the panel is already installed: $("$main_folder/x-ui" -v 2> /dev/null | tail -n 1)"
else
    if command -v docker > /dev/null 2>&1 && docker ps --format '{{.Image}}' 2> /dev/null | grep -q '3x-ui'; then
        fail "a 3x-ui panel already runs in Docker on this server"
    fi
    for port in $panel_port $open_ports; do
        if port_busy "$port"; then
            fail "port $port is already used by another program"
        fi
    done
    if [[ -z "$tag" ]]; then
        latest=$(curl -fsSLI --retry 3 --connect-timeout 20 -o /dev/null -w '%{url_effective}' "$repo_url/releases/latest")
        tag="${latest##*/tag/}"
    fi
    [[ "$tag" == isc-* ]] || fail "no fork release found at $repo_url"

    work=$(mktemp -d "${TMPDIR:-/var/tmp}/x-ui-install.XXXXXX")
    asset="x-ui-linux-$arch.tar.gz"
    say "downloading $tag"
    curl -fsSL --retry 5 --retry-delay 3 --connect-timeout 20 -o "$work/$asset" "$repo_url/releases/download/$tag/$asset" || fail "cannot download $asset of $tag"
    curl -fsSL --retry 5 --retry-delay 3 --connect-timeout 20 -o "$work/$asset.sha256" "$repo_url/releases/download/$tag/$asset.sha256" || fail "cannot download the checksum of $tag"
    (cd "$work" && sha256sum -c "$asset.sha256" > /dev/null 2>&1) || fail "checksum mismatch for $asset"
    tar -xzf "$work/$asset" -C "$work"
    [[ -s "$work/x-ui/x-ui" && -s "$work/x-ui/bin/xray-linux-$arch" && -s "$work/x-ui/x-ui.sh" ]] || fail "release archive is incomplete"
    "$work/x-ui/x-ui" -v > /dev/null || fail "the panel binary does not run on this server"

    say "installing into $main_folder"
    mkdir -p "$main_folder" "$data_folder" /var/log/x-ui
    cp -a "$work/x-ui/." "$main_folder/"
    chmod +x "$main_folder/x-ui" "$main_folder/x-ui.sh" "$main_folder/bin/xray-linux-$arch"
    if [[ -e "$main_folder/bin/mtg-linux-$arch" ]]; then
        chmod +x "$main_folder/bin/mtg-linux-$arch"
    fi
    cp -f "$main_folder/x-ui.sh" "$cli_path"
    chmod +x "$cli_path"

    unit="$main_folder/x-ui.service.rhel"
    if command -v apt-get > /dev/null 2>&1; then
        unit="$main_folder/x-ui.service.debian"
    elif command -v pacman > /dev/null 2>&1; then
        unit="$main_folder/x-ui.service.arch"
    fi
    [[ -s "$unit" ]] || fail "the release has no service file"
    cp -f "$unit" "$unit_path"

    panel_user=$(openssl rand -hex 6)
    panel_pass=$(openssl rand -hex 16)
    panel_path=$(openssl rand -hex 9)
    (cd "$main_folder" && ./x-ui setting -username "$panel_user" -password "$panel_pass" -port "$panel_port" -webBasePath "$panel_path" > /dev/null)
    (cd "$main_folder" && ./x-ui migrate > /dev/null)
    fresh=1
fi

cd "$main_folder"
moved=0
if [[ $fresh -eq 0 && "${XUI_CHANGE_PORT:-}" == "1" ]]; then
    current=$(./x-ui setting -show=true | awk -F': ' '$1 == "port" { print $2 }' | tail -n 1)
    if [[ "$current" != "$panel_port" ]]; then
        if port_busy "$panel_port"; then
            fail "port $panel_port is already used by another program"
        fi
        say "changing the panel port from $current to $panel_port"
        ./x-ui setting -port "$panel_port" > /dev/null
        moved=1
    fi
fi
settings=$(./x-ui setting -show=true)
port=$(awk -F': ' '$1 == "port" { print $2 }' <<< "$settings" | tail -n 1)
base_path=$(awk -F': ' '$1 == "webBasePath" { print $2 }' <<< "$settings" | tail -n 1)
certificates=$(./x-ui setting -getCert=true)
cert=$(awk -F': ' '$1 == "cert" { print $2 }' <<< "$certificates" | tail -n 1)
key=$(awk -F': ' '$1 == "key" { print $2 }' <<< "$certificates" | tail -n 1)
[[ -n "$port" ]] || fail "cannot read the panel port"

restart=$((fresh | moved))
if [[ -z "$cert" || -z "$key" || ! -r "$cert" ]]; then
    say "issuing a self-signed certificate for the panel"
    mkdir -p "$data_folder/certs"
    cert="$data_folder/certs/panel.crt"
    key="$data_folder/certs/panel.key"
    san="DNS:$address"
    if [[ "$address" =~ ^[0-9.]+$ || "$address" == *:* ]]; then
        san="IP:$address"
    fi
    openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -sha256 -days 3650 -nodes \
        -keyout "$key" -out "$cert" -subj "/CN=x-ui" -addext "subjectAltName=$san" > /dev/null 2>&1 || fail "cannot create a certificate"
    chmod 600 "$key"
    ./x-ui cert -webCert "$cert" -webCertKey "$key" > /dev/null
    restart=1
fi

trusted=0
check="-checkhost"
if [[ "$address" =~ ^[0-9.]+$ || "$address" == *:* ]]; then
    check="-checkip"
fi
if openssl verify -untrusted "$cert" "$cert" > /dev/null 2>&1 && openssl x509 -in "$cert" -noout "$check" "$address" 2> /dev/null | grep -q 'does match'; then
    trusted=1
fi
pin=$(openssl x509 -in "$cert" -outform der | openssl dgst -sha256 -binary | openssl base64 -A)

token=$(./x-ui setting -getApiToken=true -tokenName iscreation-master -tokenScope admin | awk -F': ' '$1 == "apiToken" { print $2 }' | tail -n 1)
[[ -n "$token" ]] || fail "cannot create an API token"

for open_port in $port $open_ports; do
    if command -v ufw > /dev/null 2>&1 && ufw status 2> /dev/null | grep -q '^Status: active'; then
        ufw allow "$open_port/tcp" > /dev/null
    fi
    if command -v firewall-cmd > /dev/null 2>&1 && firewall-cmd --state > /dev/null 2>&1; then
        firewall-cmd --permanent --add-port="$open_port/tcp" > /dev/null
        firewall-cmd --add-port="$open_port/tcp" > /dev/null
    fi
done

systemctl daemon-reload
systemctl enable x-ui > /dev/null 2>&1 || true
if [[ $restart -eq 1 ]]; then
    systemctl restart x-ui
elif ! systemctl is-active --quiet x-ui; then
    systemctl start x-ui
fi
sleep 3
if ! systemctl is-active --quiet x-ui; then
    journalctl -u x-ui -n 30 --no-pager 2> /dev/null || true
    fail "x-ui does not stay running"
fi

if [[ $fresh -eq 1 ]]; then
    (
        umask 077
        printf 'url: https://%s:%s/%s/\nusername: %s\npassword: %s\n' "$address" "$port" "$panel_path" "$panel_user" "$panel_pass" > "$credentials_file"
    )
    say "panel login is saved on the server in $credentials_file"
    if grep -q '"setup-fail2ban")' "$cli_path"; then
        say "setting up fail2ban"
        "$cli_path" setup-fail2ban > /dev/null 2>&1 < /dev/null || say "fail2ban setup did not finish, IP limits stay off"
    fi
fi

result fresh "$fresh"
result port "$port"
result basePath "$base_path"
result token "$token"
result trusted "$trusted"
result pin "$pin"
result version "$(./x-ui -v 2> /dev/null | tail -n 1)"
