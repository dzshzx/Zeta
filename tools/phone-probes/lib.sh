# shellcheck shell=bash disable=SC2034 # 这里的变量给 source 它的脚本用
# 测量、截图脚本（tools/phone-probes/）的公用部分。脚本开头 source 它：
#   . "$ZETA_ROOT/tools/phone-probes/lib.sh"
# 用的是 tools/phone-run 给的 vd、android、$ZETA_ROOT；函数在 set -euo pipefail 下也能用。

HERE=$ZETA_ROOT/tools/phone-probes
# shellcheck source=tools/config.sh
. "$ZETA_ROOT/tools/config.sh"

# probe_adb：按 tools/phone-run 选定的目标设备序列号调用 adb。
probe_adb() {
  local serial=${ZETA_TARGET_SERIAL:-$(zeta_device_serial "${ZETA_DEVICE:-emu}")}
  "$ADB" -s "$serial" "$@"
}

# 聊天页的输入框、发送键（整屏 1220×2656 的坐标，冷启动后的新对话页）
INPUT_X=320 INPUT_Y=2418 SEND_X=1091 SEND_Y=2548

# 顶栏右边的“更多”和它弹出的菜单的第一项“新对话”
MORE_X=1102 MORE_Y=84 NEW_X=863 NEW_Y=268
# menu_item <x> <y>：打开“更多”，点菜单里的一项
menu_item() {
  vd tap $MORE_X $MORE_Y >/dev/null
  sleep 1
  vd tap "$1" "$2" >/dev/null
}
# 冷启动可能停在别的对话上（还可能正在跑）：开一个空的新对话
new_chat() {
  menu_item $NEW_X $NEW_Y
  sleep 1.5
}

