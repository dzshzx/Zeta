#!/bin/bash
# 升级测试：装上一个正式版，放进设备清单、设置、置顶、草稿和常用指令，覆盖安装当前构建，核对数据都在；
# 当前构建带一次性迁移（设置、置顶、草稿各一个完成标记，记在 zeta.xml）时，另核对每个标记写上的那一刻它的数据已经在新位置。
#   tools/tag-apk && ZETA_PHONE_OWNER=<任务名> tools/phone-run tools/phone-tests/upgrade.sh
# （成套验收 tools/acceptance 会先跑 tools/tag-apk。）只在模拟器上跑：要换装旧版本、改测试版的数据目录。
#
# 上一个正式版：模拟器上只有测试版，所以是当前提交之前最近一个 vX.Y.Z tag 的代码按测试版构建的包（tools/tag-apk 的缓存，
# 没有就失败并说明怎么准备）。ZETA_UPGRADE_FROM=vX.Y.Z 指定别的 tag。
#
# 放数据：旧版本的数据在测试版的私有目录里——shared_prefs/zeta.xml（设备清单 remoteHosts、归中枢的设置、置顶 pinnedSessions、
# 常用指令 savedPrompts）、shared_prefs/zeta_drafts.xml（草稿）、files/drafts/<图片号>（草稿里的图片）。脚本以测试版自己的身份
# （run-as）按旧版本的存法写进去：zeta.xml 保留原有的 Linux 环境等设置（没有它们旧版本会当成没装环境），只把要测的几项
# 换成测试值，shared_prefs 里别的文件原样抄过去；再冷启动旧版本，等它在输入框里显示出新对话的草稿（说明旧版本认得这份数据），
# 核对它跑过之后数据还在旧位置，然后才装当前构建。置顶的会话是摆在 Debian 里的一份测试会话（核心只给存在的会话置顶）；
# 测试的远程主机关着连接（off），不会去连。
#
# 新位置：files/hub/zeta.json（设备清单、设置、常用指令；置顶先进这里，中枢再把它迁到核心，核心记在 Debian 的
# ~/.config/zeta-dev/pinned，迁完从 zeta.json 删掉，两处有一处就算在），files/hub/zeta_drafts.json 与 files/hub/drafts/。
# 常用指令没有完成标记，用户打开输入栏的「常用指令」列表时才搬，脚本照这样打开它再核对。只看这些文件、界面和完成标记，
# 不看迁移代码怎么做。
#
# 不破坏环境：测试前把测试版的 shared_prefs、files/hub、files/drafts 挪到 /data/local/tmp 下（同一个分区里改名，所有者和
# SELinux 标签不变），测完删掉测试写的、挪回原样。不卸载、不 pm clear：uid 不变，root 授权和密钥库里 Zeta 的 ssh 密钥都还在。
# 换装旧版本时系统会把测试版从无障碍启用列表里拿掉，收尾时只把测试版这一项追加回去。脚本前后各记一次 uid、通知权限、
# 默认数字助理、无障碍，收尾后和测试前不同就算失败。上次中途被打断留下的备份，开头先挪回去。测完删掉测试会话和核心里它的置顶。
# shellcheck disable=SC2016 # 单引号里的是 jq、awk 的程序和交给设备上 shell 的命令，本来就不该由这里展开
set -euo pipefail
. "$ZETA_ROOT/tools/phone-tests/lib.sh"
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

# 测试值。设置都取和默认不同的值，迁过去以后才看得出是不是原样
ID=$(cat /proc/sys/kernel/random/uuid)
SESSION_DIR=/tmp/zeta-upgrade-test
HOST_ID=r-upgrade # 远程主机的编号要以 r- 开头，否则读的时候当坏条目跳过（RemoteHosts.decode）
HOST_NAME=升级测试主机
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
# 要测的 zeta.xml 键：放测试值前先去掉原有的；三个完成标记也去掉（旧版本没有它们）
TESTED_KEYS="remoteHosts backend paneAll sessionSort dark autoLoadRemoteImages autoUpdateCheck updateCheckedAt updateNotified \
remoteClaude autoCompact autoCompactPercent autoTitle harness keepScreenOn pinnedSessions savedPrompts \
hubMigratedSettings hubMigratedPins hubMigratedDrafts"
MARKERS=(hubMigratedSettings hubMigratedPins hubMigratedDrafts)

# xml_text：把字符串转成 XML 文本里的写法（SharedPreferences 写字符串值时就这么转）
xml_text() { sed -e 's/&/\&amp;/g' -e 's/</\&lt;/g' -e 's/>/\&gt;/g' -e 's/"/\&quot;/g'; }

