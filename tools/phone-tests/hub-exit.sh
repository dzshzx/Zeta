#!/bin/bash
# zeta-hub 子进程意外退出时应用跟着退出。只在模拟器上跑测试版：经 root 按进程号 kill -9 测试版的 zeta-hub 子进程（只杀它，
# 不 am force-stop，不碰正式版），核对
#   1. 子进程运行满 STABLE_SEC 秒后被杀：应用进程跟着退出，系统因为绑着无障碍服务把应用重新拉起，无障碍服务仍启用；
#      退出记录（files/diag/hub-exits.json）多一条：这个进程号、被信号 9 结束（退出码 137）、运行中退出、连续启动失败为 0；
#      运行日志（files/diag/events.jsonl）里有这次退出和「Zeta 跟着退出」；
#   2. 新进程里的子进程起来不到 STABLE_SEC 秒就被杀，连着 MAX_FAILURES - 1 次：每次应用都跟着退出并被系统拉起，连续启动失败逐次加一；
#   3. 连续第 MAX_FAILURES 次很快被杀：应用进程不退出、不再起子进程，连续启动失败记到 MAX_FAILURES；
#   4. 诊断页的「zeta-hub 子进程」一组列出累计退出次数、连续启动失败次数和这几次退出，点开详情有退出码 137（vd nodes 读结构）；
#   5. 收尾：root kill -9 应用进程（不 force-stop）后直接打开应用（短时间内连着死了几次，系统重新拉起服务的间隔会拉长，不等它），
#      新的子进程稳定运行满 STABLE_SEC 秒，连续启动失败归零，不给后面的验收项留状态。
#   ZETA_PHONE_OWNER=<任务名> tools/phone-run tools/phone-tests/hub-exit.sh
# 截图 diag.png（诊断页）、exit.png（退出详情页）。不开对话，没有要删的测试会话。
set -euo pipefail
. "$ZETA_ROOT/tools/phone-tests/lib.sh"

[[ ${ZETA_DEVICE:-emu} == emu ]] || { echo "只在模拟器上跑（不设 ZETA_DEVICE=phone）"; exit 2; }

DIAG=/data/user/0/$PKG/files/diag
SVC=$PKG/com.dzshzx.zeta.phone.ZetaAccessibilityService
# 子进程正常运行过的门槛，对应 ZetaHubClient.STABLE_UPTIME_MS
STABLE_SEC=30
# 连续启动失败到这么多次时不再跟着退出，对应 ZetaHubClient.MAX_START_FAILURES
MAX_FAILURES=3

app_pid() { android "pidof $PKG || true" | tr -d '\r' | cut -d' ' -f1; }

# hub_of <应用进程号>：父进程是它、可执行文件是 libzeta_hub*.so 的那个进程的进程号；没有时为空
hub_of() {
  android "for d in /proc/[0-9]*; do [ \"\$(cut -d' ' -f4 \$d/stat 2>/dev/null)\" = $1 ] || continue; \
case \$(readlink \$d/exe 2>/dev/null) in *libzeta_hub*) echo \${d#/proc/} ;; esac; done; true" | tr -d '\r' | head -n 1
}

# hub_pid：测试版主进程的 zeta-hub 子进程的进程号；没有时为空
hub_pid() {
  local app
  app=$(app_pid)
  [[ -n $app ]] || return 0
  hub_of "$app"
}

alive() { [[ $(android "[ -d /proc/$1 ] && echo yes || echo no" | tr -d '\r') == yes ]]; }

# age <进程号>：进程起来了多少秒（/proc/uptime 减去 stat 第 22 项的启动时刻）
age() {
  android "hz=\$(getconf CLK_TCK 2>/dev/null || echo 100); awk -v t=\$(cut -d' ' -f22 /proc/$1/stat) -v hz=\$hz '{ printf \"%d\", \$1 - t / hz }' /proc/uptime" | tr -d '\r'
}

# a11y_on：测试版的无障碍服务在启用列表里，且无障碍总开关开着
a11y_on() {
  [[ $(android "settings get secure enabled_accessibility_services" | tr -d '\r') == *"$SVC"* &&
    $(android "settings get secure accessibility_enabled" | tr -d '\r') == 1 ]]
}

exits_json() { android "cat $DIAG/hub-exits.json 2>/dev/null || echo '{}'" | tr -d '\r'; }

# until_ok <最多等几秒> <命令…>：每半秒试一次命令，成了返回 0；到点还不成返回 1
until_ok() {
  local deadline=$((SECONDS + $1))
  shift
  until "$@"; do
    ((SECONDS < deadline)) || return 1
    sleep 0.5
  done
}

hub_up() { [[ -n $(hub_pid) ]]; }
hub_older() { (($(age "$1") > STABLE_SEC)); }
gone() { ! alive "$1"; }
relaunched() { local p; p=$(app_pid); [[ -n $p && $p != "$1" ]]; }
failures_at() { (($(exits_json | jq '.failures // 0') == $1)); }
exits_at() { (($(exits_json | jq '.exits // 0') == $1)); }

