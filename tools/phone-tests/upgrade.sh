#!/bin/bash
# 升级测试：装上一个正式版，按共用中枢的存法放进设备清单、设置、置顶、草稿和常用指令，以及 Android 自己的设置，
# 冷启动旧版本确认它认得这份数据，再覆盖安装当前构建，核对五类数据与界面上的草稿、常用指令列表都在。
#   tools/tag-apk && ZETA_PHONE_OWNER=<任务名> tools/phone-run tools/phone-tests/upgrade.sh
# （成套验收 tools/acceptance 会先跑 tools/tag-apk。）只在模拟器上跑：要换装旧版本、改测试版的数据目录。
#
# 上一个正式版：模拟器上只有测试版，所以是当前提交之前最近一个 vX.Y.Z tag 的代码按测试版构建的包（tools/tag-apk 的缓存，
# 没有就失败并说明怎么准备）。ZETA_UPGRADE_FROM=vX.Y.Z 指定别的 tag。
#
# 放数据：测试版私有目录按共用中枢存法写入——files/hub/zeta.json（设备清单 remoteHosts、归中枢的设置、常用指令 savedPrompts、
# 本机默认目录）、files/hub/zeta_drafts.json（草稿）、files/hub/drafts/<图片号>（草稿图片）；置顶直接写进核心的
# ~/.config/zeta-dev/pinned（一行一个会话 ID）；shared_prefs/zeta.xml 仅保留原有的 Linux 环境等设置、Android 独有项
# （keepScreenOn=false）和本机自定义名 localName，不含已收进中枢的键。本机自定义名照 v0.7.30 的存法只放在 zeta.xml：
# 那一版的中枢不认它，v0.7.31 起的版本启动后把它搬进 files/hub/zeta.json 并从 zeta.xml 删掉（旧版本就是这样的版本时由它自己搬）。再冷启动旧版本，打开常用指令确认它读得出 files/hub/zeta.json 并核对五类数据完好，
# 再覆盖安装当前构建，核对五类数据与界面上的新对话草稿、常用指令列表都在。
#
# 不破坏环境：测试前把测试版的 shared_prefs、files/hub、files/drafts 挪到 /data/local/tmp 下（同一个分区里改名，所有者和
# SELinux 标签不变），测完删掉测试写的、挪回原样。不卸载、不 pm clear：uid 不变，root 授权和密钥库里 Zeta 的 ssh 密钥都还在。
# 换装旧版本时系统会把测试版从无障碍启用列表里拿掉，收尾时只把测试版这一项追加回去。脚本前后各记一次 uid、通知权限、
# 默认数字助理、无障碍，收尾后和测试前不同就算失败。上次中途被打断留下的备份，开头先挪回去。测完删掉测试会话和核心里它的置顶。
# shellcheck disable=SC2016 # 单引号里的是 jq、awk 的程序和交给设备上 shell 的命令，本来就不该由这里展开
set -euo pipefail
. "$ZETA_ROOT/tools/phone-tests/lib.sh"
. "$ZETA_ROOT/tools/config.sh"
[[ $ZETA_DEVICE == emu ]] || { echo "升级测试要换装旧版本，只在模拟器上跑" >&2; exit 2; }

D=/data/user/0/$PKG
BK=/data/local/tmp/zeta-upgrade-backup
WORK=/data/local/tmp/zeta-upgrade-work
NEW_APK=$ZETA_ROOT/app/build/outputs/apk/debug/app-debug.apk
FROM=${ZETA_UPGRADE_FROM:-$(git -C "$ZETA_ROOT" tag --merged HEAD --no-contains HEAD --sort=-v:refname --list 'v[0-9]*.[0-9]*.[0-9]*' |
  grep -E '^v[0-9]+\.[0-9]+\.[0-9]+$' | head -n 1)}