# send <文字>：在聊天页的输入框里输入并发送（vd text 只能输 ASCII，%s 输成空格）。冷启动后头几秒的点按和输入会整个丢掉，
# 所以不靠固定的停顿：等有控件的文字和要发的完全一样才点发送；输入框里有东西可发时右下角的键是「发送」，
# 发出去、输入框清空后换成「停止」或「按住说话」，等它不再是「发送」才算发出。等不到就重来，三轮都不成就截图退出。
# 发送键隔 10 秒还在才重点：点早了可能落在发出后换上的「停止」上。
send() {
  local want=${1//%s/ } i
  for ((i = 1; ; i++)); do
    vd tap $INPUT_X $INPUT_Y >/dev/null
    vd text "$1"
    composer_shows "$want" 5 && break
    ((i < 3)) || { echo "输入框里等不到「$want」"; vd shot send-typed.png >/dev/null; exit 1; }
  done
  for ((i = 1; ; i++)); do
    vd tap $SEND_X $SEND_Y >/dev/null
    send_key_gone 10 && return 0
    ((i < 3)) || { echo "点了 3 次发送键，输入框还没清空"; vd shot send-stuck.png >/dev/null; exit 1; }
  done
}

# composer_shows <文字> <最多等几秒>：等测试屏上有控件的文字正好是它（输入框里打好的字）
composer_shows() {
  local i
  for ((i = 0; i < $2 * 2; i++)); do
    vd nodes | awk -F'\t' -v w="$1" '$3 == w { found = 1 } END { exit !found }' && return 0
    sleep 0.5
  done
  return 1
}

# send_key_gone <最多等几秒>：等右下角的「发送」键消失
send_key_gone() {
  local i
  for ((i = 0; i < $1 * 2; i++)); do
    [[ -z $(vd nodes '^发送$') ]] && return 0
    sleep 0.5
  done
  return 1
}

# 测试版的 SSH 公钥（密钥第一次用时写出），用于给工作站临时 sshd 夹具放行。
TEST_PUB=/data/user/0/$PKG/files/zeta_ssh.pub

# 隔离的远程 SSH 测试主机夹具（工作站临时 sshd + 临时 HOME，经 adb reverse 暴露到设备 127.0.0.1）。
PROBE_TMP=''
PROBE_HOME=''
PROBE_SSH_PORT=''
PROBE_SSHD_PID=''
PROBE_HOST_KEY=''
PROBE_PHONE_BIN=''
PROBE_SSH_ALIAS=''
HOSTS=''

probe_pick_port() {
  local p
  for _ in $(seq 1 50); do
    p=$((28000 + RANDOM % 20000))
    [[ -z $(ss -Hltn "sport = :$p" 2>/dev/null) ]] && { printf '%d' "$p"; return 0; }
  done
  echo "找不到空闲本地端口" >&2
  return 1
}

# authorize_fixture_key：等测试版写出公钥，加进临时 sshd 夹具的 authorized_keys（只给临时夹具用）。
authorize_fixture_key() {
  [[ -n $PROBE_HOME ]] || { echo "尚未启动远程夹具" >&2; return 1; }
  local pub
  for _ in $(seq 40); do
    pub=$(android "cat $TEST_PUB 2>/dev/null" | tr -d '\r' || true)
    [[ -n $pub ]] && break
    sleep 0.5
  done
  [[ -n $pub ]] || { echo "测试版没写出公钥 $TEST_PUB" >&2; return 1; }
  mkdir -p "$PROBE_HOME/.ssh"
  chmod 700 "$PROBE_HOME/.ssh"
  local auth=$PROBE_HOME/.ssh/authorized_keys
  touch "$auth"
  chmod 600 "$auth"
  grep -qxF "$pub" "$auth" || printf '%s\n' "$pub" >>"$auth"
}

# start_remote_fixture [--with-phone-bin] [--no-configure]：在工作站起临时 sshd 并经 adb reverse 暴露给测试设备。
# 默认把该主机写进测试版 remoteHosts 并设为当前 backend，随后启动测试版并放行测试版公钥。
start_remote_fixture() {
  local with_phone_bin=0 configure=1
  while [[ ${1:-} == --* ]]; do
    case $1 in
      --with-phone-bin) with_phone_bin=1 ;;
      --no-configure) configure=0 ;;
      *) echo "start_remote_fixture 不支持的参数：$1" >&2; return 2 ;;
    esac
    shift
  done
  local sshd_bin
  sshd_bin=$(command -v sshd 2>/dev/null || echo /usr/sbin/sshd)
  [[ -x $sshd_bin ]] || { echo "远程测试夹具缺少 sshd（检查 /usr/sbin/sshd）" >&2; return 1; }
  PROBE_TMP=$(mktemp -d "${TMPDIR:-/tmp}/zeta-probe-XXXXXX")
  PROBE_HOME=$PROBE_TMP/home
  HOSTS=$PROBE_HOME/.cache/zeta-dev/hosts
  mkdir -p "$PROBE_HOME/.ssh" "$PROBE_TMP/bin" "$HOSTS"
  chmod 700 "$PROBE_HOME/.ssh"
  local env_line="HOME=$PROBE_HOME ZETA_NAME=zeta-dev"
  if ((with_phone_bin == 1)); then
    PROBE_PHONE_BIN=$PROBE_TMP/bin/zeta-phone-use
    (cd "$ZETA_ROOT" && go build -o "$PROBE_PHONE_BIN" ./helper)
    env_line="$env_line FAKE_CLAUDE_PHONE_BIN=$PROBE_PHONE_BIN"
  fi
  ssh-keygen -q -t ed25519 -N "" -f "$PROBE_TMP/host_key"
  PROBE_HOST_KEY=$(awk '{print $2}' "$PROBE_TMP/host_key.pub")
  PROBE_SSH_PORT=$(probe_pick_port)
  cat >"$PROBE_TMP/sshd_config" <<EOF