# 一、准备：只往启用列表里追加测试版的无障碍服务，别的服务原样留着
android "cur=\$(settings get secure enabled_accessibility_services); case \$cur in *$SVC*) ;; null | '') settings put secure enabled_accessibility_services $SVC ;; \
*) settings put secure enabled_accessibility_services \$cur:$SVC ;; esac; settings put secure accessibility_enabled 1"
until_ok 20 a11y_on || { echo "测试版的无障碍服务没启用上"; exit 1; }
until_ok 60 hub_up || { echo "60 秒内没等到测试版的 zeta-hub 子进程"; vd shot no-hub.png >/dev/null; exit 1; }
before=$(exits_json | jq '.exits // 0')

# 二、子进程运行满门槛后被杀：应用跟着退出，系统把它拉起来
hub=$(hub_pid)
app=$(app_pid)
until_ok $((STABLE_SEC + 30)) hub_older "$hub" || { echo "zeta-hub（pid $hub）没活满 $STABLE_SEC 秒"; exit 1; }
until_ok 10 failures_at 0 || { echo "稳定运行满 $STABLE_SEC 秒后连续启动失败应归零：$(exits_json | jq -c "{failures}")"; exit 1; }
alive "$app" || { echo "应用进程 $app 在杀子进程之前就没了"; exit 1; }
echo "应用进程 $app，zeta-hub $hub 已运行 $(age "$hub") 秒"
android "kill -9 $hub"
t0=$SECONDS
until_ok 15 gone "$app" || { echo "kill -9 zeta-hub 后 15 秒应用进程 $app 还在"; exit 1; }
echo "应用进程跟着退出（$((SECONDS - t0)) 秒）"
until_ok 60 relaunched "$app" || { echo "60 秒内系统没把应用拉起来"; exit 1; }
app2=$(app_pid)
echo "系统拉起了应用：pid $app2（杀子进程后 $((SECONDS - t0)) 秒）"
until_ok 20 a11y_on || {
  echo "应用被拉起后无障碍服务不在启用状态：$(android 'settings get secure enabled_accessibility_services; settings get secure accessibility_enabled' | tr -d '\r' | paste -sd' ')"
  exit 1
}
echo "无障碍服务仍启用"

record=$(exits_json)
after=$(jq '.exits // 0' <<<"$record")
((after == before + 1)) || { echo "累计退出次数 $before → $after，应加一"; exit 1; }
last=$(jq -c '.recent[-1] | {pid, code, started, by_zeta, uptime_ms}' <<<"$record")
[[ $(jq -r '.pid' <<<"$last") == "$hub" && $(jq -r '.code' <<<"$last") == 137 && $(jq -r '.started' <<<"$last") == true &&
  $(jq -r '.by_zeta' <<<"$last") == false && $(jq -r '.uptime_ms' <<<"$last") -ge $((STABLE_SEC * 1000)) ]] ||
  { echo "退出记录不对：$last（应是 pid $hub、退出码 137、运行满 $STABLE_SEC 秒）"; exit 1; }
[[ $(jq '.failures // 0' <<<"$record") == 0 ]] || { echo "正常运行过的退出不算启动失败：$(jq -c '{failures}' <<<"$record")"; exit 1; }
echo "退出记录：$last，累计退出 $after 次"
# 取回运行日志在这边用 jq 数条数（不打印日志）
logged=$(android "cat $DIAG/events.jsonl" | tr -d '\r' |
  jq -rR --arg pid "pid $hub" 'fromjson? | select((.m | startswith("zeta-hub 子进程退出：被信号 9（SIGKILL）结束")) and (.m | contains($pid)) and (.m | contains("Zeta 跟着退出"))) | .t' | wc -l)
((logged >= 1)) || { echo "运行日志里没有这次退出"; exit 1; }

# start_young：在测试屏上打开应用，等新的子进程起来，放进 young_hub；它已经快到门槛时失败
young_hub=''
start_young() {
  android "am start --display $DISPLAY_ID -n $PKG/com.dzshzx.zeta.ui.MainActivity >/dev/null"
  until_ok 30 hub_up || { echo "30 秒内没等到新的 zeta-hub 子进程"; vd shot no-hub-young.png >/dev/null; exit 1; }
  young_hub=$(hub_pid)
  local a
  a=$(age "$young_hub")
  ((a < STABLE_SEC - 5)) || { echo "新的 zeta-hub（pid $young_hub）已运行 $a 秒，来不及在门槛前杀掉"; exit 1; }
}
quick_pids=()
total=$after

