#!/bin/bash
# 附件菜单的「拍照」：点了打开系统相机，拍一张、确认，核对照片的缩略图进了输入栏、原文件复制进了 Debian
# （~/.cache/zeta-dev/files/<目录>/IMG_<时间>.jpg）；再开一次相机、不拍就返回，核对输入栏里没多东西、缓存里没留下空文件。
# 不发消息，不起对话。相机界面的控件名（快门、完成）是模拟器自带相机（com.android.camera2）的。
#   ZETA_PHONE_OWNER=<任务名> tools/phone-run tools/phone-tests/composer-camera.sh
set -euo pipefail
. "$ZETA_ROOT/tools/phone-tests/lib.sh"

FILES=${HOSTS%/hosts}/files
SHOTS=/data/user/0/$PKG/cache/camera
copies() { android "ls -d $FILES/*/IMG_*.jpg 2>/dev/null; true" | tr -d '\r'; }
cached() { android "ls $SHOTS 2>/dev/null; true" | tr -d '\r'; }
# 以前的测试留下的先清掉，下面按「有没有」判断
android "for f in $FILES/*/IMG_*.jpg; do [ -f \"\$f\" ] && rm -rf \"\${f%/*}\"; done; rm -rf $SHOTS; true"

# open_camera：从附件菜单打开相机，等到快门出现
open_camera() {
  vd tap-text '^添加附件$' >/dev/null
  if ! wait_text '^拍照$' 5; then
    echo "附件菜单里没有「拍照」：$(vd nodes | head -20)"
    vd shot no-menu-item.png >/dev/null
    exit 1
  fi
  vd tap-text '^拍照$' >/dev/null
  if ! wait_text '^快门$' 20; then
    echo "点了「拍照」相机没开：$(vd nodes | head -20)"
    vd shot no-camera.png >/dev/null
    exit 1
  fi
}

new_chat
open_camera
# 快门露出来时相机还可能没准备好，头一两下点按会丢：点到出现确认这一步为止
for ((i = 0; i < 8; i++)); do
  vd tap-text '^快门$' >/dev/null || true
  wait_text '^完成$' 3 && break
done
if [[ -z $(vd nodes '^完成$') ]]; then
  echo "按了快门没到确认这一步：$(vd nodes | head -20)"
  vd shot no-review.png >/dev/null
  exit 1
fi
vd tap-text '^完成$' >/dev/null

# 缩小图做好之前输入栏里先是带文件名的小标签（名字是文字），做好了才是缩略图（名字是说明，第四列）
thumbnail() { [[ -n $(vd nodes '^IMG_[0-9_]+\.jpg$' | awk -F'\t' '$4 != ""') ]]; }
for ((i = 0; i < 40; i++)); do
  thumbnail && break
  sleep 0.5
done
if ! thumbnail; then
  echo "输入栏里没出现照片的缩略图：$(vd nodes | head -20)"
  vd shot no-thumbnail.png >/dev/null
  exit 1
fi
vd shot attached.png >/dev/null
for ((i = 0; i < 30; i++)); do
  [[ -n $(copies) ]] && break
  sleep 0.5
done
if [[ -z $(copies) ]]; then
  echo "照片没复制进 Debian：$(android "ls $FILES | tail -5")"
  exit 1
fi
kept=$(cached)
copied=$(copies | sed "s|.*/||")

# 再开一次相机，不拍就返回：输入栏里还是那一张，缓存里没多出文件
open_camera
vd key KEYCODE_BACK >/dev/null
if ! wait_text '^添加附件$' 10; then
  echo "从相机返回后不在聊天页：$(vd nodes | head -20)"
  vd shot after-cancel.png >/dev/null
  exit 1
fi
shown=$(vd nodes '^IMG_[0-9_]+\.jpg$' | wc -l)
if ((shown != 1)) || [[ $(cached) != "$kept" ]]; then
  echo "取消拍照后多了东西：输入栏里 $shown 张，缓存里：$(cached)（取消前：$kept）"
  vd shot after-cancel.png >/dev/null
  exit 1
fi

# 把照片从输入栏拿掉，不留在草稿里
for ((i = 0; i < 5; i++)); do
  [[ -z $(vd nodes '^移除$') ]] && break
  vd tap-text '^移除$' >/dev/null
  sleep 0.5
done
echo "拍的照片进了输入栏、复制进了 Debian（$copied）；取消的那次没留下东西"