[[ -n $FROM ]] || { echo "当前提交之前没有正式版 tag"; exit 1; }
OLD_APK=${XDG_CACHE_HOME:-$HOME/.cache}/zeta/tag-apk/$FROM.apk
[[ -s $OLD_APK ]] || { echo "没有 $FROM 的测试版包：先跑 tools/tag-apk $FROM"; exit 1; }
[[ -s $NEW_APK ]] || { echo "没有当前构建的包 $NEW_APK"; exit 1; }

# 测试值。设置都取和默认不同的值，升级后才看得出是不是原样保留
ID=$(cat /proc/sys/kernel/random/uuid)
SESSION_DIR=/tmp/zeta-upgrade-test
HOST_ID=r-upgrade # 远程主机的编号要以 r- 开头，否则中枢读盘时当坏条目跳过
HOST_NAME=升级测试主机
LOCAL_NAME=升级测试本机
LOCAL_CWD=/tmp
PROMPT_ID=upgrade-prompt-1
PROMPT_TEXT="upgrade test prompt $ID"
NEW_DRAFT="upgrade new draft"
SESSION_DRAFT="upgrade session draft $ID"
IMAGE_ID=upgrade-image-1
# 1×1 的 PNG
PNG_B64=iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==
PNG_BYTES=$(base64 -d <<<"$PNG_B64" | wc -c)
PNG_MD5=$(base64 -d <<<"$PNG_B64" | md5sum | cut -d' ' -f1)
NOW_MS=$(($(date +%s) * 1000))
PINNED_FILE=$ROOTFS/home/$ZETA_LINUX_USER/.config/zeta-dev/pinned
# 写测试 zeta.xml 前去掉这些键，确保 zeta.xml 只留 Linux 环境和 Android 独有设置，不带任何旧中枢键
STRIP_XML_KEYS="remoteHosts backend paneAll sessionSort dark autoLoadRemoteImages autoUpdateCheck updateCheckedAt updateNotified \
remoteClaude autoCompact autoCompactPercent autoTitle harness localName keepScreenOn pinnedSessions savedPrompts \
hubMigratedSettings hubMigratedPins hubMigratedDrafts"

hosts_json=$(jq -nc --arg id "$HOST_ID" --arg name "$HOST_NAME" \
  '[{id: $id, name: $name, target: "ssh://zeta-upgrade@127.0.0.1:1", home: "/home/zeta-upgrade", cwd: "/home/zeta-upgrade", off: true}]')
prompts_json=$(jq -nc --arg id "$PROMPT_ID" --arg text "$PROMPT_TEXT" '[{id: $id, name: "升级测试指令", text: $text}]')
drafts_payload=$(jq -nc --arg id "$ID" --arg nd "$NEW_DRAFT" --arg sd "$SESSION_DRAFT" --arg img "$IMAGE_ID" \
  --argjson bytes "$PNG_BYTES" --argjson at "$NOW_MS" '{version: 1, drafts: [
    {key: "new", text: $nd, selection: [($nd | length), ($nd | length)], images: [], files: [], at: $at},
    {key: $id, text: $sd, selection: [0, 0], images: [{id: $img, type: "image/png", bytes: $bytes}], files: [], at: ($at - 1000)}]}')
hub_json=$(jq -nc \
  --arg hosts "$hosts_json" \
  --arg prompts "$prompts_json" \
  --arg host "$HOST_ID" \
  --arg localCwd "$LOCAL_CWD" \
  --argjson now "$NOW_MS" \
  '{
    remoteHosts: {t: "s", v: $hosts},
    backend: {t: "s", v: "local"},
    paneAll: {t: "b", v: true},
    dark: {t: "b", v: true},
    desktopSessionSort: {t: "s", v: "created"},
    autoLoadRemoteImages: {t: "b", v: true},
    autoUpdateCheck: {t: "b", v: false},
    updateCheckedAt: {t: "l", v: $now},
    updateNotified: {t: "i", v: 990},
    remoteClaude: {t: "set", v: [
      "local/autoTitle=false",
      "local/autoCompactPercent=42",
      "local/defaultHarness=agy",
      ($host + "/autoTitle=false")
    ]},
    savedPrompts: {t: "s", v: $prompts},
    localCwd: {t: "s", v: $localCwd}
  }')
