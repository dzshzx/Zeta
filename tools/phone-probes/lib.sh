# shellcheck shell=bash disable=SC2034 # 这里的变量给 source 它的脚本用
# 测量、截图脚本（tools/phone-probes/）的公用部分。脚本开头 source 它：
#   . "$ZETA_ROOT/tools/phone-probes/lib.sh"
# 用的是 tools/phone-run 给的 vd、android、$ZETA_ROOT；函数在 set -euo pipefail 下也能用。

HERE=$ZETA_ROOT/tools/phone-probes

# 测试版的托管目录：每个对话一个子目录，out.jsonl 是 Claude（或假 Claude）的输出
HOSTS=/data/local/zeta/debian/rootfs/home/$ZETA_LINUX_USER/.cache/zeta-dev/hosts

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

# mark <名字>：放下剧本里 {"wait":"<名字>"} 等的标记，假 Claude 接着往下走。剧本在要和脚本对上的地方等标记，不用固定的停顿：
# 设备忙时脚本慢多少都不影响结果
mark() { vd fake --mark "$1" >/dev/null; }

# wait_text <正则> <最多等几秒>：等测试屏上出现文字或说明对得上的控件（vd nodes）；没等到返回 1（要不要截图、退出由脚本定）
wait_text() {
  local i
  for ((i = 0; i < $2 * 2; i++)); do
    [[ -n $(vd nodes "$1") ]] && return 0
    sleep 0.5
  done
  return 1
}

# 这次对话的托管日志放进 log：起的是假 Claude（init 里有 fake_claude）的、最新的那份。还没有时 log 是空的。
# NEWER 设成手机上的一个文件时，只看比它新的（先 android "touch <文件>"，别的测试留下的假 Claude 日志就不算），
# 其中已经答过一轮的优先：中枢查模型清单时会另起一个不发消息的假 Claude（hub/models.go 的 ModelsFor，等不到清单
# 要一分钟才收），对话答出第一轮之前选中的可能是它，wait_result 在那之前每次都重新找。
# 脚本没自己设时，NEWER 默认是 phone-run 在脚本开跑前放的记号（ZETA_RUN_MARK）：别的运行留下的、已经答过的假 Claude 日志
# 不会被当成这次的（托管目录不随 vd stop 删掉）。两样都没有时不按答没答过挑：分不出哪些是别的测试留下的。
NEWER=${ZETA_RUN_MARK:-}
log=''
find_log() {
  local answered_first=''
  [[ -z $NEWER ]] || answered_first="answered=\$(grep -l '\"type\":\"result\"' \"\$@\"); [ -z \"\$answered\" ] || set -- \$answered; "
  log=$(android "set -- \$(find $HOSTS -mindepth 2 -maxdepth 2 -name out.jsonl ${NEWER:+-newer $NEWER} 2>/dev/null); [ \$# -gt 0 ] || exit 0; \
set -- \$(grep -l '\"fake_claude\":true' \"\$@\"); [ \$# -gt 0 ] || exit 0; \
${answered_first}ls -t \"\$@\" | head -n 1" | tr -d '\r' || true)
}

# wait_result <第几轮> <最多等几秒>：等到日志里有第 n 个 result（一轮结束），放进 RESULT。
# 没等到时说一句、返回 1（要不要截图、退出由脚本定：截图可能照到个人数据）
RESULT=''
wait_result() {
  local n=$1 seconds=$2 count=0 i
  for ((i = 0; i < seconds * 2; i++)); do
    ((${count:-0} > 0)) || find_log
    [[ -n $log ]] && count=$(android "grep -c '\"type\":\"result\"' $log" || true)
    if ((${count:-0} >= n)); then
      RESULT=$(android "grep '\"type\":\"result\"' $log | sed -n '${n}p'")
      return 0
    fi
    sleep 0.5
  done
  echo "第 $n 轮 $seconds 秒没等到 result（日志：${log:-还没有假 Claude 的日志，测试版起的可能是真的 claude}）"
  return 1
}

# pref <键>：测试版设置（zeta.xml）里这一项字符串的值，XML 转义已还原；没有这一项时是空的
pref() {
  vd prefs "$1" | sed -n "s#^ *<string name=\"$1\">\(.*\)</string>\$#\1#p" |
    sed -e 's/&quot;/"/g' -e "s/&apos;/'/g" -e 's/&lt;/</g' -e 's/&gt;/>/g' -e 's/&amp;/\&/g'
}

