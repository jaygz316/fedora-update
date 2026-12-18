#!/usr/bin/env bash
# InputActions (KWin Wayland gestures plugin + ctl + overlay)
# Runs in recipes.d/dnf/ right after DNF upgrade because kwin_gestures.so is
# compiled against KWin's strict EffectPluginFactory ABI version and breaks
# whenever DNF upgrades kwin/kwin-devel.

local _ia_installer_dir="${XDG_DATA_HOME:-$HOME/.local/share}/inputactions-installer"
local _ia_plugin_so="/usr/lib64/qt6/plugins/kwin/effects/plugins/kwin_gestures.so"
local _ia_effect_name="kwin_gestures"
local _ia_installer_url="https://raw.githubusercontent.com/InputActions/installer/refs/heads/main/install.sh"

local _ia_explicit_target=false
if [ "${FORCE_UPDATE:-false}" = "true" ] && { [ "${#SELECTED_RECIPES[@]}" -gt 0 ] || [ "${#FORCE_TARGETS[@]}" -gt 0 ]; }; then
    _ia_explicit_target=true
fi

# Skip on non-KDE / headless nodes unless explicitly targeted
if ! command -v kwin_wayland &>/dev/null; then
    skip_step "InputActions (KWin)" "KWin not installed"
    return 0
fi
if [ ! -d "$_ia_installer_dir" ] && [ ! -f "$_ia_plugin_so" ] && [ "$_ia_explicit_target" != "true" ]; then
    skip_step "InputActions (KWin)" "not installed"
    return 0
fi

step "System: Updating & enabling InputActions (KWin)"

if [ "${DRY_RUN:-false}" = "true" ]; then
    log_info "[DRY-RUN] Would check KWin ABI & InputActions upstream commits, run install.sh --ctl --kwin --overlay --latest if needed, and enable ${_ia_effect_name} in KWin."
    return 0
fi

local _ia_kwin_ver="" _ia_plugin_ver="" _ia_need_rebuild=false _ia_reason=""
_ia_kwin_ver="$(rpm -q --qf '%{VERSION}' kwin 2>/dev/null || true)"
if [ -f "$_ia_plugin_so" ]; then
    _ia_plugin_ver="$(grep -aoE 'org\.kde\.kwin\.EffectPluginFactory[0-9.]+' "$_ia_plugin_so" 2>/dev/null | head -n 1 | sed 's/org\.kde\.kwin\.EffectPluginFactory//' || true)"
fi

if [ "$_ia_explicit_target" = "true" ]; then
    _ia_need_rebuild=true
    _ia_reason="explicitly targeted force rebuild"
elif [ ! -f "$_ia_plugin_so" ]; then
    _ia_need_rebuild=true
    _ia_reason="plugin missing"
elif [ -n "$_ia_kwin_ver" ] && [ "$_ia_plugin_ver" != "$_ia_kwin_ver" ]; then
    _ia_need_rebuild=true
    _ia_reason="KWin ABI mismatch (plugin=${_ia_plugin_ver:-unknown}, kwin=${_ia_kwin_ver})"
else
    # Check upstream main commits for ctl, kwin, and overlay in parallel
    local _ia_repo _ia_repo_dir _ia_local_sha _ia_remote_sha
    local _ia_sha_dir="" _ia_pids=()
    for _ia_repo in ctl kwin overlay; do
        if [ ! -d "$_ia_installer_dir/$_ia_repo/.git" ]; then
            _ia_need_rebuild=true
            _ia_reason="missing $_ia_repo checkout"
            break
        fi
    done
    if [ "$_ia_need_rebuild" != "true" ]; then
        _ia_sha_dir="$(mktemp -d -t inputactions-sha-XXXXXX)"
        for _ia_repo in ctl kwin overlay; do
            (
                timeout 15s git -C "$_ia_installer_dir/$_ia_repo" ls-remote origin refs/heads/main 2>/dev/null \
                    | awk '{print $1}' > "$_ia_sha_dir/$_ia_repo.sha" || true
            ) &
            _ia_pids+=($!)
        done
        wait "${_ia_pids[@]}" 2>/dev/null || true
        for _ia_repo in ctl kwin overlay; do
            _ia_repo_dir="$_ia_installer_dir/$_ia_repo"
            _ia_local_sha="$(git -C "$_ia_repo_dir" rev-parse HEAD 2>/dev/null || true)"
            _ia_remote_sha="$(cat "$_ia_sha_dir/$_ia_repo.sha" 2>/dev/null || true)"
            if [ -n "$_ia_remote_sha" ] && [ "$_ia_local_sha" != "$_ia_remote_sha" ]; then
                _ia_need_rebuild=true
                _ia_reason="upstream update in $_ia_repo (${_ia_local_sha:0:7} -> ${_ia_remote_sha:0:7})"
                break
            fi
        done
        rm -rf "$_ia_sha_dir"
    fi
