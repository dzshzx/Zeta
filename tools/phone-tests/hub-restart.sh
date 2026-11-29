#!/bin/bash
# zeta-hub 子进程重启：假 Claude 一轮进行到一半时，经 root 按进程号 kill -9 测试版的 zeta-hub 子进程，核对
#   1. 自动重启（出现新的 zeta-hub 进程），重启前那一轮在界面上接着跑完；
#   2. 同一个对话接着能发消息、收到回答；
#   3. 这次退出写进了退出记录（files/diag/hub-exits.json：被信号 9 结束、退出码 137、PID 对得上、累计退出加一）
#      和运行日志（files/diag/events.jsonl），诊断页的「zeta-hub 子进程」一组和退出详情页能看到（vd nodes 读结构）；
#   4. 手机工具调用往返途中再杀一次：核心只推一次这次调用、不重发，重启后回送的应答仍要送到 Claude Code，这一轮跑完。
#   ZETA_PHONE_OWNER=<任务名> tools/phone-run tools/phone-tests/hub-restart.sh
# 截图 recovered.png（重启后对话页）、diag.png（诊断页）、exit.png（退出详情页）。假 Claude 不写会话记录，没有要删的测试会话。
set -euo pipefail
. "$ZETA_ROOT/tools/phone-tests/lib.sh"

DIAG=/data/user/0/$PKG/files/diag

# hub_pid：测试版主进程的子进程里可执行文件是 libzeta_hub*.so 的那个的进程号；没有时为空
hub_pid() {
  local app
  app=$(android "pidof $PKG" | tr -d '\r' | cut -d' ' -f1)
  [[ -n $app ]] || return 0
  android "for d in /proc/[0-9]*; do [ \"\$(cut -d' ' -f4 \$d/stat 2>/dev/null)\" = $app ] || continue; \
case \$(readlink \$d/exe 2>/dev/null) in *libzeta_hub*) echo \${d#/proc/} ;; esac; done; true" | tr -d '\r' | head -n 1
}

# exits_json：退出记录（没有时是空对象）
exits_json() { android "cat $DIAG/hub-exits.json 2>/dev/null || echo '{}'" | tr -d '\r'; }

# kill_hub：经 root 按进程号 kill -9 测试版的 zeta-hub，等出现另一个 zeta-hub 进程；杀掉的进程号放进 old，新的放进 new
old='' new=''
kill_hub() {
  old=$(hub_pid)
  [[ -n $old ]] || { echo "没找到测试版的 zeta-hub 子进程"; exit 1; }
  android "kill -9 $old"
  echo "kill -9 zeta-hub（pid $old）"
  new=''
  for _ in $(seq 40); do
    new=$(hub_pid)
    [[ -n $new && $new != "$old" ]] && break
    new=''
    sleep 0.5
  done
  [[ -n $new ]] || { echo "20 秒内没有重启 zeta-hub"; vd shot no-restart.png >/dev/null; exit 1; }
  echo "已重启：pid $new"
}

new_chat
NEWER=/data/local/tmp/zeta-hub-restart.mark
android "touch $NEWER"

jq -nc '{title: "假 Claude · 重启前", steps: [{text: "开始了。"}, {wait: "hub_killed", ms: 60000}, {text: "子进程重启后这一轮接着跑完。", chunk: 6, delay: 30}]}' >restart.jsonl
jq -nc '{title: "假 Claude · 重启后", steps: [{text: "重启后接着能用。", chunk: 6, delay: 30}]}' >>restart.jsonl
# 第三轮：手机工具 wait 等一个不会出现的控件 15 秒，脚本趁它在等时杀掉子进程
jq -nc '{title: "假 Claude · 手机工具途中", steps: [{text: "等一下屏幕。"}, {phone: "wait", input: {match: "zeta-hub-restart-never-appears", timeout_ms: 15000}}, {text: "手机工具的应答送到了。", chunk: 6, delay: 30}]}' >>restart.jsonl
vd fake "$PWD/restart.jsonl" >/dev/null

before=$(exits_json | jq '.exits // 0')

# 一、一轮进行到一半（假 Claude 停在等标记上）
send before-kill
for _ in $(seq 40); do
  find_log
  [[ -n $log ]] && android "grep -q '\"type\":\"assistant\"' $log" && break
  sleep 0.5
done
[[ -n $log ]] || { echo "重启前那一轮没起来"; vd shot start-timeout.png >/dev/null; exit 1; }

# 二、杀掉子进程，自动重启
kill_hub