# task：设置里 id 为 $ID 的那个定时任务（一行 JSON）。脚本先设好 ID
task() {
  pref scheduledTasks | jq -c --arg id "$ID" '.[] | select(.id == $id)'
}

# 工具结果的文字：出错时 content 是一段文字，成功时是 [{type: text, text}]
TEXT_OF='.message.content[0].content | if type == "string" then . else ([.[]? | .text // empty] | join("\n")) end'
# 一条工具结果投影成 {text, error}
RESULT_OF="{text: ($TEXT_OF), error: (.message.content[0].is_error // false)}"

# 前台的 Activity（「包名/类名」），不在前台时空
resumed() { android "dumpsys activity activities | grep -E 'ResumedActivity'" | grep -o "$PKG/[A-Za-z0-9_.]*" | head -1; }

# fake_turn <名字（ASCII）> <标题> <步骤的 JSON 数组>：跑一轮假 Claude（步骤后面补一句「好了。」），等它跑完（最多 FAKE_TURN_WAIT 秒，
# 默认 120），这一轮的工具结果按顺序一行一个写进 results-<名字>.jsonl（{text, error}）；result_text、result_error 按序号取。
FAKE_TURNS=0
fake_turn() {
  local name=$1 title=$2 steps=$3 before=0
  jq -nc --arg t "$title" --argjson steps "$steps" '{title: $t, steps: ($steps + [{text: "好了。"}])}' >"turn-$name.jsonl"
  vd fake "$PWD/turn-$name.jsonl" >/dev/null
  [[ -n $log ]] && before=$(android "grep -c '\"type\":\"tool_result\"' $log" || true)
  FAKE_TURNS=$((FAKE_TURNS + 1))
  send "$name"
  wait_result $FAKE_TURNS "${FAKE_TURN_WAIT:-120}" || return 1
  android "grep '\"type\":\"tool_result\"' $log | tail -n +$((${before:-0} + 1))" |
    jq -c "$RESULT_OF" >"results-$name.jsonl"
}

# 设备上 Debian 的根目录
ROOTFS=/data/local/zeta/debian/rootfs

