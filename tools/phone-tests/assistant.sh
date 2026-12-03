#!/bin/bash
# 数字助理的系统接线：ASSIST 在测试屏上打开浮窗（预填问题），点发送后假 Claude（剧本 fake/assistant.jsonl）答的那句显示在面板上。
# 只在模拟器上跑。清单注册、设置里单独定的模型传进对话、面板流式出字和停止键、「在 Zeta 中继续」由 AssistantEntryTest 管；
# 默认助理和长按电源键在手机上手动核对（docs/assistant.md「用户要做的」）。不等真模型，几十秒：
#   ZETA_PHONE_OWNER=<任务名> tools/phone-run tools/phone-tests/assistant.sh
# 假 Claude 不写会话记录，没有要删的测试会话；phone-run 收尾的 vd stop 删掉剧本。截图 panel.png、reply.png 在产物目录里。
set -euo pipefail
. "$ZETA_ROOT/tools/phone-tests/lib.sh"

vd fake "$HERE/fake/assistant.jsonl" >/dev/null
echo "== ASSIST 打开浮窗，预填问题（测试屏 $DISPLAY_ID，不进最近任务）"
android "am start --display $DISPLAY_ID -f 0x18800000 -a android.intent.action.ASSIST -n $PKG/com.dzshzx.zeta.assistant.AssistantActivity --es android.intent.extra.ASSIST_PACKAGE com.android.settings --es query 'hello' >/dev/null"
panel_up() { [[ $(resumed) == "$PKG/com.dzshzx.zeta.assistant.AssistantActivity" ]]; }
until_ok 10 panel_up || { vd shot panel.png >/dev/null; echo "浮窗没在前台：$(resumed)"; exit 1; }
wait_text '^hello$' 10 || { vd shot panel.png >/dev/null; echo "问题没预填进输入框"; exit 1; }
vd shot panel.png >/dev/null

echo "== 点发送，等面板上的回答"
vd tap-text '^发送$' >/dev/null
wait_text 'assistant-ok' 40 || { vd shot reply-timeout.png >/dev/null; echo "40 秒没在面板上等到回答"; exit 1; }
vd shot reply.png >/dev/null
echo "通过：ASSIST 打开浮窗，发出去等到了回答"
