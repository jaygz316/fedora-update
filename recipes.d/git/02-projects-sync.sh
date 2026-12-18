#!/usr/bin/env bash
step "Git Projects: Pulling latest changes in ~/projects"

local projects_root="$HOME/projects"
local self_repo; self_repo="$(readlink -f "${SCRIPT_DIR:-$HOME/projects/update}" 2>/dev/null || echo "$HOME/projects/update")"

local repos=()
local git_dir repo_dir repo_real
for git_dir in "$projects_root"/*/.git; do
    [ -e "$git_dir" ] || continue
    repo_dir="$(dirname "$git_dir")"
    repo_real="$(readlink -f "$repo_dir" 2>/dev/null || echo "$repo_dir")"
    [ "$repo_real" = "$self_repo" ] && continue
    [ "$repo_real" = "$HOME/projects/update" ] && continue
    repos+=("$repo_dir")
done

local total="${#repos[@]}"
if [ "$total" -eq 0 ]; then
    log_ok "No git repositories found in ~/projects."
    return 0
fi

if [ "${DRY_RUN:-false}" = "true" ]; then
    log_info "[DRY-RUN] Would fetch & pull $total git repositories in ~/projects (skipping dirty or untracked repos)."
    return 0
fi

log_action "Syncing $total repositories in ~/projects (max 6 concurrent)..."

local tmp_dir; tmp_dir="$(mktemp -d -t projects-git-sync-XXXXXX)"
local target_log="${RECIPE_LOG_FILE:-${LOG_FILE:-/dev/null}}"
local max_jobs=6
local idx=0
local pids=()

for repo in "${repos[@]}"; do
    while :; do
        local running=0 p
        for p in "${pids[@]}"; do
            kill -0 "$p" 2>/dev/null && running=$((running + 1))
        done
        [ "$running" -lt "$max_jobs" ] && break
        sleep 0.1
    done
    idx=$((idx + 1))
    local rname; rname="$(basename "$repo")"
    (
        res_file="$tmp_dir/${idx}.res"
        dirty="$(git -C "$repo" status --porcelain 2>/dev/null || true)"
        if [ -n "$dirty" ]; then
            echo "SKIP_DIRTY|$rname|" > "$res_file"
            exit 0
        fi
        upstream_ref="$(git -C "$repo" rev-parse '@{u}' 2>/dev/null || true)"
        if [ -z "$upstream_ref" ]; then
            echo "SKIP_NO_UPSTREAM|$rname|" > "$res_file"
            exit 0
        fi
        ssh_cmd="ssh -o BatchMode=yes -o ConnectTimeout=10"
        if ! GIT_TERMINAL_PROMPT=0 GIT_SSH_COMMAND="$ssh_cmd" timeout 30s git -C "$repo" fetch --quiet >> "$target_log" 2>&1; then
            echo "FAILED|$rname|fetch failed" > "$res_file"
            exit 0
        fi
        local_head="$(git -C "$repo" rev-parse HEAD 2>/dev/null || true)"
        upstream_head="$(git -C "$repo" rev-parse '@{u}' 2>/dev/null || true)"
        if [ -n "$local_head" ] && [ -n "$upstream_head" ] && [ "$local_head" = "$upstream_head" ]; then
            echo "UP_TO_DATE|$rname|" > "$res_file"
            exit 0
        fi
        old_short="$(git -C "$repo" rev-parse --short HEAD 2>/dev/null || echo '?')"
        if GIT_TERMINAL_PROMPT=0 GIT_SSH_COMMAND="$ssh_cmd" timeout 45s git -C "$repo" pull --rebase --autostash --quiet >> "$target_log" 2>&1; then
            new_short="$(git -C "$repo" rev-parse --short HEAD 2>/dev/null || echo '?')"
            echo "UPDATED|$rname|${old_short}..${new_short}" > "$res_file"
        else
            echo "FAILED|$rname|pull/rebase failed" > "$res_file"
        fi
    ) &
    pids+=($!)
done

wait "${pids[@]}" 2>/dev/null || true

local updated_cnt=0 uptodate_cnt=0 dirty_cnt=0 noupstream_cnt=0 failed_cnt=0
local updated_list=() failed_list=()
local f status name detail
for f in "$tmp_dir"/*.res; do
    [ -f "$f" ] || continue
    IFS='|' read -r status name detail < "$f"
    case "$status" in
        UPDATED)          updated_cnt=$((updated_cnt + 1)); updated_list+=("${name} (${detail})") ;;
        UP_TO_DATE)       uptodate_cnt=$((uptodate_cnt + 1)) ;;
        SKIP_DIRTY)       dirty_cnt=$((dirty_cnt + 1)) ;;
        SKIP_NO_UPSTREAM) noupstream_cnt=$((noupstream_cnt + 1)) ;;
        FAILED)           failed_cnt=$((failed_cnt + 1)); failed_list+=("${name} (${detail})") ;;
    esac
done
rm -rf "$tmp_dir"

if [ "${#updated_list[@]}" -gt 0 ]; then
    local item
    for item in "${updated_list[@]}"; do
        log_info "Updated: $item"
    done
fi
if [ "${#failed_list[@]}" -gt 0 ]; then
    local item
    for item in "${failed_list[@]}"; do
        log_warn "Failed: $item"
    done
fi

log_ok "Synced $total repos: $updated_cnt updated, $uptodate_cnt up to date, $dirty_cnt skipped (dirty), $noupstream_cnt skipped (no upstream), $failed_cnt failed."