# 收掉会话记录里带 $1（grep -E 的模式）的测试对话：先按会话 ID 找到接着它的托管进程并结束，再删托管目录和会话记录
# （托管进程的输出里没有用户发的话，只有会话 ID）。
# 只删会话记录不够：进程还在跑或在等确认时，测试版下次冷启动会把它接回来放在后台，挡住别人的测试，
# 账号页也会因为「还有对话在进行」不让换号。进程先收 TERM（Claude Code 借此放掉手里的锁），5 秒内没退出再 KILL。
reap_marked() {
  android "for f in \$(grep -lE '$1' $ROOTFS/home/$ZETA_LINUX_USER/.claude/projects/*/*.jsonl 2>/dev/null); do
    id=\${f##*/}; id=\${id%.jsonl}
    for o in \$(grep -l \"\$id\" $HOSTS/*/out.jsonl 2>/dev/null); do
      d=\${o%/out.jsonl}; p=\$(cat \$d/pid 2>/dev/null)
      if [ -n \"\$p\" ] && kill \$p 2>/dev/null; then
        n=0; while kill -0 \$p 2>/dev/null && [ \$n -lt 50 ]; do sleep 0.1; n=\$((n + 1)); done
        kill -9 \$p 2>/dev/null
      fi
      rm -rf \$d; echo \"结束托管进程 \${d##*/}\"; done
    rm -rf \"\$f\" \"\${f%.jsonl}\"; echo \"删掉测试会话 \$id\"; done; true"
}

# end_pids <进程号…>：结束设备上的这些进程，等它们都不在了才返回；5 秒后还有在的就失败，并列出是哪几个。
# 一起结束的进程常常互相带着退（比如同一条 SSH 连接的几个进程，前一个结束后一个跟着退出），轮到时已经不在的不算失败。
end_pids() {
  android "kill $* 2>/dev/null; n=0; while [ \$n -lt 50 ]; do left=; for p in $*; do [ -d /proc/\$p ] && left=\"\$left \$p\"; done; [ -z \"\$left\" ] && exit 0; sleep 0.1; n=\$((n + 1)); done; echo \"进程还在：\$left\" >&2; exit 1"
}

# 设备 Debian 里进程名（/proc/<pid>/comm）是 $1 的进程号，空格分开（OpenSSH 改了进程标题，pidof 认不出）
debian_pids() {
  android "for d in /proc/[0-9]*; do [ \"\$(cat \$d/comm 2>/dev/null)\" = $1 ] && [ \"\$(readlink \$d/root)\" = $ROOTFS ] && echo \${d#/proc/}; done; true" | tr -d '\r' | xargs
}

# 远程主机的测试把设备自己的 Debian 当远程主机：那里的 sshd 只听 127.0.0.1:8022。装了没起（模拟器重启过）就起上，
# 用 vd 放好的进入脚本进 Debian，sshd 自己转到后台；没装就说明怎么准备。在 vd fake 之后调（它会放好进入脚本）。
# （设备上的 netstat 加了 -l 也列已经连上的：列全部、只认 LISTEN）
# 只在模拟器上：手机 Debian 的 sshd 和 authorized_keys 是用户在用的，测试不重启它、不往里加公钥。
# 手机上测远程主机用真的主机（见 remote-latency.sh 的 LATENCY_ALIAS）。
loopback_emu_only() {
  [[ $ZETA_DEVICE == emu ]] || { echo "把设备自己的回环 sshd 当远程主机的测试只在模拟器上跑" >&2; exit 2; }
}
loopback_sshd_listening() { android "netstat -atn 2>/dev/null | grep -q '127.0.0.1:8022 .*LISTEN'"; }
ensure_loopback_sshd() {
  loopback_emu_only
  loopback_sshd_listening || android "[ -x $ROOTFS/usr/sbin/sshd ] && [ -f /data/local/tmp/zeta-enter.sh ] && \
    sh /data/local/tmp/zeta-enter.sh /bin/bash -c 'mkdir -p /run/sshd && /usr/sbin/sshd'" || true
  loopback_sshd_listening || { echo "设备上 127.0.0.1:8022 没有 sshd：在测试版的设置 › Linux 环境 › SSH 服务里装上"; return 1; }
}

# 重启设备 Debian 里的 sshd：OpenSSH 会记下认证失败过的来源，一阵子不让它连（PerSourcePenalties），重启就清掉
restart_loopback_sshd() {
  local listeners
  loopback_emu_only
  listeners=$(debian_pids sshd)
  # shellcheck disable=SC2086  # 进程号以空格分开，各是一个参数
  [[ -z $listeners ]] || end_pids $listeners
  # 等旧的真的不听了再起新的，否则 ensure_loopback_sshd 以为它还在
  for _ in $(seq 20); do loopback_sshd_listening || break; sleep 0.5; done
  ensure_loopback_sshd
}

# 测试版的公钥（应用私有目录的 zeta_ssh.pub，密钥第一次用时写出）：等它写出来，加进设备 Debian 里 Linux 用户自己的
# authorized_keys（已经在的不重复加，同一个注释的旧行先删掉），再重启回环的 sshd（加公钥以前那几次登录失败会让它一阵子
# 不理 127.0.0.1）。只给回环的 sshd 用：往别的主机加公钥是新增访问权限，脚本不做。
TEST_PUB=/data/user/0/$PKG/files/zeta_ssh.pub
authorize_test_key() {
  loopback_emu_only
  for _ in $(seq 40); do android "[ -s $TEST_PUB ]" && break; sleep 0.5; done
  android "[ -s $TEST_PUB ]" || { echo "测试版没写出公钥 $TEST_PUB"; return 1; }
  android "k=\$(cat $TEST_PUB); c=\${k##* }; f=$ROOTFS/home/$ZETA_LINUX_USER/.ssh/authorized_keys; grep -qxF \"\$k\" \$f || \
    { grep -v \" \$c\\\$\" \$f > \$f.new; echo \"\$k\" >> \$f.new; cat \$f.new > \$f; rm -f \$f.new; }"
  restart_loopback_sshd
}

# cpu_warm_up <剧本>：量 CPU 的脚本的开头：用假 Claude 的 <剧本> 开个新对话、记下测试版的进程号 pid，
# 答完第一轮（预热）再清零帧数，之后发的第二轮由脚本用 measure_cpu 量
cpu_warm_up() {
  NEWER=/data/local/tmp/zeta-$(basename "$0" .sh).mark
  trap 'android "rm -f $NEWER" >/dev/null 2>&1 || true' EXIT
  vd fake "$1"
  android "touch $NEWER"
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
