#!/bin/bash
# 数字助理的浮窗盖在 Zeta 的聊天页上：ASSIST 在测试屏上打开浮窗，按返回键关掉后回到 Zeta 的 MainActivity。只在模拟器上跑。
# 数字助理发话不换走中枢的聊天窗由 HubConversationBridgeTest 与 hub/mobile 的 TestBackgroundRPCsGoToTheirConvID 管，
# 面板流式出字、停止键由 AssistantEntryTest 管。不发消息，十几秒：
#   ZETA_PHONE_OWNER=<任务名> tools/phone-run tools/phone-tests/assistant-chat-window.sh
set -euo pipefail
. "$ZETA_ROOT/tools/phone-tests/lib.sh"
MAIN=$PKG/com.dzshzx.zeta.ui.MainActivity
PANEL=$PKG/com.dzshzx.zeta.assistant.AssistantActivity
on_top() { [[ $(resumed) == "$1" ]]; }

until_ok 10 on_top "$MAIN" || { echo "开跑时聊天页不在前台：$(resumed)"; exit 1; }
echo "== 从数字助理打开浮窗（测试屏 $DISPLAY_ID，不进最近任务）"
android "am start --display $DISPLAY_ID -f 0x18800000 -a android.intent.action.ASSIST -n $PANEL --es android.intent.extra.ASSIST_PACKAGE com.android.settings >/dev/null"
until_ok 10 on_top "$PANEL" || { vd shot panel.png >/dev/null; echo "浮窗没在前台：$(resumed)"; exit 1; }
vd shot panel.png >/dev/null

echo "== 关掉面板，回到聊天页"
vd key KEYCODE_BACK >/dev/null
until_ok 10 on_top "$MAIN" || { vd shot back.png >/dev/null; echo "关掉面板后没回到 Zeta：$(resumed)"; exit 1; }
vd shot back.png >/dev/null
echo "通过：关掉面板回到了聊天页"
