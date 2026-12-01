#!/bin/bash
# 数字助理发话不换走中枢的聊天窗：聊天页上的对话在等的时候从数字助理问一句，助手面板照旧流式出字、显示工具步骤；
# 关掉面板回到聊天页，原对话仍收到后来的内容，停止键仍停得下它。在模拟器上再从面板接着问一句，等到第二轮的回答。
# 用假 Claude 的剧本 fake/assistant-chat-window.jsonl（几个对话按收到消息的先后共用一份进度：聊天页的对话、助手的第一问、
# 助手的接着问），剧本在要和脚本对上的地方等标记，不等固定的秒数。不等真模型，一两分钟：
#   ZETA_PHONE_OWNER=<任务名> [ZETA_DEVICE=phone] tools/phone-run tools/phone-tests/assistant-chat-window.sh
# 手机上不做接着问：要点面板的输入框，浮窗上弹的键盘会弹到用户的主屏上（见 assistant.sh）。
# 假 Claude 不写会话记录，没有要删的测试会话；phone-run 收尾的 vd stop 删掉剧本、结束测试版。
# 面板发送键的坐标同 assistant.sh（测试屏 1220×2656，没有系统栏）。
set -euo pipefail
. "$ZETA_ROOT/tools/phone-tests/lib.sh"
PANEL_SEND_X=1062 PANEL_SEND_Y=2504

# need <正则> <秒数> <没等到时说的话>：等测试屏上出现它，没等到就截图退出
need() {
  wait_text "$1" "$2" && return 0
  vd shot "missing.png" >/dev/null
  echo "$3"
  exit 1
}

vd fake "$HERE/fake/assistant-chat-window.jsonl"
new_chat
send chatwindow
need 'chat-started' 30 "聊天页的对话没开始回答"
echo "聊天页的对话在等"

echo "== 从数字助理问一句（测试屏 $DISPLAY_ID，不进最近任务）"
android "am start --display $DISPLAY_ID -f 0x18800000 -a android.intent.action.ASSIST -n $PKG/com.dzshzx.zeta.assistant.AssistantActivity --es android.intent.extra.ASSIST_PACKAGE com.android.settings --es query 'hello' >/dev/null"
sleep 3
[[ $(resumed) == "$PKG/com.dzshzx.zeta.assistant.AssistantActivity" ]] || { echo "浮窗没在前台：$(resumed)"; exit 1; }
vd tap $PANEL_SEND_X $PANEL_SEND_Y >/dev/null
# 剧本停在工具调用之后、回答之前：这时面板上已有的字和工具那一行只能是一边出一边推来的
need 'assistant-thinking' 30 "面板上没有流式出字"
need '调用 1 个工具|第 1 步' 30 "面板上没有工具步骤"
vd shot streaming.png >/dev/null
echo "面板流式出字、显示工具步骤"
mark assistant_go
need 'assistant-answer-one' 30 "面板上没等到第一轮的回答"
echo "面板上有第一轮的回答"

if [[ ${ZETA_DEVICE:-} != phone ]]; then
  echo "== 接着问"
  vd tap-text '^问问 ' >/dev/null
  vd text more
  sleep 1
  vd tap $PANEL_SEND_X $PANEL_SEND_Y >/dev/null
  need 'assistant-answer-two' 30 "接着问的回答没显示在面板上"
  echo "接着问有回答"
fi
vd shot panel.png >/dev/null

echo "== 关掉面板，回到聊天页"
vd key KEYCODE_BACK >/dev/null
sleep 2
[[ $(resumed) == "$PKG/com.dzshzx.zeta.ui.MainActivity" ]] || { echo "关掉面板后没回到 Zeta：$(resumed)"; exit 1; }
mark chat_go
need 'chat-updated' 30 "聊天页的对话收不到后来的内容"
echo "聊天页的对话仍收到更新"
vd tap-text '^停止$' >/dev/null
for i in $(seq 30); do
  [[ -z $(vd nodes '^停止$') ]] && break
  ((i == 30)) && { vd shot stop-stuck.png >/dev/null; echo "点了停止，聊天页的对话 15 秒还没停下"; exit 1; }
  sleep 0.5
done
vd shot stopped.png >/dev/null
echo "停止键停下了聊天页的对话"
echo "通过"
