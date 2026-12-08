#!/usr/bin/env bash
# lib/restart.sh — post-run kernel and fwupd reboot detection (--restart / -r).

firmware_reboot_pending() {
    command -v fwupdmgr &>/dev/null || return 1
    timeout 20s fwupdmgr get-devices --json 2>/dev/null | grep -Eq '"UpdateState" *: *[14]([^0-9]|$)'
}

maybe_auto_restart() {
    [ "$AUTO_RESTART" = "true" ] || return 0

    if [ "$DRY_RUN" = "true" ]; then
        echo -e "${YELLOW}[DRY-RUN] Would reboot now if 'dnf needs-restarting -r' or a staged fwupd firmware update requires it.${RESET}"
        return 0
    fi
    if ! command -v dnf &>/dev/null; then
        log_warn "--restart: dnf not found; cannot determine whether a reboot is required."
        return 0
    fi

    local rc=0
    if [ -n "${REBOOT_CHECK_RC:-}" ]; then
        rc="$REBOOT_CHECK_RC"
    else
        with_rpm_lock sudo dnf needs-restarting -q -r >/dev/null 2>&1 || rc=$?
    fi
    if [ "$rc" -ne 1 ] && firmware_reboot_pending; then
        log_info "--restart: Firmware update staged by fwupd; reboot required to apply it."
        rc=1
    fi
    if [ "$rc" -eq 0 ]; then
        log_ok "--restart: No reboot required."
        return 0
    elif [ "$rc" -ne 1 ]; then
        log_warn "--restart: 'dnf needs-restarting -r' failed (exit $rc); not rebooting."
        return 0
    fi

    local delay="${UPDATE_RESTART_DELAY:-30}"
    echo -e "\n${BOLD}${RED}Reboot required — restarting in ${delay}s. Press any key to cancel.${RESET}"
    if [ -r /dev/tty ] && { true </dev/tty; } 2>/dev/null; then
        if read -r -s -n 1 -t "$delay" </dev/tty; then
            log_warn "--restart: Reboot cancelled by user. Run: systemctl reboot"
            return 0
        fi
    else
        sleep "$delay"
    fi

    echo "[$(date '+%F %T')] --restart: rebooting system" >> "$LOG_FILE" 2>/dev/null || true
    systemctl reboot 2>/dev/null || sudo systemctl reboot
}
