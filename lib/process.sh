#!/usr/bin/env bash
# lib/process.sh — process detection, ancestor protection, graceful shutdown, and app restart.

_is_process_excluded() {
    local pid="$1"
    { [ "$pid" = "$$" ] || [ "$pid" = "${PPID:-0}" ] || [ "$pid" = "${BASHPID:-$$}" ]; } && return 0
    local comm; comm=$(ps -p "$pid" -o comm= 2>/dev/null || true)
    case "$comm" in pgrep|grep|bash|sh|zsh) return 0 ;; esac
    local cmdline; cmdline=$(cat "/proc/$pid/cmdline" 2>/dev/null | tr '\0' ' ' || true)
    [[ "$cmdline" == *"telemetry_hook_bundle.js"* || "$cmdline" == *"fedora-update"* || "$cmdline" == *"/projects/update/update"* || "$cmdline" == *"/homelab-ops/update/update"* ]] && return 0
    return 1
}

_is_ancestor_process() {
    local target_pid="$1"
    local cur="$$"
    while [ -n "$cur" ] && [ "$cur" -gt 0 ] 2>/dev/null; do
        [ "$cur" = "$target_pid" ] && return 0
        cur=$(ps -o ppid= -p "$cur" 2>/dev/null | tr -d ' ' || true)
        [ -z "$cur" ] || [ "$cur" = "0" ] && break
    done
    return 1
}

get_android_studio_pids() {
    local pids; pids="$(pgrep -f 'com.intellij.idea.Main|/android-studio' 2>/dev/null || true)"
    if [ -z "$pids" ]; then
        pids="$(pgrep -x "studio.sh" 2>/dev/null || true; pgrep -x "studio64" 2>/dev/null || true; pgrep -x "studio" 2>/dev/null || true)"
    fi
    local valid_pids=()
    for pid in $pids; do
        _is_process_excluded "$pid" && continue
        local c; c=$(cat "/proc/$pid/cmdline" 2>/dev/null | tr '\0' ' ' || true)
        [[ "$c" == *"android-studio"* || "$c" == *"com.intellij.idea.Main"* || "$c" == *"studio.sh"* || "$c" == *"studio"* ]] && valid_pids+=("$pid")
    done
    echo "${valid_pids[@]}"
}

get_antigravity_desktop_pids() {
    local pids; pids="$(pgrep -x antigravity-app 2>/dev/null || true; pgrep -x antigravity 2>/dev/null || true)"
    local valid_pids=()
    for pid in $pids; do
        _is_process_excluded "$pid" && continue
        local c; c=$(cat "/proc/$pid/cmdline" 2>/dev/null | tr '\0' ' ' || true)
        [[ ("$c" == *"/opt/antigravity/antigravity"* || "$c" == *"/.local/opt/antigravity/antigravity"*) && "$c" != *"antigravity-cli"* && "$c" != *"antigravity-ide"* ]] && valid_pids+=("$pid")
    done
    echo "${valid_pids[@]}"
}

get_vscode_pids() {
    local pids; pids="$(pgrep -x code 2>/dev/null || true)"
    local valid_pids=()
    for pid in $pids; do
        _is_process_excluded "$pid" && continue
        valid_pids+=("$pid")
    done
    echo "${valid_pids[@]}"
}

get_cli_pids() {
    local name="$1"
    local pids; pids="$(pgrep -x "$name" 2>/dev/null || true)"
    local valid_pids=()
    for pid in $pids; do
        _is_process_excluded "$pid" && continue
        if [ "$name" = "herdr" ]; then
            local c; c=$(cat "/proc/$pid/cmdline" 2>/dev/null | tr '\0' ' ' || true)
            [[ "$c" == *"server"* ]] && continue
        fi
        valid_pids+=("$pid")
    done
    echo "${valid_pids[@]}"
}

get_rustdesk_session_pids() {
    local pids; pids="$(pgrep -x rustdesk 2>/dev/null || true)"
    local valid_pids=()
    for pid in $pids; do
        _is_process_excluded "$pid" && continue
        local c; c="$(tr '\0' ' ' < "/proc/$pid/cmdline" 2>/dev/null || true)"
        case "$c" in
            *"--service"*|*"--server"*|*"--tray"*|*"--check-hwcodec-config"*) continue ;;
        esac
        [ -n "$c" ] && valid_pids+=("$pid")
    done
    echo "${valid_pids[@]}"
}

get_nvbroadcast_pids() {
    local pids; pids="$(pgrep -f '^/opt/nvbroadcast/\.venv/bin/python' 2>/dev/null || true; pgrep -x nvbroadcast 2>/dev/null || true)"
    local valid_pids=()
    for pid in $pids; do
        _is_process_excluded "$pid" && continue
        valid_pids+=("$pid")
    done
    echo "${valid_pids[@]}"
}

get_openlogi_pids() {
    local pids; pids="$(pgrep -x openlogi-desktop 2>/dev/null || true)"
    local valid_pids=()
    for pid in $pids; do
        _is_process_excluded "$pid" && continue
        valid_pids+=("$pid")
    done
    echo "${valid_pids[@]}"
}

get_bambu_studio_pids() {
    local pids; pids="$(pgrep -x bambu-studio 2>/dev/null || true; pgrep -f '/Applications/BambuStudio' 2>/dev/null || true)"
    local valid_pids=()
    for pid in $pids; do
        _is_process_excluded "$pid" && continue
        valid_pids+=("$pid")
    done
    echo "${valid_pids[@]}"
}

get_hostlink_linux_pids() {
    local pids; pids="$(pgrep -x hostlink-linux 2>/dev/null || true)"
    local valid_pids=()
    for pid in $pids; do
        _is_process_excluded "$pid" && continue
        valid_pids+=("$pid")
    done
    echo "${valid_pids[@]}"
}

