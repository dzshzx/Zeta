#!/bin/bash
# 中枢晚于空白新对话起来时，新对话在中枢起来后自己开成（中枢的第一份设备快照换上新的空白对话，聊天页接着去开它）。只动测试版，模拟器和手机都能跑：
#   1. 经 root 去掉测试版 zeta-hub 可执行文件的执行权限，结束应用进程（kill -9，不 force-stop）再打开应用，在聊天页开一个空白新对话：
#      这时谁来调中枢都起不来（连续启动失败往上加），新对话没开成，模型菜单里没有中枢下发的模型；
#   2. 把执行权限改回去，打开再关上侧栏（侧栏刷新会话列表时把中枢拉起来；聊天页一直在，设备可用状态也不变）：中枢起来以后，
#      不重新进聊天页，模型菜单里就有中枢下发的 Sonnet（新对话在中枢里开成了）；
#   3. 收尾：执行权限恢复原样，新的子进程稳定运行满 30 秒、连续启动失败归零，不给后面的测试留状态。
#   ZETA_PHONE_OWNER=<任务名> tools/phone-run tools/phone-tests/blank-chat-hub-late.sh
# 不发消息，不建会话。
set -euo pipefail
. "$ZETA_ROOT/tools/phone-tests/lib.sh"

DIAG=/data/user/0/$PKG/files/diag
# 子进程正常运行过的门槛，对应 ZetaHubClient.STABLE_UPTIME_MS
STABLE_SEC=30

app_pid() { android "pidof $PKG || true" | tr -d '\r' | cut -d' ' -f1; }
hub_pid() {
  local app
  app=$(app_pid)
  [[ -n $app ]] || return 0
  android "for d in /proc/[0-9]*; do [ \"\$(cut -d' ' -f4 \$d/stat 2>/dev/null)\" = $app ] || continue; \
case \$(readlink \$d/exe 2>/dev/null) in *libzeta_hub*) echo \${d#/proc/} ;; esac; done; true" | tr -d '\r' | head -n 1
}
hub_up() { [[ -n $(hub_pid) ]]; }
alive() { [[ $(android "[ -d /proc/$1 ] && echo yes || echo no" | tr -d '\r') == yes ]]; }
gone() { ! alive "$1"; }
exits_json() { android "cat $DIAG/hub-exits.json 2>/dev/null || echo '{}'" | tr -d '\r'; }
failures() { exits_json | jq '.failures // 0'; }
failures_above() { (($(failures) > $1)); }
failures_at() { (($(failures) == $1)); }
until_ok() {
  local deadline=$((SECONDS + $1))
  shift
  until "$@"; do
    ((SECONDS < deadline)) || return 1
    sleep 0.5
  done
}
# 顶栏的模型胶囊（没开成时是「Claude · 默认」）；点开的模型菜单里有 Sonnet 说明中枢下发了这个对话的模型清单
PILL='^Claude · '
open_menu() { vd tap-text "$PILL" >/dev/null; sleep 1; }
back() { android "input -d $DISPLAY_ID keyevent KEYCODE_BACK" || true; sleep 1; }
SVC=$PKG/com.dzshzx.zeta.phone.ZetaAccessibilityService
a11y_on() { [[ $(android "settings get secure enabled_accessibility_services" | tr -d "\r") == *"$SVC"* ]]; }
nodes_ready() { vd nodes "." 2>/dev/null | grep -q .; }

until_ok 60 hub_up || { echo "60 秒内没等到测试版的 zeta-hub 子进程"; exit 1; }
BIN=$(android "readlink /proc/$(hub_pid)/exe" | tr -d '\r')
MODE=$(android "stat -c %a $BIN" | tr -d '\r')
[[ -n $BIN && -n $MODE ]] || { echo "取不到 zeta-hub 可执行文件"; exit 1; }
echo "zeta-hub：$BIN（权限 $MODE）"
restore() { android "chmod $MODE $BIN" || true; }
trap restore EXIT

# 一、中枢起不来时开空白新对话
android "chmod 600 $BIN"
app=$(app_pid)
android "kill -9 $app"
until_ok 15 gone "$app" || { echo "应用进程 $app 没结束"; exit 1; }
before=$(failures)
android "am start --display $DISPLAY_ID -n $PKG/com.dzshzx.zeta.ui.MainActivity >/dev/null"
until_ok 20 failures_above "$before" || { echo "20 秒内中枢没有启动失败：$(exits_json | jq -c '{failures}')"; exit 1; }
until_ok 30 a11y_on || { echo "应用被重新打开后测试版的无障碍服务没连上"; exit 1; }
until_ok 30 nodes_ready || { echo "30 秒内读不到测试屏上的控件"; exit 1; }
wait_text "$PILL" 20 || true
new_chat
wait_text "$PILL" 15 || { echo "新对话页没有模型胶囊"; vd shot no-pill.png >/dev/null; exit 1; }
hub_up && { echo "去掉执行权限后中枢还是起来了"; exit 1; }
open_menu
vd nodes >menu-before.txt || true
vd shot before.png >/dev/null
if grep -q 'Sonnet' menu-before.txt; then
  echo "中枢没起来时模型菜单里就有 Sonnet"
  exit 1
fi
back
echo "中枢起不来：连续启动失败 $(failures) 次，新对话的模型菜单里没有中枢下发的模型"

# 二、恢复执行权限，打开侧栏（它刷新会话列表，把中枢拉起来；聊天页一直在，不算重新进聊天页，设备可用状态也不变）再关上
restore
t0=$SECONDS
open_pane
back
until_ok 30 hub_up || { echo "恢复执行权限、打开侧栏后 30 秒内中枢没起来"; vd shot no-hub.png >/dev/null; exit 1; }
echo "中枢起来了：pid $(hub_pid)（恢复执行权限后 $((SECONDS - t0)) 秒）"
# 菜单开着时不一定跟着刷新：每几秒关了重开一次
sonnet_listed() { open_menu; wait_text "^Sonnet" 3 && return 0; back; return 1; }
until_ok 30 sonnet_listed || {
  echo "中枢起来以后新对话没开成：模型菜单里没有 Sonnet（$(vd nodes "$PILL" | tr '\n' ' ')）"
  vd shot not-opened.png >/dev/null
  exit 1
}
vd shot opened.png >/dev/null
back
echo "中枢起来后新对话自己开成了"

# 三、收尾：子进程稳定运行满门槛，连续启动失败归零
until_ok $((STABLE_SEC + 30)) failures_at 0 || { echo "收尾时连续启动失败没归零：$(exits_json | jq -c '{failures}')"; exit 1; }
echo "收尾：连续启动失败已归零"
