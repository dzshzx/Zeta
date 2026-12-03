#!/bin/bash
# 结果卡片的窗口真的挂上、按返回键收起：假 Claude 剧本 fake/result-card.jsonl 经 Zeta 调一次 open_app（在后台屏幕上开设置），
# 脚本把测试版压到后台再放标记让这一轮结束，测试屏上应出现标题 ZetaResultCard 的窗口；按返回键后它收起。悬浮窗挂在无障碍服务上，
# 原生 Android 就能代表，只在模拟器上跑。发出去就压到后台：这一轮整个在 Zeta 不在前台时跑完，和用户发完就切走一样。弹不弹、卡片上的按钮、往下拖收起由 ResultCardTest、ResultCardPolicyTest 管，样子见 ResultCardShots。
# 不等真模型，几十秒：
#   ZETA_PHONE_OWNER=<任务名> tools/phone-run tools/phone-tests/result-card.sh
# 假 Claude 不写会话记录，没有要删的测试会话；phone-run 收尾的 vd stop 删掉剧本。截图 card.png、after-back.png 在产物目录里。
set -euo pipefail
. "$ZETA_ROOT/tools/phone-tests/lib.sh"

card() { [[ $(android "dumpsys window windows | grep -c 'Window{.*ZetaResultCard'; true" | tr -d '\r') -gt 0 ]]; }
no_card() { ! card; }

vd fake "$HERE/fake/result-card.jsonl" >/dev/null
send result-card
background
mark away
until_ok 30 card || {
  vd shot no-card.png >/dev/null
  echo "这一轮结束后 30 秒没等到结果卡片的窗口；前台：$(resumed)"
  find_log
  echo "假 Claude 的日志：${log:-没有}"
  [[ -z $log ]] || android "tail -c 600 $log"
  echo "运行日志末尾："
  android "tail -n 8 /data/user/0/$PKG/files/diag/events.jsonl" || true
  exit 1
}
sleep 1.5 # 等进场动画放完再截图
vd shot card.png >/dev/null
echo "结果卡片的窗口挂上了"
vd key 4 >/dev/null
until_ok 10 no_card || { vd shot after-back.png >/dev/null; echo "按返回键后 10 秒卡片还在"; exit 1; }
vd shot after-back.png >/dev/null
echo "按返回键后卡片收起了"