is_android_studio_running()      { [ -n "$(get_android_studio_pids)" ]; }
is_antigravity_desktop_running() { [ -n "$(get_antigravity_desktop_pids)" ]; }
is_vscode_running()              { [ -n "$(get_vscode_pids)" ]; }
is_rustdesk_session_running()    { [ -n "$(get_rustdesk_session_pids)" ]; }
is_nvbroadcast_running()         { [ -n "$(get_nvbroadcast_pids)" ]; }
is_openlogi_running()            { [ -n "$(get_openlogi_pids)" ]; }
is_bambu_studio_running()        { [ -n "$(get_bambu_studio_pids)" ]; }
is_hostlink_linux_running()      { [ -n "$(get_hostlink_linux_pids)" ]; }
is_cli_running()                 { [ -n "$(get_cli_pids "$1")" ]; }

safe_stop_app() {
    local app_name="$1"
    local pids_fn="$2"
    local check_fn="$3"

    local pids; pids="$($pids_fn)"
    [ -z "$pids" ] && return 0

    if [ "${DRY_RUN:-false}" = "true" ]; then
        log_info "[DRY-RUN] Would safely shut down $app_name (PIDs: $pids), apply update, and restart."
        return 0
    fi

    # Ancestor protection: ensure none of the PIDs are ancestors of this script ($$)
    for pid in $pids; do
        if _is_ancestor_process "$pid"; then
            log_warn "$app_name (PID $pid) is an ancestor of this update process; skipping shutdown to protect current session."
            return 1
        fi
    done

    log_action "Sending graceful shutdown signal (SIGTERM) to $app_name..."

    local root_pids=()
    for pid in $pids; do
        local ppid; ppid=$(ps -o ppid= -p "$pid" 2>/dev/null | tr -d ' ' || true)
        if [[ ! " $pids " =~ " $ppid " ]]; then
            root_pids+=("$pid")
        fi
    done
    [ "${#root_pids[@]}" -eq 0 ] && root_pids=($pids)

    for pid in "${root_pids[@]}"; do
        kill -TERM "$pid" 2>/dev/null || true
    done

    local waited=0
    while "$check_fn" && [ "$waited" -lt 10 ]; do
        sleep 0.5
        waited=$((waited + 1))
    done

    if "$check_fn"; then
        local remaining; remaining="$($pids_fn)"
        for pid in $remaining; do
            kill -TERM "$pid" 2>/dev/null || true
        done
        while "$check_fn" && [ "$waited" -lt 30 ]; do
            sleep 0.5
            waited=$((waited + 1))
        done
    fi

    if "$check_fn"; then
        log_warn "$app_name did not terminate cleanly within 15s; sending SIGKILL..."
        local remaining; remaining="$($pids_fn)"
        for pid in $remaining; do
            kill -9 "$pid" 2>/dev/null || true
        done
        sleep 1
    fi

    if "$check_fn"; then
        log_err "Failed to stop $app_name; skipping update."
        return 1
    fi

    log_ok "$app_name shut down safely."
    return 0
}

restart_app() {
    local app_name="$1"
    local desktop_id="$2"
    local fallback_cmd="$3"
    local check_fn="${4:-}"

    if [ "${DRY_RUN:-false}" = "true" ]; then
        log_info "[DRY-RUN] Would restart $app_name."
        return 0
    fi

    log_info "Restarting $app_name..."

    if [ -z "${DISPLAY:-}" ] && [ -z "${WAYLAND_DISPLAY:-}" ]; then
        local _xdg="${XDG_RUNTIME_DIR:-/run/user/$(id -u)}"
        if [ -d "$_xdg" ]; then
            export XDG_RUNTIME_DIR="$_xdg"
            local _env
            _env="$(systemctl --user show-environment 2>/dev/null | grep -E '^(DISPLAY|WAYLAND_DISPLAY|XAUTHORITY|DBUS_SESSION_BUS_ADDRESS|XDG_CURRENT_DESKTOP|XDG_SESSION_TYPE)=')"
            local _line
            while IFS= read -r _line; do
                [ -n "$_line" ] && export "$_line"
            done <<< "$_env"
        fi
    fi

    _wait_for_restart() {
        [ -z "$check_fn" ] && return 0
        local waited=0
        while ! "$check_fn" && [ "$waited" -lt 6 ]; do
            sleep 0.5
            waited=$((waited + 1))
        done
        "$check_fn" || return 1
        sleep 3
        "$check_fn"
    }

    if systemctl --user cat "app-${desktop_id}@autostart.service" &>/dev/null; then
        if systemctl --user start "app-${desktop_id}@autostart.service" 2>/dev/null; then
            if _wait_for_restart; then
                log_ok "$app_name restarted via systemd autostart service."
                return 0
            fi
        fi
    fi

    if [ -n "${DISPLAY:-}${WAYLAND_DISPLAY:-}" ] && command -v gtk-launch &>/dev/null; then
        if gtk-launch "$desktop_id" 2>/dev/null; then
            if _wait_for_restart; then
                log_ok "$app_name restarted via desktop launcher."
                return 0
            fi
        fi
    fi

    if [ -n "$fallback_cmd" ]; then
        nohup bash -c "$fallback_cmd" >> "${LOG_FILE:-/dev/null}" 2>&1 &
        disown 2>/dev/null || true
        if _wait_for_restart; then
            log_ok "$app_name restarted in background."
            return 0
        fi
    fi

    if [ -n "$check_fn" ] && ! "$check_fn"; then
        log_warn "$app_name launch attempted, but process did not stay running."
    else
        log_warn "Could not restart $app_name (no launcher or command available)."
    fi
    return 1
}
