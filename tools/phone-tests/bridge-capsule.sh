#!/bin/bash
# 外部客户端经外部入口（core/BridgeFocus.kt）在主屏上用手机工具时，顶部胶囊和主屏边缘流光的窗口（ZetaCapsule、ZetaEdgeGlow）真的挂出来，
# 调用结束、停留过后都收起。悬浮窗挂在无障碍服务上，原生 Android 就能代表，只在模拟器上跑。胶囊和流光都在 Zeta 的「主屏」上，phone-run
# 把它指到了测试屏。流光只在主屏动手时亮由 EdgeGlowFocusTest 管，停留多久由 BridgeFocusTest 管。截图 main-glow.png、gone.png。
# 用法：ZETA_PHONE_OWNER=<任务名> tools/phone-run tools/phone-tests/bridge-capsule.sh
set -euo pipefail
. "$ZETA_ROOT/tools/phone-tests/lib.sh"
bridge_helper

windows() { android 'dumpsys window windows' | grep -oE 'ZetaCapsule|ZetaEdgeGlow' | sort -u | tr '\n' ' '; }
both() { [[ $(windows) == "ZetaCapsule ZetaEdgeGlow " ]]; }
neither() { [[ -z $(windows) ]]; }

# 在主屏（测试屏）上滑一下聊天区的空白处，再等 8 秒：等待期间两个窗口都在
bridge_talk workstation main1 "$(bridge_call 2 screen '{"display":"main"}')" "$(bridge_call 3 swipe '{"x1":360,"y1":900,"x2":360,"y2":1000,"duration_ms":300}')"
bridge_ok main1.jsonl 3 || { echo "在主屏上滑动没成功：$(bridge_reply main1.jsonl 3)"; exit 1; }
bridge_talk workstation main2 "$(bridge_call 4 wait '{"duration_ms":8000}')" &
waiter=$!
bridge_answered main2
until_ok 6 both || { vd shot main-glow.png >/dev/null; echo "主屏上动手后的悬浮窗口：$(windows)，应有胶囊和边缘流光"; exit 1; }
vd shot main-glow.png >/dev/null
echo "主屏上动手：胶囊和边缘流光的窗口都挂出来了"
wait "$waiter"
bridge_ok main2.jsonl 4 || { echo "主屏上的等待没做完"; exit 1; }

# 最后一个调用结束：停留约 30 秒后两个窗口都收起
until_ok 60 neither || { vd shot gone.png >/dev/null; echo "调用结束 60 秒后还有悬浮窗口：$(windows)"; exit 1; }
vd shot gone.png >/dev/null
echo "调用结束后胶囊和边缘流光都收起了"
