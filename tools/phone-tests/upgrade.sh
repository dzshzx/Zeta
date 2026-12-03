#!/bin/bash
# 升级测试（只留手机系统这一段）：装上一个正式版、冷启动它，再覆盖安装当前构建，核对覆盖安装保住了应用的数据目录
# （测试前放进 files 的一个记号文件还在、所有者不变）、uid、通知权限、默认数字助理和无障碍里的测试版，当前构建能冷启动。
#   tools/tag-apk && ZETA_PHONE_OWNER=<任务名> tools/phone-run tools/phone-tests/upgrade.sh
# （成套验收 tools/acceptance 会先跑 tools/tag-apk。）只在模拟器上跑：要换装旧版本、改测试版的数据目录。
#
# 由单元测试管的：上一个正式版存下的五类数据（设备清单、设置、置顶、草稿、常用指令）和 Android 自己的设置，现在的代码读不读得出，
# 由固定样例 hub/settings/testdata/upgrade-v0.7.35 测：Go 的 TestReadsDataFromPreviousRelease（hub/settings）、
# TestReadsPinsFromPreviousRelease（helper），Robolectric 的 UpgradeFixtureTest。发了新的正式版、存法变了时照那里说的再做一份样例。
#
# 上一个正式版：模拟器上只有测试版，所以是当前提交之前最近一个 vX.Y.Z tag 的代码按测试版构建的包（tools/tag-apk 的缓存，
# 没有就失败并说明怎么准备）。ZETA_UPGRADE_FROM=vX.Y.Z 指定别的 tag。
#
# 不破坏环境：测试前把测试版的 shared_prefs、files/hub、files/drafts 挪到 /data/local/tmp 下（同一个分区里改名，所有者和
# SELinux 标签不变），旧版本起来时读不到、改不了它们，测完挪回原样。不卸载、不 pm clear：uid 不变，root 授权和密钥库里 Zeta 的
# ssh 密钥都还在。换装旧版本时系统会把测试版从无障碍启用列表里拿掉，装上旧版本后、收尾时都只把测试版这一项追加回去。脚本前后
# 各记一次 uid、通知权限、默认数字助理、无障碍，收尾后和测试前不同就算失败。上次中途被打断留下的备份，开头先挪回去。
set -euo pipefail
. "$ZETA_ROOT/tools/phone-tests/lib.sh"
. "$ZETA_ROOT/tools/config.sh"
[[ $ZETA_DEVICE == emu ]] || { echo "升级测试要换装旧版本，只在模拟器上跑" >&2; exit 2; }

D=/data/user/0/$PKG
BK=/data/local/tmp/zeta-upgrade-backup
MARK_FILE=files/upgrade-mark
MARK=$(cat /proc/sys/kernel/random/uuid)
NEW_APK=$ZETA_ROOT/app/build/outputs/apk/debug/app-debug.apk
FROM=${ZETA_UPGRADE_FROM:-$(git -C "$ZETA_ROOT" tag --merged HEAD --no-contains HEAD --sort=-v:refname --list 'v[0-9]*.[0-9]*.[0-9]*' |
  grep -E '^v[0-9]+\.[0-9]+\.[0-9]+$' | head -n 1)}
[[ -n $FROM ]] || { echo "当前提交之前没有正式版 tag"; exit 1; }
OLD_APK=${XDG_CACHE_HOME:-$HOME/.cache}/zeta/tag-apk/$FROM.apk
[[ -s $OLD_APK ]] || { echo "没有 $FROM 的测试版包：先跑 tools/tag-apk $FROM"; exit 1; }
[[ -s $NEW_APK ]] || { echo "没有当前构建的包 $NEW_APK"; exit 1; }

# restore_backup：测试版停着时（同一条命令里先停），删掉旧版本写的三处，把备份挪回去
restore_backup() {
  android "[ -d $BK ] || exit 0; am force-stop $PKG; rm -rf $D/shared_prefs $D/files/hub $D/files/drafts; \
for p in shared_prefs files/hub files/drafts; do [ -e $BK/\$p ] && mv $BK/\$p $D/\$p; done; am force-stop $PKG; \
rm -rf $BK"
}

installed_version() { android "dumpsys package $PKG | awk '/versionName=/ && !n++'" | tr -d '\r' | sed 's/.*versionName=//'; }
apk_version() { "$AAPT2" dump badging "$1" | sed -n "s/.*versionName='\([^']*\)'.*/\1/p"; }
AAPT2=$(zeta_aapt2)
[[ -n $AAPT2 ]] || { echo "找不到 aapt2，核对不了装上的版本"; exit 1; }
NEW_VERSION=$(apk_version "$NEW_APK")
OLD_VERSION=$(apk_version "$OLD_APK")

install_apk() {
  local size
  size=$(stat -c %s "$1")
  vd sh --stdin "pm install -r -d -S $size" <"$1" | tr -d '\r'
}

