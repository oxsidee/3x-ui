#!/usr/bin/env bash
set -Eeuo pipefail

repo_url="${XUI_UPDATE_BASE_URL:-https://github.com/oxsidee/3x-ui}"
main_folder="${XUI_MAIN_FOLDER:-/usr/local/x-ui}"
cli_path="${XUI_CLI_PATH:-/usr/bin/x-ui}"
tag="${XUI_UPDATE_TAG:-}"
health_seconds="${XUI_UPDATE_HEALTH_SECONDS:-15}"
run_id="${XUI_UPDATE_RUN_ID:-0}"
[[ "$run_id" =~ ^[0-9]+$ ]] || run_id=0
status_file="${XUI_UPDATE_STATUS_FILE:-/etc/x-ui/update-status.json}"

work=""
stage="prepare"

write_status() {
    mkdir -p "$(dirname "$status_file")" 2> /dev/null || return 0
    printf '{"runId":"%s","state":"%s","exitCode":%s,"finishedAt":%s}\n' \
        "$run_id" "$1" "$2" "$(date +%s)" > "$status_file.tmp" 2> /dev/null || return 0
    mv -f "$status_file.tmp" "$status_file" 2> /dev/null || true
}

fail() {
    echo "x-ui update: $1" >&2
    exit 1
}

restore() {
    echo "x-ui update: restoring the previous version" >&2
    local file
    for file in "${replaced[@]}"; do
        if [[ -e "$work/backup/$file" ]]; then
            cp -pf "$work/backup/$file" "$main_folder/$file.restore"
            mv -f "$main_folder/$file.restore" "$main_folder/$file"
        else
            rm -f -- "${main_folder:?}/${file:?}"
        fi
    done
    systemctl start x-ui || true
}

finish() {
    local code=$?
    set +e
    if [[ $code -ne 0 && "$stage" == "replace" ]]; then
        restore
    fi
    if [[ -n "$work" && -d "$work" ]]; then
        rm -rf -- "${work:?}"
    fi
    if [[ $code -eq 0 ]]; then
        write_status success 0
    else
        write_status failed "$code"
    fi
}
trap finish EXIT
trap 'exit 143' TERM
trap 'exit 130' INT

case "$(uname -m)" in
    x86_64 | amd64) arch=amd64 ;;
    aarch64 | arm64) arch=arm64 ;;
    *) fail "unsupported CPU architecture $(uname -m)" ;;
esac

[[ -x "$main_folder/x-ui" ]] || fail "x-ui is not installed in $main_folder"
[[ -w "$main_folder" ]] || fail "no write access to $main_folder, run as root"

env_file="${XUI_ENV_FILE:-}"
if [[ -z "$env_file" ]]; then
    for candidate in /etc/default/x-ui /etc/conf.d/x-ui /etc/sysconfig/x-ui; do
        if [[ -r "$candidate" ]]; then
            env_file="$candidate"
            break
        fi
    done
fi
if [[ -n "$env_file" && -r "$env_file" ]]; then
    set -a
    source "$env_file"
    set +a
fi

if [[ -z "$tag" ]]; then
    latest=$(curl -fsSLI --retry 3 --connect-timeout 15 -o /dev/null -w '%{url_effective}' "$repo_url/releases/latest")
    tag="${latest##*/tag/}"
    [[ "$tag" == isc-* ]] || fail "no fork release found at $repo_url"
fi

work=$(mktemp -d "${TMPDIR:-/tmp}/x-ui-update.XXXXXX")
asset="x-ui-linux-$arch.tar.gz"
curl -fsSL --retry 3 --connect-timeout 15 -o "$work/$asset" "$repo_url/releases/download/$tag/$asset" || fail "cannot download $asset of $tag"
curl -fsSL --retry 3 --connect-timeout 15 -o "$work/$asset.sha256" "$repo_url/releases/download/$tag/$asset.sha256" || fail "cannot download the checksum of $tag"
(cd "$work" && sha256sum -c "$asset.sha256" > /dev/null 2>&1) || fail "checksum mismatch for $asset"
tar -xzf "$work/$asset" -C "$work"
new="$work/x-ui"

[[ -s "$new/x-ui" && -s "$new/bin/xray-linux-$arch" && -s "$new/x-ui.sh" ]] || fail "release archive is incomplete"
chmod +x "$new/x-ui" "$new/bin/xray-linux-$arch" "$new/x-ui.sh"
"$new/x-ui" -v > /dev/null || fail "the new panel binary does not run on this server"
"$new/bin/xray-linux-$arch" version > /dev/null || fail "the new xray binary does not run on this server"

replaced=(x-ui x-ui.sh "bin/xray-linux-$arch")
for optional in "bin/xray-speed-limit" "bin/mtg-linux-$arch"; do
    [[ -e "$new/$optional" ]] && replaced+=("$optional")
done

mkdir -p "$work/backup/bin" "$main_folder/bin"
for file in "${replaced[@]}"; do
    if [[ -e "$main_folder/$file" ]]; then
        cp -pf "$main_folder/$file" "$work/backup/$file"
    fi
done

echo "x-ui update: installing $tag"
stage="replace"
systemctl stop x-ui
pkill -f 'mtg-linux-[^ ]* run ' > /dev/null 2>&1 || true

for file in "${replaced[@]}"; do
    cp -f "$new/$file" "$main_folder/$file.new"
    mv -f "$main_folder/$file.new" "$main_folder/$file"
done
for geo in "$new"/bin/*.dat; do
    if [[ -e "$geo" && ! -e "$main_folder/bin/${geo##*/}" ]]; then
        cp -f "$geo" "$main_folder/bin/"
    fi
done

cd "$main_folder"
"$main_folder/x-ui" migrate
systemctl start x-ui

pid=""
for ((second = 0; second < health_seconds; second++)); do
    sleep 1
    systemctl is-active --quiet x-ui || fail "x-ui did not stay running"
    current=$(systemctl show -p MainPID --value x-ui)
    [[ -z "$pid" || "$pid" == "$current" ]] || fail "x-ui keeps restarting"
    pid="$current"
done

stage="done"
if ! { cp -f "$main_folder/x-ui.sh" "$cli_path.new" && chmod +x "$cli_path.new" && mv -f "$cli_path.new" "$cli_path"; }; then
    echo "x-ui update: could not refresh $cli_path" >&2
fi
echo "x-ui update: $tag installed"
