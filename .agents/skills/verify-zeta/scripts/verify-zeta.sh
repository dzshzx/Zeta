#!/usr/bin/env bash
# verify-zeta.sh — Executable verification harness for Zeta (Android debug build on local emulator + isolated zeta-helper CLI).
# Run with no args or --help for subcommand usage.
set -euo pipefail

SCRIPT_DIR=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
ZETA_ROOT=$(cd "$SCRIPT_DIR/../../../.." && pwd)
[[ -f "$ZETA_ROOT/tools/vd" && -f "$ZETA_ROOT/tools/config.sh" ]] || {
  echo "verify-zeta: cannot locate Zeta repo root from $SCRIPT_DIR" >&2
  exit 2
}

# shellcheck source=tools/config.sh
source "$ZETA_ROOT/tools/config.sh"
# shellcheck source=tools/ssh-fixture.sh
source "$ZETA_ROOT/tools/ssh-fixture.sh"

PKG=com.dzshzx.zeta.dev
COMPONENT="$PKG/com.dzshzx.zeta.ui.MainActivity"
A11Y_SERVICE="$PKG/com.dzshzx.zeta.phone.ZetaAccessibilityService"
UINODES_COMPONENT="$PKG/com.dzshzx.zeta.core.diag.UiNodes"
TEST_PUB="/data/user/0/$PKG/files/zeta_ssh.pub"
DRAFTS_BAK="/data/local/tmp/${PKG}-verify-drafts.bak"
STATE_FILE="${ZETA_VERIFY_STATE:-${XDG_RUNTIME_DIR:-/tmp}/zeta-verify-session.env}"

# Guardrails: never touch physical phone or release package from this harness.
enforce_emu_env() {
  if [[ -n ${ZETA_DEVICE:-} && ${ZETA_DEVICE} != emu ]]; then
    echo "verify-zeta: refusing ZETA_DEVICE=$ZETA_DEVICE (this harness targets emulator only; physical phone checks live in docs/manual-checks.md)" >&2
    exit 2
  fi
  export ZETA_DEVICE=emu
  export ZETA_PHONE_OWNER=main
  unset ZETA_PHONE_TICKET || true
}

emu_adb() {
  "$ADB" -s "$EMU_SERIAL" "$@"
}

emu_sh() {
  "$ADB" -s "$EMU_SERIAL" shell -T "$1" </dev/null
}

vd_cmd() {
  "$ZETA_ROOT/tools/vd" "$@"
}

proc_matches() {
  local pid=${1:-} start=${2:-}
  [[ -n $pid ]] || return 1
  kill -0 "$pid" 2>/dev/null || return 1
  if [[ -n $start ]]; then
    [[ $(zeta_proc_start "$pid") == "$start" ]] || return 1
  fi
  return 0
}

stop_pid_gracefully() {
  local pid=${1:-} start=${2:-} i
  proc_matches "$pid" "$start" || return 0
  kill "$pid" 2>/dev/null || true
  for i in $(seq 1 30); do
    proc_matches "$pid" "$start" || return 0
    sleep 0.1
  done
  if proc_matches "$pid" "$start"; then
    kill -9 "$pid" 2>/dev/null || true
  fi
}