# env_state：覆盖安装不该改动的：测试版的 uid（root 授权按它认）、通知权限、默认数字助理、无障碍里有没有测试版
env_state() {
  # shellcheck disable=SC2016 # awk 的程序交给设备上的 shell
  android "echo uid=\$(stat -c %u $D); \
echo notify=\$(dumpsys package $PKG | awk '/POST_NOTIFICATIONS: granted/ && !n++' | grep -o 'granted=[a-z]*'); \
echo assistant=\$(cmd role get-role-holders --user 0 android.app.role.ASSISTANT); \
case \$(settings get secure enabled_accessibility_services) in *$PKG/*) echo a11y=on ;; *) echo a11y=off ;; esac" | tr -d '\r'
}

# 无障碍里没有测试版时只把它这一项追加回去，别的服务不动
add_back_a11y() {
  android "s=$PKG/com.dzshzx.zeta.phone.ZetaAccessibilityService; cur=\$(settings get secure enabled_accessibility_services); \
case \$cur in *\$s*) exit 0 ;; null | '') cur=\$s ;; *) cur=\$cur:\$s ;; esac; settings put secure enabled_accessibility_services \$cur; \
settings put secure accessibility_enabled 1"
}

cleanup() {
  local rc=$?
  set +e
  trap - EXIT
  [[ $(installed_version) == "$NEW_VERSION" ]] || { echo "装回当前构建 $NEW_VERSION"; install_apk "$NEW_APK"; }
  android "rm -f $D/$MARK_FILE"
  restore_backup
  if grep -qx a11y=on <<<"$ENV_BEFORE" && [[ $(env_state) == *a11y=off* ]]; then
    echo "无障碍里的测试版被拿掉了，追加回去"
    add_back_a11y
  fi
  local after
  after=$(env_state)
  if [[ $after != "$ENV_BEFORE" ]]; then
    echo "环境和测试前不一样："
    diff <(echo "$ENV_BEFORE") <(echo "$after")
    rc=1
  fi
  exit "$rc"
}

# 上次中途被打断时留下的备份是真正的测试前数据：先挪回去再开始
android "[ -d $BK ]" && { echo "上次的备份还在，先挪回去"; restore_backup; }
ENV_BEFORE=$(env_state)
echo "测试前的环境：$(paste -sd ' ' <<<"$ENV_BEFORE")"
trap cleanup EXIT

# ---- 挪开数据，放记号，装旧版本并冷启动 ----
android "am force-stop $PKG; rm -rf $BK; mkdir -p $BK/files; \
for p in shared_prefs files/hub files/drafts; do [ -e $D/\$p ] && mv $D/\$p $BK/\$p; done; am force-stop $PKG; true"
# 以测试版自己的身份写：所有者和 SELinux 标签就是应用自己写出来的样子
android "run-as $PKG sh -c 'echo $MARK > $MARK_FILE'"
owner_before=$(android "stat -c %u:%g $D/$MARK_FILE" | tr -d '\r')

echo "装 $FROM（$OLD_VERSION）"
install_apk "$OLD_APK"
[[ $(installed_version) == "$OLD_VERSION" ]] || { echo "装上的不是 $OLD_VERSION：$(installed_version)"; exit 1; }
# 换装旧版本（降级）时系统拿掉了无障碍里的测试版：照用户升级前的样子开着
grep -qx a11y=on <<<"$ENV_BEFORE" && add_back_a11y
vd launch >/dev/null
wait_text '.' 40 || { echo "旧版本 $FROM 冷启动后一直没有界面"; vd shot old-missing.png >/dev/null; exit 1; }
vd shot old.png >/dev/null

# ---- 覆盖安装当前构建 ----
echo "覆盖安装当前构建（$NEW_VERSION）"
install_apk "$NEW_APK"
[[ $(installed_version) == "$NEW_VERSION" ]] || { echo "装上的不是 $NEW_VERSION：$(installed_version)"; exit 1; }
upgraded=$(env_state)
fail=0
if [[ $upgraded != "$ENV_BEFORE" ]]; then
  echo "覆盖安装后 uid、权限、助理或无障碍和升级前不一样："
  diff <(echo "$ENV_BEFORE") <(echo "$upgraded") || true
  fail=1
fi
got=$(android "cat $D/$MARK_FILE 2>/dev/null" | tr -d '\r')
owner_after=$(android "stat -c %u:%g $D/$MARK_FILE 2>/dev/null" | tr -d '\r')
if [[ $got != "$MARK" || $owner_after != "$owner_before" ]]; then
  echo "覆盖安装后数据目录里的记号文件不对：内容「$got」、所有者 $owner_after（原来 $owner_before）"
  fail=1
fi
vd launch >/dev/null
wait_text '.' 40 || { echo "覆盖安装后当前构建冷启动一直没有界面"; fail=1; }
vd shot new.png >/dev/null
((fail == 0)) || { echo "从 $FROM 覆盖安装到 $NEW_VERSION 没保住系统状态"; exit 1; }
echo "从 $FROM 覆盖安装到 $NEW_VERSION：数据目录、uid、通知权限、默认助理、无障碍都保住了，当前构建能冷启动"
