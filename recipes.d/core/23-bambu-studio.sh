#!/usr/bin/env bash
local app_path="$HOME/Applications/BambuStudio"
local desktop_file="$HOME/.local/share/applications/BambuStudio.desktop"
local appmgr_db="$HOME/.local/share/app-manager/installations.json"

if [ ! -x "$app_path" ] && ! command -v bambustudio &>/dev/null; then
    skip_step "Bambu Studio" "not installed"
    return 0
fi

step "Core: Bambu Studio (Beta/Latest AppImage)"
log_action "Checking Bambu Studio version (including prereleases)..."

local current_ver=""
local current_src=""
if [ -f "$desktop_file" ]; then
    current_ver="$(grep -m1 '^X-AppImage-Version=' "$desktop_file" 2>/dev/null | cut -d= -f2- | tr -d '\r' || true)"
fi
if [ -f "$appmgr_db" ]; then
    local db_info
    db_info="$(python3 -c '
import json, sys
try:
    data = json.load(open(sys.argv[1]))
    for item in data.get("installations", []):
        if item.get("name") == "BambuStudio":
            print(item.get("version", ""), item.get("source_path", ""), sep="|")
            break
except Exception:
    pass
' "$appmgr_db" 2>/dev/null || true)"
    [ -z "$current_ver" ] && current_ver="${db_info%%|*}"
    current_src="${db_info#*|}"
fi

local releases_json=""
if command -v gh &>/dev/null; then
    releases_json="$(env -u FORCE_COLOR -u CLICOLOR_FORCE NO_COLOR=1 gh api 'repos/bambulab/BambuStudio/releases?per_page=10' 2>/dev/null || true)"
fi
if [ -z "$releases_json" ]; then
    releases_json="$(curl -fsSL --max-time 10 'https://api.github.com/repos/bambulab/BambuStudio/releases?per_page=10' 2>/dev/null || true)"
fi

if [ -z "$releases_json" ]; then
    log_warn "Unable to query Bambu Studio releases from GitHub; continuing..."
    return 0
fi

local release_info
release_info="$(python3 -c '
import json, re, sys
try:
    releases = json.loads(sys.stdin.read())
except Exception:
    sys.exit(0)
if not isinstance(releases, list):
    sys.exit(0)
for rel in releases:
    if rel.get("draft"):
        continue
    assets = rel.get("assets", [])
    fedora = None
    ubu24 = None
    for a in assets:
        name = a.get("name", "")
        url = a.get("browser_download_url", "")
        if not name.lower().endswith(".appimage") or not url:
            continue
        low = name.lower()
        if "fedora" in low and fedora is None:
            fedora = (name, url)
        elif re.search(r"(ubuntu|ubu)24", low) and ubu24 is None:
            ubu24 = (name, url)
    chosen = fedora or ubu24
    if chosen:
        tag = rel.get("tag_name", "")
        pre = "beta" if rel.get("prerelease") else "stable"
        print(f"{tag}|{pre}|{chosen[0]}|{chosen[1]}")
        break
' <<< "$releases_json" 2>/dev/null || true)"

if [ -z "$release_info" ]; then
    log_warn "No compatible Fedora/Ubuntu 24.04 AppImage found in recent Bambu Studio releases; continuing..."
    return 0
fi

local latest_tag latest_channel asset_name asset_url
IFS='|' read -r latest_tag latest_channel asset_name asset_url <<< "$release_info"
local latest_ver="${latest_tag#v}"

local needs_variant_fix="false"
if [[ "${current_src,,}" == *ubuntu22* || "${current_src,,}" == *ubu22* ]]; then
    needs_variant_fix="true"
fi

if [ -n "$current_ver" ] && [ "$current_ver" = "$latest_ver" ] && [ "$needs_variant_fix" = "false" ]; then
    log_ok "Bambu Studio up to date ($current_ver, $latest_channel)."
    return 0
fi

local update_desc="${current_ver:-none} -> ${latest_ver} (${latest_channel})"
[ "$needs_variant_fix" = "true" ] && update_desc="${current_ver:-none} [ubuntu22] -> ${latest_ver} (${asset_name})"

if is_bambu_studio_running && [ "${FORCE_UPDATE:-false}" != "true" ]; then
    echo -e "  ${YELLOW}[SKIP] Bambu Studio is running; update ($update_desc) is available (use --force to update).${RESET}"
    return 0
fi

if [ "${DRY_RUN:-false}" = "true" ]; then
    log_info "[DRY-RUN] Would download ${asset_name} and install Bambu Studio (${update_desc})..."
    return 0
fi

log_info "Updating Bambu Studio (${update_desc})..."
log_action "Downloading ${asset_name}..."
local tmp_dir; tmp_dir="$(mktemp -d -t "bambu-studio-update-XXXXXX")"
local appimage_file="$tmp_dir/$asset_name"

if ! fast_download "$asset_url" "$appimage_file"; then
    log_warn "Failed to download Bambu Studio AppImage from $asset_url; continuing..."
    rm -rf "$tmp_dir"
    return 1
fi
chmod +x "$appimage_file"

local was_running="false"
if is_bambu_studio_running; then
    was_running="true"
    if ! safe_stop_app "Bambu Studio" get_bambu_studio_pids is_bambu_studio_running; then
        rm -rf "$tmp_dir"
        return 0
    fi
fi

local app_mgr=""
if command -v app-manager &>/dev/null; then
    app_mgr="$(command -v app-manager)"
elif [ -x "$HOME/.local/bin/app-manager" ]; then
    app_mgr="$HOME/.local/bin/app-manager"
elif [ -x "$HOME/Applications/AppManager" ]; then
    app_mgr="$HOME/Applications/AppManager"
fi

local installed_ok="false"
if [ -n "$app_mgr" ]; then
    log_action "Installing via AppManager..."
    if "$app_mgr" install "$appimage_file" >> "$LOG_FILE" 2>&1; then
        installed_ok="true"
        # Keep AppManager auto-updates disabled for BambuStudio so it never reverts to ubuntu22.04
        if [ -f "$appmgr_db" ]; then
            python3 -c '
import json, pathlib, sys
p = pathlib.Path(sys.argv[1])
data = json.loads(p.read_text())
for item in data.get("installations", []):
    if item.get("name") == "BambuStudio":
        item["updates_enabled"] = False
        item["original_update_link"] = ""
p.write_text(json.dumps(data, indent=2))
' "$appmgr_db" 2>/dev/null || true
        fi
        [ -f "$desktop_file" ] && sed -i '/^X-AppImage-UpdateURL=/d' "$desktop_file" 2>/dev/null || true
    else
        log_warn "AppManager install returned non-zero; falling back to direct AppImage swap..."
    fi
fi

if [ "$installed_ok" != "true" ]; then
    mv -f "$appimage_file" "$app_path"
    chmod +x "$app_path"
    if [ -f "$desktop_file" ]; then
        if grep -q '^X-AppImage-Version=' "$desktop_file"; then
            sed -i "s/^X-AppImage-Version=.*/X-AppImage-Version=${latest_ver}/" "$desktop_file"
        else
            echo "X-AppImage-Version=${latest_ver}" >> "$desktop_file"
        fi
    fi
fi

rm -rf "$tmp_dir"
log_ok "Bambu Studio updated to ${latest_ver} (${latest_channel})."

if [ "$was_running" = "true" ]; then
    restart_app "Bambu Studio" "BambuStudio" "$app_path" is_bambu_studio_running || true
fi
