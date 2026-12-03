#!/bin/bash
# 输入框的光标跟着文字走（docs/ui.md「补上游缺口」里输入框那一条，要真的输入法才出现，单元测试测不到）：
# 从深链打开「外观与主题」，点「界面缩放」开输入对话框，点清除，再在系统输入法的键盘上依次点 9、5，框里应是 95；
# 光标没跟到末尾时第二个字插到前面，成了 59。最后按返回关掉对话框，不改缩放。
# 字要经输入法进来：vd text（input text）发的是按键事件，输入框自己处理，不经输入法，这一条测不出来。所以点的是键盘上的键
# （键盘是最上层的窗口，vd nodes 列出它的按键，排在输入框前面）。输入法只服务全局焦点所在的屏，下一行让 phone-run 把测试版开在设备的主屏上。
# 手机的主屏是用户在用的：上手机要经维护者同意，再加 ZETA_ALLOW_PHONE_MAIN=1。
# phone-run: --main
#   ZETA_PHONE_OWNER=<任务名> tools/phone-run tools/phone-tests/textfield-cursor.sh
set -euo pipefail
. "$ZETA_ROOT/tools/phone-tests/lib.sh"

fail() {
  echo "$1（看 $2）"
  vd nodes --main >"${2%.png}-nodes.txt" || true
  exit 1
}
# shown <正则>：主屏上有文字或说明对得上的控件
shown() { [[ -n $(vd nodes --main "$1") ]]; }
# grep 读完整段再判断：grep -q 提前退出时 dumpsys 会报 Broken pipe
ime_shown() { android "dumpsys input_method | grep mInputShown=true >/dev/null"; }
# expect <说明> <截图名> <命令…>：10 秒内命令成功就返回，否则截图、失败退出
expect() {
  local what=$1 shot=$2
  shift 2
  until_ok 10 "$@" || { vd shot --main "$shot" >/dev/null; fail "10 秒没等到：$what" "$shot"; }
}

android "am start --display 0 --activity-single-top -n $PKG/com.dzshzx.zeta.ui.MainActivity --es com.dzshzx.zeta.extra.SETTINGS_PAGE Appearance >/dev/null"
expect "外观与主题页" 01-appearance.png shown '^界面缩放$'
vd tap-text --main '^界面缩放$' >/dev/null
expect "缩放输入框和清除键" 02-dialog.png shown '^清除$'
# 对话框打开时输入框自己拿焦点、弹键盘
expect "输入法弹出来" 02-dialog.png ime_shown
vd tap-text --main '^清除$' >/dev/null
expect "清除后键盘上的 9" 03-cleared.png shown '^9$'
vd shot --main 03-cleared.png >/dev/null
vd tap-text --main '^9$' >/dev/null
# 框里有了 9（键盘上的 9 也算一个，所以数到两个）再点 5
typed_nine() { (($(vd nodes --main '^9$' | wc -l) >= 2)); }
expect "框里出现 9" 04-nine.png typed_nine
vd tap-text --main '^5$' >/dev/null
typed_two() { shown '^(95|59)$'; }
expect "框里出现两个字" 05-typed.png typed_two
vd shot --main 05-typed.png >/dev/null
fields=$(vd nodes --main '^(95|59)$' | cut -f3)
android "input keyevent KEYCODE_BACK; input keyevent KEYCODE_BACK"
case $fields in
95) echo "光标跟到了末尾：95" ;;
59) echo "光标停在开头：输入 9、5 得到 59（看 05-typed.png）" && exit 1 ;;
*) echo "框里不是 95 也不是 59：[$fields]（看 05-typed.png）" && exit 1 ;;
esac
