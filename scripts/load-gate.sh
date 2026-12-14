# shellcheck shell=bash
# 在拿 Gradle 名额前先按整机余量排队。上层检查持有存活租约时直接放行。
zeta_load_gate() {
  local kind=$1 marker=$2 self=$3 rc=0
  shift 3
  [[ ${!marker:-0} != 1 && ${CI:-} != true && ${GITHUB_ACTIONS:-} != true ]] || return 0
  command -v agent-hooks >/dev/null 2>&1 || return 0
  case ${AGENT_LOAD_GATE:-} in
    0 | false | off | FALSE | OFF) return 0 ;;
  esac
  if [[ -n ${AGENT_LOAD_GATE_LEASE:-} && -f $AGENT_LOAD_GATE_LEASE ]] && command -v flock >/dev/null 2>&1; then
    flock -n -E 11 "$AGENT_LOAD_GATE_LEASE" true 2>/dev/null || rc=$?
    [[ $rc -eq 11 ]] && return 0
  fi
  exec env "$marker=1" agent-hooks load-gate --kind "$kind" -- bash "$self" "$@"
}
