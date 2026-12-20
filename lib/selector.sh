#!/usr/bin/env bash
# lib/selector.sh — recipe discovery, query matching, interactive selector, and step counting.

_recipe_slug() {
    local base; base="$(basename "$1" .sh)"
    echo "${base#[0-9][0-9]-}"
}

_recipe_title() {
    local raw; raw="$(grep -m1 -E '^[[:space:]]*step "' "$1" 2>/dev/null | grep -oE 'step "[^"]+"' | cut -d'"' -f2 || true)"
    if [ -n "$raw" ]; then
        echo "${raw#*: }"
    else
        _recipe_slug "$1"
    fi
}

_recipe_run_status() {
    local slug="$1"
    case "$slug" in
        rustdesk)              is_rustdesk_session_running    && echo "running" || echo "idle" ;;
        openlogi)              is_openlogi_running            && echo "running" || echo "idle" ;;
        antigravity-desktop)   is_antigravity_desktop_running && echo "running" || echo "idle" ;;
        android-studio-canary) is_android_studio_running      && echo "running" || echo "idle" ;;
        nvbroadcast)           is_nvbroadcast_running         && echo "running" || echo "idle" ;;
        vscode-extensions)     is_vscode_running              && echo "running" || echo "idle" ;;
        agy-cli)               is_cli_running "agy"           && echo "running" || echo "idle" ;;
        herdr-cli)             is_cli_running "herdr"         && echo "running" || echo "idle" ;;
        bambu-studio)          is_bambu_studio_running        && echo "running" || echo "idle" ;;
        hostlink)              is_hostlink_linux_running      && echo "running" || echo "idle" ;;
        claude-code)           is_cli_running "claude"        && echo "running" || echo "idle" ;;
        *)                     echo "recipe" ;;
    esac
}

