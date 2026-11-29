#!/bin/sh

main="${XUI_MAIN_FOLDER:-/app}"
data="${XUI_DB_FOLDER:-/etc/x-ui}"
store="$data/release"
status_file="$data/update-status.json"
cli_path="${XUI_CLI_PATH:-/usr/bin/x-ui}"
health_seconds="${XUI_UPDATE_HEALTH_SECONDS:-20}"
export XUI_DOCKER_UPDATER=1

child=""
stopping=0
backup=""

log() {
    echo "x-ui update: $1" >&2
}

newer() {
    awk -v a="$1" -v b="$2" '
        function key(version, parts, i, out) {
            sub(/-isc\./, ".", version)
            split(version, parts, ".")
            for (i = 1; i <= 4; i++) out = out sprintf("%010d", parts[i])
            return out
        }
        BEGIN { exit !(key(a) "" > key(b) "") }'
}

write_status() {
    printf '{"runId":"%s","state":"%s","exitCode":%s,"finishedAt":%s}\n' \
        "$1" "$2" "$3" "$(date +%s)" > "$status_file.tmp" && mv -f "$status_file.tmp" "$status_file"
}

release_files() {
    (cd "$1" && find . -type f ! -name VERSION ! -name RUN_ID | sed 's|^\./||')
}

install_files() {
    for file in $(release_files "$1"); do
        mkdir -p "$(dirname "$main/$file")" &&
            cp -f "$1/$file" "$main/$file.new" &&
            chmod +x "$main/$file.new" &&
            mv -f "$main/$file.new" "$main/$file" || return 1
    done
    if [ -f "$1/x-ui.sh" ]; then
        cp -f "$1/x-ui.sh" "$cli_path" && chmod +x "$cli_path" || log "could not refresh $cli_path"
    fi
}

back_up() {
    backup=$(mktemp -d) || return 1
    for file in $(release_files "$1"); do
        if [ -f "$main/$file" ]; then
            mkdir -p "$(dirname "$backup/$file")" && cp -p "$main/$file" "$backup/$file" || return 1
        fi
    done
}

restore() {
    for file in $(release_files "$1"); do
        if [ -f "$backup/$file" ]; then
            cp -pf "$backup/$file" "$main/$file.new" && mv -f "$main/$file.new" "$main/$file"
        else
            rm -f -- "${main:?}/${file:?}"
        fi
    done
    if [ -f "$backup/x-ui.sh" ]; then
        cp -f "$backup/x-ui.sh" "$cli_path" || log "could not refresh $cli_path"
    fi
}

drop() {
    if [ -n "$1" ] && [ -d "$1" ]; then
        rm -rf -- "${1:?}"
    fi
}

forward() {
    if [ -n "$child" ]; then
        kill -"$1" "$child" 2> /dev/null
    fi
}

trap 'stopping=1; forward TERM' TERM INT
trap 'forward HUP' HUP
trap 'forward USR1' USR1

if [ -f "$store/current/VERSION" ]; then
    kept=$(cat "$store/current/VERSION")
    installed=$("$main/x-ui" -v 2> /dev/null | tr -d '[:space:]')
    if newer "$kept" "$installed"; then
        log "applying $kept over the image"
        install_files "$store/current" || log "could not apply $kept"
    elif newer "$installed" "$kept"; then
        drop "$store/current"
    fi
fi

while :; do
    trial=""
    if [ -f "$store/pending/VERSION" ]; then
        trial=$(cat "$store/pending/VERSION")
        run_id=$(cat "$store/pending/RUN_ID" 2> /dev/null || echo 0)
        log "installing $trial"
        installed_all=0
        if back_up "$store/pending"; then
            if install_files "$store/pending"; then
                installed_all=1
            else
                restore "$store/pending"
            fi
        fi
        if [ "$installed_all" -eq 0 ]; then
            log "could not install $trial"
            drop "$store/pending"
            drop "$backup"
            write_status "$run_id" failed 1
            trial=""
        fi
    fi

    "$main/x-ui" &
    child=$!

    if [ -n "$trial" ]; then
        second=0
        while [ "$second" -lt "$health_seconds" ] && [ "$stopping" -eq 0 ] && kill -0 "$child" 2> /dev/null; do
            sleep 1
            second=$((second + 1))
        done
        if [ "$stopping" -eq 1 ]; then
            restore "$store/pending"
            drop "$backup"
        elif kill -0 "$child" 2> /dev/null; then
            drop "$store/current"
            mv "$store/pending" "$store/current"
            drop "$backup"
            write_status "$run_id" success 0
            log "$trial installed"
        else
            wait "$child"
            log "$trial did not stay running, restoring the previous version"
            restore "$store/pending"
            drop "$store/pending"
            drop "$backup"
            write_status "$run_id" failed 1
            continue
        fi
    fi

    while :; do
        wait "$child"
        code=$?
        kill -0 "$child" 2> /dev/null || break
    done

    if [ "$stopping" -eq 0 ] && [ -f "$store/pending/VERSION" ]; then
        continue
    fi
    exit "$code"
done
