#!/bin/bash
# zeta-hub 子进程意外退出时应用跟着退出、由系统拉起。只在模拟器上跑测试版：经 root 按进程号 kill -9 测试版的 zeta-hub 子进程
# （只杀它，不 am force-stop，不碰正式版），子进程已运行满 STABLE_SEC 秒，核对应用进程跟着退出、系统因为绑着无障碍服务把应用重新拉起、
# 无障碍服务仍启用。收尾 root kill -9 应用进程后直接打开应用，放回开跑前的退出记录（不给诊断页留下测试造成的记录），新的子进程稳定运行满
# STABLE_SEC 秒、连续启动失败归零，不给后面的验收项留状态。
# 退出记录怎么算（先落盘再结束应用、很快退出算连续启动失败、到上限不再跟着退出）由 ZetaHubClientTest 管，运行日志里那一条由
# HubExitLogLinesTest 管，诊断页「zeta-hub 子进程」一组和退出详情由 HubExitsPageTest 管。
#   ZETA_PHONE_OWNER=<任务名> tools/phone-run tools/phone-tests/hub-exit.sh
# 不开对话，没有要删的测试会话。
set -euo pipefail
. "$ZETA_ROOT/tools/phone-tests/lib.sh"

[[ ${ZETA_DEVICE:-emu} == emu ]] || { echo "只在模拟器上跑（不设 ZETA_DEVICE=phone）"; exit 2; }

# age <进程号>：进程起来了多少秒（/proc/uptime 减去 stat 第 22 项的启动时刻）
age() {
  android "hz=\$(getconf CLK_TCK 2>/dev/null || echo 100); awk -v t=\$(cut -d' ' -f22 /proc/$1/stat) -v hz=\$hz '{ printf \"%d\", \$1 - t / hz }' /proc/uptime" | tr -d '\r'
}

hub_older() { (($(age "$1") > STABLE_SEC)); }
relaunched() { local p; p=$(app_pid); [[ -n $p && $p != "$1" ]]; }

# 一、准备：只往启用列表里追加测试版的无障碍服务，别的服务原样留着
android "cur=\$(settings get secure enabled_accessibility_services); case \$cur in *$SVC*) ;; null | '') settings put secure enabled_accessibility_services $SVC ;; \
*) settings put secure enabled_accessibility_services \$cur:$SVC ;; esac; settings put secure accessibility_enabled 1"
until_ok 20 a11y_on || { echo "测试版的无障碍服务没启用上"; exit 1; }
until_ok 60 hub_up || { echo "60 秒内没等到测试版的 zeta-hub 子进程"; vd shot no-hub.png >/dev/null; exit 1; }
before=$(save_hub_exits)

# 二、子进程运行满门槛后被杀：应用跟着退出，系统把它拉起来，无障碍服务仍启用
hub=$(hub_pid)
app=$(app_pid)
until_ok $((STABLE_SEC + 30)) hub_older "$hub" || { echo "zeta-hub（pid $hub）没活满 $STABLE_SEC 秒"; exit 1; }
alive "$app" || { echo "应用进程 $app 在杀子进程之前就没了"; exit 1; }
echo "应用进程 $app，zeta-hub $hub 已运行 $(age "$hub") 秒"
android "kill -9 $hub"
t0=$SECONDS
until_ok 15 pid_gone "$app" || { echo "kill -9 zeta-hub 后 15 秒应用进程 $app 还在"; exit 1; }
echo "应用进程跟着退出（$((SECONDS - t0)) 秒）"
until_ok 60 relaunched "$app" || { echo "60 秒内系统没把应用拉起来"; exit 1; }
echo "系统拉起了应用：pid $(app_pid)（杀子进程后 $((SECONDS - t0)) 秒）"
until_ok 20 a11y_on || {
  echo "应用被拉起后无障碍服务不在启用状态：$(android 'settings get secure enabled_accessibility_services; settings get secure accessibility_enabled' | tr -d '\r' | paste -sd' ')"
  exit 1
}
echo "无障碍服务仍启用"

# 三、收尾：结束应用进程再直接打开应用，放回开跑前的退出记录；新的子进程稳定运行满门槛，连续启动失败归零
restart_restoring_exits "$before"
echo "收尾：退出记录已放回开跑前的样子，连续启动失败已归零"
