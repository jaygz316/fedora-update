#!/usr/bin/env bash
# Hostlink: native Linux GTK4 desktop client (hostlink-linux) and server daemon (hostlink.service).
# Updates only where ~/projects/hostlink and at least one component are already installed.

local repo_dir="$HOME/projects/hostlink"
local client_bin="$HOME/.local/bin/hostlink-linux"
local service_file="$HOME/.config/systemd/user/hostlink.service"

local has_client=false
local has_server=false
if [ -x "$client_bin" ] || command -v hostlink-linux &>/dev/null; then
    has_client=true
fi
if [ -f "$service_file" ] || systemctl --user cat hostlink.service &>/dev/null 2>&1; then
    has_server=true
fi

if [ ! -d "$repo_dir/.git" ]; then
    skip_step "Hostlink" "repo not present"
    return 0
fi
if [ "$has_client" != "true" ] && [ "$has_server" != "true" ]; then
    skip_step "Hostlink" "not installed"
    return 0
fi

step "Core: Hostlink (Remote Desktop Client & Server)"

local components=()
[ "$has_client" = "true" ] && components+=("hostlink-linux")
[ "$has_server" = "true" ] && components+=("hostlink.service")

if [ "${DRY_RUN:-false}" = "true" ]; then
    log_info "[DRY-RUN] Would sync ~/projects/hostlink and rebuild installed components (${components[*]}) if commits changed."
    return 0
fi

if ! command -v go &>/dev/null; then
    log_warn "Go compiler not found; skipping Hostlink build."
    return 0
fi

local target_log="${RECIPE_LOG_FILE:-${LOG_FILE:-/dev/null}}"
local state_dir="${XDG_STATE_HOME:-$HOME/.local/state}/fedora-update"
mkdir -p "$state_dir"

local explicit_target=false
if [ "${FORCE_UPDATE:-false}" = "true" ] && { [ "${#SELECTED_RECIPES[@]}" -gt 0 ] || [ "${#FORCE_TARGETS[@]}" -gt 0 ]; }; then
    explicit_target=true
fi

# Pull latest commits cleanly under a shared per-repo lock (coordinates with git/02-projects-sync.sh)
log_action "Syncing ~/projects/hostlink..."
local lock_file="${XDG_RUNTIME_DIR:-/tmp}/fedora-update-git-hostlink.lock"
(
    if command -v flock &>/dev/null; then
        exec 9>"$lock_file"
        flock -w 60 9 || exit 0
    fi
    dirty="$(git -C "$repo_dir" status --porcelain 2>/dev/null || true)"
    if [ -n "$dirty" ] || [ -d "$repo_dir/.git/rebase-merge" ] || [ -d "$repo_dir/.git/rebase-apply" ] || [ -f "$repo_dir/.git/MERGE_HEAD" ]; then
        exit 0
    fi
    upstream_ref="$(git -C "$repo_dir" rev-parse '@{u}' 2>/dev/null || true)"
    [ -z "$upstream_ref" ] && exit 0
    ssh_cmd="ssh -o BatchMode=yes -o ConnectTimeout=10"
    GIT_TERMINAL_PROMPT=0 GIT_SSH_COMMAND="$ssh_cmd" timeout 30s git -C "$repo_dir" fetch --quiet >> "$target_log" 2>&1 || exit 0
    ahead=0; behind=0
    read -r ahead behind < <(git -C "$repo_dir" rev-list --left-right --count HEAD...@{u} 2>/dev/null || echo "0 0")
    if [ "${behind:-0}" -gt 0 ] && [ "${ahead:-0}" -eq 0 ]; then
        GIT_TERMINAL_PROMPT=0 GIT_SSH_COMMAND="$ssh_cmd" timeout 45s git -C "$repo_dir" pull --ff-only --quiet >> "$target_log" 2>&1 || true
    fi
)

