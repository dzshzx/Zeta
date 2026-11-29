#!/bin/bash
# 归属中枢的设置冷启动后改、重启后还在：设置首页的「自动加载网络图片」在冷启动后点一下，等 zeta-hub 把新值存进
# files/hub/zeta.json，force-stop 后重开，文件和 zeta.xml 里还是新值；重开后一能点就再点一下改回原值，再重开一次确认改回去的也留着。
# zeta.json 只由 zeta-hub 写（Kotlin 经 settings.sync 推给它），这里只按键名读这一项。
#   ZETA_PHONE_OWNER=<任务名> tools/phone-run tools/phone-tests/hub-settings-persist.sh
# 测试版被 force-stop 后无障碍服务由 AccessibilityGuard 加回去，要几十秒，所以找控件的等待放得宽。
set -euo pipefail
. "$ZETA_ROOT/tools/phone-tests/lib.sh"

COMPONENT=$PKG/com.dzshzx.zeta.ui.MainActivity
EXTRA=com.dzshzx.zeta.extra.SETTINGS_PAGE
HUB_JSON=/data/user/0/$PKG/files/hub/zeta.json
TITLE='^自动加载网络图片$'

# zeta.json 里 autoLoadRemoteImages 的值（true、false；没有这一项时为空）
hub_value() {
  android "grep -oE '\"autoLoadRemoteImages\": *\\{[^}]*\\}' $HUB_JSON 2>/dev/null || true" |
    grep -oE 'true|false' || true
}

# zeta.xml 里 autoLoadRemoteImages 的值（没有这一项时为空）
pref_value() { vd prefs autoLoadRemoteImages | grep -oE 'value="(true|false)"' | grep -oE 'true|false' || true; }

# 冷启动：force-stop 后在测试屏上重开
relaunch() {
  android "am force-stop $PKG"
  vd launch >/dev/null
}

# 开设置首页（经权限健康页的深链再按返回，同 settings-pages.sh），往下翻到开关那一行再点它
toggle() {
  wait_text '.' 90 || { echo "测试屏上一直没有控件（无障碍服务没回来？）"; vd shot no-nodes.png >/dev/null; exit 1; }
  android "am start --display $DISPLAY_ID --activity-single-top -n $COMPONENT --es $EXTRA Permissions >/dev/null"
  wait_text '^权限与状态$' 30 || { echo "没打开权限健康页"; vd shot no-permissions.png >/dev/null; exit 1; }
  vd key 4 >/dev/null
  local i
  for ((i = 0; i < 8; i++)); do
    wait_text "$TITLE" 3 && break
    vd swipe 600 2000 600 900 300 >/dev/null
  done
  vd tap-text "$TITLE" >/dev/null || { echo "设置首页找不到「自动加载网络图片」"; vd shot no-switch.png >/dev/null; exit 1; }
}

# wait_hub <值> <最多等几秒>：等 zeta-hub 把 <值> 存进 zeta.json
wait_hub() {
  local i
  for ((i = 0; i < $2 * 2; i++)); do
    [[ $(hub_value) == "$1" ]] && return 0
    sleep 0.5
  done
  echo "zeta.json 里的 autoLoadRemoteImages 是「$(hub_value)」，应为 $1"
  return 1
}

# expect_kept <值>：重开后 zeta.json 和 zeta.xml 里都还是 <值>
expect_kept() {
  relaunch
  wait_text '.' 90 || true
  [[ $(hub_value) == "$1" ]] || { echo "重开后 zeta.json 里是「$(hub_value)」，应为 $1"; exit 1; }
  [[ $(pref_value) == "$1" ]] || { echo "重开后 zeta.xml 里是「$(pref_value)」，应为 $1"; exit 1; }
}

orig=$(pref_value)
[[ -n $orig ]] || orig=false
if [[ $orig == true ]]; then flipped=false; else flipped=true; fi
echo "原值 $orig，先改成 $flipped"

toggle
wait_hub "$flipped" 15 || exit 1
[[ $(pref_value) == "$flipped" ]] || { echo "zeta.xml 里没跟着改：$(pref_value)"; exit 1; }
expect_kept "$flipped"
echo "改成 $flipped 后重开，设置还在"

# 重开后一能点就改回去（无障碍服务回来之前点不了，所以不一定赶在中枢初始化期间；那种时序由 HubSettingsSyncTest 覆盖）
toggle
wait_hub "$orig" 15 || exit 1
expect_kept "$orig"
echo "冷启动后改回 $orig，重开后也还在"