# 重启前那一轮接着跑完，界面上看得到
mark hub_killed
wait_result 1 40 || { vd shot turn1-timeout.png >/dev/null; exit 1; }
wait_text '子进程重启后这一轮接着跑完' 20 || { echo "重启后界面上没出现那一轮的回答"; vd shot turn1-missing.png >/dev/null; exit 1; }

# 三、同一个对话接着能用
send after-restart
wait_result 2 40 || { vd shot turn2-timeout.png >/dev/null; exit 1; }
wait_text '重启后接着能用' 20 || { echo "重启后发的消息界面上没有回答"; vd shot turn2-missing.png >/dev/null; exit 1; }
vd shot recovered.png >/dev/null
echo "重启后对话接着能用"

# 四、退出记录：累计加一，最新一条是这个进程被 SIGKILL 结束
record=$(exits_json)
after=$(jq '.exits // 0' <<<"$record")
((after == before + 1)) || { echo "累计退出次数 $before → $after，应加一"; exit 1; }
last=$(jq -c '.recent[-1] | {pid, code, started, by_zeta, uptime_ms}' <<<"$record")
[[ $(jq -r '.pid' <<<"$last") == "$old" && $(jq -r '.code' <<<"$last") == 137 && $(jq -r '.started' <<<"$last") == true &&
  $(jq -r '.by_zeta' <<<"$last") == false ]] || { echo "退出记录不对：$last（应是 pid $old、退出码 137）"; exit 1; }
echo "退出记录：$last，累计退出 $after 次、累计自动重启 $(jq '.restarts // 0' <<<"$record") 次"
# 取回运行日志在这边用 jq 找（只数条数，不打印日志）
logged=$(android "cat $DIAG/events.jsonl" | tr -d '\r' |
  jq -rR --arg pid "pid $old" 'fromjson? | select((.m | startswith("zeta-hub 子进程退出：被信号 9（SIGKILL）结束")) and (.m | contains($pid))) | .t' | wc -l)
((logged >= 1)) || { echo "运行日志里没有这次退出"; exit 1; }
first=$old

# 五、手机工具调用往返途中再杀一次：回送的应答带着重启前的编号，要找到接回的那一份送到 Claude Code
send phone-midway
for _ in $(seq 40); do
  android "grep -q 'mcp__phone__wait' $log" && break
  sleep 0.5
done
android "grep -q 'mcp__phone__wait' $log" || { echo "手机工具那一轮没起来"; vd shot phone-start-timeout.png >/dev/null; exit 1; }
kill_hub
wait_result 3 60 || { echo "手机工具调用途中重启后这一轮没跑完"; vd shot turn3-timeout.png >/dev/null; exit 1; }
wait_text '手机工具的应答送到了' 20 || { echo "界面上没出现手机工具那一轮的回答"; vd shot turn3-missing.png >/dev/null; exit 1; }
calls=$(android "grep -c 'tools/call' $log" || true) # 假 Claude 发给 Zeta 的 mcp_message 控制请求，一次调用一行
((calls == 1)) || { echo "这次手机工具调用出现了 $calls 次，应只有一次"; exit 1; }
echo "手机工具调用途中重启：应答送到了，这一轮跑完"
after=$(exits_json | jq '.exits // 0')

# 六、诊断页：「zeta-hub 子进程」一组列着这次退出，点开详情有退出码
android "am start --display $DISPLAY_ID --activity-single-top -n $PKG/com.dzshzx.zeta.ui.MainActivity \
--es com.dzshzx.zeta.extra.SETTINGS_PAGE Diagnostics >/dev/null"
wait_text '^zeta-hub 子进程$' 10 || { echo "诊断页没有「zeta-hub 子进程」一组"; vd shot diag-missing.png >/dev/null; exit 1; }
wait_text "^累计退出$" 5 || { echo "诊断页没有累计退出这一行"; vd shot diag.png >/dev/null; exit 1; }
wait_text "^$after 次$" 5 || { echo "诊断页的累计退出不是 $after 次"; vd shot diag.png >/dev/null; exit 1; }
wait_text "PID $first" 5 || { echo "诊断页没列出 pid $first 的退出"; vd shot diag.png >/dev/null; exit 1; }
vd shot diag.png >/dev/null
vd tap-text 'SIGKILL' >/dev/null
wait_text '^退出码$' 10 || { echo "没打开退出详情页"; vd shot exit.png >/dev/null; exit 1; }
wait_text '^137$' 5 || { echo "退出详情页没有退出码 137"; vd shot exit.png >/dev/null; exit 1; }
vd nodes '退出时间|怎么结束的|退出码|运行时长|^PID$|^137$|SIGKILL' || true
vd shot exit.png >/dev/null
echo "诊断页看得到这次退出"
