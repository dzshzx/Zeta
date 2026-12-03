#!/bin/bash
# 附件菜单的「拍照」交给系统相机：点了打开模拟器自带的相机，拍一张、确认，回到聊天页，核对照片的缩略图进了输入栏、
# 原文件复制进了 Debian（~/.cache/zeta-dev/files/<目录>/IMG_<时间>.jpg）。最后把照片从输入栏移掉，不留在草稿里。
# 菜单里有「拍照」、取消拍照后输入栏不多东西、照片文件删掉、移除时删掉 Debian 里那份由 ComposerPhotosTest 测（相机由测试接手）；
# 这里只留真的系统相机。不发消息，不起对话。相机界面的控件名（快门、完成）是模拟器自带相机（com.android.camera2）的。
#   ZETA_PHONE_OWNER=<任务名> tools/phone-run tools/phone-tests/composer-camera.sh
set -euo pipefail
. "$ZETA_ROOT/tools/phone-tests/lib.sh"

FILES=${HOSTS%/hosts}/files
SHOTS=/data/user/0/$PKG/cache/camera
copies() { android "ls -d $FILES/*/IMG_*.jpg 2>/dev/null; true" | tr -d '\r'; }
# 以前的测试留下的先清掉，下面按「有没有」判断
android "for f in $FILES/*/IMG_*.jpg; do [ -f \"\$f\" ] && rm -rf \"\${f%/*}\"; done; rm -rf $SHOTS; true"

new_chat
vd tap-text '^添加附件$' >/dev/null
wait_text '^拍照$' 5 || { echo "附件菜单没打开：$(vd nodes | head -20)"; exit 1; }
vd tap-text '^拍照$' >/dev/null
if ! wait_text '^快门$' 20; then
  echo "点了「拍照」相机没开：$(vd nodes | head -20)"
  vd shot no-camera.png >/dev/null
  exit 1
fi
# 快门露出来时相机还可能没准备好，头一两下点按会丢：点到出现确认这一步为止
shutter() {
  vd tap-text '^快门$' >/dev/null || true
  wait_text '^完成$' 3
}
if ! until_ok 24 shutter; then
  echo "按了快门没到确认这一步：$(vd nodes | head -20)"
  vd shot no-review.png >/dev/null
  exit 1
fi
vd tap-text '^完成$' >/dev/null

# 缩小图做好之前输入栏里先是带文件名的小标签（名字是文字），做好了才是缩略图（名字是说明，第四列）
thumbnail() { [[ -n $(vd nodes '^IMG_[0-9_]+\.jpg$' | awk -F'\t' '$4 != ""') ]]; }
if ! until_ok 20 thumbnail; then
  echo "回到聊天页后输入栏里没出现照片的缩略图：$(vd nodes | head -20)"
  vd shot no-thumbnail.png >/dev/null
  exit 1
fi
vd shot attached.png >/dev/null
has_copy() { [[ -n $(copies) ]]; }
if ! until_ok 15 has_copy; then
  echo "照片没复制进 Debian：$(android "ls $FILES | tail -5")"
  exit 1
fi
copied=$(copies | sed "s|.*/||")

# 收尾：把照片从输入栏拿掉，不留在草稿里
removed() {
  [[ -z $(vd nodes '^移除$') ]] && return 0
  vd tap-text '^移除$' >/dev/null || true
  return 1
}
until_ok 5 removed || echo "收尾时输入栏里的照片没移掉：$(vd nodes '^IMG_' | head -3)"
echo "系统相机拍的照片进了输入栏、复制进了 Debian（$copied）"
