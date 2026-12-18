#!/usr/bin/env bash
# lib/apps.sh — fast downloads, tarball app swaps, git sync guard, and Go tool updater.

fast_download() {
    local url="$1"
    local dest="$2"
    if command -v aria2c &>/dev/null; then
        aria2c -x 16 -s 16 -k 1M --file-allocation=none --console-log-level=error --summary-interval=0 \
            --allow-overwrite=true -d "$(dirname "$dest")" -o "$(basename "$dest")" "$url" >> "${RECIPE_LOG_FILE:-${LOG_FILE:-/dev/null}}" 2>&1 \
            && [ -s "$dest" ] && return 0
    fi
    curl -fSL -sS -o "$dest" "$url" 2>> "${RECIPE_LOG_FILE:-${LOG_FILE:-/dev/null}}"
}

sync_tar_app() {
    local app_name="$1"
    local target_dir="$2"
    local download_url="$3"
    local latest_ver="$4"
    local current_ver="$5"
    local pids_fn="$6"
    local check_fn="$7"
    local desktop_id="$8"
    local fallback_cmd="$9"
    local launcher_fn="${10:-}"
    local priv_mode="${11:-user}"

    local sudo_cmd=""; [ "$priv_mode" = "sudo" ] && sudo_cmd="sudo"

    if "$check_fn" && [ "${FORCE_UPDATE:-false}" != "true" ]; then
        echo -e "  ${YELLOW}[SKIP] $app_name is running; skipping update (use --force to restart).${RESET}"
        [ -n "$launcher_fn" ] && "$launcher_fn"
        return 0
    fi

    if [ "${DRY_RUN:-false}" = "true" ]; then
        log_info "[DRY-RUN] Would download & stage $app_name (${current_ver:-none} -> $latest_ver) while it keeps running..."
        "$check_fn" && log_info "[DRY-RUN] Would then shut down $app_name, swap in the new build, and restart it."
        [ -n "$launcher_fn" ] && "$launcher_fn"
        return 0
    fi

    local parent_dir; parent_dir="$(dirname "$target_dir")"
    local stage_dir="$parent_dir/.$(basename "$target_dir").staging"
    local old_dir="$parent_dir/.$(basename "$target_dir").old"

    log_info "Updating $app_name (${current_ver:-none} -> $latest_ver)..."
    log_action "Downloading $app_name archive ($latest_ver)..."
    local tmp_w; tmp_w="$(mktemp -d -t "app-update-XXXXXX")"
    local archive_file="$tmp_w/app.tar.gz"
    if ! fast_download "$download_url" "$archive_file"; then
        log_warn "Failed to download $app_name archive from $download_url"
        rm -rf "$tmp_w"
        [ -n "$launcher_fn" ] && "$launcher_fn"
        return 1
    fi

    log_action "Staging $app_name $latest_ver..."
    $sudo_cmd mkdir -p "$parent_dir"
    $sudo_cmd rm -rf "$stage_dir" "$old_dir" 2>/dev/null || true
    $sudo_cmd mkdir -p "$stage_dir" && $sudo_cmd chown "$(id -u):$(id -g)" "$stage_dir"
    if ! tar -xzf "$archive_file" -C "$stage_dir"; then
        log_warn "Failed to extract $app_name archive."
        rm -rf "$tmp_w"; $sudo_cmd rm -rf "$stage_dir"
        [ -n "$launcher_fn" ] && "$launcher_fn"
        return 1
    fi
    rm -rf "$tmp_w"
    local new_build="$stage_dir"
    local entries=("$stage_dir"/*)
    [ "${#entries[@]}" -eq 1 ] && [ -d "${entries[0]}" ] && new_build="${entries[0]}"

    local was_running=false
    if "$check_fn"; then
        if [ "${FORCE_UPDATE:-false}" != "true" ]; then
            echo -e "  ${YELLOW}[SKIP] $app_name was launched during download; leaving it running.${RESET}"
            $sudo_cmd rm -rf "$stage_dir"
            [ -n "$launcher_fn" ] && "$launcher_fn"
            return 0
        elif ! safe_stop_app "$app_name" "$pids_fn" "$check_fn"; then
            $sudo_cmd rm -rf "$stage_dir"
            [ -n "$launcher_fn" ] && "$launcher_fn"
            return 1
        fi
        was_running=true
    fi

    log_action "Swapping in $app_name $latest_ver..."
    [ -e "$target_dir" ] && $sudo_cmd mv "$target_dir" "$old_dir"
    if $sudo_cmd mv "$new_build" "$target_dir"; then
        echo "$latest_ver" > "$target_dir/.version" 2>/dev/null || sudo bash -c "echo '$latest_ver' > '$target_dir/.version'"
        [ -n "$launcher_fn" ] && "$launcher_fn"
        log_ok "$app_name updated to $latest_ver."
    else
        log_warn "Failed to install $app_name; restoring previous version."
        [ -e "$old_dir" ] && $sudo_cmd mv "$old_dir" "$target_dir"
    fi
    [ "$was_running" = "true" ] && restart_app "$app_name" "$desktop_id" "$fallback_cmd" "$check_fn"
    $sudo_cmd rm -rf "$stage_dir" "$old_dir" 2>/dev/null || true
}

safe_git_repo_update() {
    local repo_path="$1"
    local repo_name; repo_name="$(basename "$repo_path")"
    [ ! -d "$repo_path" ] && { log_warn "$repo_name not found, skipping."; return 0; }
    (
        cd "$repo_path" || return 1
        git rev-parse --is-inside-work-tree >/dev/null 2>&1 || { log_warn "$repo_name is not a git repo."; return 1; }
        log_action "Inspecting $repo_name..."
        export GIT_TERMINAL_PROMPT=0 GIT_SSH_COMMAND="ssh -o BatchMode=yes -o ConnectTimeout=15"
        local dirty; dirty="$(git status --porcelain 2>/dev/null || true)"
        if [ -n "$dirty" ]; then
            echo -e "  ${YELLOW}[SKIP] Local changes in $repo_name; skipping pull to preserve local edits.${RESET}"
            return 0
        fi
        local upstream_c
        upstream_c="$(git rev-parse '@{u}' 2>/dev/null || true)"
        if [ -z "$upstream_c" ]; then
            echo -e "  ${YELLOW}[SKIP] $repo_name has no upstream tracking branch; skipping.${RESET}"
            return 0
        fi
        if [ "${DRY_RUN:-false}" = "true" ]; then
            log_info "[DRY-RUN] Would fetch & pull upstream changes into $repo_name"
            return 0
        fi
        log_action "Fetching upstream for $repo_name..."
        timeout 45s git fetch --all --prune 2>/dev/null || { log_warn "Fetch timed out for $repo_name."; return 0; }
        local local_c
        local_c="$(git rev-parse HEAD 2>/dev/null || true)"
        upstream_c="$(git rev-parse '@{u}' 2>/dev/null || true)"
        if [ -n "$local_c" ] && [ -n "$upstream_c" ] && [ "$local_c" = "$upstream_c" ]; then
            log_ok "$repo_name is already up to date."
        else
            log_info "Pulling upstream changes into $repo_name..."
            timeout 60s git pull --rebase --autostash \
                && log_ok "$repo_name synchronized." \
                || log_warn "Pull/rebase failed for $repo_name."
        fi
    ) || log_warn "Git operation failed on $repo_path"
}

self_update_preflight() {
    [ "${FEDORA_UPDATE_REEXEC:-0}" = "1" ] && return 0
    [ "${DRY_RUN:-false}" = "true" ] && return 0
    local _sk
    for _sk in "${SKIP_MODULES[@]}"; do
        [ "$_sk" = "self" ] && return 0
    done

    local repo_path="${SCRIPT_DIR:-$HOME/projects/update}"
    [ -d "$repo_path/.git" ] || return 0

    local dirty
    dirty="$(git -C "$repo_path" status --porcelain 2>/dev/null || true)"
    if [ -n "$dirty" ]; then
        echo -e "  ${YELLOW}[SKIP] Local changes in fedora-update; skipping pre-flight self-update.${RESET}"
        return 0
    fi

    local upstream_ref
    upstream_ref="$(git -C "$repo_path" rev-parse '@{u}' 2>/dev/null || true)"
    [ -z "$upstream_ref" ] && return 0

    local ssh_cmd="ssh -o BatchMode=yes -o ConnectTimeout=10"
    if ! GIT_TERMINAL_PROMPT=0 GIT_SSH_COMMAND="$ssh_cmd" timeout 20s git -C "$repo_path" fetch --quiet origin 2>/dev/null; then
        echo -e "  ${YELLOW}^ WARNING: Could not fetch origin for fedora-update (offline or unreachable); continuing with local copy.${RESET}"
        return 0
    fi

    local local_head upstream_head
    local_head="$(git -C "$repo_path" rev-parse HEAD 2>/dev/null || true)"
    upstream_head="$(git -C "$repo_path" rev-parse '@{u}' 2>/dev/null || true)"
    if [ -n "$local_head" ] && [ -n "$upstream_head" ] && [ "$local_head" = "$upstream_head" ]; then
        export FEDORA_UPDATE_PREFLIGHT_DONE=1
        return 0
    fi

    local old_short new_short
    old_short="$(git -C "$repo_path" rev-parse --short HEAD 2>/dev/null || echo '?')"
    if GIT_TERMINAL_PROMPT=0 GIT_SSH_COMMAND="$ssh_cmd" timeout 30s git -C "$repo_path" pull --rebase --autostash --quiet 2>/dev/null; then
        new_short="$(git -C "$repo_path" rev-parse --short HEAD 2>/dev/null || echo '?')"
        if [ "$old_short" != "$new_short" ]; then
            echo -e "  ${GREEN}[OK] fedora-update updated (${old_short} -> ${new_short}); restarting with latest version...${RESET}"
            export FEDORA_UPDATE_REEXEC=1
            exec "$SCRIPT_PATH" "$@"
        fi
        export FEDORA_UPDATE_PREFLIGHT_DONE=1
    else
        echo -e "  ${YELLOW}^ WARNING: Pre-flight pull failed for fedora-update; continuing with local copy.${RESET}"
    fi
}

_update_or_install_go_tool() {
    local bin_name="$1" install_path="$2"
    local bin_path="$HOME/go/bin/$bin_name"
    if [ -x "$bin_path" ]; then
        local mod_line mod_path current_ver latest_ver
        mod_line="$(go version -m "$bin_path" 2>/dev/null | grep -E "^\s*mod\s+" | head -n 1)"
        mod_path="$(echo "$mod_line" | awk '{print $2}')"
        current_ver="$(echo "$mod_line" | awk '{print $3}')"
        if [ -n "$mod_path" ]; then
            latest_ver="$(curl -s --max-time 3 "https://proxy.golang.org/$mod_path/@latest" 2>/dev/null | grep -o '"Version":"[^"]*"' | cut -d'"' -f4 || true)"
        fi
        if [ -n "$current_ver" ] && [ -n "$latest_ver" ] && [ "$current_ver" = "$latest_ver" ]; then
            log_ok "$bin_name already up to date ($current_ver)."; return 0
        fi
    fi
    if [ "${DRY_RUN:-false}" = "true" ]; then
        log_info "[DRY-RUN] Would install/update $bin_name ($install_path@latest)"
        return 0
    fi
    log_info "Installing/updating $bin_name..."
    if GOTOOLCHAIN=auto go install "$install_path@latest"; then
        log_ok "$bin_name updated."
    else
        log_warn "Failed to update $bin_name."
    fi
}
