#!/bin/bash
# 强行停掉测试版不会结束 Debian 里托管的 Claude Code 进程：测试版换用假 Claude（剧本 fake/mode-reattach.jsonl），发一条；
# 回答到一半（剧本在这里等标记）am force-stop 测试版，等应用进程没了，核对托管目录记的进程还在；再放标记，它照样把这一轮
# 答完（日志里有第二句和 result）。这是 Android 的进程管理（force-stop 只结束应用自己的进程），只在模拟器上跑。
# 接回以后权限模式照旧、冷启动后在后台打开还在回答的对话，由 hub 的 TestReattachedConversationKeepsTheUsersMode 测。
#   ZETA_PHONE_OWNER=<任务名> tools/phone-run tools/phone-tests/mode-reattach.sh
# 假 Claude 不写会话记录，没有要删的测试会话；托管的进程脚本退出时结束（vd stop 撤掉剧本后它也会自己退出）。
set -euo pipefail
. "$ZETA_ROOT/tools/phone-tests/lib.sh"
NEWER=/data/local/tmp/zeta-mode-reattach.mark
pid=''
trap 'android "rm -f $NEWER; [ -z \"$pid\" ] || kill $pid" >/dev/null 2>&1 || true' EXIT

android "touch $NEWER"
vd fake "$HERE/fake/mode-reattach.jsonl"
vd launch
sleep 10 # 冷启动后马上输入会丢字

send "fake-reattach-1"
# 等假 Claude 开始回答（剧本先说一句，再等标记）
for _ in $(seq 30); do
  find_log
  [[ -n $log ]] && android "grep -q '\"type\":\"assistant\"' $log" && break
  sleep 0.5
done
[[ -n $log ]] || { echo "没找到这次假 Claude 的日志"; exit 1; }
pid=$(android "cat ${log%/out.jsonl}/pid" | tr -dc 0-9)
if [[ -z $pid ]] || ! alive "$pid"; then echo "托管目录里没有活着的进程号（${pid:-空}）"; exit 1; fi

android "am force-stop $PKG"
app_gone() { [[ -z $(app_pid) ]]; }
until_ok 10 app_gone || { echo "force-stop 10 秒后应用进程还在：$(app_pid)"; exit 1; }
alive "$pid" || { echo "强行停掉测试版后，托管的进程 $pid 跟着没了"; exit 1; }
echo "应用进程没了，托管的进程 $pid 还在"

mark relaunched
wait_result 1 30 || exit 1
android "cat $log" >run.jsonl
answer=$(jq -r 'select(.type == "assistant") | .message.content[]? | select(.type == "text") | .text' run.jsonl | paste -sd ' ')
[[ $answer == *答完了* ]] || { echo "放标记后这一轮没答完：回答「$answer」，结果 $RESULT"; exit 1; }
alive "$pid" || { echo "答完以后托管的进程 $pid 没了"; exit 1; }
echo "应用停掉期间，托管的进程照样把这一轮答完"
