#!/usr/bin/env bash
# lib/runner.sh — recipe execution, ordered output streaming, and parallel wave orchestration.

_CORE_BOOTSTRAPPED=false

_run_single_recipe() {
    local recipe="$1"
    if ! bash -n "$recipe" 2>/dev/null; then
        log_err "Syntax error in $recipe; skipping to protect suite."
        return 0
    fi
    local _prev_force="$FORCE_UPDATE"
    if [ "${#FORCE_TARGETS[@]}" -gt 0 ]; then
        if _is_recipe_force_targeted "$recipe"; then
            FORCE_UPDATE=true
        else
            FORCE_UPDATE=false
        fi
    fi
    source "$recipe"
    rpm_lock_release
    FORCE_UPDATE="$_prev_force"
    tty_restore
}

_stream_job_output() {
    local term="$1" done_file="$2" pid="$3"
    local off=0 size finished=0 grace=0 tick=0
    while :; do
        if [ -e "$done_file" ]; then
            finished=1
        elif ! kill -0 "$pid" 2>/dev/null; then
            grace=$((grace + 1))
            [ "$grace" -ge 8 ] && finished=1
        fi
        size="$(stat -c %s "$term" 2>/dev/null || echo 0)"
        if [ "$size" -gt "$off" ]; then
            tail -c +"$((off + 1))" "$term" | head -c "$((size - off))" >&3
            off="$size"
        fi
        tick=$((tick + 1)); [ $((tick % 4)) -eq 0 ] && tty_restore
        [ "$finished" -eq 1 ] && break
        sleep 0.25
    done
    tty_restore
    wait "$pid" 2>/dev/null || true
}

_run_parallel_recipe_batch() {
    local recipes=("$@")
    local count="${#recipes[@]}"
    [ "$count" -eq 0 ] && return 0

    if [ "$count" -eq 1 ] || [ "${UPDATE_SEQUENTIAL:-0}" = "1" ]; then
        local r
        for r in "${recipes[@]}"; do
            _run_single_recipe "$r"
        done
        return 0
    fi

    local batch_dir; batch_dir="$(mktemp -d -t update-batch-XXXXXX)"
    local pids=()
    local idx=0

    for r in "${recipes[@]}"; do
        idx=$((idx + 1))
        STEP_COUNT=$((STEP_COUNT + 1))
        local assigned_step="$STEP_COUNT"
        local term_log="$batch_dir/${idx}.term"
        local full_log="$batch_dir/${idx}.full"
        local done_file="$batch_dir/${idx}.done"
        (
            STEP_COUNT=$((assigned_step - 1))
            LOG_FILE="$full_log"
            RECIPE_LOG_FILE="$full_log"
            exec </dev/null
            exec > >(tee -a "$full_log" >> "$term_log"; : > "$done_file") 2>&1
            _run_single_recipe "$r"
        ) &
        pids+=($!)
    done

    local i
    for i in $(seq 1 "$count"); do
        _stream_job_output "$batch_dir/${i}.term" "$batch_dir/${i}.done" "${pids[$((i - 1))]}"
        if [ -f "$batch_dir/${i}.full" ]; then
            cat "$batch_dir/${i}.full" >> "$LOG_FILE"
        fi
    done

    rm -rf "$batch_dir"
}

_is_core_bootstrap_recipe() {
    case "$(basename "$1")" in 01-*|02-*|03-*|04-*|05-*) return 0 ;; esac
    return 1
}