fi

local _ia_rebuilt=false
if [ "$_ia_need_rebuild" = "true" ]; then
    log_action "Rebuilding InputActions (${_ia_reason})..."
    local _ia_tmp_script _ia_log="${RECIPE_LOG_FILE:-${LOG_FILE:-/dev/null}}"
    _ia_tmp_script="$(mktemp -t inputactions-installer-XXXXXX.sh)"
    if curl -fsSL -o "$_ia_tmp_script" "$_ia_installer_url" 2>> "$_ia_log"; then
        chmod +x "$_ia_tmp_script"
        local _ia_env=()
        if command -v ccache &>/dev/null; then
            _ia_env=(env CMAKE_C_COMPILER_LAUNCHER=ccache CMAKE_CXX_COMPILER_LAUNCHER=ccache)
        fi
        "${_ia_env[@]}" "$_ia_tmp_script" --ctl --kwin --overlay --latest 2>&1 | tee -a "$_ia_log" | while IFS= read -r _ia_line; do
            case "$_ia_line" in
                *"Built target "*|*"-- Installing:"*|*"Install the project"*)
                    echo -e "  ${CYAN}-->${RESET} $_ia_line" ;;
                *"CMake Error"*|*"error:"*|*"fatal:"*|*"FAILED:"*)
                    echo -e "  ${RED}$_ia_line${RESET}" ;;
            esac
        done
        local _ia_rc=${PIPESTATUS[0]}
        if [ "$_ia_rc" -eq 0 ]; then
            _ia_rebuilt=true
            log_ok "InputActions built and installed for KWin ${_ia_kwin_ver:-unknown}."
        else
            log_warn "InputActions installer failed (exit ${_ia_rc}); see ${_ia_log} for details."
            rm -f "$_ia_tmp_script"
            return 0
        fi
    else
        log_warn "Failed to download InputActions installer script."
        rm -f "$_ia_tmp_script"
        return 0
    fi
    rm -f "$_ia_tmp_script"
else
    log_ok "InputActions already up to date (KWin ABI ${_ia_kwin_ver:-unknown})."
fi

# Always ensure kwin_gestures is enabled in kwinrc and loaded in live KWin
if command -v kwriteconfig6 &>/dev/null; then
    kwriteconfig6 --file kwinrc --group Plugins --key "${_ia_effect_name}Enabled" true 2>/dev/null || true
fi

# Restore session D-Bus address if invoked headless / via SSH
if [ -z "${DBUS_SESSION_BUS_ADDRESS:-}" ]; then
    local _ia_xdg="${XDG_RUNTIME_DIR:-/run/user/$(id -u)}"
    [ -S "$_ia_xdg/bus" ] && export DBUS_SESSION_BUS_ADDRESS="unix:path=$_ia_xdg/bus"
fi

local _ia_qdbus=""
for _ia_bin in qdbus-qt6 qdbus6 qdbus; do
    if command -v "$_ia_bin" &>/dev/null; then
        _ia_qdbus="$_ia_bin"
        break
    fi
done

if [ -n "$_ia_qdbus" ]; then
    local _ia_loaded=""
    if _ia_loaded="$("$_ia_qdbus" org.kde.KWin /Effects org.kde.kwin.Effects.isEffectLoaded "$_ia_effect_name" 2>/dev/null)"; then
        if [ "$_ia_rebuilt" = "true" ] && [ "$_ia_loaded" = "true" ]; then
            "$_ia_qdbus" org.kde.KWin /Effects org.kde.kwin.Effects.unloadEffect "$_ia_effect_name" >/dev/null 2>&1 || true
            _ia_loaded="false"
        fi
        if [ "$_ia_loaded" != "true" ]; then
            "$_ia_qdbus" org.kde.KWin /Effects org.kde.kwin.Effects.loadEffect "$_ia_effect_name" >/dev/null 2>&1 || true
            _ia_loaded="$("$_ia_qdbus" org.kde.KWin /Effects org.kde.kwin.Effects.isEffectLoaded "$_ia_effect_name" 2>/dev/null || echo false)"
        fi
        if [ "$_ia_loaded" = "true" ]; then
            log_ok "InputActions KWin effect (${_ia_effect_name}) enabled and active."
        else
            log_warn "InputActions enabled in kwinrc, but live KWin could not load it yet (if KWin was just upgraded to ${_ia_kwin_ver:-new version}, relogin or reboot to activate)."
        fi
    else
        log_ok "InputActions enabled in kwinrc (no active KWin session to reload)."
    fi
else
    log_ok "InputActions enabled in kwinrc (qdbus not available for live reload)."
fi