# 1. Native Linux GTK4 client (clients/linux -> ~/.local/bin/hostlink-linux)
if [ "$has_client" = "true" ] && [ -d "$repo_dir/clients/linux" ]; then
    local client_stamp="$state_dir/hostlink-linux.sha"
    local client_sha prev_client_sha=""
    client_sha="$(git -C "$repo_dir" rev-list -1 HEAD -- clients/linux 2>/dev/null || true)"
    [ -f "$client_stamp" ] && prev_client_sha="$(tr -d '[:space:]' < "$client_stamp" 2>/dev/null || true)"

    if [ "$explicit_target" != "true" ] && [ -x "$client_bin" ] && [ -n "$client_sha" ] && [ "$prev_client_sha" = "$client_sha" ]; then
        log_ok "Hostlink Linux client up to date (${client_sha:0:7})."
    elif is_hostlink_linux_running && [ "${FORCE_UPDATE:-false}" != "true" ]; then
        echo -e "  ${YELLOW}[SKIP] Hostlink Linux client is running; update (${prev_client_sha:0:7} -> ${client_sha:0:7}) is available (use --force to update).${RESET}"
    elif ! pkg-config --exists gtk4 libadwaita-1 cairo dav1d 2>/dev/null; then
        log_warn "Missing GTK4/libadwaita/cairo/dav1d devel headers for hostlink-linux (install gtk4-devel libadwaita-devel cairo-devel libdav1d-devel); skipping client build."
    else
        log_action "Building Hostlink Linux client (${prev_client_sha:+${prev_client_sha:0:7} -> }${client_sha:0:7})..."
        if make -C "$repo_dir/clients/linux" build >> "$target_log" 2>&1; then
            local client_was_running=false
            local client_can_swap=true
            if is_hostlink_linux_running; then
                if [ "${FORCE_UPDATE:-false}" != "true" ]; then
                    echo -e "  ${YELLOW}[SKIP] Hostlink Linux client was launched during build; leaving it running.${RESET}"
                    client_can_swap=false
                elif safe_stop_app "Hostlink" get_hostlink_linux_pids is_hostlink_linux_running; then
                    client_was_running=true
                else
                    client_can_swap=false
                fi
            fi

            if [ "$client_can_swap" = "true" ]; then
                log_action "Installing Hostlink Linux client..."
                if make -C "$repo_dir/clients/linux" install-desktop >> "$target_log" 2>&1; then
                    [ -n "$client_sha" ] && printf '%s\n' "$client_sha" > "$client_stamp"
                    log_ok "Hostlink Linux client updated to ${client_sha:0:7}."
                else
                    log_warn "Failed to install Hostlink Linux client; see ${target_log} for details."
                fi
                if [ "$client_was_running" = "true" ]; then
                    restart_app "Hostlink" "hostlink-linux" "hostlink-linux" is_hostlink_linux_running
                fi
            fi
        else
            log_warn "Failed to build Hostlink Linux client; see ${target_log} for details."
        fi
    fi
fi

# 2. Server daemon (bin/hostlink + systemd --user hostlink.service)
if [ "$has_server" = "true" ]; then
    local server_stamp="$state_dir/hostlink-server.sha"
    local server_sha prev_server_sha=""
    server_sha="$(git -C "$repo_dir" rev-list -1 HEAD -- cmd internal web go.mod go.sum Makefile deploy 2>/dev/null || true)"
    [ -f "$server_stamp" ] && prev_server_sha="$(tr -d '[:space:]' < "$server_stamp" 2>/dev/null || true)"

    local unit_changed=false
    if [ -f "$repo_dir/deploy/hostlink.service" ] && [ -f "$service_file" ]; then
        cmp -s "$repo_dir/deploy/hostlink.service" "$service_file" || unit_changed=true
    fi

    if [ "$explicit_target" != "true" ] && [ -x "$repo_dir/bin/hostlink" ] && [ -n "$server_sha" ] && [ "$prev_server_sha" = "$server_sha" ] && [ "$unit_changed" = "false" ]; then
        log_ok "Hostlink server up to date (${server_sha:0:7})."
    else
        log_action "Building Hostlink server (${prev_server_sha:+${prev_server_sha:0:7} -> }${server_sha:0:7})..."
        if (cd "$repo_dir" && mkdir -p bin && go build -ldflags="-s -w" -o bin/hostlink.new ./cmd/hostlink) >> "$target_log" 2>&1; then
            mv -f "$repo_dir/bin/hostlink.new" "$repo_dir/bin/hostlink"
            if [ -f "$repo_dir/deploy/hostlink.service" ] && { [ ! -f "$service_file" ] || ! cmp -s "$repo_dir/deploy/hostlink.service" "$service_file"; }; then
                mkdir -p "$(dirname "$service_file")"
                cp "$repo_dir/deploy/hostlink.service" "$service_file"
                systemctl --user daemon-reload >> "$target_log" 2>&1 || true
            fi
            if systemctl --user is-active --quiet hostlink.service 2>/dev/null; then
                log_action "Restarting hostlink.service (Xvnc sessions stay alive)..."
                systemctl --user restart hostlink.service >> "$target_log" 2>&1 || log_warn "Failed to restart hostlink.service."
            fi
            [ -n "$server_sha" ] && printf '%s\n' "$server_sha" > "$server_stamp"
            log_ok "Hostlink server updated to ${server_sha:0:7}."
        else
            rm -f "$repo_dir/bin/hostlink.new"
            log_warn "Failed to build Hostlink server; see ${target_log} for details."
        fi
    fi
fi