ListenAddress 127.0.0.1:$PROBE_SSH_PORT
HostKey $PROBE_TMP/host_key
PidFile $PROBE_TMP/sshd.pid
AuthorizedKeysFile $PROBE_HOME/.ssh/authorized_keys
StrictModes no
UsePAM no
PasswordAuthentication no
KbdInteractiveAuthentication no
PubkeyAuthentication yes
AllowAgentForwarding no
AllowTcpForwarding yes
SetEnv $env_line
Subsystem sftp internal-sftp
EOF
  "$sshd_bin" -D -e -f "$PROBE_TMP/sshd_config" >"$PROBE_TMP/sshd.log" 2>&1 &
  PROBE_SSHD_PID=$!
  local i
  for ((i = 0; i < 50; i++)); do
    ss -Hltn "sport = :$PROBE_SSH_PORT" 2>/dev/null | grep -q . && break
    kill -0 "$PROBE_SSHD_PID" 2>/dev/null || { cat "$PROBE_TMP/sshd.log" >&2; return 1; }
    sleep 0.1
  done
  probe_adb reverse "tcp:$PROBE_SSH_PORT" "tcp:$PROBE_SSH_PORT" >/dev/null
  if ((configure == 1)); then
    local user target
    user=$(id -un)
    target="$user@127.0.0.1:$PROBE_SSH_PORT"
    vd hub-prefs-set \
      "remoteHosts=[{\"id\":\"r-probe\",\"name\":\"探针主机\",\"target\":\"$target\",\"home\":\"$PROBE_HOME\",\"cwd\":\"$PROBE_HOME\",\"via\":\"direct\",\"hostKey\":\"$PROBE_HOST_KEY\"}]" \
      "backend=r-probe" >/dev/null
    vd launch >/dev/null
    authorize_fixture_key
    sleep 6
  fi
}

# install_fake_claude <剧本.jsonl>：在临时夹具 HOME 中部署假 Claude 剧本。
install_fake_claude() {
  [[ -n $PROBE_HOME ]] || { echo "尚未启动远程夹具" >&2; return 1; }
  local dir=$PROBE_HOME/.config/zeta-dev/fake-claude
  rm -rf "$dir/marks" "$dir/scenario.jsonl.turn" "$dir/scenario.jsonl"
  mkdir -p "$dir/marks"
  cp "$ZETA_ROOT/tools/fake-claude/fake-claude.sh" "$dir/fake-claude.sh"
  chmod 755 "$dir/fake-claude.sh"
  cp "$1" "$dir/scenario.jsonl.tmp"
  mv "$dir/scenario.jsonl.tmp" "$dir/scenario.jsonl"
}

stop_remote_fixture() {
  if [[ -n $PROBE_SSH_PORT ]]; then
    probe_adb reverse --remove "tcp:$PROBE_SSH_PORT" >/dev/null 2>&1 || true
    PROBE_SSH_PORT=''
  fi
  if [[ -n $PROBE_SSHD_PID ]] && kill -0 "$PROBE_SSHD_PID" 2>/dev/null; then
    kill "$PROBE_SSHD_PID" 2>/dev/null || true
    wait "$PROBE_SSHD_PID" 2>/dev/null || true
    PROBE_SSHD_PID=''
  fi
  if [[ -n $PROBE_TMP ]]; then
    rm -rf "$PROBE_TMP"
    PROBE_TMP=''
    PROBE_HOME=''
    HOSTS=''
  fi
}

# run_probe_host <命令>：在日志所在主机上跑一条 shell 命令（工作站临时夹具直接本机执行，远端别名经 ssh 执行）。
run_probe_host() {
  if [[ -n $PROBE_SSH_ALIAS ]]; then
    ssh -o BatchMode=yes -- "$PROBE_SSH_ALIAS" "$1"
  else
    bash -c "$1"
  fi
}

