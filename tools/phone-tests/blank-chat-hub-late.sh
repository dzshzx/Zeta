#!/bin/bash
# 中枢起不来时应用照样起来：经 root 去掉测试版 zeta-hub 可执行文件的执行权限，结束应用进程（kill -9，不 force-stop）再打开应用，
# 核对中枢启动失败记进退出记录（连续启动失败往上加）、子进程没起来、测试版的无障碍服务照样连上。只在模拟器上跑（只动测试版）。
# 收尾：执行权限恢复原样，放回开跑前的退出记录（不给诊断页留下测试造成的记录），新的子进程稳定运行满 30 秒、连续启动失败归零，
# 不给后面的测试留状态。中枢晚起来以后空白新对话自己开成、模型菜单里有中枢下发的 Sonnet 由 BlankChatHubLateScreenTest、
# BlankChatModelMenuTest 管。
#   ZETA_PHONE_OWNER=<任务名> tools/phone-run tools/phone-tests/blank-chat-hub-late.sh
# 不发消息，不建会话。
set -euo pipefail
. "$ZETA_ROOT/tools/phone-tests/lib.sh"

failures() { exits_json | jq '.failures // 0'; }
failures_above() { (($(failures) > $1)); }

until_ok 60 hub_up || { echo "60 秒内没等到测试版的 zeta-hub 子进程"; exit 1; }
exits0=$(save_hub_exits)
BIN=$(android "readlink /proc/$(hub_pid)/exe" | tr -d '\r')
MODE=$(android "stat -c %a $BIN" | tr -d '\r')
[[ -n $BIN && -n $MODE ]] || { echo "取不到 zeta-hub 可执行文件"; exit 1; }
echo "zeta-hub：$BIN（权限 $MODE）"
restore() { android "chmod $MODE $BIN" || true; }
trap restore EXIT

# 一、去掉执行权限，结束应用进程再打开：中枢起不来，无障碍服务照样连上
android "chmod 600 $BIN"
app=$(app_pid)
android "kill -9 $app"
until_ok 15 pid_gone "$app" || { echo "应用进程 $app 没结束"; exit 1; }
before=$(failures)
android "am start --display $DISPLAY_ID -n $PKG/com.dzshzx.zeta.ui.MainActivity >/dev/null"
until_ok 20 failures_above "$before" || { echo "20 秒内中枢没有启动失败：$(exits_json | jq -c '{failures}')"; exit 1; }
until_ok 30 a11y_on || { echo "应用被重新打开后测试版的无障碍服务没连上"; exit 1; }
hub_up && { echo "去掉执行权限后中枢还是起来了"; exit 1; }
vd shot no-hub.png >/dev/null
echo "中枢起不来：连续启动失败 $(failures) 次，无障碍服务照样连上"

# 二、收尾：恢复执行权限，结束应用进程再打开，放回开跑前的退出记录；子进程稳定运行满门槛，连续启动失败归零
restore
restart_restoring_exits "$exits0"
echo "收尾：执行权限和退出记录已放回，连续启动失败已归零"
