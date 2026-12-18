#!/usr/bin/env bash
if [ -d "$HOME/.agents" ]; then
    step "Dev: Agent Skills & Configurations"
    log_action "Updating Agent Skills & Configurations..."
    if [ "${DRY_RUN:-false}" = "true" ]; then
        log_info "[DRY-RUN] Would run: npx -y skills update --yes --global && android skills update --all --agent=common && sync_agent_configs.py --install-watcher"
        log_ok "Agent skills updated."
    else
        local _sk_tmp _sk_npx_pid="" _sk_and_pid="" _sk_log="${RECIPE_LOG_FILE:-$LOG_FILE}"
        _sk_tmp="$(mktemp -d -t agent-skills-XXXXXX)"
        if [ -f "$HOME/.agents/.skill-lock.json" ] && command -v npx &>/dev/null; then
            timeout --kill-after=10s 120s npx -y skills update --yes --global </dev/null > "$_sk_tmp/npx.log" 2>&1 &
            _sk_npx_pid=$!
        fi
        if command -v android &>/dev/null; then
            timeout --kill-after=10s 120s android skills update --all --agent=common </dev/null > "$_sk_tmp/android.log" 2>&1 &
            _sk_and_pid=$!
        fi
        if [ -n "$_sk_npx_pid" ]; then
            wait "$_sk_npx_pid" || log_warn "Agent skills update had issues, continuing..."
            [ -f "$_sk_tmp/npx.log" ] && cat "$_sk_tmp/npx.log" >> "$_sk_log"
        fi
        if [ -n "$_sk_and_pid" ]; then
            wait "$_sk_and_pid" || true
            [ -f "$_sk_tmp/android.log" ] && cat "$_sk_tmp/android.log" >> "$_sk_log"
        fi
        rm -rf "$_sk_tmp"
        python3 "$SCRIPT_DIR/helpers/sync_agent_configs.py" --install-watcher >> "$_sk_log" 2>&1 || log_warn "Agent config sync had issues, continuing..."
        log_ok "Agent skills & unified configurations synced."
    fi
else
    skip_step "Agent Skills directory" "not present"
fi
