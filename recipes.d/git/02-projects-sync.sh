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
        lock_file="${XDG_RUNTIME_DIR:-/tmp}/fedora-update-git-${rname}.lock"
        if command -v flock &>/dev/null; then
            exec 9>"$lock_file"
            flock -w 60 9 || { echo "FAILED|$rname|lock timeout" > "$res_file"; exit 0; }
        fi
        dirty="$(git -C "$repo" status --porcelain 2>/dev/null || true)"
        if [ -n "$dirty" ]; then
            echo "SKIP_DIRTY|$rname|" > "$res_file"
            exit 0
        fi
        if [ -d "$repo/.git/rebase-merge" ] || [ -d "$repo/.git/rebase-apply" ] || [ -f "$repo/.git/MERGE_HEAD" ]; then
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
        ahead=0; behind=0
        read -r ahead behind < <(git -C "$repo" rev-list --left-right --count HEAD...@{u} 2>/dev/null || echo "0 0")
        if [ "${behind:-0}" -eq 0 ] && [ "${ahead:-0}" -eq 0 ]; then
            echo "UP_TO_DATE|$rname|" > "$res_file"
            exit 0
        fi
        if [ "${behind:-0}" -eq 0 ] && [ "${ahead:-0}" -gt 0 ]; then
            echo "SKIP_AHEAD|$rname|${ahead} ahead" > "$res_file"
            exit 0
        fi
        if [ "${ahead:-0}" -gt 0 ] && [ "${behind:-0}" -gt 0 ]; then
            echo "SKIP_DIVERGED|$rname|${ahead} ahead, ${behind} behind" > "$res_file"
            exit 0
        fi
        old_short="$(git -C "$repo" rev-parse --short HEAD 2>/dev/null || echo '?')"
        if GIT_TERMINAL_PROMPT=0 GIT_SSH_COMMAND="$ssh_cmd" timeout 45s git -C "$repo" pull --ff-only --quiet >> "$target_log" 2>&1; then
            new_short="$(git -C "$repo" rev-parse --short HEAD 2>/dev/null || echo '?')"
            echo "UPDATED|$rname|${old_short}..${new_short}" > "$res_file"
        else
            echo "FAILED|$rname|fast-forward pull failed" > "$res_file"
        fi
    ) &
    pids+=($!)
done

wait "${pids[@]}" 2>/dev/null || true

local updated_cnt=0 uptodate_cnt=0 dirty_cnt=0 noupstream_cnt=0 ahead_cnt=0 diverged_cnt=0 failed_cnt=0
local updated_list=() diverged_list=() failed_list=()
local f status name detail
for f in "$tmp_dir"/*.res; do
    [ -f "$f" ] || continue
    IFS='|' read -r status name detail < "$f"
    case "$status" in
        UPDATED)          updated_cnt=$((updated_cnt + 1)); updated_list+=("${name} (${detail})") ;;
        UP_TO_DATE)       uptodate_cnt=$((uptodate_cnt + 1)) ;;
        SKIP_DIRTY)       dirty_cnt=$((dirty_cnt + 1)) ;;
        SKIP_NO_UPSTREAM) noupstream_cnt=$((noupstream_cnt + 1)) ;;
        SKIP_AHEAD)       ahead_cnt=$((ahead_cnt + 1)) ;;
        SKIP_DIVERGED)    diverged_cnt=$((diverged_cnt + 1)); diverged_list+=("${name} (${detail})") ;;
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
if [ "${#diverged_list[@]}" -gt 0 ]; then
    local item
    for item in "${diverged_list[@]}"; do
        log_info "Skipped (diverged): $item"
    done
fi
if [ "${#failed_list[@]}" -gt 0 ]; then
    local item
    for item in "${failed_list[@]}"; do
        log_warn "Failed: $item"
    done
fi

local summary="${updated_cnt} updated, ${uptodate_cnt} up to date, ${dirty_cnt} skipped (dirty), ${noupstream_cnt} skipped (no upstream)"
[ "$ahead_cnt" -gt 0 ] && summary+=", ${ahead_cnt} skipped (ahead)"
[ "$diverged_cnt" -gt 0 ] && summary+=", ${diverged_cnt} skipped (diverged)"
summary+=", ${failed_cnt} failed"
log_ok "Synced $total repos: ${summary}."
