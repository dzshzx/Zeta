#!/bin/bash
# 调手机工具以后顶部胶囊的窗口真的挂出来（悬浮窗挂在无障碍服务上，原生 Android 就能代表，只在模拟器上跑）：假 Claude 剧本
# fake/capsule-live.jsonl 经 Zeta 真调一次手机工具在后台屏幕上开系统设置，测试屏上应出现标题 ZetaCapsule 的窗口；剧本随后等标记，
# 脚本看到胶囊再放。胶囊显示着这个对话时那条通知撤掉、不上岛由 ConversationNoticeTest 管，超级岛上不重复出现要在手机上看。
# 不等真模型，几十秒：
#   ZETA_PHONE_OWNER=<任务名> tools/phone-run tools/phone-tests/capsule-live.sh
# 假 Claude 不写会话记录，没有要删的测试会话；phone-run 收尾的 vd stop 删掉剧本。截图 capsule.png 在产物目录里。
set -euo pipefail
. "$ZETA_ROOT/tools/phone-tests/lib.sh"

capsule() { [[ $(android "dumpsys window windows | grep -c ZetaCapsule; true" | tr -d '\r') -gt 0 ]]; }

vd fake "$HERE/fake/capsule-live.jsonl" >/dev/null
send capsule-live
until_ok 30 capsule || { vd shot no-capsule.png >/dev/null; echo "调过手机工具后 30 秒没等到胶囊窗口"; exit 1; }
vd shot capsule.png >/dev/null
mark capsule
echo "调过手机工具后胶囊窗口挂出来了"
