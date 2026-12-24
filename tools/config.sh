# shellcheck shell=bash
# 本机的开发配置，由 tools/ 下的脚本 source。每一项先看环境变量，再看本仓的 git config（zeta.<键>），都没有就用默认值。
# git config 写在本仓的 .git/config 里，不进提交，各个 worktree 共用，设一次就行，例如：
#   git config zeta.phoneSerial <序列号>  # 真机的 adb 序列号（ZETA_DEVICE=phone 或 --release 时必须显式指定）
# 各项的含义和默认值见 docs/testing.md「本机配置」。
#
# 用法：zeta_config <环境变量名> <git config 键> [默认值]，打印取到的值（可能是空的）。
zeta_config() {
  local value=${!1:-}
  [[ -n $value ]] || value=$(git -C "$(dirname "${BASH_SOURCE[0]}")" config --get "zeta.$2" 2>/dev/null || true)
  printf '%s' "${value:-${3:-}}"
}

# POSIX 单引号转义，供拼接远端 Android /system/bin/sh 命令（与 tools/vdisplay/device.go 的 shQuote 一致）。
zeta_sh_quote() {
  printf "'%s'" "${1//\'/\'\"\'\"\'}"
}

# 真机的 adb 序列号；未配置、含空白或误指模拟器时报错退出（只在目标为真机时调）。
zeta_phone_serial() {
  local serial
  serial=$(zeta_config ZETA_PHONE_SERIAL phoneSerial)
  [[ -n $serial ]] || { echo "连真机必须显式指定 adb 序列号：设 ZETA_PHONE_SERIAL，或 git config zeta.phoneSerial <序列号>" >&2; exit 2; }
  [[ $serial != *[[:space:]]* ]] || { echo "真机 adb 序列号不能包含空白字符（现在是 $serial）" >&2; exit 2; }
  [[ $serial != emulator-* ]] || { echo "真机序列号不能是模拟器（现在是 $serial）：请设真实设备的 ZETA_PHONE_SERIAL 或 zeta.phoneSerial" >&2; exit 2; }
  printf '%s' "$serial"
}

# zeta_device_kind [dev|release]：按变体与 ZETA_DEVICE 决定目标设备类型（emu 或 phone）。
# 正式版只在真机上；测试版默认 emu，ZETA_DEVICE=phone 时选真机；其他值立即报错。
zeta_device_kind() {
  local variant=${1:-dev} want=${ZETA_DEVICE:-emu}
  [[ $want == emu || $want == phone ]] || { echo "ZETA_DEVICE 只能是 emu 或 phone（现在是 $want）" >&2; exit 2; }
  if [[ $variant == release ]]; then
    printf '%s' phone
  else
    printf '%s' "$want"
  fi
}

# zeta_device_serial <emu|phone>：返回目标设备的唯一 adb 序列号，缺失或不匹配时停止。
zeta_device_serial() {
  case ${1:-} in
    emu) printf '%s' "$EMU_SERIAL" ;;
    phone) zeta_phone_serial ;;
    *) echo "不支持的设备类型：${1:-（空）}" >&2; exit 2 ;;
  esac
}

# Android SDK 里版本最高的 aapt2 的路径；SDK 在 ANDROID_HOME（默认 ~/Android/Sdk，同 tools/gradle）。没有时打印空的。
zeta_aapt2() {
  local dir="${ANDROID_HOME:-${HOME:-}/Android/Sdk}/build-tools"
  [[ -d $dir ]] || return 0
  find "$dir" -name aapt2 -type f 2>/dev/null | sort -V | tail -n 1
}

# 本机模拟器的 adb：SDK 里的 adb 加上模拟器的序列号（tools/emu 在 5554 端口开它）。tools/emu、tools/devicetest、tools/install.sh 共用。
# shellcheck disable=SC2034 # 由 source 本文件的脚本使用
EMU_SERIAL=emulator-5554
# shellcheck disable=SC2034
ADB=${ANDROID_HOME:-${HOME:-}/Android/Sdk}/platform-tools/adb