hub_drafts_json=$(jq -nc --arg drafts "$drafts_payload" '{drafts: {t: "s", v: $drafts}}')

# 放进 zeta.xml 的测试键：Android 独有的一项，和 v0.7.30 只存在这里的本机自定义名；其余保留原环境配置
seed_xml_lines() {
  cat <<EOF
    <boolean name="keepScreenOn" value="false" />
    <string name="localName">$LOCAL_NAME</string>
EOF
}

# 从原 zeta.xml 去掉 STRIP_XML_KEYS 的各项（单行的、跨行的 set 和字符串），在 </map> 前插入 Android 测试键
FILTER_AWK='BEGIN { n = split(keys, k, " "); for (i = 1; i <= n; i++) drop[k[i]] = 1 }
skip { if (index($0, "</" tag ">")) skip = 0; next }
match($0, /<[a-z]+ name="[^"]*"/) {
  s = substr($0, RSTART + 1, RLENGTH - 1); sp = index(s, " "); tag = substr(s, 1, sp - 1)
  key = substr(s, sp + 7); key = substr(key, 1, length(key) - 1)
  if (key in drop) { if (!index($0, "/>") && !index($0, "</" tag ">")) skip = 1; next }
}
/<\/map>/ { while ((getline line < seed) > 0) print line }
{ print }'

# ---- 收尾：装回当前构建、把挪走的数据挪回原样、删测试会话和核心里它的置顶 ----

# restore_backup：测试版停着时（同一条命令里先停），删掉测试写的三处，把备份挪回去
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

# env_state：不该被升级测试改动的环境：测试版的 uid（root 授权按它认）、通知权限、默认数字助理、无障碍里有没有测试版
env_state() {
  android "echo uid=\$(stat -c %u $D); \
echo notify=\$(dumpsys package $PKG | awk '/POST_NOTIFICATIONS: granted/ && !n++' | grep -o 'granted=[a-z]*'); \
echo assistant=\$(cmd role get-role-holders --user 0 android.app.role.ASSISTANT); \
case \$(settings get secure enabled_accessibility_services) in *$PKG/*) echo a11y=on ;; *) echo a11y=off ;; esac" | tr -d '\r'
}