_match_recipe_by_query() {
    local q="$1"
    local q_low="${q,,}"
    local q_norm="${q_low//[-_ ]/}"

    case "$q_low" in
        studio|android-studio) q_low="android-studio-canary"; q_norm="androidstudiocanary" ;;
        vscode|code)           q_low="vscode-extensions";     q_norm="vscodeextensions" ;;
        rust)                  q_low="rust-toolchain";        q_norm="rusttoolchain" ;;
        claude-cli)            q_low="claude-code";           q_norm="claudecode" ;;
        ollama)                q_low="ollama-models";         q_norm="ollamamodels" ;;
        agy)                   q_low="agy-cli";               q_norm="agycli" ;;
        herdr)                 q_low="herdr-cli";             q_norm="herdrcli" ;;
        hostlink-linux|hostlink-client|hostlink-server) q_low="hostlink"; q_norm="hostlink" ;;
    esac

    local mod r slug title slug_norm title_norm base_low
    for mod in "${MODULE_ORDER[@]}"; do
        local mod_dir="$SCRIPT_DIR/recipes.d/$mod"
        [ -d "$mod_dir" ] || continue
        for r in "$mod_dir"/*.sh; do
            [ -f "$r" ] || continue
            slug="$(_recipe_slug "$r")"
            base_low="$(basename "$r" .sh)"
            slug_norm="${slug//[-_ ]/}"
            if [ "$slug" = "$q_low" ] || [ "$slug_norm" = "$q_norm" ] || [ "$base_low" = "$q_low" ] || [ "$mod/$slug" = "$q_low" ] || [ "$mod/$base_low" = "$q_low" ]; then
                echo "$r"
                return 0
            fi
        done
    done

    local matches=()
    for mod in "${MODULE_ORDER[@]}"; do
        local mod_dir="$SCRIPT_DIR/recipes.d/$mod"
        [ -d "$mod_dir" ] || continue
        for r in "$mod_dir"/*.sh; do
            [ -f "$r" ] || continue
            slug="$(_recipe_slug "$r")"
            title="$(_recipe_title "$r")"
            slug_norm="${slug,,}"; slug_norm="${slug_norm//[-_ ]/}"
            title_norm="${title,,}"; title_norm="${title_norm//[-_ ]/}"
            if [[ "$slug_norm" == *"$q_norm"* ]] || [[ "$title_norm" == *"$q_norm"* ]]; then
                matches+=("$r")
            fi
        done
    done

    if [ "${#matches[@]}" -gt 0 ]; then
        printf '%s\n' "${matches[@]}"
        return 0
    fi
    return 1
}

_add_selected_recipe() {
    local target="$1"
    local existing
    for existing in "${SELECTED_RECIPES[@]}"; do
        [ "$existing" = "$target" ] && return 0
    done
    SELECTED_RECIPES+=("$target")
}

resolve_app_queries() {
    local q matched
    for q in "${APP_QUERIES[@]}"; do
        [ -z "$q" ] && continue
        if matched="$(_match_recipe_by_query "$q")"; then
            while IFS= read -r r; do
                [ -n "$r" ] && _add_selected_recipe "$r"
            done <<< "$matched"
        else
            echo -e "${RED}^ ERROR: No app or recipe matching '$q'. Run 'update --app' to browse available targets.${RESET}" >&2
            exit 1
        fi
    done
    FORCE_UPDATE=true
}

select_apps_interactively() {
    local tier_running=() tier_idle=() tier_other=()
    local mod r slug title status entry

    for mod in "${MODULE_ORDER[@]}"; do
        local mod_dir="$SCRIPT_DIR/recipes.d/$mod"
        [ -d "$mod_dir" ] || continue
        for r in "$mod_dir"/*.sh; do
            [ -f "$r" ] || continue
            slug="$(_recipe_slug "$r")"
            title="$(_recipe_title "$r")"
            status="$(_recipe_run_status "$slug")"
            entry="${r}|${mod}|${slug}|${title}|${status}"
            case "$status" in
                running) tier_running+=("$entry") ;;
                idle)    tier_idle+=("$entry") ;;
                *)       tier_other+=("$entry") ;;
            esac
        done
    done

    local all_entries=("${tier_running[@]}" "${tier_idle[@]}" "${tier_other[@]}")
    local display_lines=()
    local idx=1
    for entry in "${all_entries[@]}"; do
        IFS='|' read -r r mod slug title status <<< "$entry"
        local badge=""
        case "$status" in
            running) badge="$(printf "${YELLOW}[RUNNING]${RESET}")" ;;
            idle)    badge="$(printf "${GREEN}[idle]   ${RESET}")" ;;
            *)       badge="$(printf "${CYAN}[recipe] ${RESET}")" ;;
        esac
        display_lines+=("$(printf "%2d) %-44s %b  (%s/%s)" "$idx" "$title" "$badge" "$mod" "$slug")")
        idx=$((idx + 1))
    done

    if command -v fzf &>/dev/null && [ -t 0 ] && [ -t 1 ] && [ "${UPDATE_NO_FZF:-0}" != "1" ]; then
        local picked
        picked="$(printf '%s\n' "${display_lines[@]}" | fzf \
            --multi \
            --ansi \
            --height=~70% \
            --layout=reverse \
            --border=rounded \
            --prompt="Force-Update App > " \
            --header="↑/↓: Navigate  |  TAB: Select multiple  |  ENTER: Force-update  |  ESC: Cancel")" || {
            echo -e "${YELLOW}Selection cancelled.${RESET}"
            exit 0
        }
        while IFS= read -r line; do
            [ -z "$line" ] && continue
            local num; num="$(echo "$line" | awk -F')' '{gsub(/ /, "", $1); print $1}')"
            if [[ "$num" =~ ^[0-9]+$ ]] && [ "$num" -ge 1 ] && [ "$num" -le "${#all_entries[@]}" ]; then
                IFS='|' read -r r _ _ _ _ <<< "${all_entries[$((num - 1))]}"
                _add_selected_recipe "$r"
            fi
        done <<< "$picked"
    else
        echo -e "\n${BOLD}${CYAN}============================================================${RESET}"
        echo -e "${BOLD}${CYAN}       Select Application(s) / Recipe(s) to Force-Update    ${RESET}"
        echo -e "${BOLD}${CYAN}============================================================${RESET}"
        printf '%s\n' "${display_lines[@]}"
        echo -e "${CYAN}------------------------------------------------------------${RESET}"
        printf "${BOLD}Enter number(s) or name(s) (e.g. 1, 1,3, rustdesk) [q to quit]: ${RESET}"
        local reply=""
        read -r reply || exit 0
        [ -z "$reply" ] || [[ "${reply,,}" == "q" ]] || [[ "${reply,,}" == "quit" ]] && {
            echo -e "${YELLOW}Selection cancelled.${RESET}"
            exit 0
        }
        IFS=', ' read -ra tokens <<< "$reply"
        for tok in "${tokens[@]}"; do
            [ -z "$tok" ] && continue
            if [[ "$tok" =~ ^[0-9]+$ ]] && [ "$tok" -ge 1 ] && [ "$tok" -le "${#all_entries[@]}" ]; then
                IFS='|' read -r r _ _ _ _ <<< "${all_entries[$((tok - 1))]}"
                _add_selected_recipe "$r"
            else
                APP_QUERIES+=("$tok")
            fi
        done
        [ "${#APP_QUERIES[@]}" -gt 0 ] && resolve_app_queries
    fi

    if [ "${#SELECTED_RECIPES[@]}" -eq 0 ]; then
        echo -e "${YELLOW}No applications selected.${RESET}"
        exit 0
    fi
    FORCE_UPDATE=true
}

_is_recipe_selected() {
    local target="$1"
    [ "${#SELECTED_RECIPES[@]}" -eq 0 ] && return 0
    local r
    for r in "${SELECTED_RECIPES[@]}"; do
        [ "$r" = "$target" ] && return 0
    done
    return 1
}

_is_recipe_force_targeted() {
    local target="$1"
    [ "${#FORCE_TARGETS[@]}" -eq 0 ] && return 1
    local q matched r
    for q in "${FORCE_TARGETS[@]}"; do
        if matched="$(_match_recipe_by_query "$q" 2>/dev/null)"; then
            while IFS= read -r r; do
                [ "$r" = "$target" ] && return 0
            done <<< "$matched"
        fi
    done
    return 1
}

should_run() {
    local k="$1"
    if [ "${#SELECTED_RECIPES[@]}" -gt 0 ]; then
        local r
        for r in "${SELECTED_RECIPES[@]}"; do
            [[ "$r" == "$SCRIPT_DIR/recipes.d/$k/"* ]] && return 0
        done
        return 1
    fi
    [ -n "$ONLY_MODULE" ] && [ "$ONLY_MODULE" != "$k" ] && return 1
    if [ "${#SKIP_MODULES[@]}" -gt 0 ]; then
        local s; for s in "${SKIP_MODULES[@]}"; do [ "$s" = "$k" ] && return 1; done
    fi
    return 0
}

compute_total_steps() {
    TOTAL_STEPS=0
    for mod in "${MODULE_ORDER[@]}"; do
        should_run "$mod" || continue
        local mod_dir="$SCRIPT_DIR/recipes.d/$mod"
        [ -d "$mod_dir" ] || continue
        for r in "$mod_dir"/*.sh; do
            [ -f "$r" ] || continue
            if [ "${#SELECTED_RECIPES[@]}" -gt 0 ]; then
                _is_recipe_selected "$r" || continue
            elif [ "$mod" = "cleanup" ] && [[ "$r" == *"trim"* ]] && [ "${DO_TRIM:-false}" != "true" ]; then
                continue
            fi
            TOTAL_STEPS=$((TOTAL_STEPS + 1))
        done
    done
}
