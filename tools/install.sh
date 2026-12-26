#!/bin/bash
# 装机。用法：tools/install.sh [--no-build] | tools/install.sh --release [vX.Y.Z]
#   不带      构建并装测试版（com.dzshzx.zeta.dev，桌面名「Zeta 测试」），默认装到本机的模拟器（emulator-5554，没开就由 tools/emu 开机），
#             ZETA_DEVICE=phone 时装到真机，和用户日常用的正式版并存。开发测试一律用它，一般经 tools/phone-run 调。
#             版本号跟着提交走，比设备上的旧也照装（任务分支可能比别人的旧）。--no-build 装上次构建的包。
#   --release 上线：把 GitHub Release 上的正式版（com.dzshzx.zeta）装到真机，不给 tag 就装最新的 Release。
#             只在用户说上线时由主会话装：命令前要写明 ZETA_PHONE_OWNER=main，没设或是别的名字都不装。不在本机构建、不打 tag（发版见 docs/release.md）：
#             用 gh release download 取 APK、.sha256 和 update.json，经 tools/release check-download 核对 sha256、
#             签名证书（本仓 release/signing-certs.txt 登记的）、包名和版本后再装。要 gh、go 和 Android SDK 的 build-tools。
# 真机路径（ZETA_DEVICE=phone 或 --release）统一经 adb -s <序列号> 并通过 su 提权流式安装（序列号取 ZETA_PHONE_SERIAL 或 git config zeta.phoneSerial）；
# 序列号缺失、误指模拟器、设备离线或签名不符时立即停止，不自动回退、不卸载重装。
# APK 从标准输入交给 pm install -S，真机、模拟器都走这一条路，复用哈希校验，不用先拷到设备上。
set -euo pipefail
cd "$(dirname "$0")/.."
source tools/config.sh
variant=dev build=1 tag=
usage() { echo "用法：tools/install.sh [--no-build] | tools/install.sh --release [vX.Y.Z]" >&2; exit 2; }
for arg in "$@"; do
  case $arg in
    --release) variant=release ;;
    --no-build) build= ;;
    v[0-9]*.[0-9]*.[0-9]*) tag=$arg ;;
    *) usage ;;
  esac
done
[[ $variant == release && -n $build || $variant == dev && -z $tag ]] || usage # --no-build 只给测试版，tag 只给 --release
device=$(zeta_device_kind "$variant")
lease=main
[[ $variant == dev ]] && lease=$([[ $device == emu ]] && echo emu || echo dev)
# 谁能装哪个包由 tools/phone-lock 定；构建或下载前先问一次，被拒绝时不白做。
tools/phone-lock --check "$lease" || exit 2
# 真机序列号没配或误指模拟器时在构建/下载前停下。
serial=$(zeta_device_serial "$device")

if [[ $variant == release ]]; then
  # 上线：装 Release 上的包，核对通过才装；check-download 在标准输出打印核对过的 APK 路径
  dl=$(mktemp -d)
  trap 'rm -rf "$dl"' EXIT
  gh release download ${tag:+"$tag"} --repo dzshzx/Zeta --dir "$dl" \
    --pattern 'Zeta-v*.apk' --pattern 'Zeta-v*.apk.sha256' --pattern update.json
  APK=$(go -C tools/release run . check-download -dir "$dl")
else
  if [[ -n $build ]]; then
    # 构建失败就停，不装旧包；输出只留错误、Kotlin 警告和结果行。
    tools/gradle --console=plain :app:assembleDebug 2>&1 \
      | grep -E '^e: |^w: .*\.kt|BUILD|FAILED|What went wrong|error:' -A3 | cut -c1-400
  fi
  APK=app/build/outputs/apk/debug/app-debug.apk
  [ -f "$APK" ] || { echo "没有 $APK" >&2; exit 1; }
  # 包名对不上（例如上次构建被别的变体覆盖）就不装
  aapt2=$(zeta_aapt2)
  if [[ -n $aapt2 ]]; then
    built=$("$aapt2" dump packagename "$APK")
    [[ $built == com.dzshzx.zeta.dev ]] || { echo "$APK 是 $built 的包，不是测试版：去掉 --no-build 重新构建" >&2; exit 1; }
  fi
fi

# 测试版可以比设备上的旧（-d）：任务分支的提交数可能比别人刚装的少。正式版不允许降级。
pkg=com.dzshzx.zeta.dev
allow_downgrade=1
if [[ $variant == release ]]; then
  pkg=com.dzshzx.zeta
  allow_downgrade=0
fi

tools/phone-lock "$lease" # 先构建/下载，装之前才拿租约：构建的几分钟不占设备；拿到再开模拟器
if [[ $device == emu ]]; then
  tools/emu start
fi
zeta_install_apk "$device" "$serial" "$pkg" "$APK" "$allow_downgrade"
# 仅对真机或显式开启 ZETA_COMPILE_PROFILE=1 时异步触发 speed-profile 预编译，避免拖慢模拟器与 devicetest。
if [[ $device == phone || ${ZETA_COMPILE_PROFILE:-0} == 1 ]]; then
  zeta_adb_root_shell "$device" "$serial" \
    "(cmd package compile -m speed-profile $(zeta_sh_quote "$pkg") </dev/null >/dev/null 2>&1 || true) </dev/null >/dev/null 2>&1 &" \
    </dev/null >/dev/null 2>&1 || true
fi
[[ $variant == dev ]] || echo "正式版已是 $(basename "$APK" .apk)"
