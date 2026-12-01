#!/bin/bash
# 复制会话链接：顶栏「更多」里的「复制会话链接」。空白新对话的菜单里没有这一项；假 Claude 答完一轮、有了会话号以后有，点了把
# 中枢给的链接放进剪贴板。剪贴板经输入框粘贴读回来：第一行是工具和会话号（托管日志 init 里的 session_id），第二行是工作目录
# （控件清单把换行压成空格）。截图 new-menu.png、menu.png、pasted.png。
#   ZETA_PHONE_OWNER=<任务名> tools/phone-run tools/phone-tests/copy-session-link.sh
# 假 Claude 不写会话记录，没有要删的测试会话；粘贴进输入框的字测完删掉，不留成草稿。坐标按整屏 1220×2656。
set -euo pipefail
. "$ZETA_ROOT/tools/phone-tests/lib.sh"

# open_more：打开「更多」，等菜单出来（第一项「新对话」）
open_more() {
  vd tap $MORE_X $MORE_Y >/dev/null
  wait_text '^新对话$' 5 || { echo "「更多」菜单没打开"; vd shot more-closed.png >/dev/null; exit 1; }
  sleep 0.5
}

new_chat

# 一、空白新对话：没有会话号，菜单里没有这一项
open_more
vd shot new-menu.png >/dev/null
[[ -z $(vd nodes '^复制会话链接$') ]] || { echo "空白新对话的菜单里有「复制会话链接」"; exit 1; }
vd key KEYCODE_BACK >/dev/null
sleep 1
echo "空白新对话：菜单里没有「复制会话链接」"

# 二、答过一轮的对话：有这一项，点了放进剪贴板的是这个会话的链接
vd fake "$HERE/fake/text.jsonl" >/dev/null
send copy-link
wait_result 1 20 || { vd shot answer-timeout.png >/dev/null; exit 1; }
session=$(android "grep -m1 '\"subtype\":\"init\"' $log" | jq -r .session_id)
[[ -n $session && $session != null ]] || { echo "托管日志里没有会话号"; exit 1; }
open_more
wait_text '^复制会话链接$' 5 || { echo "有会话号的对话菜单里没有「复制会话链接」"; vd shot menu.png >/dev/null; exit 1; }
vd shot menu.png >/dev/null
# 手机上只核对到菜单：后台测试屏上粘贴读不回剪贴板，点了还会换掉用户剪贴板里的内容；放进剪贴板的内容只在模拟器上核对
if [[ $ZETA_DEVICE == phone ]]; then
  vd key KEYCODE_BACK >/dev/null
  echo "答过一轮的对话：菜单里有「复制会话链接」（手机上不点，剪贴板的内容只在模拟器上核对）"
  exit 0
fi
vd tap-text '^复制会话链接$' >/dev/null
sleep 1

# 粘贴进输入框读回来
vd tap $INPUT_X $INPUT_Y >/dev/null
sleep 0.5
vd key KEYCODE_PASTE >/dev/null
want="^Claude Code session $session cwd: /"
wait_text "$want" 5 || {
  echo "输入框里没有预期的链接（要的是 $want）："
  vd nodes 'Claude Code session' || true
  vd shot pasted.png >/dev/null
  exit 1
}
vd shot pasted.png >/dev/null
echo "复制出来的：$(vd nodes 'Claude Code session' | cut -f3 | head -1)"

# 删掉粘贴进去的字
android "input -d $DISPLAY_ID keycombination KEYCODE_CTRL_LEFT KEYCODE_A" || true
vd key KEYCODE_DEL >/dev/null
for _ in $(seq 10); do
  [[ -z $(vd nodes 'Claude Code session') ]] && break
  sleep 0.5
done
[[ -z $(vd nodes 'Claude Code session') ]] || { echo "粘贴进输入框的字没删掉"; vd shot not-cleared.png >/dev/null; exit 1; }
echo "答过一轮的对话：「复制会话链接」放进剪贴板的是这个会话的链接"