# 进程的启动时刻（开机以来的时钟滴答）：和进程号一起认，进程号被重用时不会认错。tools/emu、tools/phone-lock 共用。
zeta_proc_start() {
  local s fields
  [[ -r /proc/$1/stat ]] || return 0
  IFS= read -r s 2>/dev/null <"/proc/$1/stat" || return 0
  read -ra fields <<<"${s##*) }"
  printf '%s' "${fields[19]:-}"
}

# zeta_check_adb_device <序列号>：核对指定序列号的 adb 设备在线且已授权；离线、缺失或未授权时停止，不回退到其他设备。
zeta_check_adb_device() {
  local serial=$1 state
  state=$("$ADB" -s "$serial" get-state 2>/dev/null | tr -d '\r' || true)
  if [[ $state != device ]]; then
    echo "adb 设备 $serial 不可用（状态：${state:-未连接}）；请检查连接与序列号，不自动回退到其他设备" >&2
    return 1
  fi
}

# zeta_adb_root_shell <emu|phone> <序列号> <命令>：在目标设备的 Android 一侧以 root 跑一条命令（保留标准输入）。
# 模拟器（tools/emu）adbd 已是 root；真机统一经 adb -s <序列号> 走 su -c 提权。
zeta_adb_root_shell() {
  local device=$1 serial=$2 cmd=$3
  if [[ $device == phone ]]; then
    "$ADB" -s "$serial" shell -T "su -c $(zeta_sh_quote "$cmd")"
  else
    "$ADB" -s "$serial" shell -T "$cmd"
  fi
}

# zeta_install_apk <emu|phone> <序列号> <包名> <APK> [allow_downgrade=1]：
# 目标设备上装的和这份 sha256 不一样才流式覆盖安装（不先拷到设备）。签名不匹配时停止，绝不卸载重装。
zeta_install_apk() {
  local device=$1 serial=$2 pkg=$3 apk=$4 allow_downgrade=${5:-1}
  local aapt2 want have='' path size flags='-r' out rc=0
  aapt2=$(zeta_aapt2)
  if [[ -n $aapt2 ]] && "$aapt2" dump badging "$apk" 2>/dev/null | grep -q "versionName='0.0.0-fast'"; then
    echo "$apk 是快速检查占位包（0.0.0-fast），不能装到设备：去掉 --no-build 重新构建" >&2
    return 1
  fi
  zeta_check_adb_device "$serial"
  want=$(sha256sum "$apk" | cut -d' ' -f1)
  path=$(zeta_adb_root_shell "$device" "$serial" "pm path $(zeta_sh_quote "$pkg")" </dev/null 2>/dev/null | tr -d '\r' | sed -n 's/^package://p' | head -n 1 || true)
  [[ -z $path ]] || have=$(zeta_adb_root_shell "$device" "$serial" "sha256sum $(zeta_sh_quote "$path")" </dev/null 2>/dev/null | cut -d' ' -f1 || true)
  if [[ $have == "$want" ]]; then
    echo "$pkg 没变，不重装"
    return 0
  fi
  size=$(stat -c %s "$apk")
  [[ $allow_downgrade == 1 ]] && flags='-r -d'
  out=$(zeta_adb_root_shell "$device" "$serial" "timeout 300 pm install $flags -S $size" <"$apk" 2>&1) || rc=$?
  printf '%s\n' "$out"
  if ((rc != 0)) || ! grep -q '^Success' <<<"$out"; then
    if grep -q 'INSTALL_FAILED_UPDATE_INCOMPATIBLE' <<<"$out"; then
      echo "签名不匹配，已停止安装（禁止卸载重装，以免清空数据）" >&2
    fi
    return 1
  fi
  # 已有 Baseline Profile / 运行画像时覆盖安装后顺带触发 speed-profile AOT 编译，避免重装后退回 verify 解释态。
  zeta_adb_root_shell "$device" "$serial" "cmd package compile -m speed-profile $(zeta_sh_quote "$pkg") >/dev/null 2>&1 || true" </dev/null || true
}