hosts_json=$(jq -nc --arg id "$HOST_ID" --arg name "$HOST_NAME" \
  '[{id: $id, name: $name, target: "ssh://zeta-upgrade@127.0.0.1:1", home: "/home/zeta-upgrade", cwd: "/home/zeta-upgrade", off: true}]')
prompts_json=$(jq -nc --arg id "$PROMPT_ID" --arg text "$PROMPT_TEXT" '[{id: $id, name: "升级测试指令", text: $text}]')
drafts_json=$(jq -nc --arg id "$ID" --arg nd "$NEW_DRAFT" --arg sd "$SESSION_DRAFT" --arg img "$IMAGE_ID" \
  --argjson bytes "$PNG_BYTES" --argjson at "$NOW_MS" '{version: 1, drafts: [
    {key: "new", text: $nd, selection: [($nd | length), ($nd | length)], images: [], files: [], at: $at},
    {key: $id, text: $sd, selection: [0, 0], images: [{id: $img, type: "image/png", bytes: $bytes}], files: [], at: ($at - 1000)}]}')

seed_lines() {
  cat <<EOF
    <string name="remoteHosts">$(xml_text <<<"$hosts_json")</string>
    <string name="backend">local</string>
    <boolean name="paneAll" value="true" />
    <boolean name="dark" value="true" />
    <string name="sessionSort">created</string>
    <boolean name="autoLoadRemoteImages" value="true" />
    <boolean name="autoUpdateCheck" value="false" />
    <long name="updateCheckedAt" value="$NOW_MS" />
    <int name="updateNotified" value="990" />
    <boolean name="autoTitle" value="false" />
    <int name="autoCompactPercent" value="42" />
    <set name="remoteClaude">
        <string>$HOST_ID/autoTitle=false</string>
    </set>
    <boolean name="keepScreenOn" value="false" />
    <set name="pinnedSessions">
        <string>$ID</string>
    </set>
    <string name="savedPrompts">$(xml_text <<<"$prompts_json")</string>
EOF
}

# 从旧 zeta.xml 去掉 TESTED_KEYS 的各项（单行的、跨行的 set 和字符串），在 </map> 前插入种子文件的各行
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
AAPT2=$(find "${ANDROID_HOME:-$HOME/Android/Sdk}/build-tools" -name aapt2 -type f 2>/dev/null | sort -V | tail -n 1)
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

# ---- 备份，装旧版本，放数据 ----
android "am force-stop $PKG; rm -rf $BK $WORK; mkdir -p $BK/files $WORK; \
for p in shared_prefs files/hub files/drafts; do [ -e $D/\$p ] && mv $D/\$p $BK/\$p; done; am force-stop $PKG; true"
android "[ -f $BK/shared_prefs/zeta.xml ]" || { echo "测试版没有 zeta.xml，没法保留它的 Linux 环境设置"; exit 1; }

echo "装 $FROM（$OLD_VERSION）"
install_apk "$OLD_APK"
[[ $(installed_version) == "$OLD_VERSION" ]] || { echo "装上的不是 $OLD_VERSION：$(installed_version)"; exit 1; }

seed_session "$ID" "$SESSION_DIR" "upgrade test question" "upgrade test answer"
seed_lines | vd sh --stdin "cat > $WORK/seed.xml"
printf '%s\n' "$FILTER_AWK" | vd sh --stdin "cat > $WORK/filter.awk"
printf '<?xml version='"'"'1.0'"'"' encoding='"'"'utf-8'"'"' standalone='"'"'yes'"'"' ?>\n<map>\n    <string name="drafts">%s</string>\n</map>\n' \
  "$(xml_text <<<"$drafts_json")" | vd sh --stdin "cat > $WORK/zeta_drafts.xml"
base64 -d <<<"$PNG_B64" | vd sh --stdin "cat > $WORK/image"
android "chmod 644 $WORK/*"
# 以测试版自己的身份写（run-as）：文件的所有者和 SELinux 标签就是应用自己写出来的样子。停、写、再停在同一条命令里，
# 免得系统重新绑定通知监听时拉起来的进程先读到半份数据
android "am force-stop $PKG; \
awk -v keys='$TESTED_KEYS' -v seed=$WORK/seed.xml -f $WORK/filter.awk $BK/shared_prefs/zeta.xml | \
  run-as $PKG sh -c 'mkdir -p shared_prefs files/drafts && cat > shared_prefs/zeta.xml' && \
run-as $PKG sh -c 'cat > shared_prefs/zeta_drafts.xml' < $WORK/zeta_drafts.xml && \
for x in $BK/shared_prefs/*.xml; do case \${x##*/} in zeta.xml | zeta_drafts.xml) ;; *) run-as $PKG sh -c \"cat > shared_prefs/\${x##*/}\" < \$x ;; esac; done && \
run-as $PKG sh -c 'cat > files/drafts/$IMAGE_ID' < $WORK/image; rc=\$?; am force-stop $PKG; exit \$rc"
for k in remoteHosts pinnedSessions savedPrompts rootfs; do
  [[ -n $(vd prefs "$k") ]] || { echo "放进 zeta.xml 的数据不全：没有 $k"; exit 1; }