# 三、新进程里的子进程很快被杀，连着 MAX_FAILURES - 1 次：应用每次都跟着退出、被系统拉起
for n in $(seq 1 $((MAX_FAILURES - 1))); do
  start_young
  app=$(app_pid)
  android "kill -9 $young_hub"
  quick_pids+=("$young_hub")
  total=$((total + 1))
  until_ok 15 gone "$app" || { echo "第 $n 次很快被杀后应用进程 $app 应跟着退出"; exit 1; }
  until_ok 60 relaunched "$app" || { echo "第 $n 次很快被杀后 60 秒内系统没把应用拉起来"; exit 1; }
  until_ok 10 failures_at "$n" || { echo "连续启动失败应是 $n：$(exits_json | jq -c '{exits, failures}')"; exit 1; }
  until_ok 20 a11y_on || { echo "第 $n 次拉起后无障碍服务不在启用状态"; exit 1; }
  echo "第 $n 次很快被杀（pid $young_hub）：应用跟着退出并被拉起（pid $(app_pid)），连续启动失败 $n 次"
done

# 四、连续第 MAX_FAILURES 次很快被杀：应用不退出，不再起子进程
start_young
app=$(app_pid)
android "kill -9 $young_hub"
quick_pids+=("$young_hub")
total=$((total + 1))
until_ok 15 failures_at $MAX_FAILURES || { echo "连续启动失败应是 $MAX_FAILURES：$(exits_json | jq -c '{exits, failures}')"; exit 1; }
until_ok 5 exits_at $total || { echo "累计退出次数应是 $total"; exit 1; }
alive "$app" || { echo "连续第 $MAX_FAILURES 次很快退出时应用进程 $app 不应退出"; exit 1; }
[[ -z $(hub_of "$app") ]] || { echo "到上限后不应再起子进程"; exit 1; }
failed_logged=$(android "cat $DIAG/events.jsonl" | tr -d '\r' |
  jq -rR --arg pid "pid $young_hub" --arg n "连续启动失败 $MAX_FAILURES 次" 'fromjson? | select((.m | contains($pid)) and (.m | contains($n)) and (.m | contains("Zeta 跟着退出") | not)) | .t' | wc -l)
((failed_logged >= 1)) || { echo "运行日志里没有这次启动失败"; exit 1; }
echo "连续第 $MAX_FAILURES 次很快被杀（pid $young_hub）：应用进程 $app 还在，不再起子进程"

# 五、诊断页：「zeta-hub 子进程」一组列着累计退出、连续启动失败和这几次退出，点开详情有退出码
android "am start --display $DISPLAY_ID --activity-single-top -n $PKG/com.dzshzx.zeta.ui.MainActivity \
--es com.dzshzx.zeta.extra.SETTINGS_PAGE Diagnostics >/dev/null"
wait_text '^zeta-hub 子进程$' 15 || { echo "诊断页没有「zeta-hub 子进程」一组"; vd shot diag-missing.png >/dev/null; exit 1; }
wait_text '^累计退出$' 5 || { echo "诊断页没有累计退出这一行"; vd shot diag.png >/dev/null; exit 1; }
wait_text "^$total 次$" 5 || { echo "诊断页的累计退出不是 $total 次"; vd shot diag.png >/dev/null; exit 1; }
wait_text '^连续启动失败$' 5 || { echo "诊断页没有连续启动失败这一行"; vd shot diag.png >/dev/null; exit 1; }
wait_text "^$MAX_FAILURES 次\$" 5 || { echo "诊断页的连续启动失败不是 $MAX_FAILURES 次"; vd shot diag.png >/dev/null; exit 1; }
for p in "$hub" "${quick_pids[@]}"; do
  wait_text "PID $p\$" 5 || { echo "诊断页没列出 pid $p 的退出"; vd shot diag.png >/dev/null; exit 1; }
done
vd shot diag.png >/dev/null
vd tap-text 'SIGKILL' >/dev/null
wait_text '^退出码$' 10 || { echo "没打开退出详情页"; vd shot exit.png >/dev/null; exit 1; }
wait_text '^137$' 5 || { echo "退出详情页没有退出码 137"; vd shot exit.png >/dev/null; exit 1; }
vd nodes '退出时间|怎么结束的|退出码|运行时长|^PID$|^137$|SIGKILL' || true
vd shot exit.png >/dev/null
echo "诊断页看得到这几次退出"

# 六、收尾：结束应用进程（root kill -9，不 force-stop）再直接打开应用，新的子进程稳定运行满门槛，连续启动失败归零
android "kill -9 $app"
until_ok 15 gone "$app" || { echo "应用进程 $app 没结束"; exit 1; }
android "am start --display $DISPLAY_ID -n $PKG/com.dzshzx.zeta.ui.MainActivity >/dev/null"
until_ok 30 hub_up || { echo "收尾时没等到新的 zeta-hub 子进程"; exit 1; }
until_ok $((STABLE_SEC + 30)) failures_at 0 || { echo "收尾时连续启动失败没归零：$(exits_json | jq -c '{failures}')"; exit 1; }
echo "收尾：连续启动失败已归零"