# find_log [--real]：把这次对话的托管日志放进 log。
# 默认找假 Claude（init 里有 fake_claude）的、最新的那份；带 --real 时排除假 Claude，只找已经答过一轮的真 Claude 日志。
# 还没有时 log 是空的。
# NEWER 设成日志所在主机上的一个文件时，只看比它新的（别的测试留下的日志就不算），
# 假 Claude 模式下其中已经答过一轮的优先：中枢查模型清单时会另起一个不发消息的假 Claude（hub/models.go 的 ModelsFor，等不到清单
# 要一分钟才收），对话答出第一轮之前选中的可能是它，wait_result 在那之前每次都重新找。
NEWER=''
log=''
find_log() {
  local mode=${1:-}
  [[ -n $HOSTS ]] || { echo "HOSTS 未设置" >&2; return 1; }
  if [[ $mode == --real ]]; then
    log=$(run_probe_host "set -- \$(find '$HOSTS' -mindepth 2 -maxdepth 2 -name out.jsonl ${NEWER:+-newer '$NEWER'} 2>/dev/null); [ \$# -gt 0 ] || exit 0; \
for f in \$(ls -t \"\$@\"); do grep -q '\"fake_claude\":true' \"\$f\" || ! grep -q '\"type\":\"result\"' \"\$f\" || { echo \"\$f\"; break; }; done; true" | tr -d '\r' || true)
    return
  fi
  local answered_first=''
  [[ -z $NEWER ]] || answered_first="answered=\$(grep -l '\"type\":\"result\"' \"\$@\"); [ -z \"\$answered\" ] || set -- \$answered; "
  log=$(run_probe_host "set -- \$(find '$HOSTS' -mindepth 2 -maxdepth 2 -name out.jsonl ${NEWER:+-newer '$NEWER'} 2>/dev/null); [ \$# -gt 0 ] || exit 0; \
set -- \$(grep -l '\"fake_claude\":true' \"\$@\"); [ \$# -gt 0 ] || exit 0; \
${answered_first}ls -t \"\$@\" | head -n 1" | tr -d '\r' || true)
}

# wait_result [--real] [--interval <秒>] <第几轮> <最多等几秒>：等到日志里有第 n 个 result（一轮结束），放进 RESULT。
# 默认找假 Claude 的日志，每 0.5 秒看一次；--real 改找真 Claude 的日志；--interval 改轮询间隔（秒）。
# 没等到时说一句、返回 1（要不要截图、退出由脚本定：截图可能照到个人数据）
RESULT=''
wait_result() {
  local mode='' interval=0.5
  while [[ ${1:-} == --* ]]; do
    case $1 in
      --real) mode=--real ;;
      --interval) interval=$2; shift ;;
      *) break ;;
    esac
    shift
  done
  local n=$1 seconds=$2 count=0
  local deadline=$((SECONDS + seconds))
  while :; do
    if [[ $mode == --real ]]; then
      [[ -n $log ]] || find_log --real
    else
      ((${count:-0} > 0)) || find_log
    fi
    [[ -n $log ]] && count=$(run_probe_host "grep -c '\"type\":\"result\"' '$log'" | tr -d '\r' || true)
    if ((${count:-0} >= n)); then
      RESULT=$(run_probe_host "grep '\"type\":\"result\"' '$log' | sed -n '${n}p'")
      return 0
    fi
    ((SECONDS < deadline)) || break
    sleep "$interval"
  done
  if [[ $mode == --real ]]; then
    echo "第 $n 轮 $seconds 秒没等到回答（日志：${log:-还没找到托管日志}）"
  else
    echo "第 $n 轮 $seconds 秒没等到 result（日志：${log:-还没有假 Claude 的日志，测试版起的可能是真的 claude}）"
  fi
  return 1
}

# 前台的 Activity（「包名/类名」），不在前台时空
resumed() { android "dumpsys activity activities | grep -E 'ResumedActivity'" | grep -o "$PKG/[A-Za-z0-9_.]*" | head -1; }