done

# old_data_ok：数据还在旧位置（旧版本跑过以后看一次）
old_data_ok() {
  local missing=() k
  for k in remoteHosts paneAll sessionSort pinnedSessions savedPrompts; do
    [[ -n $(vd prefs "$k") ]] || missing+=("zeta.xml 的 $k")
  done
  vd prefs remoteHosts | grep -q "$HOST_ID" || missing+=("zeta.xml 设备清单里的 $HOST_ID")
  android "grep -q '$ID' $D/shared_prefs/zeta_drafts.xml" || missing+=("zeta_drafts.xml 里这个会话的草稿")
  [[ $(android "md5sum $D/files/drafts/$IMAGE_ID 2>/dev/null" | cut -d' ' -f1) == "$PNG_MD5" ]] || missing+=("files/drafts/$IMAGE_ID")
  ((${#missing[@]} == 0)) || { echo "旧版本跑过以后数据不在了：${missing[*]}"; return 1; }
}

echo "冷启动 $FROM，等它在输入框里显示新对话的草稿"
vd launch >/dev/null
if ! wait_text "^$NEW_DRAFT\$" 40; then
  echo "40 秒内 $FROM 没在输入框里显示新对话的草稿：放的数据它不认，这次升级测试不算数"
  vd shot old-no-draft.png >/dev/null
  exit 1
fi
vd shot old.png >/dev/null
old_data_ok || exit 1
# 旧版本已经有中枢（自己会迁）时，后面的迁移标记就不归当前构建管
OLD_HAS_HUB=$(android "[ -d $D/files/hub ] && echo 1 || true" | tr -d '\r')

# ---- 覆盖安装当前构建，等迁移 ----
echo "覆盖安装当前构建（$NEW_VERSION）"
install_apk "$NEW_APK"
[[ $(installed_version) == "$NEW_VERSION" ]] || { echo "装上的不是 $NEW_VERSION：$(installed_version)"; exit 1; }
vd launch >/dev/null

# snapshot：一次读出要核对的全部：三个标记、zeta.json、zeta_drafts.json、草稿图片的 md5、核心的置顶里有没有这个会话
SNAP=''
snapshot() {
  SNAP=$(android "for m in ${MARKERS[*]}; do grep -q \"name=\\\"\$m\\\" value=\\\"true\\\"\" $D/shared_prefs/zeta.xml && echo \"marker \$m\"; done; \
echo -n 'json '; cat $D/files/hub/zeta.json 2>/dev/null | tr -d '\n'; echo; \
echo -n 'drafts '; cat $D/files/hub/zeta_drafts.json 2>/dev/null | tr -d '\n'; echo; \
echo \"image \$(md5sum $D/files/hub/drafts/$IMAGE_ID 2>/dev/null | cut -d' ' -f1)\"; \
grep -qE '^$ID( |\$)' $PINNED_FILE 2>/dev/null && echo core-pinned; \
grep -q 'name=\"keepScreenOn\" value=\"false\"' $D/shared_prefs/zeta.xml && echo android-kept; true" | tr -d '\r')
}
snap_field() { sed -n "s/^$1 //p" <<<"$SNAP"; }
marker_set() { grep -qx "marker $1" <<<"$SNAP"; }

# 各类数据在新位置的核对：对上时返回 0，对不上时把差在哪写进 WHY
WHY=''
json_check() {
  local json filter=$1
  shift
  json=$(snap_field json)
  [[ -n $json ]] || { WHY="没有 files/hub/zeta.json"; return 1; }
  jq -e "$@" "$filter" <<<"$json" >/dev/null 2>&1
}
settings_ok() {
  local json bad
  json=$(snap_field json)
  WHY="没有 files/hub/zeta.json"
  [[ -n $json ]] || return 1
  # 逐项核对，对不上的列出键名（不打印值：zeta.json 里还有别的设置）
  bad=$(jq -r --arg host "$HOST_ID" --arg name "$HOST_NAME" --argjson now "$NOW_MS" '[
    {k: "remoteHosts", ok: ((.remoteHosts.v // "[]" | fromjson | map(select(.id == $host and .name == $name and .off == true)) | length) == 1)},
    {k: "paneAll", ok: (.paneAll.v == true)},
    {k: "dark", ok: (.dark.v == true)},
    {k: "desktopSessionSort", ok: (.desktopSessionSort.v == "created")},
    {k: "autoLoadRemoteImages", ok: (.autoLoadRemoteImages.v == true)},
    {k: "autoUpdateCheck", ok: (.autoUpdateCheck.v == false)},
    {k: "updateCheckedAt", ok: (.updateCheckedAt.v == $now)},
    {k: "updateNotified", ok: (.updateNotified.v == 990)},
    {k: "remoteClaude", ok: ((.remoteClaude.v // []) as $r | ($r | index("local/autoTitle=false")) != null
      and ($r | index("local/autoCompactPercent=42")) != null and ($r | index($host + "/autoTitle=false")) != null)}
    ] | map(select(.ok | not) | .k) | join("、")' <<<"$json" 2>&1) || bad="zeta.json 读不了"
  WHY="zeta.json 里这几项不对：$bad"
  # 设备清单里只有测试放的那一台，列出各台的编号、名字和地址，看得出差在哪
  [[ $bad != *remoteHosts* ]] ||
    WHY+="（设备清单现在是 $(jq -c '.remoteHosts.v // "[]" | fromjson? // [] | map({id, name, target})' <<<"$json")）"
  [[ -z $bad ]]
}
pins_ok() {
  WHY="置顶既不在 zeta.json 的 pinnedSessions 里，也不在核心的置顶里"
  grep -qx core-pinned <<<"$SNAP" && return 0
  json_check '.pinnedSessions.v | index($id) != null' --arg id "$ID"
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

declare -A marker_of=([settings]=hubMigratedSettings [pins]=hubMigratedPins [drafts]=hubMigratedDrafts)
declare -A early=() # 标记写了而数据还没到的那一类，记下当时差在哪
# 常用指令没有完成标记，中枢在用户打开常用指令列表时才从旧位置搬（HubComposerBridge 的 loadPrompts），放在后面单独核对
CATS=(settings pins drafts android)
# 轮询到全部对上（有标记的三类标记也写了）或 90 秒截止；每一轮都核对「标记写了，数据就得在」
deadline=$((SECONDS + 90))
while :; do
  snapshot
  done_all=1
  for c in "${CATS[@]}"; do
    if "${c}_ok"; then
      [[ -n $OLD_HAS_HUB || -z ${marker_of[$c]:-} ]] || marker_set "${marker_of[$c]}" || done_all=''
    else
      done_all=''
      if [[ -n ${marker_of[$c]:-} ]] && marker_set "${marker_of[$c]}" && [[ -z ${early[$c]:-} ]]; then
        early[$c]=$WHY
        echo "${marker_of[$c]} 已写，数据却不在新位置：$WHY"
      fi
    fi
  done
  [[ -z $done_all ]] || break
  ((SECONDS < deadline)) || break
  sleep 0.5
done
vd shot new.png >/dev/null

# 用户看得到：新对话的输入框里是那份草稿
wait_text "^$NEW_DRAFT\$" 20 && ui_draft=1 || ui_draft=''

# 常用指令：照用户的做法打开输入栏 + 号菜单里的「常用指令」，列表里要有这一条，之后 zeta.json 里也要有
ui_prompt=''
if vd tap-text '^添加附件$' >/dev/null && wait_text '^常用指令$' 10 && vd tap-text '^常用指令$' >/dev/null &&
  wait_text '^升级测试指令$' 20; then
  ui_prompt=1
fi
vd shot prompts.png >/dev/null
deadline=$((SECONDS + 20))
until snapshot && prompts_ok || ((SECONDS >= deadline)); do sleep 0.5; done
CATS+=(prompts)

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
  m=${marker_of[$c]:-}
  if [[ -n $m && -z $OLD_HAS_HUB ]]; then
    if [[ -n ${early[$c]:-} ]]; then
      status=失败 fail=1 note="${note:+$note；}标记写上时数据不在新位置（当时：${early[$c]}）"
    elif ! marker_set "$m"; then
      status=失败 fail=1 note="${note:+$note；}90 秒内没写完成标记 $m"
    else
      note="${note:+$note；}标记 $m 写上时数据已在"
    fi
  fi
  row "$c" "$status" "$note"
done
if [[ -n $ui_draft ]]; then row 界面草稿 通过 "输入框里是新对话的草稿"; else row 界面草稿 失败 "输入框里没出现新对话的草稿"; fail=1; fi
if [[ -n $ui_prompt ]]; then row 界面指令 通过 "常用指令列表里有这一条"; else row 界面指令 失败 "常用指令列表里没出现这一条"; fail=1; fi
[[ -z $OLD_HAS_HUB ]] || echo "（$FROM 自己已有中枢目录，迁移标记不归当前构建核对）"
((fail == 0)) || { echo "从 $FROM 升级到 $NEW_VERSION 有数据没过来"; exit 1; }
echo "从 $FROM 升级到 $NEW_VERSION：设备清单、设置、置顶、草稿、常用指令都在"
