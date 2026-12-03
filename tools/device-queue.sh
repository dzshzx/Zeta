# shellcheck shell=bash
# 排队拿设备租约（tools/phone-lock），由 tools/phone-run 和 tools/devicetest source。
# 调用方先设好 ZETA_PHONE_TICKET（排队号，一般是自己的进程号：先来先到，这个进程没了号就作废）。

# wait_device <种类> <最多等几秒> <放说明的临时文件>：等到拿到种类 <种类>（emu、dev）的租约才返回；排队的情况变了才说一声。
# 等满还没拿到时说明原因、以退出码 75 退出。
wait_device() {
  local kind=$1 wait=$2 err=$3 start=$SECONDS said='' msg
  until "$(dirname "${BASH_SOURCE[0]}")/phone-lock" "$kind" 2>"$err"; do
    if ((SECONDS - start >= wait)); then
      echo "排了 $wait 秒还没拿到测试版：$(cat "$err")" >&2
      exit 75
    fi
    msg=$(cat "$err")
    [[ $msg == "$said" ]] || { said=$msg; echo "等测试版：$msg"; }
    sleep 2
  done
  rm -f "$err"
}