# 收掉远程主机上会话记录里带 $1（grep -E 的模式）的测试对话：先按会话 ID 找到接着它的托管进程并结束，再删托管目录和会话记录
# （托管进程的输出里没有用户发的话，只有会话 ID）。
# 只删会话记录不够：进程还在跑或在等确认时，测试版下次冷启动会把它接回来放在后台，挡住别人的测试，
# 账号页也会因为「还有对话在进行」不让换号。进程先收 TERM（Claude Code 借此放掉手里的锁），5 秒内没退出再 KILL。
reap_marked() {
  run_probe_host "for f in \$(grep -lE '$1' \"\$HOME\"/.claude/projects/*/*.jsonl 2>/dev/null); do
    id=\${f##*/}; id=\${id%.jsonl}
    for o in \$(grep -l \"\$id\" '$HOSTS'/*/out.jsonl 2>/dev/null); do
      d=\${o%/out.jsonl}; p=\$(sed -n 's/.*\"pid\":\([0-9][0-9]*\).*/\1/p' \"\$d/meta.json\" 2>/dev/null)
      if [ -n \"\$p\" ] && kill \"\$p\" 2>/dev/null; then
        n=0; while kill -0 \"\$p\" 2>/dev/null && [ \$n -lt 50 ]; do sleep 0.1; n=\$((n + 1)); done
        kill -9 \"\$p\" 2>/dev/null
      fi
      rm -rf \"\$d\"; echo \"结束托管进程 \${d##*/}\"; done
    rm -rf \"\$f\" \"\${f%.jsonl}\"; echo \"删掉测试会话 \$id\"; done; true"
}

# end_pids <进程号…>：结束设备上的这些进程，等它们都不在了才返回；5 秒后还有在的就失败，并列出是哪几个。
# 一起结束的进程常常互相带着退（比如同一条 SSH 连接的几个进程，前一个结束后一个跟着退出），轮到时已经不在的不算失败。
end_pids() {
  android "kill $* 2>/dev/null; n=0; while [ \$n -lt 50 ]; do left=; for p in $*; do [ -d /proc/\$p ] && left=\"\$left \$p\"; done; [ -z \"\$left\" ] && exit 0; sleep 0.1; n=\$((n + 1)); done; echo \"进程还在：\$left\" >&2; exit 1"
}

# cpu_warm_up <剧本>：量 CPU 的脚本的开头：起工作站临时远程夹具、放假 Claude 的 <剧本>，开个新对话、记下测试版的进程号 pid，
# 答完第一轮（预热）再清零帧数，之后发的第二轮由脚本用 measure_cpu 量
cpu_warm_up() {
  trap stop_remote_fixture EXIT
  start_remote_fixture
  install_fake_claude "$1"
  NEWER=$PROBE_TMP/mark
  touch "$NEWER"
  new_chat
  pid=$(android "pidof $PKG" | tr -d '\r')
  [[ -n $pid ]] || { echo "测试版没在跑"; exit 1; }
  send warm
  wait_result 1 60
  sleep 3
  android "dumpsys gfxinfo $PKG reset" >/dev/null
}
# app_threads：测试版（进程号 $pid）每个线程的「线程号 名字 CPU 节拍（用户态加内核态）」
app_threads() {
  android "cd /proc/$pid/task && for t in *; do echo \"\$t \$(tr ' ' _ < \$t/comm) \$(sed 's/.*) //' \$t/stat | cut -d' ' -f12,13)\"; done" |
    tr -d '\r' | awk '{ print $1, $2, $3 + $4 }'
}
# measure_cpu <序号> <标题>：等第 <序号> 轮答完，打印这段时间按线程名合计的 CPU（节拍是 10 毫秒）和前 6 名
measure_cpu() {
  local start=$SECONDS
  app_threads >before
  wait_result "$1" 90
  app_threads >after
  awk -v title="$2" -v secs=$((SECONDS - start)) 'NR == FNR { a[$1] = $3; next } { d = $3 - a[$1]; if (d > 0) { by[$2] += d; total += d } }
    END { printf "%s（%s 秒）：合计 %d 毫秒；", title, secs, total * 10; n = 0; PROCINFO["sorted_in"] = "@val_num_desc"
      for (k in by) { if (n++ == 6) break; printf "%s %d，", k, by[k] * 10 } }' before after
}
# frames：测试版自上次 dumpsys gfxinfo reset 以来画了多少帧
frames() { android "dumpsys gfxinfo $PKG | grep -m1 'Total frames rendered'" | tr -d '\r' | grep -o '[0-9]*$'; }
