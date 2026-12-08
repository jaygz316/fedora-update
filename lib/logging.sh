#!/usr/bin/env bash
# lib/logging.sh — colors, step counters, RPM lock, log init, TTY guard, passwordless sudo.

BOLD="\033[1m"; GREEN="\033[0;32m"; YELLOW="\033[0;33m"
RED="\033[0;31m"; CYAN="\033[0;36m"; MAGENTA="\033[0;35m"; RESET="\033[0m"

STEP_COUNT=0; TOTAL_STEPS=0; _SUDO_KEEPALIVE_PID=""; _STEP_START_TIME=0

format_duration() {
    local s="$1"
    if [ "$s" -ge 60 ]; then
        echo "$((s / 60))m $((s % 60))s"
    else
        echo "${s}s"
    fi
}

step() {
    STEP_COUNT=$((STEP_COUNT + 1))
    _STEP_START_TIME=$(date +%s)
    [ "$TOTAL_STEPS" -gt 0 ] \
        && echo -e "\n${BOLD}${GREEN}[+] [${STEP_COUNT}/${TOTAL_STEPS}] $1...${RESET}" \
        || echo -e "\n${BOLD}${GREEN}[+] [${STEP_COUNT}] $1...${RESET}"
}

skip_step() {
    STEP_COUNT=$((STEP_COUNT + 1))
    local title="$1" reason="${2:-not found}"
    [ "$TOTAL_STEPS" -gt 0 ] \
        && echo -e "\n${YELLOW}[-] [${STEP_COUNT}/${TOTAL_STEPS}] ${title} (${reason}, skipping)${RESET}" \
        || echo -e "\n${YELLOW}[-] [${STEP_COUNT}] ${title} (${reason}, skipping)${RESET}"
}

log_substep()  { echo -e "  ${BOLD}${CYAN}--> [$1/$2]${RESET} $3"; }
log_action()   { echo -e "  ${CYAN}... $1${RESET}"; }
log_info()     { echo -e "  ${BOLD}[*] $1${RESET}"; }
log_ok()       {
    if [ "$_STEP_START_TIME" -gt 0 ]; then
        local elapsed=$(( $(date +%s) - _STEP_START_TIME ))
        if [ "$elapsed" -ge 3 ]; then
            echo -e "  ${GREEN}[OK] $1 ${CYAN}(took $(format_duration "$elapsed"))${RESET}"
            _STEP_START_TIME=0
            return
        fi
    fi
    echo -e "  ${GREEN}[OK] $1${RESET}"
    _STEP_START_TIME=0
}
log_warn()     { echo -e "  ${YELLOW}^ WARNING: $1${RESET}"; }
log_err()      { echo -e "  ${RED}^ ERROR: $1${RESET}"; }
log_bootstrap(){ echo -e "  ${BOLD}${MAGENTA}--> [BOOTSTRAP] $1${RESET}"; }

run_or_dry() {
    if [ "${DRY_RUN:-false}" = "true" ]; then
        echo -e "  ${MAGENTA}[DRY-RUN] Would run: $*${RESET}"; return 0
    fi
    if [ "${1:-}" = "sudo" ] && { [ "${2:-}" = "dnf" ] || [ "${2:-}" = "rpm" ]; }; then
        with_rpm_lock "$@"
    else
        "$@"
    fi
}

run_silent_log() {
    if [ "${DRY_RUN:-false}" = "true" ]; then
        echo -e "  ${MAGENTA}[DRY-RUN] Would run: $*${RESET}"; return 0
    fi
    local target_log="${RECIPE_LOG_FILE:-$LOG_FILE}"
    if [ "${1:-}" = "sudo" ] && { [ "${2:-}" = "dnf" ] || [ "${2:-}" = "rpm" ]; }; then
        with_rpm_lock "$@" >> "$target_log" 2>&1
    else
        "$@" >> "$target_log" 2>&1
    fi
}

RPM_LOCK_FILE="/tmp/fedora-update-rpm-${UID:-$(id -u)}.lock"
RPM_LOCK_TIMEOUT="${UPDATE_RPM_LOCK_TIMEOUT:-1800}"
_RPM_LOCK_FD=""

with_rpm_lock() {
    # Already held by this (sub)shell via rpm_lock_acquire: flocking again would self-deadlock
    if [ -n "$_RPM_LOCK_FD" ] || ! command -v flock &>/dev/null; then
        "$@"
    else
        flock -w "$RPM_LOCK_TIMEOUT" "$RPM_LOCK_FILE" "$@"
    fi
}