# Reap detached daemons (zeta-helper core, host-run, fake-agy) spawned inside this run's unique scratch root.
# Never kills by generic process name: only PIDs recorded in core.lock/meta.json or executing from inside <root_dir>/.
reap_fixture_daemons() {
  local root_dir=${1:-} core_dir=${2:-} hosts_dir=${3:-}
  [[ -n $root_dir && $root_dir == /tmp/zv-* ]] || return 0

  # 1. Stop detached host-run daemons recorded in hosts/*/meta.json.
  if [[ -n $hosts_dir && -d $hosts_dir ]]; then
    local meta hpid
    for meta in "$hosts_dir"/*/meta.json; do
      [[ -f $meta ]] || continue
      hpid=$(jq -r '.pid // empty' "$meta" 2>/dev/null || true)
      if [[ $hpid =~ ^[0-9]+$ ]]; then
        stop_pid_gracefully "$hpid"
      fi
    done
  fi

  # 2. Stop detached zeta-helper core recorded in core.lock.
  if [[ -n $core_dir && -f "$core_dir/core.lock" ]]; then
    local cpid
    cpid=$(tr -dc '0-9' <"$core_dir/core.lock" 2>/dev/null || true)
    if [[ $cpid =~ ^[0-9]+$ ]]; then
      stop_pid_gracefully "$cpid"
    fi
  fi

  # 3. Stop any remaining child binary whose /proc/<pid>/exe lives strictly inside this run's unique /tmp/zv-* dir.
  local p exe pid
  for p in /proc/[0-9]*; do
    pid=${p##*/}
    [[ $pid != "$$" ]] || continue
    exe=$(readlink "$p/exe" 2>/dev/null || true)
    exe=${exe% (deleted)}
    if [[ $exe == "$root_dir"/* ]]; then
      stop_pid_gracefully "$pid"
    fi
  done
}

load_state() {
  if [[ ! -f $STATE_FILE ]]; then
    echo "verify-zeta: no active session state at $STATE_FILE (run 'launch' first)" >&2
    exit 1
  fi
  # shellcheck disable=SC1090
  source "$STATE_FILE"
}

save_state() {
  local tmp="${STATE_FILE}.tmp.$$"
  umask 077
  {
    printf 'RUN_ID=%q\n' "$RUN_ID"
    printf 'RUN_TMP=%q\n' "$RUN_TMP"
    printf 'RUN_HOME=%q\n' "$RUN_HOME"
    printf 'EVIDENCE_DIR=%q\n' "$EVIDENCE_DIR"
    printf 'DISPLAY_MODE=%q\n' "$DISPLAY_MODE"
    printf 'DISPLAY_ID=%q\n' "$DISPLAY_ID"
    printf 'TARGET_DISPLAY=%q\n' "$TARGET_DISPLAY"
    printf 'SSH_PORT=%q\n' "$SSH_PORT"
    printf 'SSHD_PID=%q\n' "$SSHD_PID"
    printf 'SSHD_START=%q\n' "$SSHD_START"
    printf 'HOST_KEY=%q\n' "$HOST_KEY"
    printf 'APK_SHA256=%q\n' "$APK_SHA256"
    printf 'RUN_T0=%q\n' "$RUN_T0"
  } >"$tmp"
  mv -f "$tmp" "$STATE_FILE"
}

enable_accessibility() {
  emu_sh "
    s='$A11Y_SERVICE'
    cur=\$(settings get secure enabled_accessibility_services | tr -d '\r')
    case \"\$cur\" in
      *\"\$s\"*) ;;
      null | '') settings put secure enabled_accessibility_services \"\$s\" ;;
      *) settings put secure enabled_accessibility_services \"\$cur:\$s\" ;;
    esac
    settings put secure accessibility_enabled 1
  "
}

# Read-only UiNodes JSON query directly via adb broadcast (no lease mutation).
read_nodes_json_ro() {
  local display=$1 out code rest json
  out=$(emu_sh "am broadcast -n $UINODES_COMPONENT --ei display $display --ez json true" 2>&1) || return 1
  [[ $out == *"Broadcast completed: result="* ]] || return 1
  rest=${out#*Broadcast completed: result=}
  code=${rest%%,*}
  code=$(printf '%s' "$code" | tr -d ' \r\n')
  [[ $code == 0 ]] || return 1
  [[ $rest == *' data="'* ]] || return 1
  json=${rest#* data=\"}
  json=$(printf '%s' "$json" | tr -d '\r')
  json=${json%$'\n'}
  json=${json%\"}
  printf '%s\n' "$json"
}

seed_demo_workspace() {
  local home=$1
  mkdir -p "$home/demo"
  cat >"$home/demo/README.md" <<'EOF'
# Zeta Verification Demo

Deterministic fixture workspace for verify-zeta.
EOF
  cat >"$home/demo/route.go" <<'EOF'
package demo

func Route(conf float64) string {
	if conf >= 0.85 {
		return "auto-pass"
	}
	return "manual"
}
EOF
  cat >"$home/demo/sales.csv" <<'EOF'
Store,Region,Score,Delta
Alpha,Central,94.2,+6.5%
Beta,South,88.5,-1.8%
Gamma,North,85.0,+2.1%
EOF
  cat >"$home/demo/report.html" <<'EOF'
<!doctype html>
<html lang="en">
<head><meta charset="utf-8"><title>Zeta Verification Report</title></head>
<body><h1>Verification Report</h1><p>Deterministic local HTML preview fixture.</p></body>
</html>
EOF
  local pdf_file="$home/demo/brief.pdf"
  local pdf_stream="BT /F1 18 Tf 72 700 Td (Zeta Verification PDF) Tj ET"
  local head o1 o2 o3 o4 o5 off1 off2 off3 off4 off5 xref_off
  head=$'%PDF-1.4\n'
  o1=$'1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n'
  o2=$'2 0 obj\n<< /Type /Pages /Kids [3 0 R] /Count 1 >>\nendobj\n'
  o3=$'3 0 obj\n<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents 4 0 R /Resources << /Font << /F1 5 0 R >> >> >>\nendobj\n'
  o4="4 0 obj"$'\n'"<< /Length ${#pdf_stream} >>"$'\n'"stream"$'\n'"${pdf_stream}"$'\n'"endstream"$'\n'"endobj"$'\n'
  o5=$'5 0 obj\n<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>\nendobj\n'
  off1=${#head}
  off2=$((off1 + ${#o1}))
  off3=$((off2 + ${#o2}))
  off4=$((off3 + ${#o3}))
  off5=$((off4 + ${#o4}))
  xref_off=$((off5 + ${#o5}))
  {
    printf '%s%s%s%s%s%s' "$head" "$o1" "$o2" "$o3" "$o4" "$o5"
    printf 'xref\n0 6\n0000000000 65535 f \n'
    printf '%010d 00000 n \n' "$off1" "$off2" "$off3" "$off4" "$off5"
    printf 'trailer\n<< /Size 6 /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n' "$xref_off"
  } >"$pdf_file"
  if command -v zip >/dev/null 2>&1; then
    (cd "$home/demo" && zip -q -o bundle.zip sales.csv report.html)
  else
    printf '%s' 'UEsFBgAAAAAAAAAAAAAAAAAAAAAAAA==' | base64 -d >"$home/demo/bundle.zip"
  fi
  seed_agy_sessions "$home"
}

seed_agy_sessions() {
  local home=$1 agy_dir="$1/.gemini/antigravity-cli"
  local s1="11111111-1111-4111-8111-111111111111"
  local s2="22222222-2222-4222-8222-222222222222"
  mkdir -p \
    "$agy_dir/brain/$s1/.system_generated/logs" \
    "$agy_dir/brain/$s2/.system_generated/logs"
  cat >"$agy_dir/brain/$s1/.system_generated/logs/transcript.jsonl" <<'EOF'
{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-12-29T07:00:00Z","content":"<USER_REQUEST>\nReview quarterly architecture plan\n</USER_REQUEST>"}
{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-29T07:00:02Z","model":"gemini-4-pro","content":"Quarterly architecture plan verified from agystore.","input_tokens":1200,"output_tokens":40}
EOF
  jq -cn --arg cwd "$home/demo" --arg title "Quarterly Plan Review" '{cwd:$cwd,title:$title}' \
    >"$agy_dir/brain/$s1/.zeta_meta.json"
  cat >"$agy_dir/brain/$s2/.system_generated/logs/transcript.jsonl" <<'EOF'
{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-12-29T07:05:00Z","content":"<USER_REQUEST>\nCheck release deployment steps\n</USER_REQUEST>"}
{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-29T07:05:02Z","model":"gemini-4-pro","content":"Deployment checklist verified from agystore.","input_tokens":1100,"output_tokens":35}
EOF
  jq -cn --arg cwd "$home/demo" --arg title "Deployment Checklist" '{cwd:$cwd,title:$title}' \
    >"$agy_dir/brain/$s2/.zeta_meta.json"
}

write_default_scenario() {
  local home=$1 dir="$1/.config/zeta-dev/fake-agy"
  mkdir -p "$dir/marks"
  rm -f "$dir/scenario.jsonl.turn" "$dir/scenario.jsonl"
  local route_old route_new md
  route_old=$(cat <<'EOF'
package demo

const (
	DefaultThreshold = 0.80
	FallbackThreshold = 0.50
)

func Route(conf float64) string {
	if conf >= DefaultThreshold {
		return "auto-pass"
	}
	return "manual"
}

func Explain(tier string) string {
	if tier == "auto-pass" {
		return "high confidence"
	}
	return "needs review"
}
EOF
)
  route_new=$(cat <<'EOF'
package demo

const (
	DefaultThreshold = 0.85
	ReviewThreshold = 0.65
	FallbackThreshold = 0.50
)

func Route(conf float64) string {
	if conf >= DefaultThreshold {
		return "auto-pass"
	}
	if conf >= ReviewThreshold {
		return "fast-review"
	}
	return "manual"
}

func Explain(tier string) string {
	switch tier {
	case "auto-pass":
		return "high confidence"
	case "fast-review":
		return "medium confidence"
	default:
		return "needs review"
	}
}
EOF
)
  md=$(cat <<EOF
Verification reply from fake-agy on the isolated host.

- [CSV Preview](file://${home}/demo/sales.csv)
- [HTML Preview](file://${home}/demo/report.html)
- [PDF Preview](file://${home}/demo/brief.pdf)
- [ZIP Preview](file://${home}/demo/bundle.zip)
EOF
)
  {
    jq -cn \
      --arg path "$home/demo/route.go" \
      --arg old "$route_old" \
      --arg new "$route_new" \
      --arg md "$md" \
      '{title:"Verification Turn One",steps:[
        {thinking:"Checking demo/route.go and preparing deterministic verification reply."},
        {tool:{name:"edit_file",title:"Update route.go threshold",kind:"edit",status:"completed",
          locations:[{path:$path,line:4},{path:$path,line:19}],
          content:[{type:"diff",path:$path,oldText:$old,newText:$new}]}},
        {text:$md,chunk:24,delayMs:5}
      ]}'
    jq -cn '{title:"Verification Turn Two",steps:[
      {thinking:"Processing second verification turn."},
      {text:"Second deterministic verification reply.",chunk:24,delayMs:5}
    ]}'
  } >"$dir/scenario.jsonl.tmp"
  mv -f "$dir/scenario.jsonl.tmp" "$dir/scenario.jsonl"
}

ensure_zeta_xml() {
  local prefs="/data/user/0/$PKG/shared_prefs/zeta.xml" i
  for i in $(seq 1 20); do
    emu_sh "[ -f '$prefs' ]" >/dev/null 2>&1 && return 0
    sleep 0.5
  done
  # Empty data dir fallback: create minimal valid SharedPreferences XML owned by the app UID/SELinux context.
  emu_sh "
    data='/data/user/0/$PKG'
    dir=\"\$data/shared_prefs\"
    f=\"\$dir/zeta.xml\"
    if [ ! -f \"\$f\" ]; then
      u=\$(stat -c %u:%g \"\$data\")
      ctx=\$(stat -c %C \"\$data\")
      mkdir -p \"\$dir\"
      printf \"<?xml version='1.0' encoding='utf-8' standalone='yes' ?>\n<map>\n</map>\n\" > \"\$f\"
      chown -R \"\$u\" \"\$dir\"
      chmod 771 \"\$dir\"
      chmod 660 \"\$f\"
      chcon -R \"\$ctx\" \"\$dir\"
    fi
  "
}

backup_drafts() {
  emu_sh "
    rm -rf '$DRAFTS_BAK'
    mkdir -p '$DRAFTS_BAK'
    if [ -f '/data/user/0/$PKG/files/hub/zeta_drafts.json' ]; then
      cp -a '/data/user/0/$PKG/files/hub/zeta_drafts.json' '$DRAFTS_BAK/zeta_drafts.json'
    fi
    if [ -d '/data/user/0/$PKG/files/hub/drafts' ]; then
      cp -a '/data/user/0/$PKG/files/hub/drafts' '$DRAFTS_BAK/drafts'
    fi
    rm -rf '/data/user/0/$PKG/files/hub/zeta_drafts.json' '/data/user/0/$PKG/files/hub/drafts'
  "
}

restore_drafts() {
  emu_sh "
    [ -d '$DRAFTS_BAK' ] || exit 0
    data='/data/user/0/$PKG'
    hub=\"\$data/files/hub\"
    rm -rf \"\$hub/zeta_drafts.json\" \"\$hub/drafts\"
    if [ -f '$DRAFTS_BAK/zeta_drafts.json' ]; then
      mkdir -p \"\$hub\"
      cp -a '$DRAFTS_BAK/zeta_drafts.json' \"\$hub/zeta_drafts.json\"
    fi
    if [ -d '$DRAFTS_BAK/drafts' ]; then
      mkdir -p \"\$hub\"
      cp -a '$DRAFTS_BAK/drafts' \"\$hub/drafts\"
    fi
    if [ -d \"\$hub\" ] && [ -d \"\$data\" ]; then
      u=\$(stat -c %u:%g \"\$data\")
      ctx=\$(stat -c %C \"\$data\")
      chown -R \"\$u\" \"\$hub\" 2>/dev/null || true
      chcon -R \"\$ctx\" \"\$hub\" 2>/dev/null || true
    fi
    rm -rf '$DRAFTS_BAK'
  " >/dev/null 2>&1 || true
}

cmd_launch() {
  enforce_emu_env
  local build=1 main_mode=0 clean_data=0 custom_evidence=''
  while [[ $# -gt 0 ]]; do
    case $1 in
      --no-build) build=0 ;;
      --main) main_mode=1 ;;
      --clean-data) clean_data=1 ;;
      --evidence-dir)
        [[ $# -ge 2 ]] || { echo "verify-zeta launch: --evidence-dir requires a path" >&2; exit 2; }
        custom_evidence=$2
        shift
        ;;
      *)
        echo "verify-zeta launch: unknown option '$1'" >&2
        exit 2
        ;;
    esac
    shift
  done

  # Refuse to double-drive an already live verification session.
  if [[ -f $STATE_FILE ]]; then
    local old_pid='' old_start='' old_run=''
    # shellcheck disable=SC1090
    source "$STATE_FILE" || true
    old_pid=${SSHD_PID:-}
    old_start=${SSHD_START:-}
    old_run=${RUN_ID:-unknown}
    if proc_matches "$old_pid" "$old_start"; then
      echo "verify-zeta: session $old_run is already active (sshd pid=$old_pid, state=$STATE_FILE). Run 'doctor' or 'cleanup' first." >&2
      exit 1
    fi
    echo "verify-zeta: clearing stale state file from ended session $old_run" >&2
    rm -f "$STATE_FILE"
  fi

  command -v jq >/dev/null 2>&1 || { echo "verify-zeta: missing required tool 'jq'" >&2; exit 1; }
  command -v ssh-keygen >/dev/null 2>&1 || { echo "verify-zeta: missing required tool 'ssh-keygen'" >&2; exit 1; }
  local sshd_bin
  sshd_bin=$(zeta_sshd_bin)

  RUN_ID="$(date +%Y%m%d-%H%M%S)-$$"
  RUN_TMP="/tmp/zv-$RUN_ID"
  RUN_HOME="$RUN_TMP/home"
  EVIDENCE_DIR="${custom_evidence:-${ZETA_VERIFY_EVIDENCE:-$ZETA_ROOT/build/verify-zeta/$RUN_ID}}"
  DISPLAY_MODE=$([[ $main_mode == 1 ]] && echo main || echo vd)
  DISPLAY_ID=''
  TARGET_DISPLAY=0
  SSH_PORT=''
  SSHD_PID=''
  SSHD_START=''
  HOST_KEY=''
  APK_SHA256=''
  RUN_T0=''
  local lease_held=0 emu_started=0 vd_started=0 reverse_set=0

  launch_rollback() {
    local rc=$?
    set +e
    trap - EXIT
    if ((rc != 0)); then
      echo "verify-zeta launch: failed (exit $rc), cleaning up partial resources..." >&2
      if ((vd_started)); then
        restore_drafts
        vd_cmd stop >/dev/null 2>&1 || true
      fi
      if ((reverse_set)) && [[ -n $SSH_PORT ]]; then
        emu_adb reverse --remove "tcp:$SSH_PORT" >/dev/null 2>&1 || true
      fi
      if [[ -n $SSHD_PID ]] && proc_matches "$SSHD_PID" "$SSHD_START"; then
        stop_pid_gracefully "$SSHD_PID" "$SSHD_START"
      fi
      reap_fixture_daemons "${RUN_TMP:-}" "${RUN_HOME:-}/.cache/zeta-dev/core" "${RUN_HOME:-}/.cache/zeta-dev/hosts"
      if ((lease_held)); then
        "$ZETA_ROOT/tools/phone-lock" --release >/dev/null 2>&1 || true
      elif ((emu_started)); then
        "$ZETA_ROOT/tools/emu" release >/dev/null 2>&1 || true
      fi
      rm -rf "$RUN_TMP"
      rm -f "$STATE_FILE"
    fi
    exit "$rc"
  }
  trap launch_rollback EXIT

  mkdir -p "$RUN_TMP/bin" "$RUN_HOME/.cache/zeta-dev/bin" "$RUN_HOME/.cache/zeta-dev/hosts" "$EVIDENCE_DIR"

  # 1. Build binaries before holding the emulator lease.
  if ((build)); then
    echo "verify-zeta: building :app:assembleDebug and tools/vd..."
    "$ZETA_ROOT/tools/gradle" -q --console=plain :app:assembleDebug
    "$ZETA_ROOT/tools/vd" --build-only
  else
    [[ -f "$ZETA_ROOT/app/build/outputs/apk/debug/app-debug.apk" ]] || {
      echo "verify-zeta: --no-build set but app/build/outputs/apk/debug/app-debug.apk is missing" >&2
      exit 1
    }
    "$ZETA_ROOT/tools/vd" --build-only
  fi

  echo "verify-zeta: building isolated fake-agy and zeta-helper..."
  (cd "$ZETA_ROOT" && go build -o "$RUN_TMP/bin/fake-agy" ./tools/fake-agy)
  (cd "$ZETA_ROOT" && go build -o "$RUN_HOME/.cache/zeta-dev/bin/zeta-helper" ./helper)
  cp "$RUN_HOME/.cache/zeta-dev/bin/zeta-helper" "$RUN_TMP/bin/zeta-phone-use"

  seed_demo_workspace "$RUN_HOME"
  write_default_scenario "$RUN_HOME"

  # 2. Acquire exclusive emulator lease & ensure emulator is booted and rooted.
  "$ZETA_ROOT/tools/phone-lock" emu
  lease_held=1
  "$ZETA_ROOT/tools/emu" start
  emu_started=1
  zeta_check_adb_device "$EMU_SERIAL"

  # 3. Install debug APK and prepare clean baseline on emulator.
  "$ZETA_ROOT/tools/install.sh" --no-build
  APK_SHA256=$(sha256sum "$ZETA_ROOT/app/build/outputs/apk/debug/app-debug.apk" | cut -d' ' -f1)
  RUN_T0=$(emu_sh 'date +%s' | tr -d '\r')

  if ((clean_data)); then
    echo "verify-zeta: wiping $PKG data (--clean-data)..."
    emu_sh "pm clear $PKG" >/dev/null
  fi
  emu_sh "pm grant $PKG android.permission.POST_NOTIFICATIONS >/dev/null 2>&1 || true"

  vd_cmd stop >/dev/null 2>&1 || true
  local i vd_out
  for i in $(seq 1 10); do
    [[ $(vd_cmd status) == "虚拟屏不在" ]] && break
    sleep 0.5
  done
  vd_out=$(vd_cmd start)
  vd_started=1
  DISPLAY_ID=$(grep -oE '^虚拟屏 [0-9]+' <<<"$vd_out" | grep -oE '[0-9]+' || true)
  [[ -n $DISPLAY_ID ]] || { echo "verify-zeta: failed to parse DISPLAY_ID from: $vd_out" >&2; exit 1; }
  TARGET_DISPLAY=$([[ $main_mode == 1 ]] && echo 0 || echo "$DISPLAY_ID")

  ensure_zeta_xml
  vd_cmd prefs-set "phoneDisplay:int=$DISPLAY_ID" >/dev/null
  backup_drafts

  # 4. Start isolated workstation loopback sshd + adb reverse.
  SSH_PORT=$(zeta_pick_port)
  local env_line="HOME=$RUN_HOME ZETA_NAME=zeta-dev ZETA_AGY_BIN=$RUN_TMP/bin/fake-agy FAKE_AGY_MCP_BIN=$RUN_TMP/bin/zeta-phone-use"
  HOST_KEY=$(zeta_sshd_fixture "$sshd_bin" "$RUN_TMP" "$SSH_PORT" "$env_line")
  "$sshd_bin" -D -e -f "$RUN_TMP/sshd_config" >"$RUN_TMP/sshd.log" 2>&1 </dev/null &
  SSHD_PID=$!
  SSHD_START=$(zeta_proc_start "$SSHD_PID")
  for i in $(seq 1 50); do
    ss -Hltn "sport = :$SSH_PORT" 2>/dev/null | grep -q . && break
    if ((i >= 50)) || ! proc_matches "$SSHD_PID" "$SSHD_START"; then
      echo "verify-zeta: isolated sshd failed to listen on 127.0.0.1:$SSH_PORT" >&2
      cat "$RUN_TMP/sshd.log" >&2 || true
      exit 1
    fi
    sleep 0.1
  done
  emu_adb reverse "tcp:$SSH_PORT" "tcp:$SSH_PORT" >/dev/null
  reverse_set=1

  # 5. Point Zeta at isolated remote host and authorize Zeta's SSH public key.
  local user_name
  user_name=$(id -un)
  vd_cmd hub-prefs-set \
    "remoteHosts=[{\"id\":\"r-verify\",\"name\":\"验证主机\",\"target\":\"${user_name}@127.0.0.1:${SSH_PORT}\",\"home\":\"${RUN_HOME}\",\"cwd\":\"${RUN_HOME}/demo\",\"via\":\"direct\",\"hostKey\":\"${HOST_KEY}\"}]" \
    "backend=r-verify" >/dev/null

  local pub=''
  pub=$(emu_sh "cat '$TEST_PUB' 2>/dev/null" | tr -d '\r' || true)
  if [[ -z $pub ]]; then
    if ((main_mode)); then
      emu_sh "input keyevent KEYCODE_WAKEUP; wm dismiss-keyguard" >/dev/null 2>&1 || true
      vd_cmd launch --main >/dev/null
    else
      vd_cmd launch >/dev/null
    fi
    for i in $(seq 1 40); do
      pub=$(emu_sh "cat '$TEST_PUB' 2>/dev/null" | tr -d '\r' || true)
      [[ -n $pub ]] && break
      sleep 0.5
    done
    [[ -n $pub ]] || { echo "verify-zeta: timed out waiting for $TEST_PUB" >&2; exit 1; }
    emu_sh "am force-stop $PKG" >/dev/null
  fi
  printf '%s\n' "$pub" >"$RUN_HOME/.ssh/authorized_keys"
  chmod 600 "$RUN_HOME/.ssh/authorized_keys"

  # 6. Launch app on target display, enable accessibility, and wait for full readiness.
  if ((main_mode)); then
    emu_sh "input keyevent KEYCODE_WAKEUP; wm dismiss-keyguard" >/dev/null 2>&1 || true
    vd_cmd launch --main >/dev/null
  else
    vd_cmd launch >/dev/null
  fi
  enable_accessibility

  local ssh_ok=0
  for i in $(seq 1 60); do
    if grep -q 'Accepted publickey' "$RUN_TMP/sshd.log" 2>/dev/null; then
      ssh_ok=1
      break
    fi
    sleep 0.5
  done
  if ((ssh_ok == 0)); then
    echo "verify-zeta: Zeta did not complete SSH auth to 127.0.0.1:$SSH_PORT within 30s" >&2
    cat "$RUN_TMP/sshd.log" >&2 || true
    exit 1
  fi

  local ui_ok=0 snap=''
  for i in $(seq 1 40); do
    if snap=$(read_nodes_json_ro "$TARGET_DISPLAY" 2>/dev/null) && \
       jq -e '(.nodes | type) == "array" and (.nodes | length) > 0' <<<"$snap" >/dev/null 2>&1; then
      ui_ok=1
      break
    fi
    sleep 0.5
  done
  if ((ui_ok == 0)); then
    echo "verify-zeta: UiNodes did not become readable on display $TARGET_DISPLAY within 20s" >&2
    exit 1
  fi

  # Ensure we start on a clean empty new chat.
  emu_sh "am start --user 0 --display $TARGET_DISPLAY --activity-single-top -n $COMPONENT --ez com.dzshzx.zeta.extra.NEW_CHAT true >/dev/null"
  for i in $(seq 1 20); do
    if snap=$(read_nodes_json_ro "$TARGET_DISPLAY" 2>/dev/null) && \
       jq -e '(.nodes // []) | any(((.text // "") | test("开始新对话|告诉 ")) or ((.desc // "") | test("历史对话")))' <<<"$snap" >/dev/null 2>&1; then
      break
    fi
    sleep 0.5
  done

  touch "$RUN_TMP/turn.mark"
  save_state
  trap - EXIT

  local app_pid
  app_pid=$(emu_sh "pidof $PKG" | tr -d '\r' | awk '{print $1}')
  cat <<EOF
READY
RUN_ID=$RUN_ID
EVIDENCE_DIR=$EVIDENCE_DIR
STATE_FILE=$STATE_FILE
DISPLAY_MODE=$DISPLAY_MODE
DISPLAY_ID=$DISPLAY_ID
TARGET_DISPLAY=$TARGET_DISPLAY
SSH_PORT=$SSH_PORT
SSHD_PID=$SSHD_PID
APP_PID=$app_pid
HOST_ID=r-verify
EOF
}

cmd_doctor() {
  local fail=0
  ok() { printf '[OK] %s\n' "$1"; }
  bad() { printf '[FAIL] %s\n' "$1"; fail=1; }

  if [[ ! -f $STATE_FILE ]]; then
    bad "session state missing: $STATE_FILE (run 'launch' first)"
    exit 1
  fi
  # shellcheck disable=SC1090
  source "$STATE_FILE"
  ok "session state loaded: RUN_ID=${RUN_ID:-?} mode=${DISPLAY_MODE:-?} display=${TARGET_DISPLAY:-?}"

  # 1. Emulator online, booted, root.
  local adb_state boot_done uid
  adb_state=$(emu_adb get-state 2>/dev/null | tr -d '\r' || true)
  boot_done=$(emu_sh "getprop sys.boot_completed" 2>/dev/null | tr -d '\r' || true)
  uid=$(emu_sh "id -u" 2>/dev/null | tr -d '\r' || true)
  if [[ $adb_state == device && $boot_done == 1 && $uid == 0 ]]; then
    ok "emulator $EMU_SERIAL online, booted, adbd root"
  else
    bad "emulator check failed (state=${adb_state:-none} boot=${boot_done:-?} uid=${uid:-?})"
  fi

  # 2. Lease held by main and unexpired (read-only).
  local lease_file="${XDG_RUNTIME_DIR:-/tmp}/zeta-emu.lease"
  if [[ -f $lease_file ]]; then
    local lh llast _lrest now
    read -r lh llast _lrest <"$lease_file" || true
    now=$(date +%s)
    if [[ $lh == main && -n $llast ]] && ((now < llast + 900)); then
      ok "emu lease held by main (age $((now - llast))s)"
    else
      bad "emu lease invalid or expired (holder=${lh:-none} last=${llast:-0})"
    fi
  else
    bad "emu lease missing: $lease_file"
  fi

  # 3. sshd PID matches recorded start ticks & owns SSH_PORT.
  if proc_matches "${SSHD_PID:-}" "${SSHD_START:-}" && \
     ss -Hltnp "sport = :${SSH_PORT:-0}" 2>/dev/null | grep -q "pid=${SSHD_PID},"; then
    ok "isolated sshd alive (pid=$SSHD_PID) listening on 127.0.0.1:$SSH_PORT"
  else
    bad "isolated sshd missing or not listening on 127.0.0.1:${SSH_PORT:-?} (pid=${SSHD_PID:-?})"
  fi

  # 4. adb reverse present.
  if emu_adb reverse --list 2>/dev/null | grep -q "tcp:${SSH_PORT} tcp:${SSH_PORT}"; then
    ok "adb reverse active for tcp:$SSH_PORT"
  else
    bad "adb reverse missing for tcp:${SSH_PORT:-?}"
  fi

  # 5. Auth valid.
  if [[ -s "${RUN_HOME:-}/../sshd.log" || -s "${RUN_TMP:-}/sshd.log" ]] && \
     [[ -s "${RUN_HOME:-}/.ssh/authorized_keys" ]] && \
     grep -q 'Accepted publickey' "${RUN_TMP:-}/sshd.log" 2>/dev/null; then
    ok "SSH key authorized and Accepted publickey observed"
  else
    bad "SSH auth not confirmed in ${RUN_TMP:-}/sshd.log"
  fi

  # 6. App PID + libzeta_hub.so child PID alive.
  local app_pid hub_pid=''
  app_pid=$(emu_sh "pidof $PKG" 2>/dev/null | tr -d '\r' | awk '{print $1}' || true)
  if [[ -n $app_pid ]]; then
    hub_pid=$(emu_sh "
      for p in /proc/[0-9]*; do
        pid=\${p##*/}
        ppid=\$(awk '/^PPid:/ {print \$2}' \"\$p/status\" 2>/dev/null)
        [ \"\$ppid\" = '$app_pid' ] || continue
        case \$(readlink \"\$p/exe\" 2>/dev/null) in
          *libzeta_hub*) echo \"\$pid\"; break ;;
        esac
      done
    " 2>/dev/null | tr -d '\r' | head -n 1 || true)
  fi
  if [[ -n $app_pid && -n $hub_pid ]]; then
    ok "$PKG alive (pid=$app_pid) with zeta-hub child (pid=$hub_pid)"
  else
    bad "process check failed ($PKG pid=${app_pid:-none}, zeta-hub pid=${hub_pid:-none})"
  fi

  # 7. Installed APK matches session APK_SHA256 (and workspace build if present).
  local apk_path installed_sha='' ws_apk="$ZETA_ROOT/app/build/outputs/apk/debug/app-debug.apk" ws_sha=''
  apk_path=$(emu_sh "pm path $PKG" 2>/dev/null | tr -d '\r' | sed -n 's/^package://p' | head -n 1 || true)
  [[ -z $apk_path ]] || installed_sha=$(emu_sh "sha256sum '$apk_path'" 2>/dev/null | cut -d' ' -f1 || true)
  [[ ! -f $ws_apk ]] || ws_sha=$(sha256sum "$ws_apk" | cut -d' ' -f1)
  if [[ -n $installed_sha && $installed_sha == "${APK_SHA256:-}" ]] && [[ -z $ws_sha || $installed_sha == "$ws_sha" ]]; then
    ok "installed APK sha256 matches build (${installed_sha:0:12})"
  else
    bad "APK mismatch (installed=${installed_sha:0:12} session=${APK_SHA256:0:12} workspace=${ws_sha:0:12})"
  fi

  # 8. Target display exists.
  if [[ ${DISPLAY_MODE:-vd} == main ]]; then
    ok "target display is main (0)"
  else
    local disp_ok
    disp_ok=$(emu_sh "cmd display get-displays 2>/dev/null | grep -F '{\"zeta-vd\"' | grep -oE 'Display id [0-9]+|displayId[ =][0-9]+' | head -n 1 | grep -oE '[0-9]+$'" 2>/dev/null | tr -d '\r' || true)
    if [[ -n $disp_ok && $disp_ok == "${DISPLAY_ID:-}" ]]; then
      ok "virtual display zeta-vd active (id=$disp_ok)"
    else
      bad "virtual display zeta-vd missing or changed (want=${DISPLAY_ID:-?} got=${disp_ok:-none})"
    fi
  fi

  # 9. Accessibility enabled.
  local a11y_list a11y_on
  a11y_list=$(emu_sh "settings get secure enabled_accessibility_services" 2>/dev/null | tr -d '\r' || true)
  a11y_on=$(emu_sh "settings get secure accessibility_enabled" 2>/dev/null | tr -d '\r' || true)
  if [[ $a11y_list == *"$A11Y_SERVICE"* && $a11y_on == 1 ]]; then
    ok "ZetaAccessibilityService enabled"
  else
    bad "ZetaAccessibilityService disabled (enabled=$a11y_on list=$a11y_list)"
  fi

  # 10. Live UiNodes JSON readable.
  local snap node_count=0
  if snap=$(read_nodes_json_ro "${TARGET_DISPLAY:-0}" 2>/dev/null) && \
     node_count=$(jq -r 'if (.nodes | type) == "array" then (.nodes | length) else -1 end' <<<"$snap" 2>/dev/null) && \
     ((node_count > 0)); then
    ok "UiNodes live on display $TARGET_DISPLAY ($node_count nodes)"
  else
    bad "UiNodes unreadable or empty on display ${TARGET_DISPLAY:-0}"
  fi

  # 11. Evidence dir writable.
  if [[ -n ${EVIDENCE_DIR:-} && -d $EVIDENCE_DIR && -w $EVIDENCE_DIR ]]; then
    ok "evidence dir writable: $EVIDENCE_DIR"
  else
    bad "evidence dir unavailable: ${EVIDENCE_DIR:-unset}"
  fi

  return "$fail"
}

cmd_nodes() {
  enforce_emu_env
  load_state
  local args=()
  [[ $DISPLAY_MODE != main ]] || args+=(--main)
  vd_cmd nodes "${args[@]}" "$@"
}

cmd_wait_node() {
  enforce_emu_env
  load_state
  [[ $# -ge 1 ]] || { echo "usage: verify-zeta.sh wait-node <regex> [timeout_sec]" >&2; exit 2; }
  local re=$1 timeout=${2:-20} i snap
  for i in $(seq 1 $((timeout * 2))); do
    if snap=$(read_nodes_json_ro "$TARGET_DISPLAY" 2>/dev/null) && \
       jq -e --arg re "$re" '(.nodes // []) | any(((.tag // "") | test($re)) or ((.text // "") | test($re)) or ((.desc // "") | test($re)))' <<<"$snap" >/dev/null 2>&1; then
      return 0
    fi
    sleep 0.5
  done
  echo "verify-zeta wait-node: timed out after ${timeout}s waiting for /$re/" >&2
  return 1
}

cmd_tap_node() {
  enforce_emu_env
  load_state
  local max_x=99999
  while [[ ${1:-} == --* ]]; do
    case $1 in
      --max-x)
        [[ $# -ge 2 && $2 =~ ^[0-9]+$ ]] || { echo "usage: verify-zeta.sh tap-node [--max-x <px>] <regex> [scroll_attempts]" >&2; exit 2; }
        max_x=$2
        shift 2
        ;;
      *)
        echo "verify-zeta tap-node: unknown option '$1'" >&2
        exit 2
        ;;
    esac
  done
  [[ $# -ge 1 ]] || { echo "usage: verify-zeta.sh tap-node [--max-x <px>] <regex> [scroll_attempts]" >&2; exit 2; }
  local re=$1 max_scroll=${2:-0} i snap center x y
  for ((i = 0; i <= max_scroll; i++)); do
    snap=$(read_nodes_json_ro "$TARGET_DISPLAY")
    center=$(jq -r --arg re "$re" --argjson mx "$max_x" '
      (.nodes // [])
      | map(select((.bounds[0] < $mx) and (((.tag // "") | test($re)) or ((.text // "") | test($re)) or ((.desc // "") | test($re)))))
      | .[0] // empty
      | "\(((.bounds[0] + .bounds[2]) / 2) | floor) \(((.bounds[1] + .bounds[3]) / 2) | floor)"
    ' <<<"$snap")
    if [[ -n $center ]]; then
      x=${center%% *}
      y=${center#* }
      emu_sh "input -d $TARGET_DISPLAY tap $x $y"
      sleep 0.35
      echo "tapped $x $y (/$re/)"
      return 0
    fi
    if ((i < max_scroll)); then
      emu_sh "input -d $TARGET_DISPLAY swipe 610 2100 610 800 280"
      sleep 0.7
    fi
  done
  echo "verify-zeta tap-node: no node matched /$re/ (max_x=$max_x, after $max_scroll scroll attempts)" >&2
  return 1
}

cmd_tap() {
  enforce_emu_env
  load_state
  [[ $# == 2 ]] || { echo "usage: verify-zeta.sh tap <x> <y>" >&2; exit 2; }
  emu_sh "input -d $TARGET_DISPLAY tap $1 $2"
}

cmd_swipe() {
  enforce_emu_env
  load_state
  [[ $# == 4 || $# == 5 ]] || { echo "usage: verify-zeta.sh swipe <x1> <y1> <x2> <y2> [ms]" >&2; exit 2; }
  emu_sh "input -d $TARGET_DISPLAY swipe $1 $2 $3 $4 ${5:-280}"
}

cmd_key() {
  enforce_emu_env
  load_state
  [[ $# == 1 ]] || { echo "usage: verify-zeta.sh key <KEYCODE>" >&2; exit 2; }
  emu_sh "input -d $TARGET_DISPLAY keyevent $1"
  sleep 0.5
}

cmd_text() {
  enforce_emu_env
  load_state
  [[ $# == 1 ]] || { echo "usage: verify-zeta.sh text <ascii>" >&2; exit 2; }
  emu_sh "input -d $TARGET_DISPLAY text $(zeta_sh_quote "$1")"
}

cmd_share() {
  enforce_emu_env
  load_state
  [[ $# == 1 ]] || { echo "usage: verify-zeta.sh share <text>" >&2; exit 2; }
  local qtext
  qtext=$(zeta_sh_quote "$1")
  emu_sh "am start --user 0 --display $TARGET_DISPLAY --activity-single-top -n $COMPONENT -a android.intent.action.SEND -t text/plain --es android.intent.extra.TEXT $qtext >/dev/null"
  sleep 1.2
}

cmd_send() {
  enforce_emu_env
  load_state
  [[ $# == 1 ]] || { echo "usage: verify-zeta.sh send <text>" >&2; exit 2; }
  cmd_share "$1"
  local snap
  snap=$(read_nodes_json_ro "$TARGET_DISPLAY" 2>/dev/null || echo '{"nodes":[]}')
  if jq -e '(.nodes // []) | any(((.text // "") | test("^选择目标对话$|^继续当前对话$")))' <<<"$snap" >/dev/null 2>&1; then
    cmd_tap_node "^继续当前对话$" 0 >/dev/null
    sleep 1.0
  fi
  cmd_tap_node "^发送$" 0 >/dev/null
  echo "sent message"
}

cmd_new_chat() {
  enforce_emu_env
  load_state
  emu_sh "am start --user 0 --display $TARGET_DISPLAY --activity-single-top -n $COMPONENT --ez com.dzshzx.zeta.extra.NEW_CHAT true >/dev/null"
  cmd_wait_node "开始新对话|告诉 " 15
  echo "opened new chat"
}

cmd_open_settings() {
  enforce_emu_env
  load_state
  [[ $# == 1 ]] || { echo "usage: verify-zeta.sh open-settings <page>" >&2; exit 2; }
  local qpage
  qpage=$(zeta_sh_quote "$1")
  emu_sh "am start --user 0 --display $TARGET_DISPLAY --activity-single-top -n $COMPONENT --es com.dzshzx.zeta.extra.SETTINGS_PAGE $qpage >/dev/null"
  sleep 1.0
}

cmd_open_host_settings() {
  enforce_emu_env
  load_state
  local host=${1:-r-verify}
  local qhost
  qhost=$(zeta_sh_quote "$host")
  emu_sh "am start --user 0 --display $TARGET_DISPLAY --activity-single-top -n $COMPONENT --es com.dzshzx.zeta.extra.SETTINGS_HOST $qhost >/dev/null"
  sleep 1.2
}

cmd_set_scenario() {
  load_state
  [[ $# == 1 ]] || { echo "usage: verify-zeta.sh set-scenario <file.jsonl|builtin|default>" >&2; exit 2; }
  local dir="$RUN_HOME/.config/zeta-dev/fake-agy"
  rm -rf "$dir/marks" "$dir/scenario.jsonl.turn" "$dir/scenario.jsonl"
  mkdir -p "$dir/marks"
  case $1 in
    builtin)
      echo "scenario cleared (built-in @scenario:<preset> mode active)"
      ;;
    default)
      write_default_scenario "$RUN_HOME"
      echo "restored default 2-turn scenario"
      ;;
    *)
      [[ -f $1 ]] || { echo "verify-zeta set-scenario: file not found: $1" >&2; exit 2; }
      cp "$1" "$dir/scenario.jsonl.tmp"
      mv -f "$dir/scenario.jsonl.tmp" "$dir/scenario.jsonl"
      echo "installed scenario from $1"
      ;;
  esac
}

cmd_mark_turn() {
  load_state
  touch "$RUN_TMP/turn.mark"
  echo "marked turn reference at $RUN_TMP/turn.mark"
}

cmd_wait_turn() {
  load_state
  local want_n=${1:-1} timeout=${2:-30} hosts="$RUN_HOME/.cache/zeta-dev/hosts"
  local deadline=$((SECONDS + timeout))
  local log='' count=0 line=''
  while :; do
    log=$(find "$hosts" -mindepth 2 -maxdepth 2 -name out.jsonl -newer "$RUN_TMP/turn.mark" 2>/dev/null | xargs -r ls -t 2>/dev/null | head -n 1 || true)
    if [[ -n $log ]]; then
      count=$(grep -c '"kind":"turn_result"' "$log" 2>/dev/null || true)
      if ((count >= want_n)); then
        line=$(grep '"kind":"turn_result"' "$log" | sed -n "${want_n}p")
        printf 'LOG=%s\nRESULT=%s\n' "$log" "$line"
        return 0
      fi
    fi
    ((SECONDS < deadline)) || break
    sleep 0.5
  done
  echo "verify-zeta wait-turn: timed out after ${timeout}s waiting for turn #$want_n (latest log: ${log:-none})" >&2
  return 1
}

cmd_capture() {
  enforce_emu_env
  load_state
  [[ $# -ge 1 ]] || { echo "usage: verify-zeta.sh capture <label> [must_match_regex...]" >&2; exit 2; }
  local label=$1
  shift
  [[ $label =~ ^[A-Za-z0-9._-]+$ ]] || { echo "verify-zeta capture: invalid label '$label'" >&2; exit 2; }
  mkdir -p "$EVIDENCE_DIR"
  local png="$EVIDENCE_DIR/${label}.png"
  local nodes_file="$EVIDENCE_DIR/${label}.nodes.json"
  local manifest="$EVIDENCE_DIR/manifest.jsonl"
  local shot_args=()
  [[ $DISPLAY_MODE != main ]] || shot_args+=(--main)
  vd_cmd shot "${shot_args[@]}" "$png" >/dev/null
  read_nodes_json_ro "$TARGET_DISPLAY" >"$nodes_file"

  [[ -s $png ]] || { echo "verify-zeta capture: empty screenshot $png" >&2; return 1; }
  jq -e '(.nodes | type) == "array" and (.nodes | length) > 0' "$nodes_file" >/dev/null || {
    echo "verify-zeta capture: invalid or empty semantic tree $nodes_file" >&2
    return 1
  }

  local re
  for re in "$@"; do
    if ! jq -e --arg re "$re" '(.nodes // []) | any(((.tag // "") | test($re)) or ((.text // "") | test($re)) or ((.desc // "") | test($re)))' "$nodes_file" >/dev/null; then
      echo "verify-zeta capture: [$label] missing required node regex /$re/" >&2
      jq -r '(.nodes // [])[:25][] | "  tag=\(.tag) text=\(.text) desc=\(.desc)"' "$nodes_file" >&2 || true
      return 1
    fi
  done

  local count
  count=$(jq '.nodes | length' "$nodes_file")
  jq -cn \
    --arg ts "$(date -Is)" \
    --arg label "$label" \
    --arg png "${label}.png" \
    --arg nodes "${label}.nodes.json" \
    --argjson display "$TARGET_DISPLAY" \
    --argjson node_count "$count" \
    '{ts:$ts,label:$label,png:$png,nodes:$nodes,display:$display,node_count:$node_count}' >>"$manifest"
  echo "captured $png and $nodes_file ($count nodes)"
}

cmd_reset() {
  enforce_emu_env
  load_state
  enable_accessibility
  write_default_scenario "$RUN_HOME"
  emu_sh "am start --user 0 --display $TARGET_DISPLAY --activity-single-top -n $COMPONENT --ez com.dzshzx.zeta.extra.NEW_CHAT true >/dev/null"
  cmd_wait_node "开始新对话|告诉 " 15
  touch "$RUN_TMP/turn.mark"
  echo "reset to baseline empty chat"
}

cmd_host_sh() {
  load_state
  [[ $# == 1 ]] || { echo "usage: verify-zeta.sh host-sh '<cmd>'" >&2; exit 2; }
  env -u CODEX_HOME -u AGY_HOME \
    HOME="$RUN_HOME" \
    XDG_CONFIG_HOME="$RUN_HOME/.config" \
    ZETA_NAME=zeta-dev \
    ZETA_AGY_BIN="$RUN_TMP/bin/fake-agy" \
    FAKE_AGY_MCP_BIN="$RUN_TMP/bin/zeta-phone-use" \
    bash -c "$1"
}

cmd_helper_cli() {
  local ev_name='' from_install_dir=0 stdin_data='' has_stdin=0 keep_home=''
  while [[ $# -gt 0 ]]; do
    case $1 in
      --evidence)
        [[ $# -ge 2 ]] || { echo "verify-zeta helper-cli: --evidence requires a name" >&2; exit 2; }
        ev_name=$2
        shift
        ;;
      --from-install-dir) from_install_dir=1 ;;
      --stdin)
        [[ $# -ge 2 ]] || { echo "verify-zeta helper-cli: --stdin requires a value" >&2; exit 2; }
        stdin_data=$2
        has_stdin=1
        shift
        ;;
      --home)
        [[ $# -ge 2 ]] || { echo "verify-zeta helper-cli: --home requires a dir" >&2; exit 2; }
        keep_home=$2
        shift
        ;;
      --)
        shift
        break
        ;;
      *)
        echo "verify-zeta helper-cli: unknown option '$1' (pass zeta-helper args after '--')" >&2
        exit 2
        ;;
    esac
    shift
  done
  [[ $# -ge 1 ]] || { echo "usage: verify-zeta.sh helper-cli [--evidence <name>] [--from-install-dir] [--stdin '<str>'] [--home <dir>] -- <args...>" >&2; exit 2; }

  # Determine evidence destination (active session evidence dir, or standalone build/verify-zeta/cli-<ts>).
  local ev_root=''
  if [[ -f $STATE_FILE ]]; then
    # shellcheck disable=SC1090
    source "$STATE_FILE" || true
    ev_root=${EVIDENCE_DIR:-}
  fi
  [[ -n $ev_root ]] || ev_root="${ZETA_VERIFY_EVIDENCE:-$ZETA_ROOT/build/verify-zeta/cli-$(date +%Y%m%d-%H%M%S)}"

  local cli_tmp='' cli_home='' own_tmp=0
  if [[ -n $keep_home ]]; then
    cli_home=$keep_home
    mkdir -p "$cli_home"
  else
    cli_tmp=$(mktemp -d /tmp/zv-cli-XXXXXX)
    cli_home="$cli_tmp/h"
    mkdir -p "$cli_home"
    own_tmp=1
  fi
  local core_dir="$cli_home/.cache/zeta-dev/c"
  mkdir -p "$core_dir"

  # Locate or build zeta-helper binary.
  local src_bin=''
  if [[ -n ${RUN_HOME:-} && -x "${RUN_HOME}/.cache/zeta-dev/bin/zeta-helper" ]]; then
    src_bin="${RUN_HOME}/.cache/zeta-dev/bin/zeta-helper"
  else
    mkdir -p "$ZETA_ROOT/build/verify-zeta-bin"
    src_bin="$ZETA_ROOT/build/verify-zeta-bin/zeta-helper"
    if [[ ! -x $src_bin || "$ZETA_ROOT/go.mod" -nt $src_bin || -n $(find "$ZETA_ROOT/helper" -name '*.go' -newer "$src_bin" -print -quit 2>/dev/null) ]]; then
      (cd "$ZETA_ROOT" && go build -o "${src_bin}.tmp.$$" ./helper && mv -f "${src_bin}.tmp.$$" "$src_bin")
    fi
  fi

  local run_bin=$src_bin
  if ((from_install_dir)); then
    mkdir -p "$cli_home/.cache/zeta-dev/bin"
    cp "$src_bin" "$cli_home/.cache/zeta-dev/bin/zeta-helper"
    chmod 755 "$cli_home/.cache/zeta-dev/bin/zeta-helper"
    run_bin="$cli_home/.cache/zeta-dev/bin/zeta-helper"
  fi

  local out_file err_file rc=0
  out_file=$(mktemp /tmp/zv-out-XXXXXX)
  err_file=$(mktemp /tmp/zv-err-XXXXXX)
  if ((has_stdin)); then
    printf '%s' "$stdin_data" | env -u CODEX_HOME -u AGY_HOME -u AGENT_USAGE_DATA_DIR -u AGENT_USAGE_CONFIG -u OPENAI_BASE_URL -u OPENAI_API_KEY \
      HOME="$cli_home" \
      XDG_CONFIG_HOME="$cli_home/.config" \
      ZETA_NAME=zeta-dev \
      ZETA_CORE_DIR="$core_dir" \
      "$run_bin" "$@" >"$out_file" 2>"$err_file" || rc=$?
  else
    env -u CODEX_HOME -u AGY_HOME -u AGENT_USAGE_DATA_DIR -u AGENT_USAGE_CONFIG -u OPENAI_BASE_URL -u OPENAI_API_KEY \
      HOME="$cli_home" \
      XDG_CONFIG_HOME="$cli_home/.config" \
      ZETA_NAME=zeta-dev \
      ZETA_CORE_DIR="$core_dir" \
      "$run_bin" "$@" </dev/null >"$out_file" 2>"$err_file" || rc=$?
  fi

  # Reap any detached zeta-helper core/host-run spawned inside this disposable CLI sandbox.
  if ((own_tmp)); then
    reap_fixture_daemons "$cli_tmp" "$core_dir" "$cli_home/.cache/zeta-dev/hosts"
  elif ((from_install_dir)) && [[ -f "$core_dir/core.lock" ]]; then
    local cpid
    cpid=$(tr -dc '0-9' <"$core_dir/core.lock" 2>/dev/null || true)
    [[ ! $cpid =~ ^[0-9]+$ ]] || stop_pid_gracefully "$cpid"
  fi

  if [[ -n $ev_name ]]; then
    mkdir -p "$ev_root/cli"
    local ev_file="$ev_root/cli/${ev_name}.txt"
    {
      printf 'CMD: %s' "$run_bin"
      printf ' %q' "$@"
      printf '\nHOME: %s\nEXIT_CODE: %d\n--- STDOUT ---\n' "$cli_home" "$rc"
      cat "$out_file"
      printf '\n--- STDERR ---\n'
      cat "$err_file"
      printf '\n'
    } >"$ev_file"
    echo "saved CLI evidence: $ev_file (exit=$rc)" >&2
  fi

  cat "$out_file"
  [[ ! -s $err_file ]] || cat "$err_file" >&2
  rm -f "$out_file" "$err_file"
  ((own_tmp == 0)) || rm -rf "$cli_tmp"
  return "$rc"
}

cmd_cleanup() {
  enforce_emu_env
  if [[ ! -f $STATE_FILE ]]; then
    echo "verify-zeta cleanup: no active session state at $STATE_FILE (nothing to tear down)"
    return 0
  fi
  # shellcheck disable=SC1090
  source "$STATE_FILE"
  set +e

  # 1. Preserve crash log if the debug package crashed during the run.
  if [[ -n ${EVIDENCE_DIR:-} && -d $EVIDENCE_DIR && -n ${RUN_T0:-} ]]; then
    local crashes
    crashes=$(emu_sh "logcat -d -b crash -t '${RUN_T0}.000'" 2>/dev/null)
    awk -v p="Process: $PKG," 'NR == FNR { if (index($0, p)) pids[$3] = 1; next } $3 in pids' \
      <(printf '%s\n' "$crashes") <(printf '%s\n' "$crashes") >"$EVIDENCE_DIR/crash.txt"
    [[ -s $EVIDENCE_DIR/crash.txt ]] || rm -f "$EVIDENCE_DIR/crash.txt"
  fi

  # 2. Disconnect Android client and reverse tunnel FIRST so nothing can reconnect or respawn core.
  restore_drafts
  vd_cmd stop >/dev/null 2>&1 || true
  if [[ -n ${SSH_PORT:-} ]]; then
    emu_adb reverse --remove "tcp:$SSH_PORT" >/dev/null 2>&1 || true
  fi

  # 3. Stop ONLY our recorded sshd PID (verified by start ticks) and any detached daemons inside RUN_TMP.
  if [[ -n ${SSHD_PID:-} ]] && proc_matches "$SSHD_PID" "${SSHD_START:-}"; then
    stop_pid_gracefully "$SSHD_PID" "${SSHD_START:-}"
  fi
  reap_fixture_daemons "${RUN_TMP:-}" "${RUN_HOME:-}/.cache/zeta-dev/core" "${RUN_HOME:-}/.cache/zeta-dev/hosts"
  sleep 0.2
  reap_fixture_daemons "${RUN_TMP:-}" "${RUN_HOME:-}/.cache/zeta-dev/core" "${RUN_HOME:-}/.cache/zeta-dev/hosts"

  # 4. Release phone-lock lease and emulator hold.
  "$ZETA_ROOT/tools/phone-lock" --release >/dev/null 2>&1 || true

  # 5. Remove scratch dir and state file — NEVER touch EVIDENCE_DIR.
  [[ -z ${RUN_TMP:-} ]] || rm -rf "$RUN_TMP"
  rm -f "$STATE_FILE"

  local ev_count=0
  if [[ -n ${EVIDENCE_DIR:-} && -d $EVIDENCE_DIR ]]; then
    ev_count=$(find "$EVIDENCE_DIR" -type f | wc -l | tr -d ' ')
  fi
  echo "CLEANUP_OK"
  echo "EVIDENCE_DIR=${EVIDENCE_DIR:-none}"
  echo "EVIDENCE_FILES=$ev_count"
}

usage() {
  cat <<'EOF'
Usage: verify-zeta.sh <command> [args...]

Session lifecycle:
  launch [--no-build] [--main] [--clean-data] [--evidence-dir <dir>]
  doctor
  reset
  cleanup

UI driving (uses active session display):
  nodes [--json] [regex]
  wait-node <regex> [timeout_sec]
  tap-node [--max-x <px>] <regex> [scroll_attempts]
  tap <x> <y>
  swipe <x1> <y1> <x2> <y2> [ms]
  key <KEYCODE>
  text <ascii>
  share <utf8_text>
  send <utf8_text>
  new-chat
  open-settings <Appearance|Permissions|Phone|Diagnostics|Storage|Backup|RemoteHosts|SshKeys|License|OpenSource|Credits|Update>
  open-host-settings [host_id]
  capture <label> [must_match_regex...]

Fixture & host inspection:
  set-scenario <path.jsonl|builtin|default>
  mark-turn
  wait-turn [turn_n] [timeout_sec]
  host-sh '<shell command>'

Isolated host CLI (works with or without an active emulator session):
  helper-cli [--evidence <name>] [--from-install-dir] [--stdin '<str>'] [--home <dir>] -- <zeta-helper args...>
EOF
}

cmd=${1:-}
[[ -n $cmd ]] || { usage; exit 2; }
shift
case $cmd in
  launch) cmd_launch "$@" ;;
  doctor) cmd_doctor "$@" ;;
  nodes) cmd_nodes "$@" ;;
  wait-node) cmd_wait_node "$@" ;;
  tap-node) cmd_tap_node "$@" ;;
  tap) cmd_tap "$@" ;;
  swipe) cmd_swipe "$@" ;;
  key) cmd_key "$@" ;;
  text) cmd_text "$@" ;;
  share) cmd_share "$@" ;;
  send) cmd_send "$@" ;;
  new-chat) cmd_new_chat "$@" ;;
  open-settings) cmd_open_settings "$@" ;;
  open-host-settings) cmd_open_host_settings "$@" ;;
  set-scenario) cmd_set_scenario "$@" ;;
  mark-turn) cmd_mark_turn "$@" ;;
  wait-turn) cmd_wait_turn "$@" ;;
  capture) cmd_capture "$@" ;;
  reset) cmd_reset "$@" ;;
  host-sh) cmd_host_sh "$@" ;;
  helper-cli) cmd_helper_cli "$@" ;;
  cleanup) cmd_cleanup "$@" ;;
  -h | --help | help) usage ;;
  *) echo "verify-zeta: unknown command '$cmd'" >&2; usage >&2; exit 2 ;;
esac