_module_active_recipes() {
    local mod="$1"
    should_run "$mod" || return 0
    local mod_dir="$SCRIPT_DIR/recipes.d/$mod"
    [ -d "$mod_dir" ] || return 0
    local r
    for r in "$mod_dir"/*.sh; do
        [ -f "$r" ] || continue
        if [ "${#SELECTED_RECIPES[@]}" -gt 0 ]; then
            _is_recipe_selected "$r" || continue
        elif [ "$mod" = "cleanup" ] && [[ "$r" == *"trim"* ]] && [ "${DO_TRIM:-false}" != "true" ]; then
            continue
        fi
        [ "$mod" = "core" ] && [ "$_CORE_BOOTSTRAPPED" = "true" ] && _is_core_bootstrap_recipe "$r" && continue
        echo "$r"
    done
}

_count_module_active_recipes() {
    local list; list="$(_module_active_recipes "$1")"
    [ -z "$list" ] && { echo 0; return 0; }
    wc -l <<< "$list"
}

run_core_bootstrap() {
    local boot=() r
    while IFS= read -r r; do
        [ -n "$r" ] && _is_core_bootstrap_recipe "$r" && boot+=("$r")
    done < <(_module_active_recipes core)
    _CORE_BOOTSTRAPPED=true
    [ "${#boot[@]}" -eq 0 ] && return 0
    local t0; t0=$(date +%s)
    for r in "${boot[@]}"; do _run_single_recipe "$r"; done
    local elapsed=$(( $(date +%s) - t0 ))
    MODULE_KEYS+=("core-bootstrap"); MODULE_LABELS+=("Core Bootstrap"); MODULE_DURATIONS+=("$elapsed")
    echo -e "  ${CYAN}[core bootstrap time: $(format_duration "$elapsed")]${RESET}"
}

run_parallel_modules() {
    local pairs=("$@")
    local active_pairs=()
    local p mod lbl cnt
    for p in "${pairs[@]}"; do
        IFS='|' read -r mod lbl <<< "$p"
        cnt="$(_count_module_active_recipes "$mod")"
        [ "$cnt" -gt 0 ] && active_pairs+=("${mod}|${lbl}|${cnt}")
    done

    local num_active="${#active_pairs[@]}"
    [ "$num_active" -eq 0 ] && return 0

    if [ "$num_active" -eq 1 ] || [ "${UPDATE_SEQUENTIAL:-0}" = "1" ]; then
        for p in "${active_pairs[@]}"; do
            IFS='|' read -r mod lbl cnt <<< "$p"
            run_module_recipes "$mod" "$lbl"
        done
        return 0
    fi

    local wave_dir; wave_dir="$(mktemp -d -t update-modwave-XXXXXX)"
    local pids=()
    local idx=0

    for p in "${active_pairs[@]}"; do
        idx=$((idx + 1))
        IFS='|' read -r mod lbl cnt <<< "$p"
        local start_step="$STEP_COUNT"
        STEP_COUNT=$((STEP_COUNT + cnt))
        local term_log="$wave_dir/${idx}.term"
        local full_log="$wave_dir/${idx}.full"
        local dur_file="$wave_dir/${idx}.dur"
        local done_file="$wave_dir/${idx}.done"
        (
            STEP_COUNT="$start_step"
            LOG_FILE="$full_log"
            RECIPE_LOG_FILE="$full_log"
            exec 3>>"$term_log"
            exec </dev/null
            exec > >(tee -a "$full_log" >> "$term_log"; : > "$done_file") 2>&1
            local mt0 mt1
            mt0=$(date +%s)
            run_module_recipes "$mod" "$lbl"
            mt1=$(date +%s)
            echo "$((mt1 - mt0))" > "$dur_file"
        ) &
        pids+=($!)
    done

    local i
    for i in $(seq 1 "$num_active"); do
        _stream_job_output "$wave_dir/${i}.term" "$wave_dir/${i}.done" "${pids[$((i - 1))]}"
        IFS='|' read -r mod lbl cnt <<< "${active_pairs[$((i - 1))]}"
        [ -f "$wave_dir/${i}.full" ] && cat "$wave_dir/${i}.full" >> "$LOG_FILE"
        local dur="0"
        [ -f "$wave_dir/${i}.dur" ] && dur="$(cat "$wave_dir/${i}.dur" 2>/dev/null || echo 0)"
        MODULE_KEYS+=("$mod")
        MODULE_LABELS+=("$lbl")
        MODULE_DURATIONS+=("$dur")
    done

    rm -rf "$wave_dir"
}

run_module_recipes() {
    local mod="$1"
    local label="$2"
    should_run "$mod" || return 0

    local mod_dir="$SCRIPT_DIR/recipes.d/$mod"
    [ -d "$mod_dir" ] || return 0

    MODULE_KEYS+=("$mod")
    MODULE_LABELS+=("$label")
    local t0 t1; t0=$(date +%s)

    local active_recipes=() recipe
    while IFS= read -r recipe; do
        [ -n "$recipe" ] && active_recipes+=("$recipe")
    done < <(_module_active_recipes "$mod")

    case "$mod" in
        core)
            local core_seq=() core_par=()
            for r in "${active_recipes[@]}"; do
                if _is_core_bootstrap_recipe "$r"; then core_seq+=("$r"); else core_par+=("$r"); fi
            done
            for r in "${core_seq[@]}"; do _run_single_recipe "$r"; done
            _run_parallel_recipe_batch "${core_par[@]}"
            ;;
        ai|dev)
            _run_parallel_recipe_batch "${active_recipes[@]}"
            ;;
        cleanup)
            local clean_par=() clean_last=()
            for r in "${active_recipes[@]}"; do
                case "$(basename "$r")" in
                    06-reboot-check.sh) clean_last+=("$r") ;;
                    *)                  clean_par+=("$r") ;;
                esac
            done
            _run_parallel_recipe_batch "${clean_par[@]}"
            for r in "${clean_last[@]}"; do _run_single_recipe "$r"; done
            ;;
        *)
            for r in "${active_recipes[@]}"; do
                _run_single_recipe "$r"
            done
            ;;
    esac

    t1=$(date +%s)
    local elapsed=$((t1 - t0))
    MODULE_DURATIONS+=("$elapsed")
    echo -e "  ${CYAN}[${mod} time: $(format_duration "$elapsed")]${RESET}"
}