# Hold the RPM lock across several commands (stop app -> install -> release), so a running
# app is only closed once the RPM database is free (e.g. after a concurrent dnf upgrade).
# Release BEFORE relaunching anything: a child inherits the fd and would hold the lock.
rpm_lock_acquire() {
    [ -n "$_RPM_LOCK_FD" ] && return 0
    command -v flock &>/dev/null || return 0
    exec {_RPM_LOCK_FD}>>"$RPM_LOCK_FILE" || { _RPM_LOCK_FD=""; return 1; }
    if ! flock -w "$RPM_LOCK_TIMEOUT" "$_RPM_LOCK_FD"; then
        exec {_RPM_LOCK_FD}>&-; _RPM_LOCK_FD=""
        return 1
    fi
}

rpm_lock_release() {
    [ -z "$_RPM_LOCK_FD" ] && return 0
    flock -u "$_RPM_LOCK_FD" 2>/dev/null || true
    exec {_RPM_LOCK_FD}>&-
    _RPM_LOCK_FD=""
}

init_logging() {
    local log_dir="${XDG_STATE_HOME:-$HOME/.local/state}/update"
    mkdir -p "$log_dir"
    LOG_FILE="$log_dir/update_$(date +%Y%m%d_%H%M%S).log"
    LAST_LOG_FILE="$log_dir/last-update.log"
    : > "$LOG_FILE"
    ln -sfn "$LOG_FILE" "$LAST_LOG_FILE" 2>/dev/null || : > "$LAST_LOG_FILE"
    find "$log_dir" -name "update_*.log" -type f 2>/dev/null | sort -r | tail -n +11 | xargs -r rm -f
    exec 3>&1
    exec > >(tee -a "$LOG_FILE") 2>&1
}

# A tool in a parallel job can leave the terminal in raw mode (-opost -icanon -echo),
# turning piped progress output into a staircase. Snapshot at startup and restore on drift.
_TTY_STATE=""
tty_snapshot() {
    [ -t 0 ] && _TTY_STATE="$(stty -g 2>/dev/null)" || true
}
tty_restore() {
    [ -n "$_TTY_STATE" ] || return 0
    { [ "$(stty -g 2>/dev/null)" = "$_TTY_STATE" ] || stty "$_TTY_STATE" 2>/dev/null; } </dev/tty 2>/dev/null || true
}
_on_exit() {
    tty_restore
    [ -n "${_SUDO_KEEPALIVE_PID:-}" ] && kill -9 "$_SUDO_KEEPALIVE_PID" $(pgrep -P "$_SUDO_KEEPALIVE_PID" 2>/dev/null || true) 2>/dev/null || true
}

ensure_passwordless_sudo() {
    ! command -v sudo &>/dev/null && { log_warn "'sudo' not found."; return 0; }
    local sudoers_file="/etc/sudoers.d/$USER"
    local polkit_rule="/etc/polkit-1/rules.d/49-nopasswd-fedora-update.rules"

    _write_polkit_rule() {
        [ -d "/etc/polkit-1/rules.d" ] && [ ! -f "$polkit_rule" ] || return 0
        sudo tee "$polkit_rule" >/dev/null <<EOF
polkit.addRule(function(action, subject) {
    if (subject.user == "$USER" || subject.isInGroup("wheel")) {
        return polkit.Result.YES;
    }
});
EOF
        sudo chmod 0644 "$polkit_rule" 2>/dev/null || true
    }

    if sudo -n true 2>/dev/null; then
        _write_polkit_rule
        log_ok "Passwordless sudo & Polkit verified."
    else
        echo -e "\n${BOLD}${CYAN}------------------------------------------------------------${RESET}"
        echo -e "${CYAN}  Configuring passwordless sudo for 1-click runs...${RESET}"
        echo -e "${BOLD}${CYAN}------------------------------------------------------------${RESET}"
        if [ -t 0 ] || [ -e /dev/tty ]; then
            if sudo -v; then
                echo "$USER ALL=(ALL:ALL) NOPASSWD: ALL" | sudo tee "$sudoers_file" >/dev/null
                sudo chmod 0440 "$sudoers_file"; sudo chown root:root "$sudoers_file" 2>/dev/null || true
                _write_polkit_rule
                sudo -n true 2>/dev/null \
                    && log_ok "Passwordless sudo configured for $USER." \
                    || log_warn "Configured rules but validation returned non-zero."
            else
                log_warn "Authentication failed. Privileged operations may prompt."
            fi
        else
            log_warn "Non-interactive session. Run 'update' in a terminal once to finish setup."
        fi
    fi

    if sudo -n true 2>/dev/null; then
        while true; do sudo -n true; sleep 60; kill -0 "$$" 2>/dev/null || exit; done </dev/null >/dev/null 2>&1 &
        _SUDO_KEEPALIVE_PID=$!
    fi
}
