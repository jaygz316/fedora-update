#!/usr/bin/env bash
step "Self-Update: Checking fedora-update suite"
if [ "${FEDORA_UPDATE_PREFLIGHT_DONE:-0}" = "1" ] || [ "${FEDORA_UPDATE_REEXEC:-0}" = "1" ]; then
    log_ok "fedora-update suite already synced in pre-flight."
    return 0
fi
local repo_path="${SCRIPT_DIR:-$HOME/projects/update}"
[ ! -d "$repo_path/.git" ] && repo_path="$HOME/projects/update"
if [ ! -d "$repo_path" ]; then
    log_warn "Repo not found at $repo_path; skipping."
    return 0
fi
safe_git_repo_update "$repo_path"
log_ok "fedora-update suite is up to date."
