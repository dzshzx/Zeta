#!/bin/bash
# 输入栏的草稿只由界面写进中枢（中枢的输入栏不跟着 Android 的对话记草稿）。核对两样：
# 一、清空的草稿不被写回：新对话里打一句，等它存进中枢的 zeta_drafts.json；冷启动，新对话的输入框里放回这一句；
#    把它删光，等存着的那条没了，过了中枢定时存盘的间隔（约一秒）还没回来；再冷启动，输入框里没有这一句。
# 二、新对话的带图草稿拿到会话号后还在：换用假 Claude（剧本 fake/drafts.jsonl，回答前等标记），新对话发一句；
#    回答期间截一张屏放进输入栏（AgentService 的截屏，选「继续当前对话」），再打一句；草稿记在会话号下，
#    zeta_drafts.json 里这条带着这张图、图片文件在；放标记让这一轮答完，还是这样。
#    最后清空输入框、移掉图，存着的那条跟着没了（假 Claude 不写会话记录，冷启动后按会话号打不开这个对话，所以不冷启动）。
#   ZETA_PHONE_OWNER=<任务名> tools/phone-run tools/phone-tests/composer-drafts.sh
# 假 Claude 不写会话记录，没有要删的测试会话；截的是测试屏，存进草稿的截图在最后随草稿删掉。
set -euo pipefail
. "$ZETA_ROOT/tools/phone-tests/lib.sh"

D=/data/user/0/$PKG
CLEARED=zdraft-cleared-$RANDOM
PICTURED=zdraft-image-$RANDOM

cleanup() {
  android "am startservice -n $PKG/com.dzshzx.zeta.core.AgentService -a $PKG.action.STOP >/dev/null 2>&1; true"
}
trap cleanup EXIT
trap 'exit 143' TERM INT

# draft_with <文字>：中枢存着的、文字正好是它的那条草稿（一行 JSON）；没有时是空的
draft_with() {
  android "cat $D/files/hub/zeta_drafts.json 2>/dev/null; true" | tr -d '\r' |
    jq -c --arg t "$1" '.drafts.v | fromjson | .drafts[]? | select(.text == $t)' 2>/dev/null || true
}

# wait_draft <文字> <有|无> <最多等几秒>：等存着的草稿里有（或没有）文字是它的那条
wait_draft() {
  local i
  for ((i = 0; i < $3 * 2; i++)); do
    if [[ $2 == 有 ]]; then [[ -n $(draft_with "$1") ]] && return 0; else [[ -z $(draft_with "$1") ]] && return 0; fi
    sleep 0.5
  done
  return 1
}

# restart：冷启动测试版（中枢是它的子进程，一起重起）
restart() {
  android "am force-stop $PKG"
  sleep 1
  vd launch >/dev/null
  sleep 10 # 冷启动后马上输入会丢字
}

# type_in <文字>：在输入框里接着打这些字（ASCII），等输入框里正好是它；三轮都不成就截图退出
type_in() {
  local i
  for ((i = 1; ; i++)); do
    vd tap $INPUT_X $INPUT_Y >/dev/null
    vd text "$1"
    composer_shows "$1" 5 && return 0
    ((i < 3)) || { echo "输入框里等不到「$1」"; vd shot type-in.png >/dev/null; exit 1; }
  done
}

# erase <文字>：把输入框里的这些字删光（光标挪到末尾，按退格），等输入框里不再有它
erase() {
  local i
  vd tap $INPUT_X $INPUT_Y >/dev/null
  vd key KEYCODE_MOVE_END >/dev/null
  for ((i = 0; i < ${#1} + 2; i++)); do
    vd key KEYCODE_DEL >/dev/null
  done
  for ((i = 0; i < 10; i++)); do
    composer_shows "$1" 1 || return 0
  done
  echo "输入框里的「$1」没删掉"
  vd shot erase.png >/dev/null
  exit 1
}

# ---- 一、清空的草稿不被写回 ----
new_chat
type_in "$CLEARED"
wait_draft "$CLEARED" 有 10 || { echo "新对话的草稿没存进中枢"; exit 1; }
restart
new_chat
if ! wait_text "^$CLEARED\$" 40; then
  echo "冷启动后新对话的输入框里没放回草稿"
  vd shot cleared-not-restored.png >/dev/null
  exit 1
fi
erase "$CLEARED"
wait_draft "$CLEARED" 无 10 || { echo "输入框删光以后，存着的草稿还在：$(draft_with "$CLEARED")"; exit 1; }
# 中枢定时存盘约一秒：过了这个间隔再看，删掉的那条没被写回
sleep 3
[[ -z $(draft_with "$CLEARED") ]] || { echo "删光的草稿又被写回来了：$(draft_with "$CLEARED")"; exit 1; }
restart
new_chat
if wait_text "^$CLEARED\$" 10; then
  echo "删光的草稿冷启动后又回到了输入框里"
  vd shot cleared-back.png >/dev/null
  exit 1
fi
echo "清空的草稿：删光后存着的那条没了，冷启动后也没回来"

# ---- 二、新对话的带图草稿拿到会话号后还在 ----
vd fake "$HERE/fake/drafts.jsonl"
new_chat
send "zdraft-first"
for _ in $(seq 60); do
  find_log
  [[ -n $log ]] && break
  sleep 0.5
done
[[ -n $log ]] || { echo "没找到这次假 Claude 的日志"; exit 1; }
session=$(android "grep -m1 '\"session_id\"' $log" | jq -r .session_id)
[[ -n $session && $session != null ]] || { echo "假 Claude 的日志里没有会话号"; exit 1; }
android "am startservice -n $PKG/com.dzshzx.zeta.core.AgentService -a $PKG.action.CAPTURE >/dev/null"
if ! wait_text '^继续当前对话$' 20; then
  echo "截屏以后没问放进哪个对话"
  vd shot no-intake.png >/dev/null
  exit 1
fi
vd tap-text '^继续当前对话$' >/dev/null
type_in "$PICTURED"
pictured_ok() {
  local r
  r=$(draft_with "$PICTURED")
  [[ -n $r && $(jq -r .key <<<"$r") == "$session" && $(jq '.images | length' <<<"$r") == 1 ]] || return 1
  android "[ -s $D/files/hub/drafts/$(jq -r '.images[0].id' <<<"$r") ]"
}
for _ in $(seq 20); do
  pictured_ok && break
  sleep 0.5
done
pictured_ok || { echo "带图的草稿没记在会话号 $session 下、或图片文件不在：$(draft_with "$PICTURED")"; exit 1; }
mark drafted
wait_result 1 40 || exit 1
pictured_ok || { echo "这一轮答完以后带图的草稿不对：$(draft_with "$PICTURED")"; exit 1; }
vd shot pictured.png >/dev/null
echo "带图的草稿：记在会话号 $session 下，答完一轮后文字和图片都在"

# 收尾：清空输入框、移掉图，存着的那条跟着没了（假 Claude 不写会话记录，冷启动后按会话号打不开这个对话，所以在这里清）
erase "$PICTURED"
for _ in $(seq 5); do
  [[ -z $(vd nodes '^移除$') ]] && break
  vd tap-text '^移除$' >/dev/null
  sleep 0.5
done
wait_draft "$PICTURED" 无 10 || { echo "清空输入框、移掉图以后存着的草稿还在：$(draft_with "$PICTURED")"; exit 1; }
echo "清空以后存着的草稿删掉了"