cleanup() {
  local rc=$?
  set +e
  trap - EXIT
  [[ $(installed_version) == "$NEW_VERSION" ]] || { echo "装回当前构建 $NEW_VERSION"; install_apk "$NEW_APK"; }
  restore_backup
  android "rm -rf $WORK"
  drop_session "$ID" "$SESSION_DIR"
  vd debian "f=~/.config/zeta-dev/pinned; [ -f \$f ] && sed -i '/^$ID\( .*\)\{0,1\}\$/d' \$f; true" >/dev/null
  # 换装旧版本时系统把测试版从无障碍启用列表里拿掉了；测试前开着的，只把测试版这一项追加回去，别的服务不动
  if grep -qx a11y=on <<<"$ENV_BEFORE" && [[ $(env_state) == *a11y=off* ]]; then
    echo "无障碍里的测试版被拿掉了，追加回去"
    android "s=$PKG/com.dzshzx.zeta.phone.ZetaAccessibilityService; cur=\$(settings get secure enabled_accessibility_services); \
case \$cur in null | '') cur=\$s ;; *) cur=\$cur:\$s ;; esac; settings put secure enabled_accessibility_services \$cur; \
settings put secure accessibility_enabled 1"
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

# ---- 备份，装旧版本，按中枢存法放数据 ----
android "am force-stop $PKG; rm -rf $BK $WORK; mkdir -p $BK/files $WORK; \
for p in shared_prefs files/hub files/drafts; do [ -e $D/\$p ] && mv $D/\$p $BK/\$p; done; am force-stop $PKG; true"
android "[ -f $BK/shared_prefs/zeta.xml ]" || { echo "测试版没有 zeta.xml，没法保留它的 Linux 环境设置"; exit 1; }

echo "装 $FROM（$OLD_VERSION）"
install_apk "$OLD_APK"
[[ $(installed_version) == "$OLD_VERSION" ]] || { echo "装上的不是 $OLD_VERSION：$(installed_version)"; exit 1; }

seed_session "$ID" "$SESSION_DIR" "upgrade test question" "upgrade test answer"
vd debian "mkdir -p ~/.config/zeta-dev && grep -qxF '$ID' ~/.config/zeta-dev/pinned 2>/dev/null || echo '$ID' >> ~/.config/zeta-dev/pinned"
seed_xml_lines | vd sh --stdin "cat > $WORK/seed.xml"
printf '%s\n' "$FILTER_AWK" | vd sh --stdin "cat > $WORK/filter.awk"
printf '%s\n' "$hub_json" | vd sh --stdin "cat > $WORK/zeta.json"
printf '%s\n' "$hub_drafts_json" | vd sh --stdin "cat > $WORK/zeta_drafts.json"
base64 -d <<<"$PNG_B64" | vd sh --stdin "cat > $WORK/image"
android "chmod 644 $WORK/*"
# 以测试版自己的身份写（run-as）：文件的所有者和 SELinux 标签就是应用自己写出来的样子。停、写、再停在同一条命令里，
# 免得系统重新绑定通知监听时拉起来的进程先读到半份数据
android "am force-stop $PKG; \
awk -v keys='$STRIP_XML_KEYS' -v seed=$WORK/seed.xml -f $WORK/filter.awk $BK/shared_prefs/zeta.xml | \
  run-as $PKG sh -c 'mkdir -p shared_prefs files/hub/drafts && cat > shared_prefs/zeta.xml' && \
for x in $BK/shared_prefs/*.xml; do case \${x##*/} in zeta.xml | zeta_drafts.xml) ;; *) run-as $PKG sh -c \"cat > shared_prefs/\${x##*/}\" < \$x ;; esac; done && \
run-as $PKG sh -c 'cat > files/hub/zeta.json' < $WORK/zeta.json && \
run-as $PKG sh -c 'cat > files/hub/zeta_drafts.json' < $WORK/zeta_drafts.json && \
run-as $PKG sh -c 'cat > files/hub/drafts/$IMAGE_ID' < $WORK/image; rc=\$?; am force-stop $PKG; exit \$rc"
for k in rootfs keepScreenOn localName; do
  [[ -n $(vd prefs "$k") ]] || { echo "放进 zeta.xml 的数据不全：没有 $k"; exit 1; }
done

# snapshot：一次读出要核对的全部：zeta.json、zeta_drafts.json、草稿图片的 md5、核心的置顶、Android 独有设置
SNAP=''
snapshot() {
  SNAP=$(android "echo -n 'json '; cat $D/files/hub/zeta.json 2>/dev/null | tr -d '\n'; echo; \
echo -n 'drafts '; cat $D/files/hub/zeta_drafts.json 2>/dev/null | tr -d '\n'; echo; \
echo \"image \$(md5sum $D/files/hub/drafts/$IMAGE_ID 2>/dev/null | cut -d' ' -f1)\"; \
grep -qE '^$ID( |\$)' $PINNED_FILE 2>/dev/null && echo core-pinned; \
grep -q 'name=\"keepScreenOn\" value=\"false\"' $D/shared_prefs/zeta.xml && echo android-kept; \
grep -q 'name=\"localName\"' $D/shared_prefs/zeta.xml && echo xml-localname; true" | tr -d '\r')
}
snap_field() { sed -n "s/^$1 //p" <<<"$SNAP"; }

# 各类数据核对：对上时返回 0，对不上时把差在哪写进 WHY
WHY=''
need_json() {
  json=$(snap_field json)
  [[ -n $json ]] || { WHY="没有 files/hub/zeta.json"; return 1; }
}
json_check() {
  local json filter=$1
  shift
  need_json || return 1
  jq -e "$@" "$filter" <<<"$json" >/dev/null 2>&1
}
settings_ok() {
  local json bad
  need_json || return 1
  # 逐项核对，对不上的列出键名（不打印值：zeta.json 里还有别的设置）
  bad=$(jq -r --arg host "$HOST_ID" --arg name "$HOST_NAME" --arg localCwd "$LOCAL_CWD" --argjson now "$NOW_MS" '[
    {k: "remoteHosts", ok: ((.remoteHosts.v // "[]" | fromjson | map(select(.id == $host and .name == $name and .off == true)) | length) == 1)},
    {k: "backend", ok: (.backend.v == "local")},
    {k: "paneAll", ok: (.paneAll.v == true)},
    {k: "dark", ok: (.dark.v == true)},
    {k: "desktopSessionSort", ok: (.desktopSessionSort.v == "created")},
    {k: "autoLoadRemoteImages", ok: (.autoLoadRemoteImages.v == true)},
    {k: "autoUpdateCheck", ok: (.autoUpdateCheck.v == false)},
    {k: "updateCheckedAt", ok: (.updateCheckedAt.v == $now)},
    {k: "updateNotified", ok: (.updateNotified.v == 990)},
    {k: "localCwd", ok: (.localCwd.v == $localCwd)},
    {k: "remoteClaude", ok: ((.remoteClaude.v // []) as $r | ($r | index("local/autoTitle=false")) != null
      and ($r | index("local/autoCompactPercent=42")) != null
      and ($r | index("local/defaultHarness=agy")) != null
      and ($r | index($host + "/autoTitle=false")) != null)}
    ] | map(select(.ok | not) | .k) | join("、")' <<<"$json" 2>&1) || bad="zeta.json 读不了"
  WHY="zeta.json 里这几项不对：$bad"
  [[ $bad != *remoteHosts* ]] ||
    WHY+="（设备清单现在是 $(jq -c '.remoteHosts.v // "[]" | fromjson? // [] | map({id, name, target})' <<<"$json")）"
  [[ -z $bad ]]
}
pins_ok() {
  WHY="核心的置顶文件（$PINNED_FILE）里没有 $ID"
  grep -qx core-pinned <<<"$SNAP"
}
drafts_ok() {
  local raw
  raw=$(snap_field drafts)
  WHY="没有 files/hub/zeta_drafts.json"
  [[ -n $raw ]] || return 1
  WHY="zeta_drafts.json 里的草稿不对"
  jq -e --arg id "$ID" --arg nd "$NEW_DRAFT" --arg sd "$SESSION_DRAFT" --arg img "$IMAGE_ID" '.drafts.v | fromjson | .drafts |
    (map(select(.key == "new" and .text == $nd)) | length == 1)
    and (map(select((.key | endswith($id)) and .text == $sd and (.images | map(.id) | index($img) != null))) | length == 1)' \
    <<<"$raw" >/dev/null 2>&1 || return 1
  WHY="草稿图片 files/hub/drafts/$IMAGE_ID 不在或内容不同"
  [[ $(snap_field image) == "$PNG_MD5" ]]
}
prompts_ok() {
  WHY="zeta.json 里没有这条常用指令"
  json_check '.savedPrompts.v | fromjson | map(select(.id == $id and .text == $text)) | length == 1' \
    --arg id "$PROMPT_ID" --arg text "$PROMPT_TEXT"
}
android_ok() {
  WHY="zeta.xml 里 Android 自己的设置（keepScreenOn）没了"
  grep -qx android-kept <<<"$SNAP"
}

# 本机自定义名搬进中枢：新版本启动后 zeta.json 里有它，zeta.xml 里那一项删掉了（只在升级后核对）
localname_ok() {
  WHY="zeta.json 里没有从 zeta.xml 搬来的本机自定义名"
  json_check '.localName.v == $name' --arg name "$LOCAL_NAME" || return 1
  WHY="本机自定义名搬进 zeta.json 后，zeta.xml 里的 localName 还在"
  ! grep -qx xml-localname <<<"$SNAP"
}

CATS=(settings pins drafts prompts android)

echo "冷启动 $FROM，打开常用指令确认它读得出 files/hub/zeta.json"
vd launch >/dev/null
if ! wait_text '^添加附件$' 40 || ! vd tap-text '^添加附件$' >/dev/null ||
  ! wait_text '^常用指令$' 10 || ! vd tap-text '^常用指令$' >/dev/null ||
  ! wait_text '^升级测试指令$' 30; then
  echo "旧版本 $FROM 没在常用指令列表里显示放进 files/hub/zeta.json 的指令：放的数据它不认，这次升级测试不算数"
  vd shot old-no-prompt.png >/dev/null
  exit 1
fi
vd shot old.png >/dev/null
snapshot
for c in "${CATS[@]}"; do
  if ! "${c}_ok"; then
    echo "$FROM 跑过以后 $c 不在了：$WHY"
    exit 1
  fi
done
# 旧版本跑过以后，本机自定义名要么还在 zeta.xml（v0.7.30：它不搬），要么已经在 zeta.json（v0.7.31 起旧版本自己搬）；
# 两处都没有就是数据没放成
if ! grep -qx xml-localname <<<"$SNAP" && ! json_check '.localName.v == $name' --arg name "$LOCAL_NAME"; then
  echo "$FROM 跑过以后本机自定义名既不在 zeta.xml 也不在 zeta.json，这次升级测试不算数"
  exit 1
fi
CATS+=(localname)

# ---- 覆盖安装当前构建，核对五类数据与界面 ----
echo "覆盖安装当前构建（$NEW_VERSION）"
install_apk "$NEW_APK"
[[ $(installed_version) == "$NEW_VERSION" ]] || { echo "装上的不是 $NEW_VERSION：$(installed_version)"; exit 1; }
vd launch >/dev/null

deadline=$((SECONDS + 90))
while :; do
  snapshot
  done_all=1
  for c in "${CATS[@]}"; do
    "${c}_ok" || done_all=''
  done
  [[ -z $done_all ]] || break
  ((SECONDS < deadline)) || break
  sleep 0.5
done

# 用户看得到：新对话的输入框里是那份草稿（冷启动无 zeta_drafts.xml 时由中枢 drafts.list 回填）
wait_text "^$NEW_DRAFT\$" 40 && ui_draft=1 || ui_draft=''
vd shot new.png >/dev/null

# 常用指令：照用户的做法打开输入栏 + 号菜单里的「常用指令」，列表里要有这一条
ui_prompt=''
if vd tap-text '^添加附件$' >/dev/null && wait_text '^常用指令$' 10 && vd tap-text '^常用指令$' >/dev/null &&
  wait_text '^升级测试指令$' 20; then
  ui_prompt=1
fi
vd shot prompts.png >/dev/null
snapshot

fail=0
row() { printf '%-10s %-6s %s\n' "$1" "$2" "$3"; }
echo
row 类别 结果 说明
for c in "${CATS[@]}"; do
  if "${c}_ok"; then
    status=通过 note=''
  else
    status=失败 note=$WHY fail=1
  fi
  row "$c" "$status" "$note"
done
if [[ -n $ui_draft ]]; then row 界面草稿 通过 "输入框里是新对话的草稿"; else row 界面草稿 失败 "输入框里没出现新对话的草稿"; fail=1; fi
if [[ -n $ui_prompt ]]; then row 界面指令 通过 "常用指令列表里有这一条"; else row 界面指令 失败 "常用指令列表里没出现这一条"; fail=1; fi
((fail == 0)) || { echo "从 $FROM 升级到 $NEW_VERSION 有数据没过来"; exit 1; }
echo "从 $FROM 升级到 $NEW_VERSION：设备清单、设置、置顶、草稿、常用指令、本机自定义名都在"
